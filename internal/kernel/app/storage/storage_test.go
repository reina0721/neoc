package storage

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/reina0721/neoc/internal/kernel/app"
	kernelconfig "github.com/reina0721/neoc/internal/kernel/config"
	pkgstorage "github.com/reina0721/neoc/pkg/storage"
)

func TestConfigurationAndBorrowedAccess(t *testing.T) {
	binding, err := Configuration()
	if err != nil || binding.CapabilityID != string(ID) || binding.ConfigPath != ConfigPath {
		t.Fatalf("配置绑定 = %#v, %v", binding, err)
	}
	clientType := reflect.TypeOf((*Client)(nil)).Elem()
	if _, exposed := clientType.MethodByName("Close"); exposed {
		t.Fatal("Storage Client exposes shared Close ownership")
	}
}

func TestDisabledAccessReturnsTypedError(t *testing.T) {
	manager, err := pkgstorage.NewManager(t.Context(), &pkgstorage.Config{Driver: pkgstorage.DriverDisabled})
	if err != nil {
		t.Fatalf("NewManager() error = %v", err)
	}
	storageAccess := &access{delegate: fakeLease{current: manager}}
	err = storageAccess.Use(t.Context(), RoutePrimary, func(Client) error { return nil })
	if !errors.Is(err, pkgstorage.ErrDisabled) {
		t.Fatalf("Use() error = %v, want ErrDisabled", err)
	}
}

func TestAccessRoutesAndInvalidatesBorrowedClient(t *testing.T) {
	manager, err := pkgstorage.NewManager(t.Context(), &pkgstorage.Config{
		Driver: pkgstorage.DriverLocal,
		Local:  pkgstorage.LocalConfig{BasePath: t.TempDir()},
	})
	if err != nil {
		t.Fatalf("NewManager() error = %v", err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	storageAccess := &access{delegate: fakeLease{current: manager}}
	var escaped Client
	err = storageAccess.Use(t.Context(), RoutePrimary, func(client Client) error {
		escaped = client
		if _, exposed := client.(pkgstorage.StorageClient); exposed {
			t.Fatal("borrowed Client exposes StorageClient Close ownership")
		}
		if err := client.Put(t.Context(), "objects/value.txt", []byte("value"), pkgstorage.PutOptions{}); err != nil {
			return err
		}
		data, _, err := client.Get(t.Context(), "objects/value.txt")
		if err != nil {
			return err
		}
		if string(data) != "value" {
			t.Fatalf("Get() data = %q", data)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Use() error = %v", err)
	}
	if _, err := escaped.Exists(context.Background(), "objects/value.txt"); !errors.Is(err, pkgstorage.ErrClientUnavailable) {
		t.Fatalf("escaped Exists() error = %v, want ErrClientUnavailable", err)
	}
	if err := storageAccess.Use(t.Context(), RouteObject, func(Client) error { return nil }); !errors.Is(err, pkgstorage.ErrClientUnavailable) {
		t.Fatalf("Use(object) error = %v, want ErrClientUnavailable", err)
	}
	if err := storageAccess.Use(t.Context(), Route("unknown"), func(Client) error { return nil }); !errors.Is(err, pkgstorage.ErrInvalidRoute) {
		t.Fatalf("Use(unknown) error = %v, want ErrInvalidRoute", err)
	}
}

func TestOpenStorageGuardsAccessAfterClose(t *testing.T) {
	snapshot, err := kernelconfig.New(kernelconfig.MapSource("storage", map[string]any{"storage": map[string]any{"driver": "local", "local": map[string]any{"basePath": t.TempDir()}}})).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	backend, stop, err := Open(t.Context(), snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if err := stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := backend.Use(t.Context(), RoutePrimary, func(Client) error { return nil }); !errors.Is(err, app.ErrStopped) {
		t.Fatalf("关闭后的存储借用 = %v", err)
	}
}

func TestDecodeRejectsInvalidRemoteWithoutLeakingSecret(t *testing.T) {
	loader := kernelconfig.New(kernelconfig.MapSource("test", map[string]any{
		"storage": map[string]any{
			"driver": "s3",
			"s3": map[string]any{
				"accessKeyId":     "access",
				"secretAccessKey": "do-not-print",
			},
		},
	}))
	snapshot, err := loader.Load(t.Context())
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	_, err = decode(snapshot)
	if err == nil {
		t.Fatal("decode() error = nil")
	}
	if strings.Contains(err.Error(), "do-not-print") {
		t.Fatalf("decode() leaked secret: %v", err)
	}
}

type fakeLease struct{ current *pkgstorage.StorageManager }

func (f fakeLease) Use(ctx context.Context, use func(*pkgstorage.StorageManager) error) error {
	if ctx == nil {
		return app.ErrNilContext
	}
	return use(f.current)
}

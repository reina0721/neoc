package database

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/reina0721/neoc/internal/kernel/config"
	pkgdatabase "github.com/reina0721/neoc/pkg/database"
)

func TestConfigurationAndBorrowedAccess(t *testing.T) {
	binding, err := Configuration()
	if err != nil || binding.CapabilityID != string(ID) || binding.ConfigPath != ConfigPath {
		t.Fatalf("配置绑定 = %#v, %v", binding, err)
	}
	clientType := reflect.TypeOf((*Client)(nil)).Elem()
	if _, exists := clientType.MethodByName("Close"); exists {
		t.Fatal("Database Client exposes shared Close ownership")
	}
	if _, exists := clientType.MethodByName("Ping"); exists {
		t.Fatal("Database Client exposes owner-only Ping")
	}
	if _, exists := clientType.MethodByName("Stats"); exists {
		t.Fatal("Database Client exposes owner-only Stats")
	}
	resource := &fakeResource{client: &fakeClient{}}
	access := &access{delegate: fakeLease{resource: resource}}
	if err := access.Use(context.Background(), func(client Client) error {
		if _, exposed := client.(pkgdatabase.Resource); exposed {
			t.Fatal("Database Client dynamic value exposes Resource ownership")
		}
		return nil
	}); err != nil {
		t.Fatalf("Access.Use() error = %v", err)
	}
	if err := access.Ping(t.Context()); err != nil {
		t.Fatalf("Access.Ping() error = %v", err)
	}
	if err := access.Ping(nil); !errors.Is(err, pkgdatabase.ErrNilContext) {
		t.Fatalf("Access.Ping(nil) error = %v, want ErrNilContext", err)
	}
	accessType := reflect.TypeOf((*Access)(nil)).Elem()
	if _, exists := accessType.MethodByName("Close"); exists {
		t.Fatal("Database Access exposes shared Close ownership")
	}
	if _, exists := accessType.MethodByName("Stats"); exists {
		t.Fatal("Database Access exposes owner-only Stats")
	}
}

func TestAccessWithinTxUsesOneLease(t *testing.T) {
	snapshot, err := config.New(config.MapSource("database", map[string]any{"database": map[string]any{"driver": "sqlite", "dsn": ":memory:"}})).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	access, closeResource, err := Open(t.Context(), snapshot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := closeResource(context.Background()); err != nil {
			t.Error(err)
		}
	})
	called := false
	if err := access.WithinTx(context.Background(), func(_ context.Context, client Client, tx pkgdatabase.Tx) error {
		called = true
		if client == nil || tx == nil {
			t.Fatal("WithinTx() exposed nil client or transaction")
		}
		return nil
	}); err != nil {
		t.Fatalf("WithinTx() error = %v", err)
	}
	if !called {
		t.Fatal("WithinTx() did not invoke callback")
	}
}

func TestAccessInvalidatesEscapedClientAfterLease(t *testing.T) {
	resource := &fakeResource{client: &fakeClient{}}
	access := &access{delegate: fakeLease{resource: resource}}
	var escaped Client
	if err := access.Use(context.Background(), func(client Client) error {
		escaped = client
		return nil
	}); err != nil {
		t.Fatalf("Access.Use() error = %v", err)
	}
	if _, err := escaped.MigrationStatus(context.Background(), "schema_migrations"); !errors.Is(err, pkgdatabase.ErrClientUnavailable) {
		t.Fatalf("escaped Client error = %v, want ErrClientUnavailable", err)
	}
}

type fakeLease struct{ resource pkgdatabase.Resource }

func (f fakeLease) Use(ctx context.Context, use func(pkgdatabase.Resource) error) error {
	return use(f.resource)
}

type fakeResource struct{ client pkgdatabase.Client }

func (f *fakeResource) Client() pkgdatabase.Client { return f.client }
func (*fakeResource) Ping(context.Context) error   { return nil }
func (*fakeResource) Stats() pkgdatabase.Stats     { return pkgdatabase.Stats{} }
func (*fakeResource) Close() error                 { return nil }

type fakeClient struct{ transactions int }

func (f *fakeClient) WithinTx(ctx context.Context, use func(context.Context, pkgdatabase.Tx) error) error {
	f.transactions++
	return nil
}
func (*fakeClient) MigrationStatus(context.Context, string) (pkgdatabase.MigrationStatus, error) {
	return pkgdatabase.MigrationStatus{}, nil
}

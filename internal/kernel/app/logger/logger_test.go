package logger

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reina0721/neoc/internal/kernel/config"
	kernellogging "github.com/reina0721/neoc/internal/kernel/logging"
	pkglogger "github.com/reina0721/neoc/pkg/logger"
)

func TestConfiguration(t *testing.T) {
	binding, err := Configuration()
	if err != nil || binding.CapabilityID != string(ID) || binding.ConfigPath != ConfigPath {
		t.Fatalf("配置绑定 = %#v, %v", binding, err)
	}
}

func TestDecodeUsesEnvironmentLevelWhenLevelIsMissing(t *testing.T) {
	snapshot, err := config.New(config.MapSource("logger", map[string]any{
		"logger": map[string]any{"environment": "production"},
	})).Load(t.Context())
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	decoded, err := decode(snapshot)
	if err != nil {
		t.Fatalf("decode() error = %v", err)
	}
	if decoded.Environment != pkglogger.EnvironmentProduction || decoded.Level != "" {
		t.Fatalf("decode() = %#v, want production with environment-derived level", decoded)
	}
}

func TestLogTargetChangesAtProductCommit(t *testing.T) {
	baseline := pkglogger.NewTestLogger()
	manager, err := kernellogging.New(baseline)
	if err != nil {
		t.Fatal(err)
	}
	firstPath := filepath.Join(t.TempDir(), "first.log")
	secondPath := filepath.Join(t.TempDir(), "second.log")
	first, closeFirst, err := Open(t.Context(), loggerSnapshot(t, firstPath))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := closeFirst(context.Background()); err != nil {
			t.Error(err)
		}
	})
	manager.Replace(first)
	manager.Logger().Info("first active")
	second, closeSecond, err := Open(t.Context(), loggerSnapshot(t, secondPath))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := closeSecond(context.Background()); err != nil {
			t.Error(err)
		}
	})
	manager.Logger().Info("first before commit")
	manager.Replace(second)
	manager.Logger().Info("second active")
	if err := closeFirst(t.Context()); err != nil {
		t.Fatal(err)
	}
	manager.Restore()
	if err := closeSecond(t.Context()); err != nil {
		t.Fatal(err)
	}
	manager.Logger().Info("baseline restored")
	assertLogContains(t, firstPath, "first active", "first before commit")
	assertLogContains(t, secondPath, "second active")
	if strings.Contains(readLog(t, firstPath), "second active") {
		t.Fatal("提交后仍写入旧文件")
	}
	if entries := baseline.Entries(); len(entries) != 1 || entries[0].Message != "baseline restored" {
		t.Fatalf("基线日志 = %v", entries)
	}
}

func TestOpenFailureKeepsCurrentLogger(t *testing.T) {
	baseline := pkglogger.NewTestLogger()
	manager, err := kernellogging.New(baseline)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = Open(t.Context(), loggerSnapshot(t, filepath.Join(t.TempDir(), "missing", "configured.log")))
	if err == nil {
		t.Fatal("路径无效时应拒绝打开日志")
	}
	manager.Logger().Info("baseline after failure")
	if entries := baseline.Entries(); len(entries) != 1 || entries[0].Message != "baseline after failure" {
		t.Fatalf("候选日志构造失败后的基线日志 = %v", entries)
	}
}

func loggerSnapshot(t *testing.T, outputPath string) config.Snapshot {
	t.Helper()
	snapshot, err := config.New(config.MapSource("logger", map[string]any{
		"logger": map[string]any{
			"environment": "production", "level": "info", "encoding": "json",
			"outputPaths": []any{outputPath}, "errorOutputPaths": []any{outputPath},
		},
	})).Load(t.Context())
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	return snapshot
}

func assertLogContains(t *testing.T, path string, messages ...string) {
	t.Helper()
	payload := readLog(t, path)
	for _, message := range messages {
		if !strings.Contains(payload, message) {
			t.Fatalf("log %s misses %q: %s", path, message, payload)
		}
	}
}

func readLog(t *testing.T, path string) string {
	t.Helper()
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s) error = %v", path, err)
	}
	return string(payload)
}

package scaffoldverify_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestIndependentWorker 从独立模块编译和运行 Worker，并检查实际编译依赖。
func TestIndependentWorker(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	if err := os.CopyFS(directory, os.DirFS("testdata/worker")); err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "GOWORK=off")
	module := strings.TrimSpace(string(runCommand(t, root, env, "go", "list", "-m", "-f", "{{.Path}}")))
	version := strings.TrimSpace(string(runCommand(t, root, env, "go", "list", "-m", "-f", "{{.GoVersion}}")))
	manifest := fmt.Sprintf("module example.org/independent-worker\n\ngo %s\n\nrequire %s v0.0.0\nreplace %s => %q\n", version, module, module, filepath.ToSlash(root))
	if err := os.WriteFile(filepath.Join(directory, "go.mod"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	runCommand(t, directory, env, "go", "mod", "tidy")
	minimal := strings.Fields(string(runCommand(t, directory, env, "go", "list", "-deps", ".")))
	if slices.Contains(minimal, "net/http") {
		t.Fatal("最小 Worker 引入了 HTTP")
	}
	// 带文件换代的消费者同样不应引入 Console 或数据库驱动。
	withReload := strings.Fields(string(runCommand(t, directory, env, "go", "list", "-deps", "-test", ".")))
	for _, dep := range withReload {
		if dep == "database/sql" || strings.HasPrefix(dep, module+"/internal/") || dep == module+"/components/httpserver" || strings.HasPrefix(dep, "github.com/rabbitmq/") || strings.HasPrefix(dep, "gorm.io/") {
			t.Fatalf("独立 Worker 依赖了 %s", dep)
		}
	}
	runCommand(t, directory, env, "go", "test", "-count=1", "./...")
}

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
	env := append(os.Environ(), "GOWORK=off")
	module := strings.TrimSpace(string(runCommand(t, root, env, "go", "list", "-m", "-f", "{{.Path}}")))
	version := strings.TrimSpace(string(runCommand(t, root, env, "go", "list", "-m", "-f", "{{.GoVersion}}")))
	commonExcluded := []string{
		module + "/internal", module + "/components/httpserver", module + "/pkg/cache", module + "/pkg/database",
		"github.com/rabbitmq", "gorm.io", "github.com/glebarez/sqlite", "github.com/glebarez/go-sqlite",
		"github.com/go-sql-driver/mysql", "github.com/jackc/pgx", "github.com/lib/pq",
		"github.com/mattn/go-sqlite3", "modernc.org/sqlite",
	}
	for _, scenario := range []struct {
		name     string
		fixture  string
		excluded []string
	}{
		{name: "minimal-and-reload", fixture: "worker", excluded: []string{"net/http", "github.com/redis/go-redis"}},
		{name: "local-scheduler", fixture: "scheduledworker", excluded: []string{"github.com/redis/go-redis"}},
		{name: "redis-coordination", fixture: "rediscoordination", excluded: []string{module + "/components/scheduler", "github.com/alicebob/miniredis"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			directory := t.TempDir()
			if err := os.CopyFS(directory, os.DirFS(filepath.Join("testdata", scenario.fixture))); err != nil {
				t.Fatal(err)
			}
			manifest := fmt.Sprintf("module example.org/independent-worker/%s\n\ngo %s\n\nrequire %s v0.0.0\nreplace %s => %q\n", scenario.name, version, module, module, filepath.ToSlash(root))
			if err := os.WriteFile(filepath.Join(directory, "go.mod"), []byte(manifest), 0o600); err != nil {
				t.Fatal(err)
			}
			runCommand(t, directory, env, "go", "mod", "tidy")
			deps := strings.Fields(string(runCommand(t, directory, env, "go", "list", "-deps", ".")))
			assertExcludedImports(t, deps, append(slices.Clone(commonExcluded), scenario.excluded...))
			if scenario.fixture == "worker" {
				// 文件换代的代码位于测试文件，仍须保持独立的依赖闭包。
				withReload := strings.Fields(string(runCommand(t, directory, env, "go", "list", "-deps", "-test", ".")))
				if slices.Contains(withReload, "database/sql") {
					t.Fatal("带文件换代的 Worker 引入了 database/sql")
				}
				assertExcludedImports(t, withReload, commonExcluded)
			}
			runCommand(t, directory, env, "go", "build", ".")
			runCommand(t, directory, env, "go", "test", "-count=1", "-timeout=30s", ".")
		})
	}
}

func assertExcludedImports(t *testing.T, dependencies, excluded []string) {
	t.Helper()
	for _, dependency := range dependencies {
		for _, prefix := range excluded {
			if dependency == prefix || strings.HasPrefix(dependency, prefix+"/") {
				t.Errorf("仓外入口的编译闭包包含 %s，违反排除边界 %s", dependency, prefix)
				break
			}
		}
	}
}

package scaffoldverify_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const inspectionModule = "example.org/inspection-service"

// writeHTTPModule 在隔离副本写入消费方的 go.mod，使用本地 replace 测试本次源码。
func writeHTTPModule(t *testing.T, directory, framework string, env []string) string {
	t.Helper()
	module := strings.TrimSpace(string(runCommand(t, framework, env, "go", "list", "-m", "-f", "{{.Path}}")))
	version := strings.TrimSpace(string(runCommand(t, framework, env, "go", "list", "-m", "-f", "{{.GoVersion}}")))
	manifest := fmt.Sprintf("module %s\n\ngo %s\n\nrequire %s v0.0.0\nreplace %s => %q\n", inspectionModule, version, module, module, filepath.ToSlash(framework))
	if err := os.WriteFile(filepath.Join(directory, "go.mod"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	return module
}

// TestIndependentHTTPService 验证带持久化和扩展的第二个产品能从仓外独立组合。
func TestIndependentHTTPService(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "GOWORK=off")
	directory := t.TempDir()
	if err := os.CopyFS(directory, os.DirFS("testdata/independenthttp")); err != nil {
		t.Fatal(err)
	}
	module := writeHTTPModule(t, directory, root, env)
	runCommand(t, directory, env, "go", "mod", "tidy")
	runCommand(t, directory, env, "go", "build", "./...")
	deps := strings.Fields(string(runCommand(t, directory, env, "go", "list", "-deps", ".")))
	assertExcludedImports(t, deps, []string{module + "/internal", module + "/pkg/messaging", "github.com/rabbitmq", "github.com/redis/go-redis", "github.com/danielgtaylor/huma"})
	for _, required := range []string{inspectionModule + "/inspection", module + "/pkg/extension", module + "/pkg/database/migrate", module + "/pkg/httpx", module + "/pkg/supervisor", module + "/components/scheduler"} {
		if !slices.Contains(deps, required) {
			t.Fatalf("独立服务未使用 %s", required)
		}
	}
	runCommand(t, directory, env, "go", "test", "-count=1", "-timeout=45s", "./...")
}

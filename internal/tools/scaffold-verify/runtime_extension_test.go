package scaffoldverify_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/reina0721/neoc/pkg/schedule"
)

// TestDirectoryAddsRuntimeExtension 从源码新增目录，验证其数据库任务、路由和热启停共同生效。
func TestDirectoryAddsRuntimeExtension(t *testing.T) {
	if testing.Short() {
		t.Skip("需要编译隔离的 Console 二进制")
	}
	directory := t.TempDir()
	copyProductSource(t, directory)
	module := filepath.Join(directory, "internal", "console", "modules", "inspection")
	if err := os.CopyFS(module, os.DirFS("testdata/runtimeextension/inspection")); err != nil {
		t.Fatal(err)
	}
	handwritten := handwrittenGoSources(t, directory)
	buildEnv := append(withoutAppEnvironment(os.Environ()), "GOWORK=off")
	const shared = "./internal/tools/scaffold-verify/testdata/independenthttp"
	writeHTTPModule(t, filepath.Join(directory, filepath.FromSlash(shared)), directory, buildEnv)
	runCommand(t, directory, buildEnv, "go", "mod", "edit", "-require="+inspectionModule+"@v0.0.0", "-replace="+inspectionModule+"="+shared)
	generate := func() {
		runCommand(t, directory, buildEnv, "go", "generate", "./internal/transport/http/api")
		runCommand(t, directory, buildEnv, "go", "run", "./internal/tools/extension-gen", "--check")
		if !maps.Equal(handwritten, handwrittenGoSources(t, directory)) {
			t.Fatal("发现或摘除模块修改了手写 Go 源码")
		}
	}
	generate()
	if deps := strings.Fields(string(runCommand(t, directory, buildEnv, "go", "list", "-deps", "./cmd/app"))); !slices.Contains(deps, inspectionModule+"/inspection") {
		t.Fatal("Console 未使用独立服务的巡检任务")
	}
	deployment := t.TempDir()
	binary := filepath.Join(deployment, "inspection-test.exe")
	runCommand(t, directory, buildEnv, "go", "build", "-o", binary, "./cmd/app")
	env, setupToken := isolatedAppEnvironment(deployment, buildEnv)
	runCommand(t, deployment, env, binary, "config", "init")
	runCommand(t, deployment, env, binary, "db", "migrate", "up")
	path := filepath.Join(deployment, "config.yaml")
	var config map[string]any
	if err := yaml.Unmarshal(readTestFile(t, path), &config); err != nil {
		t.Fatal(err)
	}
	scheduler := config["scheduler"].(map[string]any)
	scheduler["enabled"] = true
	scheduler["tasks"] = map[string]any{"inspection.inspect": map[string]any{"enabled": true}}
	selectModule := func(enabled bool) {
		config["extensions"].(map[string]any)["inspection"] = map[string]any{"enabled": enabled}
		contents, err := yaml.Marshal(config)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, contents, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	selectModule(true)
	listeners := launchApp(t, deployment, env, binary)
	business := "http://" + listeners.Business
	client := &http.Client{Timeout: 2 * time.Second}
	t.Cleanup(client.CloseIdleConnections)
	cookies := setupAppOwner(t, client, business, setupToken)
	awaitRoute := func(enabled bool) {
		t.Helper()
		deadline := time.Now().Add(12 * time.Second)
		for time.Now().Before(deadline) {
			response, err := client.Get(business + "/api/v1/inspection")
			if err != nil {
				t.Fatal(err)
			}
			data, readErr := io.ReadAll(response.Body)
			if err := errors.Join(readErr, response.Body.Close()); err != nil {
				t.Fatal(err)
			}
			if !enabled && response.StatusCode == http.StatusNotFound {
				return
			}
			if enabled && response.StatusCode == http.StatusOK {
				var result struct{ Completed uint64 }
				if err := json.Unmarshal(data, &result); err != nil {
					t.Fatal(err)
				}
				if result.Completed > 0 {
					return
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("等待扩展启用状态 %v 超时\n%s", enabled, readTestFile(t, filepath.Join(deployment, "service.log")))
	}
	awaitRoute(true)
	if output := runCommand(t, deployment, env, binary, "inspection"); !bytes.Contains(output, []byte("inspection available")) {
		t.Fatalf("已启用的无资源命令未执行：%s", output)
	}
	selectModule(false)
	awaitRoute(false)
	_, payload := requestApp(t, client, http.MethodGet, "http://"+listeners.Management+"/diagnostics", nil, cookies, http.StatusOK)
	var diagnostic struct {
		EnabledExtensions []string
		Scheduler         schedule.Diagnostics
	}
	if err := json.Unmarshal(payload, &diagnostic); err != nil {
		t.Fatal(err)
	}
	if len(diagnostic.EnabledExtensions) == 0 || slices.Contains(diagnostic.EnabledExtensions, "inspection") ||
		slices.ContainsFunc(diagnostic.Scheduler.Tasks, func(task schedule.TaskSnapshot) bool { return task.ID == "inspection.inspect" }) {
		t.Fatalf("停用后配置仍保留任务覆盖，运行诊断应已移除模块和对应任务：%s", payload)
	}
	runCommand(t, deployment, env, binary, "inspection", "--help")
	disabled := exec.CommandContext(t.Context(), binary, "inspection")
	disabled.Dir, disabled.Env = deployment, env
	if output, err := disabled.CombinedOutput(); err == nil || !bytes.Contains(output, []byte(`extension "inspection" is disabled`)) || bytes.Contains(output, []byte("inspection available")) {
		t.Fatalf("停用后的无资源命令绕过准入：%v，%s", err, output)
	}
	selectModule(true)
	awaitRoute(true)

	if err := os.Remove(filepath.Join(module, "extension.json")); err != nil {
		t.Fatal(err)
	}
	generate()
	remaining := strings.Fields(string(runCommand(t, directory, buildEnv, "go", "list", "-deps", "./cmd/app")))
	if slices.Contains(remaining, inspectionModule+"/inspection") || slices.ContainsFunc(remaining, func(dep string) bool { return strings.Contains(dep, "/modules/inspection") }) {
		t.Fatal("摘除清单后，Console 仍依赖该扩展")
	}
}

func handwrittenGoSources(t *testing.T, directory string) map[string][sha256.Size]byte {
	t.Helper()
	source := os.DirFS(directory)
	hashes := make(map[string][sha256.Size]byte)
	if err := fs.WalkDir(source, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".gen.go") {
			return err
		}
		body, err := fs.ReadFile(source, name)
		if err == nil {
			hashes[name] = sha256.Sum256(body)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return hashes
}

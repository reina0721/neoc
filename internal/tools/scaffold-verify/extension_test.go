package scaffoldverify_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

// TestDirectoryAddsPermissionOnlyExtension 从产品编译入口验证新增声明只抵达其指定的入口。
func TestDirectoryAddsPermissionOnlyExtension(t *testing.T) {
	if testing.Short() {
		t.Skip("需要重新生成并编译隔离的应用副本")
	}
	directory := t.TempDir()
	copyProductSource(t, directory)
	reports := filepath.Join(directory, "internal", "console", "modules", "reports")
	if err := os.CopyFS(reports, os.DirFS("testdata/permissionextension/reports")); err != nil {
		t.Fatal(err)
	}
	environment := append(withoutAppEnvironment(os.Environ()), "GOWORK=off")
	stale := exec.CommandContext(t.Context(), "go", "run", "./internal/tools/extension-gen", "--check")
	stale.Dir, stale.Env = directory, environment
	if output, err := stale.CombinedOutput(); err == nil || !bytes.Contains(output, []byte("missing or stale")) {
		t.Fatalf("新目录必须使已提交的接线过期：%s，%v", output, err)
	}
	runCommand(t, directory, environment, "go", "generate", "./internal/transport/http/api")
	runCommand(t, directory, environment, "go", "run", "./internal/tools/extension-gen", "--check")
	verifyTodoMessages(t, directory, environment, "^TestSelectedTodoMessages$")
	for _, artifact := range []string{"api/openapi.yaml", "internal/transport/http/api/operation_inventory.gen.go"} {
		if bytes.Contains(readTestFile(t, filepath.Join(directory, artifact)), []byte("reports")) {
			t.Fatalf("只声明权限的扩展进入了 HTTP 产物 %s", artifact)
		}
	}

	deployment := t.TempDir()
	application := filepath.Join(deployment, "app.exe")
	runCommand(t, directory, environment, "go", "build", "-o", application, "./cmd/app")
	runCommand(t, deployment, environment, application, "config", "init")
	configPath := filepath.Join(deployment, "config.yaml")
	var defaults struct {
		Extensions map[string]struct{ Enabled bool } `yaml:"extensions"`
		Auth       struct {
			AnonymousScopes []string `yaml:"anonymousScopes"`
		} `yaml:"auth"`
	}
	if err := yaml.Unmarshal(readTestFile(t, configPath), &defaults); err != nil {
		t.Fatal(err)
	}
	if !defaults.Extensions["reports"].Enabled || slices.Contains(defaults.Auth.AnonymousScopes, "reports:inspect") {
		t.Fatal("权限扩展应有自己的启用开关，开发匿名用户不能因此获得新权限")
	}
	if help := runCommand(t, deployment, environment, application, "--help"); bytes.Contains(help, []byte("reports")) {
		t.Fatal("权限扩展出现在 CLI 帮助")
	}
	assertUnknownCommand(t, deployment, environment, application, "reports")

	const overrideText = "外部消息文件提供的待办不存在提示"
	configureTodoMessageOverride(t, configPath, overrideText)
	environment, setupToken := isolatedAppEnvironment(deployment, environment)
	runCommand(t, deployment, environment, application, "db", "migrate", "up")
	listeners := launchApp(t, deployment, environment, application)
	client := &http.Client{Timeout: 5 * time.Second}
	businessURL := "http://" + listeners.Business
	permissionURL := businessURL + "/api/v1/iam/permissions"
	requestApp(t, client, http.MethodGet, "http://"+listeners.Management+"/readyz", nil, nil, http.StatusOK)
	requestApp(t, client, http.MethodGet, permissionURL, nil, nil, http.StatusUnauthorized)
	requestApp(t, client, http.MethodGet, businessURL+"/api/v1/reports", nil, nil, http.StatusNotFound)
	cookies := setupAppOwner(t, client, businessURL, setupToken)
	requestApp(t, client, http.MethodGet, businessURL+"/api/v1/reports", nil, cookies, http.StatusNotFound)
	_, permissions := requestApp(t, client, http.MethodGet, permissionURL, nil, cookies, http.StatusOK)
	type permissionDefinition struct {
		Key                  string `json:"key"`
		OwnerModuleID        string `json:"ownerModuleId"`
		DescriptionMessageID string `json:"descriptionMessageId"`
	}
	var definitions []permissionDefinition
	if err := json.Unmarshal(permissions, &definitions); err != nil {
		t.Fatalf("读取 IAM 权限目录：%v", err)
	}
	if !slices.ContainsFunc(definitions, func(definition permissionDefinition) bool {
		return definition.Key == "reports:inspect" && definition.OwnerModuleID == "reports" &&
			definition.DescriptionMessageID == "permission.reports.inspect"
	}) {
		t.Fatal("IAM 权限目录缺少归属正确的 reports:inspect")
	}

	const absentTodo = "/api/v1/todos/2f967a00-4c5f-415b-a401-870a113e7654"
	_, response := requestApp(t, client, http.MethodGet, businessURL+absentTodo, nil, cookies, http.StatusNotFound)
	var problem struct {
		Code   string `json:"code"`
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(response, &problem); err != nil || problem.Code != "todo_not_found" || problem.Detail != overrideText {
		t.Fatalf("无源码部署的 Todo 错误没有采用外部覆盖：%s，%v", response, err)
	}
}

func configureTodoMessageOverride(t *testing.T, configPath string, translatedText string) {
	t.Helper()
	const filename = "override.zh-CN.yaml"
	payload, err := yaml.Marshal(map[string]string{"todo.error.todo_not_found": translatedText})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(configPath), filename), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	var configuration map[string]any
	if err := yaml.Unmarshal(readTestFile(t, configPath), &configuration); err != nil {
		t.Fatal(err)
	}
	i18n, ok := configuration["i18n"].(map[string]any)
	if !ok {
		t.Fatal("生成的配置缺少 i18n 节")
	}
	i18n["messageFiles"] = []string{"./" + filename}
	encoded, err := yaml.Marshal(configuration)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
}

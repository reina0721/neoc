package scaffoldverify_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/neoc/pkg/cli"
)

// TestTodoSourceRemoval 分别摘除 Todo 的选入清单和完整源码，验证余下产品都能生成并运行。
func TestTodoSourceRemoval(t *testing.T) {
	if testing.Short() {
		t.Skip("需要重新构建并启动隔离的应用副本")
	}
	const todoModule = "internal/console/modules/todo"
	t.Run("manifest-only", func(t *testing.T) {
		verifyTodoRemoval(t, todoModule+"/extension.json")
	})
	t.Run("module-directory", func(t *testing.T) {
		verifyTodoRemoval(t, todoModule)
	})
}

func verifyTodoRemoval(t *testing.T, omitted string) {
	t.Helper()
	directory := t.TempDir()
	copyProductSource(t, directory, omitted)
	if path.Base(omitted) == "extension.json" {
		moduleSource := filepath.Join(directory, filepath.FromSlash(path.Dir(omitted)), "module.go")
		if _, err := os.Stat(moduleSource); err != nil {
			t.Fatalf("取消选入的隔离副本必须保留 Todo 业务源码：%v", err)
		}
	}
	environment := withoutAppEnvironment(os.Environ())
	goEnvironment := append(append([]string(nil), environment...), "GOWORK=off")

	const openAPI = "api/openapi.yaml"
	const inventory = "internal/transport/http/api/operation_inventory.gen.go"
	runCommand(t, directory, goEnvironment, "go", "generate", "./internal/transport/http/api")
	runCommand(t, directory, goEnvironment, "go", "run", "./internal/tools/extension-gen", "--check")
	dependencies := runCommand(t, directory, goEnvironment, "go", "list", "-deps", "./cmd/app")
	assertNoTodo(t, "Console 编译依赖", dependencies)
	verifyTodoMessages(t, directory, goEnvironment, "^TestOmittedTodoMessages$")
	for _, artifact := range []string{openAPI, inventory} {
		content := readTestFile(t, filepath.Join(directory, filepath.FromSlash(artifact)))
		assertNoTodo(t, artifact, content)
		for _, endpoint := range []string{"/api/v1/iam/session", "/api/v1/auth/audit", "/api/v1/organization/departments", "/api/v1/navigation/menus"} {
			if !bytes.Contains(content, []byte(endpoint)) {
				t.Fatalf("%s 中缺少仍应交付的接口 %s", artifact, endpoint)
			}
		}
	}
	runCommand(t, directory, goEnvironment, "go", "test", "./internal/console", "-run", "^TestProductMigrationRejectsRetiredBaselines$", "-count=1")
	runCommand(t, directory, goEnvironment, "go", "build", "./...")
	application := filepath.Join(directory, "app.exe")
	runCommand(t, directory, goEnvironment, "go", "build", "-o", application, "./cmd/app")

	configPath := filepath.Join(directory, "config.yaml")
	runCommand(t, directory, environment, application, "config", "init")
	configuration := readTestFile(t, configPath)
	assertNoTodo(t, "生成的配置", configuration)
	for _, section := range []string{"auth:", "iam:", "database:"} {
		if !bytes.HasPrefix(configuration, []byte(section)) && !bytes.Contains(configuration, []byte("\n"+section)) {
			t.Fatalf("生成的配置中缺少 %s", section)
		}
	}
	assertNoTodo(t, "CLI help", runCommand(t, directory, environment, application, "--help"))
	assertUnknownCommand(t, directory, environment, application, "todo", "list")

	environment, setupToken := isolatedAppEnvironment(directory, environment)
	runCommand(t, directory, environment, application, "db", "migrate", "up")
	assertMigrationStatus(t, runCommand(t, directory, environment, application, "db", "migrate", "status"))

	listeners := launchApp(t, directory, environment, application)
	client := &http.Client{Timeout: 5 * time.Second}
	businessURL, managementURL := "http://"+listeners.Business, "http://"+listeners.Management
	requestApp(t, client, http.MethodGet, managementURL+"/readyz", nil, nil, http.StatusOK)
	requestApp(t, client, http.MethodGet, businessURL+"/api/v1/todos", nil, nil, http.StatusNotFound)
	requestApp(t, client, http.MethodGet, businessURL+"/api/v1/iam/session", nil, nil, http.StatusUnauthorized)

	cookies := setupAppOwner(t, client, businessURL, setupToken)
	for _, endpoint := range []string{"/api/v1/iam/session", "/api/v1/auth/audit", "/api/v1/organization/departments", "/api/v1/navigation/menus"} {
		requestApp(t, client, http.MethodGet, businessURL+endpoint, nil, cookies, http.StatusOK)
	}
	_, permissions := requestApp(t, client, http.MethodGet, businessURL+"/api/v1/iam/permissions", nil, cookies, http.StatusOK)
	assertNoTodo(t, "IAM 权限目录", permissions)
	for _, permission := range []string{"iam:account:read", "organization:department:read", "navigation:menu:read"} {
		if !bytes.Contains(permissions, []byte(permission)) {
			t.Fatalf("IAM 权限目录缺少仍应存在的权限 %s", permission)
		}
	}
}

func verifyTodoMessages(t *testing.T, directory string, environment []string, testName string) {
	t.Helper()
	fixture := readTestFile(t, filepath.Join("testdata", "todoi18n_test.go"))
	output := filepath.Join(directory, "internal", "console", "todo_i18n_test.go")
	if err := os.WriteFile(output, fixture, 0o600); err != nil {
		t.Fatal(err)
	}
	runCommand(t, directory, environment, "go", "test", "./internal/console", "-run", testName, "-count=1")
}

func assertUnknownCommand(t *testing.T, directory string, environment []string, application string, args ...string) {
	t.Helper()
	unknown := exec.CommandContext(t.Context(), application, args...)
	unknown.Dir, unknown.Env = directory, environment
	var exit *exec.ExitError
	if output, err := unknown.CombinedOutput(); !errors.As(err, &exit) || exit.ExitCode() != cli.ExitUsage {
		t.Fatalf("命令 %s 期望未注册，退出码 %d，得到 %v：%s", strings.Join(args, " "), cli.ExitUsage, err, output)
	}
}

func isolatedAppEnvironment(directory string, environment []string) ([]string, string) {
	setupToken := rand.Text()
	return append(environment,
		processEnvironmentPrefix+"DATABASE__DSN="+filepath.ToSlash(filepath.Join(directory, "isolated.db")),
		processEnvironmentPrefix+"IAM__LOCAL__SETUPTOKEN="+setupToken,
		processEnvironmentPrefix+"WEBUI__HOSTING__ENABLED=false",
		processEnvironmentPrefix+"HTTP__ADDR=127.0.0.1:0",
		processEnvironmentPrefix+"MANAGEMENT__ADDR=127.0.0.1:0",
		processEnvironmentPrefix+"LOGGER__ENCODING=json",
		processEnvironmentPrefix+"LOGGER__LEVEL=debug",
	), setupToken
}

func setupAppOwner(t *testing.T, client *http.Client, businessURL, setupToken string) []*http.Cookie {
	t.Helper()
	setupBody, err := json.Marshal(map[string]string{
		"setupToken": setupToken, "username": "owner", "displayName": "Owner", "password": rand.Text(),
	})
	if err != nil {
		t.Fatal(err)
	}
	setup, _ := requestApp(t, client, http.MethodPost, businessURL+"/api/v1/iam/setup", setupBody, nil, http.StatusCreated)
	cookies := setup.Cookies()
	if len(cookies) == 0 {
		t.Fatal("IAM 首次设置未建立会话")
	}
	return cookies
}

// copyProductSource 保留已有生成物，检验源码目录增删后能从原状态重新生成。
func copyProductSource(t *testing.T, directory string, omitted ...string) {
	t.Helper()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	source := os.DirFS(root)
	for _, tree := range []string{"go.mod", "go.sum", ".scaffold", "api", "cmd", "components", "internal", "locales", "pkg"} {
		err := fs.WalkDir(source, tree, func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() && entry.Name() == ".data" {
				return fs.SkipDir
			}
			if slices.Contains(omitted, name) {
				if entry.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			destination := filepath.Join(directory, filepath.FromSlash(name))
			if entry.IsDir() {
				return os.MkdirAll(destination, 0o755)
			}
			if !entry.Type().IsRegular() {
				return nil
			}
			content, err := fs.ReadFile(source, name)
			if err != nil {
				return err
			}
			return os.WriteFile(destination, content, 0o644)
		})
		if err != nil {
			t.Fatalf("复制 %s 到临时源码副本：%v", tree, err)
		}
	}
}

func withoutAppEnvironment(environment []string) []string {
	clean := make([]string, 0, len(environment))
	for _, variable := range environment {
		if !strings.HasPrefix(strings.ToUpper(variable), processEnvironmentPrefix) {
			clean = append(clean, variable)
		}
	}
	return clean
}

func runCommand(t *testing.T, directory string, environment []string, name string, arguments ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, name, arguments...)
	command.Dir, command.Env = directory, environment
	output, err := command.Output()
	if err != nil {
		var stderr []byte
		if exit, ok := err.(*exec.ExitError); ok {
			stderr = exit.Stderr
		}
		t.Fatalf("%s %s 失败：%v\n%s\n%s", filepath.Base(name), strings.Join(arguments, " "), err, output, stderr)
	}
	return output
}

func readTestFile(t *testing.T, filename string) []byte {
	t.Helper()
	content, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func assertNoTodo(t *testing.T, subject string, content []byte) {
	t.Helper()
	if bytes.Contains(bytes.ToLower(content), []byte("todo")) {
		t.Fatalf("%s 中仍含 Todo 声明", subject)
	}
}

func assertMigrationStatus(t *testing.T, output []byte) {
	t.Helper()
	var status struct {
		Compatible bool
		Sets       []struct {
			ModuleID   string `json:"moduleId"`
			Compatible bool
		}
	}
	if err := json.Unmarshal(output, &status); err != nil {
		t.Fatalf("读取 migration status：%v\n%s", err, output)
	}
	seen := make(map[string]bool, len(status.Sets))
	for _, set := range status.Sets {
		seen[set.ModuleID] = set.Compatible
	}
	if !status.Compatible || !seen["auth"] || !seen["iam"] || !seen["organization"] || !seen["navigation"] {
		t.Fatalf("移除 Todo 后 migration set 不符合预期：%s", output)
	}
	assertNoTodo(t, "migration status", output)
}

type listenerAddresses struct {
	Message    string `json:"msg"`
	Business   string `json:"bound_address"`
	Management string `json:"management_bound_address"`
}

func launchApp(t *testing.T, directory string, environment []string, application string) listenerAddresses {
	t.Helper()
	logFile, err := os.Create(filepath.Join(directory, "service.log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := logFile.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithCancel(t.Context())
	command := exec.CommandContext(ctx, application)
	command.Dir, command.Env = directory, environment
	command.Stdout, command.Stderr = logFile, logFile
	if err := command.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	finished := make(chan struct{})
	var exitError error
	go func() {
		exitError = command.Wait()
		close(finished)
	}()
	t.Cleanup(func() {
		cancel()
		<-finished
	})

	timeout := time.NewTimer(20 * time.Second)
	defer timeout.Stop()
	retry := time.NewTicker(25 * time.Millisecond)
	defer retry.Stop()
	probe := &http.Client{Transport: &http.Transport{}, Timeout: time.Second}
	defer probe.CloseIdleConnections()
	var addresses listenerAddresses
	for {
		select {
		case <-finished:
			t.Fatalf("服务在 ready 前退出：%v\n%s", exitError, readTestFile(t, logFile.Name()))
		case <-timeout.C:
			t.Fatalf("等待服务 ready 超时\n%s", readTestFile(t, logFile.Name()))
		case <-retry.C:
			if addresses.Management != "" && addresses.Business != "" {
				// 日志提供监听地址，真正的就绪状态由管理探针报告。
				response, err := probe.Get("http://" + addresses.Management + "/readyz")
				if err != nil {
					continue
				}
				_, readErr := io.Copy(io.Discard, response.Body)
				if err := errors.Join(readErr, response.Body.Close()); err != nil {
					t.Fatal(err)
				}
				switch response.StatusCode {
				case http.StatusOK:
					return addresses
				case http.StatusServiceUnavailable:
					continue
				default:
					t.Fatalf("就绪探针返回意外状态 %d", response.StatusCode)
				}
			}
			scanner := bufio.NewScanner(bytes.NewReader(readTestFile(t, logFile.Name())))
			for scanner.Scan() {
				var event listenerAddresses
				if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
					continue
				}
				if event.Message == "application HTTP admission committed" {
					addresses = event
				}
			}
			if err := scanner.Err(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func requestApp(t *testing.T, client *http.Client, method, url string, payload []byte, cookies []*http.Cookie, expectedStatus int) (*http.Response, []byte) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), method, url, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", request.URL.Scheme+"://"+request.URL.Host)
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("读取 HTTP 响应：read=%v close=%v", err, closeErr)
	}
	if response.StatusCode != expectedStatus {
		t.Fatalf("%s %s 返回 %d，期望 %d：%s", method, request.URL.Path, response.StatusCode, expectedStatus, body)
	}
	return response, body
}

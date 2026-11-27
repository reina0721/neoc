package console

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/neoc/internal/kernel/logging"
	"github.com/reina0721/neoc/pkg/clock"
	"github.com/reina0721/neoc/pkg/idgen"
	"github.com/reina0721/neoc/pkg/logger"
)

// TestTodoSelectionReload 通过原有会话和数据库验证停用、拒绝候选及重新发布的语义。
func TestTodoSelectionReload(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "config.yaml")
	base := generationConfig(directory, 120, 1<<20, filepath.Join(directory, "selection.db"))
	token := rand.Text()
	base += "\niam:\n  local:\n    setupToken: " + token + "\n"
	writeGenerationConfig(t, path, base)
	coordinator, factory := newGenerationTestCoordinator(t, path)
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := coordinator.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	address := coordinator.Diagnostics().BoundAddress
	body, err := json.Marshal(map[string]string{"username": "owner", "displayName": "Owner", "password": rand.Text(), "setupToken": token})
	if err != nil {
		t.Fatal(err)
	}
	setup := doJSON(t, address, http.MethodPost, "/api/v1/iam/setup", string(body), "", "")
	if setup.code != http.StatusCreated || setup.cookie == "" {
		t.Fatalf("首次设置返回 %d", setup.code)
	}
	owner := iamClient{address: address, cookie: setup.cookie, csrf: setup.csrf}
	created := owner.roundTrip(t, http.MethodPost, "/api/v1/todos", `{"title":"跨代保存"}`)
	if created.code != http.StatusCreated {
		t.Fatalf("创建 Todo 返回 %d %s", created.code, created.body)
	}
	resource := "/api/v1/todos/" + jsonField(created.body, "id")
	permissions := owner.roundTrip(t, http.MethodGet, "/api/v1/iam/permissions", "")
	if permissions.code != http.StatusOK || !strings.Contains(permissions.body, "todos:read") {
		t.Fatalf("初始权限目录返回 %d", permissions.code)
	}
	disabled := base + "extensions:\n  todo:\n    enabled: false\n"
	writeGenerationConfig(t, path, disabled)
	if result, err := coordinator.Reload(t.Context()); err != nil || !result.Applied {
		t.Fatalf("停用 Todo = %#v, %v", result, err)
	}
	current := factory.currentGeneration()
	if current.selected.moduleEnabled("todo") || slices.Contains(current.ResourceStats().Built, "todo") {
		t.Fatal("停用模块仍被构造")
	}
	if response := owner.roundTrip(t, http.MethodGet, resource, ""); response.code != http.StatusNotFound {
		t.Fatalf("停用后仍可访问 Todo，状态 %d", response.code)
	}
	if response := owner.roundTrip(t, http.MethodGet, "/api/v1/iam/permissions", ""); response.body != permissions.body {
		t.Fatal("停用改变了 IAM 权限目录或原有会话")
	}
	invalid := strings.Replace(disabled, "titleMaxRunes: 120", "titleMaxRunes: private-input", 1)
	writeGenerationConfig(t, path, invalid)
	if result, err := coordinator.Reload(t.Context()); err == nil || result.Applied ||
		coordinator.Diagnostics().LastRejectionReason != `invalid configuration in section "todo"` {
		t.Fatalf("停用模块的无效参数应标明配置归属并隐藏原值：%#v", coordinator.Diagnostics())
	}
	writeGenerationConfig(t, path, disabled+"  iam:\n    enabled: false\n")
	if result, err := coordinator.Reload(t.Context()); err == nil || result.Applied || factory.currentGeneration() != current {
		t.Fatalf("非法候选影响了当前代 %#v %v", result, err)
	}
	diagnostics := coordinator.Diagnostics()
	if !diagnostics.Ready || !strings.Contains(diagnostics.LastRejectionReason, "iam") {
		t.Fatalf("未报告实际选择与拒绝原因 %#v", diagnostics)
	}
	writeGenerationConfig(t, path, base)
	if result, err := coordinator.Reload(t.Context()); err != nil || !result.Applied {
		t.Fatalf("重新启用 Todo = %#v, %v", result, err)
	}
	if response := owner.roundTrip(t, http.MethodGet, resource, ""); response.code != http.StatusOK || jsonField(response.body, "title") != "跨代保存" {
		t.Fatalf("恢复原会话访问已保存的 Todo 失败 %d %s", response.code, response.body)
	}
}

// TestDisabledCLIStopsBeforeOpeningDatabase 通过实际命令验证禁用时短期运行资源始终没有打开。
func TestDisabledCLIStopsBeforeOpeningDatabase(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "config.yaml")
	database := filepath.Join(directory, "unopened.db")
	writeGenerationConfig(t, path, generationConfig(directory, 120, 1<<20, database)+"\nextensions:\n  todo:\n    enabled: false\n")
	manager, err := logging.New(logger.Noop())
	if err != nil {
		t.Fatal(err)
	}
	application, err := New(Config{
		Name: "test", Description: "CLI 选择验收", ConfigPath: path, EnvironmentPrefix: "TEST_SELECTION_",
		Clock: clock.System(), IDGenerator: idgen.UUID(), Logging: manager, Stdout: io.Discard, Stderr: io.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	err = application.Run(t.Context(), []string{"todo", "list", "--subject", "reader", "--scopes", "todos:read"})
	if err == nil || !strings.Contains(err.Error(), `extension "todo" is disabled`) {
		t.Fatalf("禁用命令返回了 %v", err)
	}
	if _, err := os.Stat(database); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("命令尝试打开数据库，stat = %v", err)
	}
}

// TestTodoRetirementTimeoutReportsActiveRequest 验证旧代排空超时和已发布选集同时可见。
func TestTodoRetirementTimeoutReportsActiveRequest(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "config.yaml")
	base := generationConfig(directory, 120, 1<<20, filepath.Join(directory, "retirement.db"))
	base = strings.Replace(base, "http:\n", "http:\n  readTimeout: 25s\n  writeTimeout: 25s\n", 1)
	token := rand.Text()
	base += "\niam:\n  local:\n    setupToken: " + token + "\n"
	writeGenerationConfig(t, path, base)
	coordinator, factory := newGenerationTestCoordinator(t, path)
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := coordinator.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	old := factory.currentGeneration()
	address := old.BoundAddress()
	body, err := json.Marshal(map[string]string{"username": "owner", "displayName": "Owner", "password": rand.Text(), "setupToken": token})
	if err != nil {
		t.Fatal(err)
	}
	setup := doJSON(t, address, http.MethodPost, "/api/v1/iam/setup", string(body), "", "")
	if setup.code != http.StatusCreated || setup.cookie == "" || setup.csrf == "" {
		t.Fatalf("首次设置返回 %d", setup.code)
	}

	dialer := net.Dialer{}
	connection, err := dialer.DialContext(t.Context(), "tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := connection.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := connection.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
		t.Fatal(err)
	}
	const payload = `{"title":"等待退役的请求"}`
	if _, err := fmt.Fprintf(connection,
		"POST /api/v1/todos HTTP/1.1\r\nHost: %s\r\nOrigin: http://%s\r\nCookie: %s\r\nX-CSRF-Token: %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		address, address, setup.cookie, setup.csrf, len(payload), payload[:len(payload)-1],
	); err != nil {
		t.Fatal(err)
	}
	wait, cancelWait := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelWait()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for old.route.Snapshot().ActiveRequests == 0 {
		select {
		case <-wait.Done():
			t.Fatal("旧代未接纳尚未发送完毕的请求")
		case <-ticker.C:
		}
	}

	writeGenerationConfig(t, path, base+"extensions:\n  todo:\n    enabled: false\n")
	result, err := coordinator.Reload(t.Context())
	if !result.Applied || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Reload() = %#v, %v", result, err)
	}
	diagnostics := coordinator.Diagnostics()
	if diagnostics.CurrentGeneration != result.CurrentGeneration || diagnostics.RetiringGeneration != old.ID() ||
		diagnostics.RetiringRequests != 1 || !diagnostics.CleanupRequired || diagnostics.Ready ||
		diagnostics.LastFailurePhase != "retire" || diagnostics.LastFailureType != "context_deadline_exceeded" ||
		slices.Contains(diagnostics.EnabledExtensions, "todo") {
		t.Fatalf("未同时报告新代和旧代待清理请求：%#v", diagnostics)
	}
	owner := iamClient{address: address, cookie: setup.cookie, csrf: setup.csrf}
	if response := owner.roundTrip(t, http.MethodGet, "/api/v1/todos", ""); response.code != http.StatusNotFound {
		t.Fatalf("新代 Todo 返回 %d，预期 404", response.code)
	}

	// 补齐同一个请求的消息体。旧代完成已接纳的工作后，可在 Stop 中重试清理。
	if _, err := io.WriteString(connection, payload[len(payload)-1:]); err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(connection), nil)
	if err != nil {
		t.Fatal(err)
	}
	_, readErr := io.Copy(io.Discard, response.Body)
	if err := errors.Join(readErr, response.Body.Close()); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("旧代请求返回 %d，预期 201", response.StatusCode)
	}
	if err := coordinator.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if factory.databasePool.remaining() != 0 || coordinator.Diagnostics().CleanupRequired {
		t.Fatal("重试停止未释放代际数据库资源")
	}
}

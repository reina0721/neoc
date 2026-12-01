package notes

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/neoc/pkg/database"
	"github.com/reina0721/neoc/pkg/extension"
	"github.com/reina0721/neoc/pkg/logger"
	"github.com/reina0721/neoc/pkg/supervisor"
)

// TestStartFailure 验证构造失败未开库，HTTP 绑定失败则归还之前启动的调度与数据库。
func TestStartFailure(t *testing.T) {
	cfg := database.DefaultConfig()
	cfg.Driver = database.DriverSQLite
	cfg.DSN = filepath.Join(t.TempDir(), "notes.db")
	log := logger.NewTestLogger()
	if _, err := New(cfg, "127.0.0.1:0", map[extension.ID]bool{"missing": true}, log); err == nil {
		t.Fatal("未知扩展通过了构造")
	}
	if _, err := os.Stat(cfg.DSN); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("选集失败后仍打开了 SQLite：%v", err)
	}
	if err := Migrate(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	var listen net.ListenConfig
	occupied, err := listen.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := occupied.Close(); err != nil {
			t.Error(err)
		}
	})
	app, err := New(cfg, occupied.Addr().String(), nil, log)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), stopTimeout)
	defer cancel()
	err = app.Host.Run(ctx)
	var bindErr *net.OpError
	if !errors.As(err, &bindErr) {
		t.Fatalf("监听失败原因丢失：%v", err)
	}
	state := app.Host.Snapshot()
	units := make(map[string]supervisor.UnitState)
	for _, unit := range state.Units {
		units[unit.Owner] = unit.State
	}
	if state.Ready || state.State != supervisor.StateFailed || units["notes-store"] != supervisor.UnitStopped || units["inspection-scheduler"] != supervisor.UnitStopped {
		t.Fatalf("启动失败后仍持有已启动的资源：%+v", state)
	}
}

// TestIndependentService 以真实 TCP 往返创建和读取笔记，再从同一 SQLite 文件重启并关闭巡检。
func TestIndependentService(t *testing.T) {
	cfg := database.DefaultConfig()
	cfg.Driver = database.DriverSQLite
	cfg.DSN = filepath.Join(t.TempDir(), "notes.db")
	logConfig := logger.DefaultConfig()
	logConfig.OutputPaths = []string{filepath.Join(t.TempDir(), "service.log")}
	logConfig.ErrorOutputPaths = logConfig.OutputPaths
	log, err := logger.New(&logConfig)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := log.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := Migrate(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 2 * time.Second}
	t.Cleanup(client.CloseIdleConnections)
	request := func(method, url, body string, expect int) string {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		payload, readErr := io.ReadAll(resp.Body)
		if err := errors.Join(readErr, resp.Body.Close()); err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != expect {
			t.Fatalf("%s %s = %d, %s", method, url, resp.StatusCode, payload)
		}
		return string(payload)
	}
	start := func(overrides map[extension.ID]bool) (string, func()) {
		t.Helper()
		app, err := New(cfg, "127.0.0.1:0", overrides, log)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		var runErr error
		go func() { defer close(done); runErr = app.Host.Run(ctx) }()
		stop := sync.OnceFunc(func() {
			cancel()
			select {
			case <-done:
				if runErr != nil || app.Host.Snapshot().State != supervisor.StateStopped {
					t.Errorf("宿主终结：%s %v", app.Host.Snapshot().State, runErr)
				}
			case <-time.After(stopTimeout + time.Second):
				t.Error("宿主未在停机预算内结束")
			}
		})
		t.Cleanup(stop)
		select {
		case <-app.Host.Ready():
		case <-done:
			t.Fatalf("就绪前退出：%v", runErr)
		case <-time.After(stopTimeout):
			t.Fatal("服务启动超时")
		}
		addr, ok := app.HTTP.Addr()
		if !ok {
			t.Fatal("就绪后缺少监听地址")
		}
		return "http://" + addr.String(), stop
	}
	address, stop := start(nil)
	const body = "独立服务创建的记录"
	request(http.MethodPost, address+"/notes/field-01", body, http.StatusCreated)
	if got := request(http.MethodGet, address+"/notes/field-01", "", http.StatusOK); got != body {
		t.Fatalf("读取笔记得到 %q", got)
	}
	deadline, cancel := context.WithTimeout(t.Context(), stopTimeout)
	defer cancel()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		text := request(http.MethodGet, address+"/inspection", "", http.StatusOK)
		count, err := strconv.ParseUint(text, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		if count > 0 {
			break
		}
		select {
		case <-deadline.Done():
			t.Fatal(fmt.Errorf("等待真实数据库巡检：%w", deadline.Err()))
		case <-ticker.C:
		}
	}
	stop()

	address, stop = start(map[extension.ID]bool{inspectionID: false})
	request(http.MethodGet, address+"/inspection", "", http.StatusNotFound)
	if got := request(http.MethodGet, address+"/notes/field-01", "", http.StatusOK); got != body {
		t.Fatalf("重新打开数据库后得到 %q", got)
	}
	stop()
}

package console

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/neoc/internal/console/modules/iam/service"
	"github.com/reina0721/neoc/internal/kernel/logging"
	"github.com/reina0721/neoc/internal/permission"
	"github.com/reina0721/neoc/pkg/clock"
	"github.com/reina0721/neoc/pkg/idgen"
	"github.com/reina0721/neoc/pkg/logger"
)

// TestCandidateAndCommandsPreserveIAMCatalog 用真实 SQLite、会话和被占用的监听端口，
// 检查补权前拒绝候选、目录匹配后的后续失败，以及独立命令的写入边界。
func TestCandidateAndCommandsPreserveIAMCatalog(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	token := rand.Text()
	base := generationConfig(dir, 120, 1<<20, filepath.Join(dir, "iam.db")) + "\niam:\n  local:\n    setupToken: " + token + "\n"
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
	session, err := old.iamModule.Service.Setup(t.Context(), token, "owner", "所有者", rand.Text())
	if err != nil {
		t.Fatal(err)
	}
	assertUnchanged := func() {
		t.Helper()
		status, err := old.iamModule.Administration.CatalogStatus(t.Context())
		if err != nil || status.State != service.CatalogCompatible || status.Revision != session.AuthorizationRevision {
			t.Fatalf("旧目录或授权版本发生变化：%+v, %v", status, err)
		}
		valid, err := old.iamModule.Sessions.Resolve(t.Context(), session.ID)
		if err != nil || valid.Identity.SecurityRevision != session.Identity.SecurityRevision || !slices.Equal(valid.Identity.Permissions, session.Identity.Permissions) {
			t.Fatalf("旧会话或权限投影发生变化：%v", err)
		}
		if factory.currentGeneration() != old || !coordinator.Diagnostics().Ready {
			t.Fatal("旧代没有继续就绪")
		}
	}
	next := *old.blueprint
	const added permission.Key = "inspection:read"
	next.permissions, err = permission.BuildCatalog(append(next.permissions.Definitions(), permission.Definition{Key: added, OwnerModuleID: "inspection", DescriptionMessageID: "permission.inspection.read", Risk: permission.RiskStandard})...)
	if err != nil {
		t.Fatal(err)
	}
	factory.blueprint = &next
	var network net.ListenConfig
	occupied, err := network.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := occupied.Close(); err != nil {
			t.Error(err)
		}
	})
	writeGenerationConfig(t, path, strings.Replace(base, "http:\n  addr: 127.0.0.1:0", "http:\n  addr: "+occupied.Addr().String(), 1))
	if result, err := coordinator.Reload(t.Context()); result.Applied || !errors.Is(err, service.ErrCatalogSyncRequired) || !strings.Contains(coordinator.Diagnostics().LastRejectionReason, "iam catalog sync") {
		t.Fatalf("权限有缺口的候选未返回同步指引：%+v, %v", result, err)
	}
	assertUnchanged()
	factory.blueprint = old.blueprint
	var networkError *net.OpError
	if result, err := coordinator.Reload(t.Context()); result.Applied || !errors.As(err, &networkError) {
		t.Fatalf("匹配目录后应在监听准备阶段失败：%+v, %v", result, err)
	}
	assertUnchanged()

	var out bytes.Buffer
	manager, err := logging.New(logger.Noop())
	if err != nil {
		t.Fatal(err)
	}
	app, err := New(Config{Name: "catalog-test", Description: "权限目录验收", ConfigPath: path, EnvironmentPrefix: "TEST_CATALOG_", Stdout: &out, Logging: manager, Clock: clock.System(), IDGenerator: idgen.UUID()})
	if err != nil {
		t.Fatal(err)
	}
	app.blueprint = &next
	if err := app.Run(t.Context(), []string{"iam", "reset-password", "--username", "owner", "--password", rand.Text()}); !errors.Is(err, service.ErrCatalogSyncRequired) {
		t.Fatalf("密码命令越过兼容检查：%v", err)
	}
	run := func(cmd string, into any) {
		t.Helper()
		out.Reset()
		if err := app.Run(t.Context(), []string{"iam", "catalog", cmd}); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(out.Bytes(), into); err != nil {
			t.Fatal(err)
		}
	}
	var pending service.CatalogStatus
	run("status", &pending)
	if pending.State != service.CatalogNeedsSync || pending.AffectedOwners != 1 || !slices.Equal(pending.Missing, []permission.Key{added}) {
		t.Fatalf("目录报告：%+v", pending)
	}
	assertUnchanged()
	var applied, repeated service.CatalogSyncResult
	run("sync", &applied)
	run("sync", &repeated)
	if !slices.Equal(applied.Added, pending.Missing) || applied.Revision != pending.Revision+1 || applied.AffectedOwners != 1 || len(repeated.Added) != 0 || repeated.AffectedOwners != 0 || repeated.Revision != applied.Revision {
		t.Fatalf("同步/重复同步：%+v, %+v", applied, repeated)
	}
	if _, err := old.iamModule.Sessions.Resolve(t.Context(), session.ID); !errors.Is(err, service.ErrSessionInvalid) {
		t.Fatalf("同步后旧会话仍有效：%v", err)
	}
}

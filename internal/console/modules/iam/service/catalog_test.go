package service_test

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"testing"
	"time"

	iampermission "github.com/reina0721/neoc/internal/console/modules/iam/binding/permission"
	"github.com/reina0721/neoc/internal/console/modules/iam/repo"
	"github.com/reina0721/neoc/internal/console/modules/iam/service"
	"github.com/reina0721/neoc/internal/permission"
	"github.com/reina0721/neoc/pkg/database"
	"gorm.io/gorm"
)

// TestCatalogSyncRefusesUnknownGrantAndRollsBack 检查人工修复边界，
// 并在数据库授权版本更新处注入故障以验证此前写入也会回滚。
func TestCatalogSyncRefusesUnknownGrantAndRollsBack(t *testing.T) {
	ctx := t.Context()
	iam, resource := newService(t)
	t.Cleanup(func() {
		if err := resource.Close(); err != nil {
			t.Error(err)
		}
	})
	session, err := iam.Setup(ctx, "setup-secret", "owner", "Owner", rand.Text())
	if err != nil {
		t.Fatal(err)
	}
	const added permission.Key = "example:read"
	expanded := serviceForResource(t, resource, append(iampermission.Definitions(), permission.Definition{Key: added, OwnerModuleID: "example", DescriptionMessageID: "permission.example.read", Risk: permission.RiskStandard}))
	pending, err := expanded.CatalogStatus(ctx)
	if err != nil || pending.State != service.CatalogNeedsSync {
		t.Fatalf("目录检查：%+v %v", pending, err)
	}
	if err := database.UseGORM(ctx, resource.Client(), func(db *gorm.DB) error {
		return db.Exec("CREATE TRIGGER refuse_catalog_bump BEFORE UPDATE ON iam_authorization_state BEGIN SELECT RAISE(ABORT, 'catalog test rollback'); END").Error
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := expanded.SyncOwnerCatalog(ctx); err == nil || errors.Is(err, service.ErrIncompatibleState) {
		t.Fatalf("数据库故障应原样返回：%v", err)
	}
	after, err := expanded.CatalogStatus(ctx)
	if err != nil || after.Revision != pending.Revision || !slices.Equal(after.Missing, pending.Missing) {
		t.Fatalf("目录同步未回滚：%+v, %v", after, err)
	}
	resolved, err := iam.Resolve(ctx, session.ID)
	if err != nil || resolved.Identity.SecurityRevision != session.Identity.SecurityRevision {
		t.Fatalf("回滚后旧会话无法使用：%v", err)
	}
	// SQLite 自身给读取事务一致快照。用触发器在 owner 写入与最终发布之间
	// 制造额外的 revision 增量，验证发现过期投影会撤销之前的所有写入。
	if err := database.UseGORM(ctx, resource.Client(), func(db *gorm.DB) error {
		if err := db.Exec("DROP TRIGGER refuse_catalog_bump").Error; err != nil {
			return err
		}
		return db.Exec("CREATE TRIGGER concurrent_catalog_bump AFTER UPDATE ON iam_roles BEGIN UPDATE iam_authorization_state SET revision = revision + 1; END").Error
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := expanded.SyncOwnerCatalog(ctx); !errors.Is(err, service.ErrCatalogChanged) {
		t.Fatalf("并发版本变化没有拒绝同步：%v", err)
	}
	after, err = expanded.CatalogStatus(ctx)
	if err != nil || after.Revision != pending.Revision || !slices.Equal(after.Missing, pending.Missing) {
		t.Fatalf("目录冲突未回滚：%+v, %v", after, err)
	}
	store := storeForResource(t, resource)
	const unknown permission.Key = "retired:grant"
	var ownerID string
	err = store.Use(ctx, func(unit *repo.Unit) error {
		owner, err := unit.OwnerRole(ctx)
		if err != nil {
			return err
		}
		ownerID = owner.ID
		return unit.CreateRolePermission(ctx, &repo.RolePermissionRecord{RoleID: owner.ID, PermissionKey: string(unknown), Active: true, UpdatedAt: time.Now()})
	})
	if err != nil {
		t.Fatal(err)
	}
	manual, err := expanded.CatalogStatus(ctx)
	if err != nil || manual.State != service.CatalogManual || !slices.Equal(manual.Unknown, []permission.Key{unknown}) || !slices.Equal(manual.Missing, pending.Missing) {
		t.Fatalf("人工处理报告：%+v, %v", manual, err)
	}
	if _, err := expanded.SyncOwnerCatalog(ctx); !errors.Is(err, service.ErrCatalogManual) {
		t.Fatalf("未知授权被自动处理：%v", err)
	}
	err = store.Use(ctx, func(unit *repo.Unit) error {
		return unit.UpdateAccountRole(ctx, session.Identity.AccountID, ownerID, false, time.Now())
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := expanded.Compatible(ctx); !errors.Is(err, service.ErrCatalogManual) {
		t.Fatalf("缺少有效 owner 未拒绝：%v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := expanded.CatalogStatus(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("读取错误丢失取消原因：%v", err)
	}
}

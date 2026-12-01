package service

import (
	"context"
	"fmt"
	"slices"

	"github.com/reina0721/neoc/internal/console/modules/iam/model"
	"github.com/reina0721/neoc/internal/console/modules/iam/repo"
	permissioncatalog "github.com/reina0721/neoc/internal/permission"
)

// CatalogState 描述数据库与本二进制编译权限目录的关系。
type CatalogState string

const (
	CatalogSetupPending CatalogState = "setup-pending"
	CatalogCompatible   CatalogState = "compatible"
	CatalogNeedsSync    CatalogState = "needs-sync"
	CatalogManual       CatalogState = "manual-intervention"
)

var (
	// ErrCatalogSyncRequired 表示现有系统 owner 只缺少编译目录中的授权。
	ErrCatalogSyncRequired = fmt.Errorf("%w: run iam catalog status, then iam catalog sync", ErrIncompatibleState)
	// ErrCatalogManual 表示继续同步会掩盖失配，须核查已有授权数据。
	ErrCatalogManual = fmt.Errorf("%w: manual intervention required; run iam catalog status", ErrIncompatibleState)
	// ErrCatalogChanged 表示检查期间已有其他操作提交了权限更改，调用方可重试整次命令。
	ErrCatalogChanged = fmt.Errorf("%w: authorization changed during catalog operation; retry iam catalog status", ErrVersionConflict)
)

// CatalogStatus 只公开权限键和账号数量，避免在命令输出中暴露主体或凭据。
type CatalogStatus struct {
	State          CatalogState            `json:"state"`
	Revision       uint64                  `json:"authorizationRevision"`
	Missing        []permissioncatalog.Key `json:"missingOwnerPermissions,omitempty"`
	Unknown        []permissioncatalog.Key `json:"unknownActivePermissions,omitempty"`
	AffectedOwners int64                   `json:"affectedOwners"`
	Reason         string                  `json:"reason,omitempty"`
}

// CatalogSyncResult 描述本次已提交的改动。重复同步时计数为零。
type CatalogSyncResult struct {
	Revision       uint64                  `json:"authorizationRevision"`
	Added          []permissioncatalog.Key `json:"addedPermissions,omitempty"`
	AffectedOwners int64                   `json:"affectedOwners"`
}

func (v CatalogStatus) compatibilityError() error {
	switch v.State {
	case CatalogCompatible, CatalogSetupPending:
		return nil
	case CatalogNeedsSync:
		return ErrCatalogSyncRequired
	default:
		return fmt.Errorf("%w: %s", ErrCatalogManual, v.Reason)
	}
}

// Compatible 在候选准备和普通管理命令中只读检查兼容性。
func (s *Service) Compatible(ctx context.Context) error {
	status, err := s.CatalogStatus(ctx)
	if err != nil {
		return err
	}
	return status.compatibilityError()
}

// CatalogStatus 在同一事务中检查目录，返回可以补齐的权限与需要人工修复的状态。
func (s *Service) CatalogStatus(ctx context.Context) (CatalogStatus, error) {
	var status CatalogStatus
	err := s.store.WithinTx(ctx, func(ctx context.Context, unit *repo.Unit) error {
		var err error
		status, _, err = s.inspectCatalog(ctx, unit)
		return err
	})
	return status, err
}

func (s *Service) inspectCatalog(ctx context.Context, unit *repo.Unit) (CatalogStatus, repo.RoleRecord, error) {
	revision, err := unit.CurrentAuthorizationRevision(ctx)
	if repo.IsNotFound(err) || err == nil && revision == 0 {
		return CatalogStatus{State: CatalogManual, Reason: "authorization revision is missing"}, repo.RoleRecord{}, nil
	}
	if err != nil {
		return CatalogStatus{}, repo.RoleRecord{}, err
	}
	status, owner, err := s.inspectOwner(ctx, unit)
	if err != nil {
		return status, owner, err
	}
	// READ COMMITTED 的多次 SELECT 可能观察到不同的已提交状态。
	// 权限关系和 revision 同事务变更，因此只接受同一 revision 的投影。
	observed, err := unit.CurrentAuthorizationRevision(ctx)
	if err != nil {
		return CatalogStatus{}, repo.RoleRecord{}, err
	}
	if observed != revision {
		return CatalogStatus{}, repo.RoleRecord{}, ErrCatalogChanged
	}
	status.Revision = revision
	return status, owner, nil
}

func (s *Service) inspectOwner(ctx context.Context, unit *repo.Unit) (CatalogStatus, repo.RoleRecord, error) {
	var owner repo.RoleRecord
	status := CatalogStatus{State: CatalogManual}
	items, err := unit.ListActiveRolePermissions(ctx)
	if err != nil {
		return status, owner, err
	}
	for _, item := range items {
		key := permissioncatalog.Key(item.PermissionKey)
		if _, known := s.catalog.Lookup(key); !known {
			status.Unknown = append(status.Unknown, key)
		}
	}
	slices.Sort(status.Unknown)
	status.Unknown = slices.Compact(status.Unknown)
	count, err := unit.CountAccounts(ctx, repo.AccountFilter{})
	if err != nil {
		return status, owner, err
	}
	owner, err = unit.OwnerRole(ctx)
	if count == 0 {
		// 开发模式允许先定义普通角色；首次设置只要求系统 owner 尚未建立。
		switch {
		case err != nil && !repo.IsNotFound(err):
			return status, owner, err
		case err == nil:
			status.Reason = "owner role exists before first account setup"
		case len(status.Unknown) != 0:
			status.Reason = "unknown active permission"
		default:
			status.State = CatalogSetupPending
		}
		return status, owner, nil
	}
	if repo.IsNotFound(err) || err == nil && (!owner.Active || owner.Archived || !owner.System) {
		status.Reason = "active system owner role is required"
		return status, owner, nil
	}
	if err != nil {
		return status, owner, err
	}
	archived := false
	activeOwners, err := unit.CountAccounts(ctx, repo.AccountFilter{RoleID: owner.ID, Status: string(model.AccountActive), Archived: &archived})
	if err != nil {
		return status, owner, err
	}
	if activeOwners == 0 {
		status.Reason = "at least one active owner account is required"
		return status, owner, nil
	}
	active := make(map[permissioncatalog.Key]bool)
	for _, item := range items {
		if item.RoleID == owner.ID {
			active[permissioncatalog.Key(item.PermissionKey)] = true
		}
	}
	for _, def := range s.catalog.Definitions() {
		if !active[def.Key] {
			status.Missing = append(status.Missing, def.Key)
		}
	}
	if len(status.Missing) != 0 {
		status.AffectedOwners, err = unit.CountAccountRolesByRole(ctx, owner.ID)
		if err != nil {
			return status, owner, err
		}
	}
	switch {
	case len(status.Unknown) != 0:
		status.Reason = "unknown active permission"
	case len(status.Missing) != 0:
		status.State = CatalogNeedsSync
	default:
		status.State = CatalogCompatible
	}
	return status, owner, nil
}

// SyncOwnerCatalog 在授权事务内重新检查目录，只向系统 owner 补齐权限。
// 账号版本、会话吊销、全局 revision 和 evaluator 随同一次提交更新。
func (s *Service) SyncOwnerCatalog(ctx context.Context) (CatalogSyncResult, error) {
	var result CatalogSyncResult
	err := s.authorizeMutation(ctx, func(ctx context.Context, unit *repo.Unit) (bool, error) {
		status, owner, err := s.inspectCatalog(ctx, unit)
		if err != nil {
			return false, err
		}
		result.Revision = status.Revision
		if status.State != CatalogNeedsSync {
			return false, status.compatibilityError()
		}
		all, err := unit.ListRolePermissions(ctx, owner.ID, false)
		if err != nil {
			return false, err
		}
		present := make(map[string]bool, len(all))
		for _, item := range all {
			present[item.PermissionKey] = true
		}
		now := s.clock.Now().UTC()
		if err := touchOwner(ctx, unit, owner, now); err != nil {
			return false, err
		}
		for _, key := range status.Missing {
			if present[string(key)] {
				err = unit.UpdateRolePermission(ctx, owner.ID, string(key), true, now)
			} else {
				err = unit.CreateRolePermission(ctx, &repo.RolePermissionRecord{RoleID: owner.ID, PermissionKey: string(key), Active: true, UpdatedAt: now})
			}
			if err != nil {
				return false, err
			}
		}
		if err := s.touchAssignedAccounts(ctx, unit, owner.ID, now); err != nil {
			return false, err
		}
		result.Added, result.AffectedOwners = status.Missing, status.AffectedOwners
		return true, nil
	}, func(ctx context.Context, unit *repo.Unit) error {
		revision, err := unit.CurrentAuthorizationRevision(ctx)
		if err != nil {
			return err
		}
		// 此时本事务已经递增并锁住 revision 行。其他写者抢先提交过就回滚，
		// 避免对过期差异再次授予权限并吊销会话。
		if revision != result.Revision+1 {
			return ErrCatalogChanged
		}
		result.Revision = revision
		return nil
	})
	if err != nil {
		return CatalogSyncResult{}, err
	}
	return result, nil
}

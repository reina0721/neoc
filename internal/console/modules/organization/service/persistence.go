package service

import (
	"context"
	"time"

	"github.com/rin721/go-scaffold-template/internal/console/modules/organization/model"
)

// Repository 是组织用例在事务之外使用的查询与单次写入端口。
type Repository interface {
	ListDepartments(ctx context.Context, offset, limit int, activeOnly bool, query string) ([]model.Department, int64, error)
	AllDepartments(context.Context) ([]model.Department, error)
	CreatePosition(context.Context, model.Position) error
	ListPositions(ctx context.Context, offset, limit int, activeOnly bool, query string) ([]model.Position, int64, error)
	Assignment(context.Context, string) (model.Assignment, error)
}

// TransactionRunner 在同一事务中执行用例回调，根据回调结果提交或回滚。
type TransactionRunner interface {
	WithinTx(context.Context, func(context.Context, Transaction) error) error
}

// Transaction 是组织用例决定原子范围时可用的操作，仅在事务回调期间有效。
type Transaction interface {
	CreateDepartment(context.Context, model.Department) error
	DepartmentByID(context.Context, string) (model.Department, error)
	UpdateDepartment(context.Context, string, uint64, DepartmentChanges) error
	CountActiveChildren(context.Context, string) (int64, error)
	CountDepartmentAssignments(context.Context, string) (int64, error)
	PositionByID(context.Context, string) (model.Position, error)
	UpdatePosition(context.Context, string, uint64, PositionChanges) error
	CountPositionAssignments(context.Context, string) (int64, error)
	ReplaceAccountDepartment(ctx context.Context, accountID string, expectedVersion uint64, departmentID *string, now time.Time) error
	AccountPositionIDs(context.Context, string) ([]string, error)
	SetAccountPosition(ctx context.Context, accountID, positionID string, assigned bool, now time.Time) error
}

// DepartmentChanges 表示部门的部分更新。ParentID 外层 nil 保留当前父级，内层 nil 清空父级。
type DepartmentChanges struct {
	Name             *string
	ParentID         **string
	Active, Archived *bool
	UpdatedAt        time.Time
}

// PositionChanges 表示岗位的部分更新，未提供的字段保持现值。
type PositionChanges struct {
	Name             *string
	Active, Archived *bool
	UpdatedAt        time.Time
}

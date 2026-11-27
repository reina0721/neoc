// Package repo 实现 Organization 对项目数据库契约的窄适配。
package repo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rin721/go-scaffold-template/internal/console/modules/organization/model"
	"github.com/rin721/go-scaffold-template/internal/console/modules/organization/service"
	"github.com/rin721/go-scaffold-template/pkg/database"
	"gorm.io/gorm"
)

const (
	departmentTable        = "organization_departments"
	positionTable          = "organization_positions"
	accountDepartmentTable = "organization_account_departments"
	accountPositionTable   = "organization_account_positions"
)

type Access interface {
	Use(context.Context, func(database.Client) error) error
	WithinTx(context.Context, func(context.Context, database.Client, database.Tx) error) error
}

type departmentRecord struct {
	ID, Code, Name       string
	ParentID             *string
	Active, Archived     bool
	Version              uint64
	CreatedAt, UpdatedAt time.Time
}
type positionRecord struct {
	ID, Code, Name       string
	Active, Archived     bool
	Version              uint64
	CreatedAt, UpdatedAt time.Time
}
type accountDepartmentRecord struct {
	AccountID, DepartmentID string
	Assigned                bool
	Version                 uint64
	UpdatedAt               time.Time
}
type accountPositionRecord struct {
	AccountID, PositionID string
	Assigned              bool
	UpdatedAt             time.Time
}

type Store struct{ access Access }

func New(access Access) (*Store, error) {
	if access == nil {
		return nil, fmt.Errorf("organization database access is nil")
	}
	return &Store{access: access}, nil
}

func (store *Store) useDB(ctx context.Context, use func(*gorm.DB) error) error {
	return organizationError(store.access.Use(ctx, func(client database.Client) error {
		return database.UseGORM(ctx, client, use)
	}))
}

func (store *Store) WithinTx(ctx context.Context, use func(context.Context, service.Transaction) error) error {
	if use == nil {
		return database.ErrNilTransactionFunc
	}
	return store.access.WithinTx(ctx, func(txCtx context.Context, _ database.Client, tx database.Tx) error {
		return use(txCtx, &transaction{token: tx})
	})
}

func (store *Store) ListDepartments(ctx context.Context, offset, limit int, activeOnly bool, query string) ([]model.Department, int64, error) {
	var records []departmentRecord
	var total int64
	err := store.useDB(ctx, func(db *gorm.DB) error {
		query := directoryQuery(db.Table(departmentTable), activeOnly, query)
		if err := query.Count(&total).Error; err != nil {
			return err
		}
		return query.Order("code ASC").Offset(offset).Limit(limit).Find(&records).Error
	})
	return departmentsFromRecords(records), total, err
}

func (store *Store) AllDepartments(ctx context.Context) ([]model.Department, error) {
	var records []departmentRecord
	err := store.useDB(ctx, func(db *gorm.DB) error {
		return db.Table(departmentTable).Order("code ASC").Find(&records).Error
	})
	return departmentsFromRecords(records), err
}

func (store *Store) CreatePosition(ctx context.Context, value model.Position) error {
	record := positionRecord(value)
	return store.useDB(ctx, func(db *gorm.DB) error { return db.Table(positionTable).Create(&record).Error })
}

func (store *Store) ListPositions(ctx context.Context, offset, limit int, activeOnly bool, query string) ([]model.Position, int64, error) {
	var records []positionRecord
	var total int64
	err := store.useDB(ctx, func(db *gorm.DB) error {
		query := directoryQuery(db.Table(positionTable), activeOnly, query)
		if err := query.Count(&total).Error; err != nil {
			return err
		}
		return query.Order("code ASC").Offset(offset).Limit(limit).Find(&records).Error
	})
	items := make([]model.Position, len(records))
	for i, record := range records {
		items[i] = model.Position(record)
	}
	return items, total, err
}

func (store *Store) Assignment(ctx context.Context, accountID string) (model.Assignment, error) {
	assignment := model.Assignment{AccountID: accountID, PositionIDs: []string{}}
	err := store.useDB(ctx, func(db *gorm.DB) error {
		var department accountDepartmentRecord
		lookup := db.Table(accountDepartmentTable).Where("account_id = ? AND assigned = ?", accountID, true).First(&department)
		if lookup.Error == nil {
			assignment.DepartmentID = &department.DepartmentID
			assignment.Version = department.Version
		} else if !errors.Is(lookup.Error, gorm.ErrRecordNotFound) {
			return lookup.Error
		}
		positions := db.Table(accountPositionTable).Where("account_id = ? AND assigned = ?", accountID, true)
		return positions.Order("position_id ASC").Pluck("position_id", &assignment.PositionIDs).Error
	})
	return assignment, err
}

func directoryQuery(query *gorm.DB, activeOnly bool, search string) *gorm.DB {
	if activeOnly {
		query = query.Where("active = ? AND archived = ?", true, false)
	}
	if search = strings.TrimSpace(search); search != "" {
		like := "%" + search + "%"
		query = query.Where("(code LIKE ? OR name LIKE ?)", like, like)
	}
	return query
}

func departmentsFromRecords(records []departmentRecord) []model.Department {
	items := make([]model.Department, len(records))
	for i, record := range records {
		items[i] = model.Department(record)
	}
	return items
}

// organizationError 在数据库边界补充模块错误语义，保留原始错误链。
func organizationError(err error) error {
	switch {
	case errors.Is(err, database.ErrNotFound):
		return fmt.Errorf("%w: %w", model.ErrNotFound, err)
	case errors.Is(err, database.ErrDuplicateKey):
		return fmt.Errorf("%w: %w", model.ErrDuplicate, err)
	case errors.Is(err, database.ErrOptimisticConflict):
		return fmt.Errorf("%w: %w", model.ErrVersionConflict, err)
	default:
		return err
	}
}

var _ service.Repository = (*Store)(nil)
var _ service.TransactionRunner = (*Store)(nil)

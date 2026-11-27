package repo

import (
	"context"
	"errors"
	"time"

	"github.com/rin721/go-scaffold-template/internal/console/modules/organization/model"
	"github.com/rin721/go-scaffold-template/internal/console/modules/organization/service"
	"github.com/rin721/go-scaffold-template/pkg/database"
	"gorm.io/gorm"
)

type transaction struct{ token database.Tx }

func (tx *transaction) useDB(ctx context.Context, use func(*gorm.DB) error) error {
	return organizationError(database.UseGORMTx(ctx, tx.token, use))
}

func (tx *transaction) CreateDepartment(ctx context.Context, value model.Department) error {
	record := departmentRecord(value)
	return tx.useDB(ctx, func(db *gorm.DB) error { return db.Table(departmentTable).Create(&record).Error })
}

func (tx *transaction) DepartmentByID(ctx context.Context, id string) (model.Department, error) {
	var record departmentRecord
	err := tx.useDB(ctx, func(db *gorm.DB) error {
		return db.Table(departmentTable).Where("id = ?", id).First(&record).Error
	})
	return model.Department(record), err
}

func (tx *transaction) UpdateDepartment(ctx context.Context, id string, version uint64, changes service.DepartmentChanges) error {
	values := map[string]any{"updated_at": changes.UpdatedAt, "version": gorm.Expr("version + 1")}
	if changes.Name != nil {
		values["name"] = *changes.Name
	}
	if changes.ParentID != nil {
		values["parent_id"] = *changes.ParentID
	}
	if changes.Active != nil {
		values["active"] = *changes.Active
	}
	if changes.Archived != nil {
		values["archived"] = *changes.Archived
	}
	return tx.updateVersioned(ctx, departmentTable, "id = ? AND version = ?", []any{id, version}, values)
}

func (tx *transaction) CountActiveChildren(ctx context.Context, id string) (int64, error) {
	return tx.count(ctx, departmentTable, "parent_id = ? AND active = ? AND archived = ?", id, true, false)
}

func (tx *transaction) CountDepartmentAssignments(ctx context.Context, id string) (int64, error) {
	return tx.count(ctx, accountDepartmentTable, "department_id = ? AND assigned = ?", id, true)
}

func (tx *transaction) PositionByID(ctx context.Context, id string) (model.Position, error) {
	var record positionRecord
	err := tx.useDB(ctx, func(db *gorm.DB) error {
		return db.Table(positionTable).Where("id = ?", id).First(&record).Error
	})
	return model.Position(record), err
}

func (tx *transaction) UpdatePosition(ctx context.Context, id string, version uint64, changes service.PositionChanges) error {
	values := map[string]any{"updated_at": changes.UpdatedAt, "version": gorm.Expr("version + 1")}
	if changes.Name != nil {
		values["name"] = *changes.Name
	}
	if changes.Active != nil {
		values["active"] = *changes.Active
	}
	if changes.Archived != nil {
		values["archived"] = *changes.Archived
	}
	return tx.updateVersioned(ctx, positionTable, "id = ? AND version = ?", []any{id, version}, values)
}

func (tx *transaction) CountPositionAssignments(ctx context.Context, id string) (int64, error) {
	return tx.count(ctx, accountPositionTable, "position_id = ? AND assigned = ?", id, true)
}

func (tx *transaction) ReplaceAccountDepartment(ctx context.Context, accountID string, expectedVersion uint64, departmentID *string, now time.Time) error {
	var existing accountDepartmentRecord
	err := tx.useDB(ctx, func(db *gorm.DB) error {
		return db.Table(accountDepartmentTable).Where("account_id = ?", accountID).First(&existing).Error
	})
	if err == nil {
		if existing.Version != expectedVersion {
			return organizationError(database.ErrOptimisticConflict)
		}
		values := map[string]any{"assigned": departmentID != nil, "version": gorm.Expr("version + 1"), "updated_at": now}
		if departmentID != nil {
			values["department_id"] = *departmentID
		}
		return tx.updateVersioned(ctx, accountDepartmentTable, "account_id = ? AND version = ?", []any{accountID, expectedVersion}, values)
	}
	if !errors.Is(err, model.ErrNotFound) {
		return err
	}
	if departmentID == nil {
		return nil
	}
	if expectedVersion != 0 {
		return organizationError(database.ErrOptimisticConflict)
	}
	return tx.useDB(ctx, func(db *gorm.DB) error {
		return db.Table(accountDepartmentTable).Create(&accountDepartmentRecord{AccountID: accountID, DepartmentID: *departmentID, Assigned: true, Version: 1, UpdatedAt: now}).Error
	})
}

func (tx *transaction) AccountPositionIDs(ctx context.Context, accountID string) ([]string, error) {
	var positions []string
	err := tx.useDB(ctx, func(db *gorm.DB) error {
		return db.Table(accountPositionTable).Where("account_id = ?", accountID).Order("position_id ASC").Pluck("position_id", &positions).Error
	})
	return positions, err
}

func (tx *transaction) SetAccountPosition(ctx context.Context, accountID, positionID string, assigned bool, now time.Time) error {
	var existing accountPositionRecord
	err := tx.useDB(ctx, func(db *gorm.DB) error {
		return db.Table(accountPositionTable).Where("account_id = ? AND position_id = ?", accountID, positionID).First(&existing).Error
	})
	if errors.Is(err, model.ErrNotFound) {
		if !assigned {
			return nil
		}
		return tx.useDB(ctx, func(db *gorm.DB) error {
			return db.Table(accountPositionTable).Create(&accountPositionRecord{AccountID: accountID, PositionID: positionID, Assigned: true, UpdatedAt: now}).Error
		})
	}
	if err != nil {
		return err
	}
	return tx.update(ctx, accountPositionTable, "account_id = ? AND position_id = ?", []any{accountID, positionID}, map[string]any{"assigned": assigned, "updated_at": now})
}

func (tx *transaction) count(ctx context.Context, table, condition string, arguments ...any) (int64, error) {
	var count int64
	err := tx.useDB(ctx, func(db *gorm.DB) error {
		return db.Table(table).Where(condition, arguments...).Count(&count).Error
	})
	return count, err
}

func (tx *transaction) update(ctx context.Context, table, condition string, arguments []any, values map[string]any) error {
	return tx.useDB(ctx, func(db *gorm.DB) error {
		return db.Table(table).Where(condition, arguments...).Updates(values).Error
	})
}

func (tx *transaction) updateVersioned(ctx context.Context, table, condition string, arguments []any, values map[string]any) error {
	return tx.useDB(ctx, func(db *gorm.DB) error {
		result := db.Table(table).Where(condition, arguments...).Updates(values)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return database.ErrOptimisticConflict
		}
		return nil
	})
}

var _ service.Transaction = (*transaction)(nil)

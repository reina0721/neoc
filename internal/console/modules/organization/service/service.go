// Package service 实现组织目录、树约束与账号组织分配用例。
package service

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"

	"github.com/rin721/go-scaffold-template/internal/console/modules/organization/model"
	"github.com/rin721/go-scaffold-template/pkg/clock"
	"github.com/rin721/go-scaffold-template/pkg/idgen"
)

const (
	defaultListLimit = 20
	maxListLimit     = 100
)

type AccountDirectory interface {
	RequireAssignableAccount(context.Context, string) error
}

// ErrAccountDirectoryRequired 表示装配方未为 Organization 提供账号目录。
var ErrAccountDirectoryRequired = errors.New("organization AccountDirectory dependency is required")

// OperationOutcome 是操作审计的低基数结果分类（模块自有窄类型）。
type OperationOutcome string

const (
	OperationSucceeded OperationOutcome = "succeeded"
	OperationFailed    OperationOutcome = "failed"
)

// OperationAuditRequest 是 Organization 写操作审计的低敏字段域。
type OperationAuditRequest struct {
	Operation    string
	Action       string
	ResourceType string
	ResourceID   string
	Outcome      OperationOutcome
}

// OperationAuditWriter 是 Organization 写操作审计的窄 port；由 composition
// 注入 Auth OperationAuditWriter 的适配实现。
type OperationAuditWriter interface {
	RecordOperation(context.Context, OperationAuditRequest) error
}

type DepartmentList struct {
	Items         []model.Department
	Offset, Limit int
	Total         int64
}
type PositionList struct {
	Items         []model.Position
	Offset, Limit int
	Total         int64
}
type DepartmentNode struct {
	Department model.Department
	Children   []DepartmentNode
}
type UpdateDepartmentCommand struct {
	ID               string
	Version          uint64
	Name             *string
	ParentID         **string
	Active, Archived *bool
}
type UpdatePositionCommand struct {
	ID               string
	Version          uint64
	Name             *string
	Active, Archived *bool
}

type Service struct {
	repository     Repository
	transactions   TransactionRunner
	clock          clock.Clock
	ids            idgen.Generator
	accounts       AccountDirectory
	operationAudit OperationAuditWriter
}

func New(repository Repository, transactions TransactionRunner, currentClock clock.Clock, ids idgen.Generator, accounts AccountDirectory) (*Service, error) {
	if accounts == nil {
		return nil, ErrAccountDirectoryRequired
	}
	if missingPersistenceDependency(repository) || missingPersistenceDependency(transactions) || currentClock == nil || ids == nil {
		return nil, fmt.Errorf("organization service dependencies are incomplete")
	}
	return &Service{repository: repository, transactions: transactions, clock: currentClock, ids: ids, accounts: accounts}, nil
}

func missingPersistenceDependency(dependency any) bool {
	value := reflect.ValueOf(dependency)
	switch value.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

// WithOperationAudit 注入业务写操作审计 writer（composition 提供 Auth 适配）；
// 未注入时写操作审计为 no-op，不阻断业务主路径。
func (s *Service) WithOperationAudit(writer OperationAuditWriter) {
	if s != nil && writer != nil {
		s.operationAudit = writer
	}
}

// auditOperation 在写操作完成边界记录低敏操作审计；writer 未注入或审计失败
// 都不阻断业务结果。
func (s *Service) auditOperation(ctx context.Context, operation, action, resourceType, resourceID string, err error) {
	if s == nil || s.operationAudit == nil {
		return
	}
	outcome := OperationSucceeded
	if err != nil {
		outcome = OperationFailed
	}
	_ = s.operationAudit.RecordOperation(ctx, OperationAuditRequest{
		Operation: operation, Action: action, ResourceType: resourceType, ResourceID: resourceID, Outcome: outcome,
	})
}

func (s *Service) CreateDepartment(ctx context.Context, code, name string, parentID *string) (model.Department, error) {
	id, err := s.ids.New()
	if err != nil {
		return model.Department{}, err
	}
	department, err := model.NewDepartment(id, code, name, parentID, s.clock.Now())
	if err != nil {
		return model.Department{}, err
	}
	err = s.transactions.WithinTx(ctx, func(txCtx context.Context, tx Transaction) error {
		if err := validateParent(txCtx, tx, department.ID, department.ParentID); err != nil {
			return err
		}
		return tx.CreateDepartment(txCtx, department)
	})
	s.auditOperation(ctx, "organization.departments.create", "create", "department", department.ID, err)
	return department, err
}

func (s *Service) ListDepartments(ctx context.Context, offset, limit int, activeOnly bool, query string) (DepartmentList, error) {
	offset, limit, err := normalizePage(offset, limit)
	if err != nil {
		return DepartmentList{}, err
	}
	items, total, err := s.repository.ListDepartments(ctx, offset, limit, activeOnly, query)
	return DepartmentList{Items: items, Offset: offset, Limit: limit, Total: total}, err
}

func (s *Service) DepartmentTree(ctx context.Context, activeOnly bool) ([]DepartmentNode, error) {
	items, err := s.repository.AllDepartments(ctx)
	if err != nil {
		return nil, err
	}
	departments := make([]model.Department, 0, len(items))
	for _, item := range items {
		if activeOnly && (!item.Active || item.Archived) {
			continue
		}
		departments = append(departments, item)
	}
	return buildTree(departments), nil
}

func (s *Service) UpdateDepartment(ctx context.Context, command UpdateDepartmentCommand) (model.Department, error) {
	var result model.Department
	err := s.transactions.WithinTx(ctx, func(txCtx context.Context, tx Transaction) error {
		current, err := tx.DepartmentByID(txCtx, command.ID)
		if err != nil {
			return err
		}
		changes := DepartmentChanges{UpdatedAt: s.clock.Now().UTC()}
		if command.Name != nil {
			name, err := model.NormalizeName(*command.Name)
			if err != nil {
				return err
			}
			changes.Name = &name
			current.Name = name
		}
		if command.ParentID != nil {
			if err := validateParent(txCtx, tx, command.ID, *command.ParentID); err != nil {
				return err
			}
			changes.ParentID = command.ParentID
			current.ParentID = cloneString(*command.ParentID)
		}
		if command.Active != nil {
			changes.Active = command.Active
			current.Active = *command.Active
		}
		if command.Archived != nil && *command.Archived && !current.Archived {
			if err := ensureDepartmentUnreferenced(txCtx, tx, command.ID); err != nil {
				return err
			}
		}
		if command.Archived != nil {
			changes.Archived = command.Archived
			current.Archived = *command.Archived
			if *command.Archived {
				inactive := false
				changes.Active = &inactive
				current.Active = false
			}
		}
		if err := tx.UpdateDepartment(txCtx, command.ID, command.Version, changes); err != nil {
			return err
		}
		current.Version++
		current.UpdatedAt = changes.UpdatedAt
		result = current
		return nil
	})
	s.auditOperation(ctx, "organization.departments.update", "update", "department", command.ID, err)
	return result, err
}

func (s *Service) CreatePosition(ctx context.Context, code, name string) (model.Position, error) {
	id, err := s.ids.New()
	if err != nil {
		return model.Position{}, err
	}
	position, err := model.NewPosition(id, code, name, s.clock.Now())
	if err != nil {
		return model.Position{}, err
	}
	err = s.repository.CreatePosition(ctx, position)
	s.auditOperation(ctx, "organization.positions.create", "create", "position", position.ID, err)
	return position, err
}
func (s *Service) ListPositions(ctx context.Context, offset, limit int, activeOnly bool, query string) (PositionList, error) {
	offset, limit, err := normalizePage(offset, limit)
	if err != nil {
		return PositionList{}, err
	}
	items, total, err := s.repository.ListPositions(ctx, offset, limit, activeOnly, query)
	return PositionList{Items: items, Offset: offset, Limit: limit, Total: total}, err
}
func (s *Service) UpdatePosition(ctx context.Context, command UpdatePositionCommand) (model.Position, error) {
	var result model.Position
	err := s.transactions.WithinTx(ctx, func(txCtx context.Context, tx Transaction) error {
		current, err := tx.PositionByID(txCtx, command.ID)
		if err != nil {
			return err
		}
		changes := PositionChanges{UpdatedAt: s.clock.Now().UTC()}
		if command.Name != nil {
			name, err := model.NormalizeName(*command.Name)
			if err != nil {
				return err
			}
			changes.Name = &name
			current.Name = name
		}
		if command.Active != nil {
			changes.Active = command.Active
			current.Active = *command.Active
		}
		if command.Archived != nil && *command.Archived && !current.Archived {
			count, err := tx.CountPositionAssignments(txCtx, command.ID)
			if err != nil {
				return err
			}
			if count > 0 {
				return model.ErrReferenced
			}
		}
		if command.Archived != nil {
			changes.Archived = command.Archived
			current.Archived = *command.Archived
			if *command.Archived {
				inactive := false
				changes.Active = &inactive
				current.Active = false
			}
		}
		if err := tx.UpdatePosition(txCtx, command.ID, command.Version, changes); err != nil {
			return err
		}
		current.Version++
		current.UpdatedAt = changes.UpdatedAt
		result = current
		return nil
	})
	s.auditOperation(ctx, "organization.positions.update", "update", "position", command.ID, err)
	return result, err
}

func (s *Service) Assignment(ctx context.Context, accountID string) (model.Assignment, error) {
	if err := s.accounts.RequireAssignableAccount(ctx, accountID); err != nil {
		return model.Assignment{}, fmt.Errorf("%w: %w", model.ErrAccountInvalid, err)
	}
	return s.repository.Assignment(ctx, accountID)
}

func (s *Service) ReplaceAssignment(ctx context.Context, accountID string, expectedVersion uint64, departmentID *string, positionIDs []string) (model.Assignment, error) {
	if err := s.accounts.RequireAssignableAccount(ctx, accountID); err != nil {
		return model.Assignment{}, fmt.Errorf("%w: %w", model.ErrAccountInvalid, err)
	}
	positionIDs = uniqueSorted(positionIDs)
	err := s.transactions.WithinTx(ctx, func(txCtx context.Context, tx Transaction) error {
		if departmentID != nil {
			department, err := tx.DepartmentByID(txCtx, *departmentID)
			if err != nil {
				return err
			}
			if !department.Active || department.Archived {
				return model.ErrNotFound
			}
		}
		for _, positionID := range positionIDs {
			position, err := tx.PositionByID(txCtx, positionID)
			if err != nil {
				return err
			}
			if !position.Active || position.Archived {
				return model.ErrNotFound
			}
		}
		now := s.clock.Now().UTC()
		if err := tx.ReplaceAccountDepartment(txCtx, accountID, expectedVersion, departmentID, now); err != nil {
			return err
		}
		existing, err := tx.AccountPositionIDs(txCtx, accountID)
		if err != nil {
			return err
		}
		next := make(map[string]struct{}, len(positionIDs))
		for _, id := range positionIDs {
			next[id] = struct{}{}
		}
		seen := map[string]struct{}{}
		for _, positionID := range existing {
			_, assigned := next[positionID]
			seen[positionID] = struct{}{}
			if err := tx.SetAccountPosition(txCtx, accountID, positionID, assigned, now); err != nil {
				return err
			}
		}
		for _, id := range positionIDs {
			if _, exists := seen[id]; exists {
				continue
			}
			if err := tx.SetAccountPosition(txCtx, accountID, id, true, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return model.Assignment{}, err
	}
	s.auditOperation(ctx, "organization.assignments.replace", "replace", "account", accountID, nil)
	version := expectedVersion + 1
	if expectedVersion == 0 && departmentID == nil {
		version = 0
	}
	return model.Assignment{AccountID: accountID, DepartmentID: cloneString(departmentID), PositionIDs: positionIDs, Version: version}, nil
}

func validateParent(ctx context.Context, tx Transaction, departmentID string, parentID *string) error {
	if parentID == nil {
		return nil
	}
	if *parentID == departmentID {
		return model.ErrCycle
	}
	currentID := *parentID
	for depth := 1; ; depth++ {
		if depth >= model.MaxTreeDepth {
			return model.ErrDepthExceeded
		}
		parent, err := tx.DepartmentByID(ctx, currentID)
		if err != nil {
			return err
		}
		if !parent.Active || parent.Archived {
			return model.ErrNotFound
		}
		if parent.ID == departmentID {
			return model.ErrCycle
		}
		if parent.ParentID == nil {
			return nil
		}
		currentID = *parent.ParentID
	}
}
func ensureDepartmentUnreferenced(ctx context.Context, tx Transaction, id string) error {
	children, err := tx.CountActiveChildren(ctx, id)
	if err != nil {
		return err
	}
	assignments, err := tx.CountDepartmentAssignments(ctx, id)
	if err != nil {
		return err
	}
	if children > 0 || assignments > 0 {
		return model.ErrReferenced
	}
	return nil
}
func normalizePage(offset, limit int) (int, int, error) {
	if offset < 0 || limit < 0 || limit > maxListLimit {
		return 0, 0, fmt.Errorf("%w: offset=%d limit=%d", model.ErrInvalidQuery, offset, limit)
	}
	if limit == 0 {
		limit = defaultListLimit
	}
	return offset, limit, nil
}
func uniqueSorted(values []string) []string {
	seen := map[string]struct{}{}
	for _, value := range values {
		if value != "" {
			seen[value] = struct{}{}
		}
	}
	result := make([]string, 0, len(seen))
	for value := range seen {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	clone := *value
	return &clone
}
func buildTree(items []model.Department) []DepartmentNode {
	byParent := map[string][]model.Department{}
	roots := []model.Department{}
	known := map[string]struct{}{}
	for _, item := range items {
		known[item.ID] = struct{}{}
	}
	for _, item := range items {
		if item.ParentID == nil {
			roots = append(roots, item)
			continue
		}
		if _, exists := known[*item.ParentID]; !exists {
			roots = append(roots, item)
			continue
		}
		byParent[*item.ParentID] = append(byParent[*item.ParentID], item)
	}
	var nodes func([]model.Department) []DepartmentNode
	nodes = func(values []model.Department) []DepartmentNode {
		result := make([]DepartmentNode, len(values))
		for index, value := range values {
			result[index] = DepartmentNode{Department: value, Children: nodes(byParent[value.ID])}
		}
		return result
	}
	return nodes(roots)
}

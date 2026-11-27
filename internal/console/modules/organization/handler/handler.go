package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/rin721/go-scaffold-template/internal/console/modules/organization/httpcontract"
	"github.com/rin721/go-scaffold-template/internal/console/modules/organization/model"
	"github.com/rin721/go-scaffold-template/internal/console/modules/organization/service"
	"github.com/rin721/go-scaffold-template/pkg/httpx"
)

type Handler struct{ service *service.Service }

func New(organizationService *service.Service) (*Handler, error) {
	if organizationService == nil {
		return nil, fmt.Errorf("organization HTTP service is nil")
	}
	return &Handler{service: organizationService}, nil
}

func (h *Handler) ListDepartments(ctx context.Context, params httpcontract.ListParams) (httpcontract.DepartmentList, error) {
	offset, limit, activeOnly, query := listValues(params)
	result, err := h.service.ListDepartments(ctx, offset, limit, activeOnly, query)
	if err != nil {
		return httpcontract.DepartmentList{}, present(err)
	}
	items := make([]httpcontract.Department, len(result.Items))
	for index, item := range result.Items {
		items[index] = departmentDTO(item)
	}
	return httpcontract.DepartmentList{Items: items, Offset: result.Offset, Limit: result.Limit, Total: result.Total}, nil
}

func (h *Handler) DepartmentTree(ctx context.Context, params httpcontract.TreeParams) ([]httpcontract.DepartmentNode, error) {
	activeOnly := false
	if params.ActiveOnly != nil {
		activeOnly = *params.ActiveOnly
	}
	result, err := h.service.DepartmentTree(ctx, activeOnly)
	if err != nil {
		return nil, present(err)
	}
	return treeDTO(result), nil
}

func (h *Handler) CreateDepartment(ctx context.Context, request httpcontract.CreateDepartmentRequest) (httpcontract.Department, error) {
	result, err := h.service.CreateDepartment(ctx, request.Code, request.Name, request.ParentID)
	if err != nil {
		return httpcontract.Department{}, present(err)
	}
	return departmentDTO(result), nil
}

func (h *Handler) UpdateDepartment(ctx context.Context, request httpcontract.UpdateDepartmentRequest) (httpcontract.Department, error) {
	var parent **string
	if request.ClearParent {
		var empty *string
		parent = &empty
	} else if request.ParentID != nil {
		value := request.ParentID
		parent = &value
	}
	result, err := h.service.UpdateDepartment(ctx, service.UpdateDepartmentCommand{ID: request.ID, Version: request.Version, Name: request.Name, ParentID: parent, Active: request.Active, Archived: request.Archived})
	if err != nil {
		return httpcontract.Department{}, present(err)
	}
	return departmentDTO(result), nil
}

func (h *Handler) ListPositions(ctx context.Context, params httpcontract.ListParams) (httpcontract.PositionList, error) {
	offset, limit, activeOnly, query := listValues(params)
	result, err := h.service.ListPositions(ctx, offset, limit, activeOnly, query)
	if err != nil {
		return httpcontract.PositionList{}, present(err)
	}
	items := make([]httpcontract.Position, len(result.Items))
	for index, item := range result.Items {
		items[index] = positionDTO(item)
	}
	return httpcontract.PositionList{Items: items, Offset: result.Offset, Limit: result.Limit, Total: result.Total}, nil
}

func (h *Handler) CreatePosition(ctx context.Context, request httpcontract.CreatePositionRequest) (httpcontract.Position, error) {
	result, err := h.service.CreatePosition(ctx, request.Code, request.Name)
	if err != nil {
		return httpcontract.Position{}, present(err)
	}
	return positionDTO(result), nil
}

func (h *Handler) UpdatePosition(ctx context.Context, request httpcontract.UpdatePositionRequest) (httpcontract.Position, error) {
	result, err := h.service.UpdatePosition(ctx, service.UpdatePositionCommand{ID: request.ID, Version: request.Version, Name: request.Name, Active: request.Active, Archived: request.Archived})
	if err != nil {
		return httpcontract.Position{}, present(err)
	}
	return positionDTO(result), nil
}

func (h *Handler) GetAssignment(ctx context.Context, accountID string) (httpcontract.Assignment, error) {
	result, err := h.service.Assignment(ctx, accountID)
	if err != nil {
		return httpcontract.Assignment{}, present(err)
	}
	return assignmentDTO(result), nil
}

func (h *Handler) ReplaceAssignment(ctx context.Context, request httpcontract.ReplaceAssignmentRequest) (httpcontract.Assignment, error) {
	result, err := h.service.ReplaceAssignment(ctx, request.AccountID, request.ExpectedVersion, request.DepartmentID, request.PositionIDs)
	if err != nil {
		return httpcontract.Assignment{}, present(err)
	}
	return assignmentDTO(result), nil
}

func present(err error) error {
	status, code := http.StatusInternalServerError, "organization_internal_error"
	switch {
	case errors.Is(err, model.ErrInvalidID), errors.Is(err, model.ErrInvalidCode), errors.Is(err, model.ErrInvalidName), errors.Is(err, model.ErrInvalidTime), errors.Is(err, model.ErrInvalidQuery):
		status, code = http.StatusBadRequest, "organization_invalid_argument"
	case errors.Is(err, model.ErrNotFound):
		status, code = http.StatusNotFound, "organization_not_found"
	case errors.Is(err, model.ErrCycle), errors.Is(err, model.ErrDepthExceeded), errors.Is(err, model.ErrReferenced), errors.Is(err, model.ErrAccountInvalid), errors.Is(err, model.ErrDuplicate), errors.Is(err, model.ErrVersionConflict):
		status, code = http.StatusConflict, "organization_conflict"
	}
	return &httpx.StatusError{StatusCode: status, Code: code, Message: code, Err: err}
}

func listValues(params httpcontract.ListParams) (int, int, bool, string) {
	offset, limit, activeOnly, query := 0, 0, false, ""
	if params.Offset != nil {
		offset = *params.Offset
	}
	if params.Limit != nil {
		limit = *params.Limit
	}
	if params.ActiveOnly != nil {
		activeOnly = *params.ActiveOnly
	}
	if params.Query != nil {
		query = *params.Query
	}
	return offset, limit, activeOnly, query
}
func departmentDTO(value model.Department) httpcontract.Department {
	return httpcontract.Department{ID: value.ID, Code: value.Code, Name: value.Name, ParentID: value.ParentID, Active: value.Active, Archived: value.Archived, Version: value.Version, CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
}
func positionDTO(value model.Position) httpcontract.Position {
	return httpcontract.Position{ID: value.ID, Code: value.Code, Name: value.Name, Active: value.Active, Archived: value.Archived, Version: value.Version, CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
}
func assignmentDTO(value model.Assignment) httpcontract.Assignment {
	return httpcontract.Assignment{AccountID: value.AccountID, DepartmentID: value.DepartmentID, PositionIDs: value.PositionIDs, Version: value.Version}
}
func treeDTO(values []service.DepartmentNode) []httpcontract.DepartmentNode {
	result := make([]httpcontract.DepartmentNode, len(values))
	for index, value := range values {
		result[index] = httpcontract.DepartmentNode{Department: departmentDTO(value.Department), Children: treeDTO(value.Children)}
	}
	return result
}

var _ httpcontract.Operations = (*Handler)(nil)

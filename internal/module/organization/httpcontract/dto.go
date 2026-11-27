// Package httpcontract 保存 Organization 的 HTTP 数据结构和处理接口。
package httpcontract

import (
	"context"
	"time"
)

type CreateDepartmentRequest struct {
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	ParentID *string `json:"parentId,omitempty"`
}

type UpdateDepartmentRequest struct {
	ID          string  `json:"-"`
	Version     uint64  `json:"version"`
	Name        *string `json:"name,omitempty"`
	ParentID    *string `json:"parentId,omitempty"`
	ClearParent bool    `json:"clearParent,omitempty"`
	Active      *bool   `json:"active,omitempty"`
	Archived    *bool   `json:"archived,omitempty"`
}

type Department struct {
	ID        string    `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	ParentID  *string   `json:"parentId,omitempty"`
	Active    bool      `json:"active"`
	Archived  bool      `json:"archived"`
	Version   uint64    `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type DepartmentNode struct {
	Department
	Children []DepartmentNode `json:"children"`
}

type DepartmentList struct {
	Items  []Department `json:"items"`
	Offset int          `json:"offset"`
	Limit  int          `json:"limit"`
	Total  int64        `json:"total"`
}

type ListParams struct {
	Offset     *int    `form:"offset"`
	Limit      *int    `form:"limit"`
	ActiveOnly *bool   `form:"activeOnly"`
	Query      *string `form:"query"`
}

type TreeParams struct {
	ActiveOnly *bool `form:"activeOnly"`
}

type CreatePositionRequest struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type UpdatePositionRequest struct {
	ID       string  `json:"-"`
	Version  uint64  `json:"version"`
	Name     *string `json:"name,omitempty"`
	Active   *bool   `json:"active,omitempty"`
	Archived *bool   `json:"archived,omitempty"`
}

type Position struct {
	ID        string    `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Active    bool      `json:"active"`
	Archived  bool      `json:"archived"`
	Version   uint64    `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type PositionList struct {
	Items  []Position `json:"items"`
	Offset int        `json:"offset"`
	Limit  int        `json:"limit"`
	Total  int64      `json:"total"`
}

type ReplaceAssignmentRequest struct {
	AccountID       string   `json:"-"`
	ExpectedVersion uint64   `json:"expectedVersion"`
	DepartmentID    *string  `json:"departmentId,omitempty"`
	PositionIDs     []string `json:"positionIds"`
}

type Assignment struct {
	AccountID    string   `json:"accountId"`
	DepartmentID *string  `json:"departmentId,omitempty"`
	PositionIDs  []string `json:"positionIds"`
	Version      uint64   `json:"version"`
}

// Operations 是 HTTP binding 调用业务适配实现的窄接口。
type Operations interface {
	ListDepartments(context.Context, ListParams) (DepartmentList, error)
	DepartmentTree(context.Context, TreeParams) ([]DepartmentNode, error)
	CreateDepartment(context.Context, CreateDepartmentRequest) (Department, error)
	UpdateDepartment(context.Context, UpdateDepartmentRequest) (Department, error)
	ListPositions(context.Context, ListParams) (PositionList, error)
	CreatePosition(context.Context, CreatePositionRequest) (Position, error)
	UpdatePosition(context.Context, UpdatePositionRequest) (Position, error)
	GetAssignment(context.Context, string) (Assignment, error)
	ReplaceAssignment(context.Context, ReplaceAssignmentRequest) (Assignment, error)
}

// Package httpcontract 保存 Todo 的 HTTP 数据结构和处理接口。
package httpcontract

import (
	"context"
	"time"
)

// TodoStatus 是 Todo 状态在 HTTP 边界的可枚举字符串。
type TodoStatus string

const (
	StatusPending   TodoStatus = "pending"
	StatusCompleted TodoStatus = "completed"
)

// CreateTodoRequest 是创建 Todo 的请求体。
type CreateTodoRequest struct {
	Title string `json:"title"`
}

// Todo 是 Todo 资源的 HTTP 表示。
type Todo struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Status      TodoStatus `json:"status"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	CompletedAt *time.Time `json:"completedAt,omitempty"`
}

// TodoList 是 Todo 分页列表的 HTTP 表示。
type TodoList struct {
	Items  []Todo `json:"items"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
	Total  int64  `json:"total"`
}

// ListTodosParams 是 listTodos 的查询参数。
type ListTodosParams struct {
	Status *TodoStatus `form:"status"`
	Offset *int        `form:"offset"`
	Limit  *int        `form:"limit"`
}

// Operations 是 HTTP binding 调用业务适配实现的窄接口。
type Operations interface {
	ListTodos(context.Context, ListTodosParams) (TodoList, error)
	CreateTodo(context.Context, CreateTodoRequest) (Todo, error)
	GetTodo(context.Context, string) (Todo, error)
	CompleteTodo(context.Context, string) (Todo, error)
}

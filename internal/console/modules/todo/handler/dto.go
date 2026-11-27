package handler

import (
	"time"

	"github.com/rin721/go-scaffold-template/internal/console/modules/todo/httpcontract"
	"github.com/rin721/go-scaffold-template/internal/console/modules/todo/model"
)

// todoDTO 把业务实体转换为 HTTP DTO。时间统一截断到毫秒，避免纳秒噪声进入契约。
func todoDTO(todo model.Todo) httpcontract.Todo {
	dto := httpcontract.Todo{
		ID:        todo.ID,
		Title:     todo.Title,
		Status:    httpcontract.TodoStatus(todo.Status),
		CreatedAt: todo.CreatedAt.Truncate(time.Millisecond),
		UpdatedAt: todo.UpdatedAt.Truncate(time.Millisecond),
	}
	if todo.CompletedAt != nil {
		completed := todo.CompletedAt.Truncate(time.Millisecond)
		dto.CompletedAt = &completed
	}
	return dto
}

package httpbinding

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	todopermission "github.com/rin721/go-scaffold-template/internal/console/modules/todo/binding/permission"
	"github.com/rin721/go-scaffold-template/internal/console/modules/todo/httpcontract"
	"github.com/rin721/go-scaffold-template/internal/transport/http/humabinding"
	"github.com/rin721/go-scaffold-template/pkg/httpx"
)

type listTodosInput struct {
	Status humabinding.Optional[httpcontract.TodoStatus] `query:"status" enum:"pending,completed"`
	Offset humabinding.Optional[int]                     `query:"offset" minimum:"0"`
	Limit  humabinding.Optional[int]                     `query:"limit" minimum:"1"`
}
type createTodoInput struct {
	Body httpcontract.CreateTodoRequest
}
type todoPathInput struct {
	ID string `path:"id" minLength:"1" maxLength:"36"`
}
type todoOutput struct{ Body httpcontract.Todo }
type listTodosOutput struct{ Body httpcontract.TodoList }

// Register 注册 Todo 的全部 typed HTTP operation。
func Register(api huma.API, operations httpcontract.Operations) {
	huma.Register(api, todoJSONOperation("createTodo", http.MethodPost, "/api/v1/todos", todopermission.Write, "todo.create", http.StatusCreated), func(ctx context.Context, input *createTodoInput) (*todoOutput, error) {
		result, err := operations.CreateTodo(ctx, input.Body)
		return todoResult(ctx, result, err)
	})
	huma.Register(api, todoOperation("listTodos", http.MethodGet, "/api/v1/todos", todopermission.Read, "todo.list", http.StatusOK), func(ctx context.Context, input *listTodosInput) (*listTodosOutput, error) {
		result, err := operations.ListTodos(ctx, httpcontract.ListTodosParams{Status: input.Status.Pointer(), Offset: input.Offset.Pointer(), Limit: input.Limit.Pointer()})
		if err != nil {
			return nil, httpx.NewProtocolProblemError(ctx, err)
		}
		return &listTodosOutput{Body: result}, nil
	})
	huma.Register(api, todoOperation("getTodo", http.MethodGet, "/api/v1/todos/{id}", todopermission.Read, "todo.read", http.StatusOK), func(ctx context.Context, input *todoPathInput) (*todoOutput, error) {
		result, err := operations.GetTodo(ctx, input.ID)
		return todoResult(ctx, result, err)
	})
	huma.Register(api, todoOperation("completeTodo", http.MethodPatch, "/api/v1/todos/{id}/complete", todopermission.Write, "todo.complete", http.StatusOK), func(ctx context.Context, input *todoPathInput) (*todoOutput, error) {
		result, err := operations.CompleteTodo(ctx, input.ID)
		return todoResult(ctx, result, err)
	})
}

func HumaRegistration(operations httpcontract.Operations) humabinding.Registration {
	return func(api huma.API) { Register(api, operations) }
}

func todoOperation(id, method, path, scope, action string, status int) huma.Operation {
	return humabinding.Define(huma.Operation{OperationID: id, Method: method, Path: path, Tags: []string{"Todo"}, DefaultStatus: status}, humabinding.Definition{Security: humabinding.SecurityBearer, Policy: humabinding.PolicyProtected, Scope: scope, Action: action})
}
func todoJSONOperation(id, method, path, scope, action string, status int) huma.Operation {
	return humabinding.JSONDefinition(huma.Operation{OperationID: id, Method: method, Path: path, Tags: []string{"Todo"}, DefaultStatus: status}, humabinding.Definition{Security: humabinding.SecurityBearer, Policy: humabinding.PolicyProtected, Scope: scope, Action: action})
}
func todoResult(ctx context.Context, result httpcontract.Todo, err error) (*todoOutput, error) {
	if err != nil {
		return nil, httpx.NewProtocolProblemError(ctx, err)
	}
	return &todoOutput{Body: result}, nil
}

// Registration 返回仅供静态目录使用的协议声明。
func Registration() humabinding.Registration {
	return HumaRegistration(nil)
}

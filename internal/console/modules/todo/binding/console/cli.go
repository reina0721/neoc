package consolebinding

import (
	"context"
	"fmt"

	"github.com/rin721/go-scaffold-template/internal/console/extensionapi"
	authmodel "github.com/rin721/go-scaffold-template/internal/console/modules/auth/model"
	todomodule "github.com/rin721/go-scaffold-template/internal/console/modules/todo"
	todocli "github.com/rin721/go-scaffold-template/internal/console/modules/todo/binding/cli"
	"github.com/rin721/go-scaffold-template/internal/console/modules/todo/model"
	"github.com/rin721/go-scaffold-template/internal/console/modules/todo/service"
	kernelcli "github.com/rin721/go-scaffold-template/internal/kernel/cli"
)

// NewCLI 声明 Todo 命令，在执行单次操作时才借用宿主资源。
func NewCLI(open extensionapi.OpenInvocation) (kernelcli.Contract, error) {
	if open == nil {
		return nil, fmt.Errorf("todo CLI invocation factory is nil")
	}
	return todocli.New(todoExecutor{open: open})
}

type todoExecutor struct{ open extensionapi.OpenInvocation }

func (e todoExecutor) run(ctx context.Context, actor service.Actor, operation func(context.Context, service.UseCases) error) error {
	invocation, err := e.open(ctx)
	if err != nil {
		return err
	}
	dependencies, err := newDependencies(invocation.Snapshot, invocation.Database, invocation.Clock, invocation.IDGenerator, invocation.Execution, invocation.AuthorizeAction)
	if err != nil {
		return err
	}
	todoModule, err := todomodule.New(dependencies)
	if err != nil {
		return fmt.Errorf("compose todo module: %w", err)
	}
	scopes := make([]authmodel.Scope, len(actor.Scopes))
	for index, scope := range actor.Scopes {
		scopes[index] = authmodel.Scope(scope)
	}
	if err := invocation.Run(ctx, actor.Subject, scopes, todoModule.Contribution.Participants, func(operationCtx context.Context) error {
		return operation(operationCtx, todoModule.Service)
	}); err != nil {
		return fmt.Errorf("execute todo application operation: %w", err)
	}
	return nil
}

func (e todoExecutor) Create(ctx context.Context, command service.CreateCommand) (model.Todo, error) {
	var result model.Todo
	err := e.run(ctx, command.Actor, func(operationCtx context.Context, useCases service.UseCases) error {
		var err error
		result, err = useCases.Create(operationCtx, command)
		return err
	})
	return result, err
}

func (e todoExecutor) Get(ctx context.Context, query service.GetQuery) (model.Todo, error) {
	var result model.Todo
	err := e.run(ctx, query.Actor, func(operationCtx context.Context, useCases service.UseCases) error {
		var err error
		result, err = useCases.Get(operationCtx, query)
		return err
	})
	return result, err
}

func (e todoExecutor) List(ctx context.Context, query service.ListQuery) (service.ListResult, error) {
	var result service.ListResult
	err := e.run(ctx, query.Actor, func(operationCtx context.Context, useCases service.UseCases) error {
		var err error
		result, err = useCases.List(operationCtx, query)
		return err
	})
	return result, err
}

func (e todoExecutor) Complete(ctx context.Context, command service.CompleteCommand) (model.Todo, error) {
	var result model.Todo
	err := e.run(ctx, command.Actor, func(operationCtx context.Context, useCases service.UseCases) error {
		var err error
		result, err = useCases.Complete(operationCtx, command)
		return err
	})
	return result, err
}

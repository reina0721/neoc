package consolebinding

import (
	"context"

	"github.com/rin721/go-scaffold-template/internal/console/modules/todo/model"
	"github.com/rin721/go-scaffold-template/internal/console/modules/todo/service"
	"github.com/rin721/go-scaffold-template/pkg/execution"
)

// todoPolicyName 是 Todo 模块引用的命名执行策略名（见 config execution.policies.todo）。
const todoPolicyName = "todo"

// todoExecutionAdapter 透传幂等键，重复完成时不重跑写操作。
func todoExecutionAdapter(access execution.OperationExecutor) service.Executor {
	return func(ctx context.Context, key string, operation func(context.Context) (model.Todo, error)) (saved model.Todo, duplicate bool, err error) {
		result, execErr := access.Execute(ctx, execution.Execution{
			Key:        execution.Key(key),
			PolicyName: todoPolicyName,
			Operation: func(operationCtx context.Context) (any, error) {
				value, opErr := operation(operationCtx)
				if opErr == nil {
					saved = value
				}
				return value, opErr
			},
		})
		if execErr != nil {
			return model.Todo{}, false, execErr
		}
		if result.Duplicate {
			return model.Todo{}, true, nil
		}
		return saved, false, nil
	}
}

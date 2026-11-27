package consolebinding

import (
	"github.com/reina0721/neoc/internal/console/extensionapi"
	todomodule "github.com/reina0721/neoc/internal/console/modules/todo"
	configbinding "github.com/reina0721/neoc/internal/console/modules/todo/binding/config"
	todohttp "github.com/reina0721/neoc/internal/console/modules/todo/binding/http"
	todopermission "github.com/reina0721/neoc/internal/console/modules/todo/binding/permission"
	"github.com/reina0721/neoc/internal/console/modules/todo/repo"
	"github.com/reina0721/neoc/internal/kernel/config"
	"github.com/reina0721/neoc/pkg/clock"
	"github.com/reina0721/neoc/pkg/execution"
	"github.com/reina0721/neoc/pkg/i18n"
	"github.com/reina0721/neoc/pkg/idgen"
)

// NewRuntime 使用本次换代借出的能力构造 Todo 的业务与 HTTP 接线。
func NewRuntime(
	snapshot config.Snapshot,
	database repo.Access,
	clock clock.Clock,
	idGenerator idgen.Generator,
	execution execution.OperationExecutor,
	translator i18n.Translator,
	authorizeAction extensionapi.AuthorizeAction,
) (extensionapi.Runtime, error) {
	dependencies, err := newDependencies(snapshot, database, clock, idGenerator, execution, authorizeAction)
	if err != nil {
		return extensionapi.Runtime{}, err
	}
	todoModule, err := todomodule.NewHTTP(todomodule.HTTPDependencies{
		Dependencies: dependencies, Translator: translator, Actors: todoActorAccessAdapter{},
	})
	if err != nil {
		return extensionapi.Runtime{}, err
	}
	return extensionapi.Runtime{
		Contribution: todoModule.Contribution,
		HTTP:         todohttp.HumaRegistration(todoModule.Operations),
	}, nil
}

func newDependencies(
	snapshot config.Snapshot,
	database repo.Access,
	currentClock clock.Clock,
	ids idgen.Generator,
	execute execution.OperationExecutor,
	authorize extensionapi.AuthorizeAction,
) (todomodule.Dependencies, error) {
	configuration, err := configbinding.Decode(snapshot)
	if err != nil {
		return todomodule.Dependencies{}, err
	}
	authorizer, err := newTodoAuthorizerAdapter(authorize)
	if err != nil {
		return todomodule.Dependencies{}, err
	}
	return todomodule.Dependencies{
		Database: database, Clock: currentClock, IDGenerator: ids,
		Config: configuration, Authorizer: authorizer, Executor: todoExecutionAdapter(execute),
	}, nil
}

// DevelopmentGrants 只授予开发示例明确允许的权限。
func DevelopmentGrants() []string {
	return []string{todopermission.Read, todopermission.Write}
}

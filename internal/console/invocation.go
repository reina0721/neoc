package console

import (
	"context"
	"fmt"

	"github.com/reina0721/neoc/internal/assembly"
	"github.com/reina0721/neoc/internal/console/extensionapi"
	"github.com/reina0721/neoc/internal/console/modules/auth"
	authmodel "github.com/reina0721/neoc/internal/console/modules/auth/model"
	"github.com/reina0721/neoc/internal/kernel"
	databaseapp "github.com/reina0721/neoc/internal/kernel/app/database"
	kernelcomposition "github.com/reina0721/neoc/internal/kernel/composition"
	"github.com/reina0721/neoc/internal/kernel/config"
	"github.com/reina0721/neoc/pkg/clock"
	"github.com/reina0721/neoc/pkg/execution"
	"github.com/reina0721/neoc/pkg/idgen"
	"github.com/reina0721/neoc/pkg/logger"
	"github.com/reina0721/neoc/pkg/supervisor"
)

type businessInvocation struct {
	snapshot     config.Snapshot
	selected     generationSelection
	database     databaseAccessAdapter
	clock        clock.Clock
	ids          idgen.Generator
	logger       logger.Logger
	execution    execution.OperationExecutor
	coordinator  *kernel.Coordinator
	verifySchema func(context.Context) error
}

type commandConfiguration struct {
	snapshot     config.Snapshot
	selected     generationSelection
	capabilities kernelcomposition.InvocationCapabilities
	coordinator  *kernel.Coordinator
}

// prepareCommandConfiguration 只装配显式端口和校验配置，资源由具体命令启动和关闭。
func (a *Application) prepareCommandConfiguration(ctx context.Context) (commandConfiguration, error) {
	loader := config.New(config.FileSource(a.config.ConfigPath), config.EnvSource(a.config.EnvironmentPrefix))
	runtime, err := kernel.New(loader, kernel.Options{Logging: a.config.Logging})
	if err != nil {
		return commandConfiguration{}, fmt.Errorf("create kernel: %w", err)
	}
	capabilities, coordinator, err := kernelcomposition.ComposeInvocation(runtime, kernelcomposition.Options{
		Logger: kernelcomposition.ConfiguredLoggerReplacement, Clock: a.config.Clock,
		IDGenerator: a.config.IDGenerator,
	}, a.blueprint.configurationBindings()...)
	if err != nil {
		return commandConfiguration{}, fmt.Errorf("compose application capabilities: %w", err)
	}
	candidate, err := coordinator.Prepare(ctx)
	if err != nil {
		return commandConfiguration{}, fmt.Errorf("prepare application configuration: %w", err)
	}
	selected, err := a.blueprint.selectExtensions(candidate)
	if err != nil {
		return commandConfiguration{}, err
	}
	a.config.Logging.Logger().Info("application CLI configuration selected",
		logger.String("config_path", a.config.ConfigPath), logger.String("config_digest", candidate.Digest()),
		logger.Any("enabled_extensions", selected.IDs()))
	return commandConfiguration{snapshot: candidate, selected: selected, capabilities: capabilities, coordinator: coordinator}, nil
}

func (scope commandScope) prepareBusinessInvocation(owner assembly.ID) (businessInvocation, error) {
	command, err := scope.forExtension(owner)
	if err != nil {
		return businessInvocation{}, err
	}
	candidate, capabilities := command.snapshot, command.capabilities
	databaseConfig, err := databaseapp.Decode(candidate)
	if err != nil {
		return businessInvocation{}, err
	}
	migrationService, err := applicationMigrationService(candidate, databaseConfig.PackageConfig())
	if err != nil {
		return businessInvocation{}, err
	}
	databaseAccess, err := adaptDatabaseAccess(capabilities.Database)
	if err != nil {
		return businessInvocation{}, err
	}
	return businessInvocation{
		snapshot: candidate, selected: command.selected, database: databaseAccess, clock: capabilities.Clock, ids: capabilities.IDGenerator,
		logger: capabilities.Logger, execution: capabilities.Execution, coordinator: command.coordinator,
		verifySchema: migrationService.Compatible,
	}, nil
}

func (invocation businessInvocation) run(ctx context.Context, participants []supervisor.Participant, operation func(context.Context) error) error {
	if operation == nil {
		return fmt.Errorf("application invocation operation is nil")
	}
	owner, err := newInvocationSupervisor(invocation.coordinator, participants)
	if err != nil {
		return fmt.Errorf("create invocation supervisor: %w", err)
	}
	return owner.RunOperation(ctx, func(operationCtx context.Context) error {
		if err := invocation.verifySchema(operationCtx); err != nil {
			return fmt.Errorf("verify application migration compatibility: %w", err)
		}
		return operation(operationCtx)
	})
}

func (scope commandScope) openInvocationFor(owner assembly.ID) extensionapi.OpenInvocation {
	return func(ctx context.Context) (extensionapi.Invocation, error) {
		if err := ctx.Err(); err != nil {
			return extensionapi.Invocation{}, err
		}
		return scope.openInvocation(owner)
	}
}

func (scope commandScope) openInvocation(owner assembly.ID) (extensionapi.Invocation, error) {
	invocation, err := scope.prepareBusinessInvocation(owner)
	if err != nil {
		return extensionapi.Invocation{}, err
	}
	authModule, err := auth.NewLocal(auth.Dependencies{
		Clock: invocation.clock, Logger: invocation.logger, Policies: invocation.selected.policyCopy(),
	})
	if err != nil {
		return extensionapi.Invocation{}, fmt.Errorf("compose local auth module: %w", err)
	}
	return extensionapi.Invocation{
		Snapshot: invocation.snapshot, Database: invocation.database, Clock: invocation.clock, IDGenerator: invocation.ids,
		Execution: invocation.execution, AuthorizeAction: authModule.Service.EnforceAction,
		Run: func(ctx context.Context, subject string, scopes []authmodel.Scope, participants []supervisor.Participant, operation func(context.Context) error) error {
			if operation == nil {
				return fmt.Errorf("application invocation operation is nil")
			}
			return invocation.run(ctx, participants, func(operationCtx context.Context) error {
				principal, err := authModule.Service.LocalPrincipal(operationCtx, subject, scopes)
				if err != nil {
					return fmt.Errorf("construct CLI actor: %w", err)
				}
				return operation(authmodel.WithPrincipal(operationCtx, principal))
			})
		},
	}, nil
}

func newInvocationSupervisor(coordinator supervisor.Participant, participants []supervisor.Participant) (*supervisor.Supervisor, error) {
	ordered := make([]supervisor.Participant, 0, len(participants)+1)
	ordered = append(ordered, coordinator)
	ordered = append(ordered, participants...)
	return supervisor.New(supervisor.Config{}, ordered...)
}

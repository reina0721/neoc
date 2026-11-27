package console

import (
	"context"
	"fmt"

	"github.com/rin721/go-scaffold-template/internal/console/extensionapi"
	"github.com/rin721/go-scaffold-template/internal/console/modules/auth"
	authmodel "github.com/rin721/go-scaffold-template/internal/console/modules/auth/model"
	"github.com/rin721/go-scaffold-template/internal/kernel"
	databaseapp "github.com/rin721/go-scaffold-template/internal/kernel/app/database"
	messagingapp "github.com/rin721/go-scaffold-template/internal/kernel/app/messaging"
	scheduleapp "github.com/rin721/go-scaffold-template/internal/kernel/app/schedule"
	kernelcomposition "github.com/rin721/go-scaffold-template/internal/kernel/composition"
	"github.com/rin721/go-scaffold-template/internal/kernel/config"
	"github.com/rin721/go-scaffold-template/pkg/clock"
	"github.com/rin721/go-scaffold-template/pkg/execution"
	"github.com/rin721/go-scaffold-template/pkg/idgen"
	"github.com/rin721/go-scaffold-template/pkg/logger"
	"github.com/rin721/go-scaffold-template/pkg/supervisor"
)

type businessInvocation struct {
	snapshot     config.Snapshot
	database     databaseAccessAdapter
	clock        clock.Clock
	ids          idgen.Generator
	logger       logger.Logger
	execution    execution.OperationExecutor
	coordinator  *kernel.Coordinator
	verifySchema func(context.Context) error
}

func (a *Application) prepareBusinessInvocation(ctx context.Context) (businessInvocation, error) {
	if a == nil {
		return businessInvocation{}, fmt.Errorf("application is nil")
	}
	loader := config.New(config.FileSource(a.config.ConfigPath), config.EnvSource(a.config.EnvironmentPrefix))
	runtime, err := kernel.New(loader, kernel.Options{Logging: a.config.Logging})
	if err != nil {
		return businessInvocation{}, fmt.Errorf("create kernel: %w", err)
	}
	capabilities, err := kernelcomposition.Compose(runtime, kernelcomposition.Options{
		Logger: kernelcomposition.ConfiguredLoggerReplacement, Clock: a.config.Clock,
		IDGenerator: a.config.IDGenerator, Messages: a.blueprint.messages,
	})
	if err != nil {
		return businessInvocation{}, fmt.Errorf("compose application capabilities: %w", err)
	}
	coordinator, err := kernel.NewCoordinator(runtime, a.blueprint.invocationConfigurationBindings()...)
	if err != nil {
		return businessInvocation{}, fmt.Errorf("create configuration coordinator: %w", err)
	}
	candidate, err := coordinator.Prepare(ctx)
	if err != nil {
		return businessInvocation{}, fmt.Errorf("prepare application configuration: %w", err)
	}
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
		snapshot: candidate, database: databaseAccess, clock: capabilities.Clock, ids: capabilities.IDGenerator,
		logger: capabilities.Logger, execution: capabilities.Execution, coordinator: coordinator,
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

func (a *Application) openInvocation(ctx context.Context) (extensionapi.Invocation, error) {
	invocation, err := a.prepareBusinessInvocation(ctx)
	if err != nil {
		return extensionapi.Invocation{}, err
	}
	authModule, err := auth.NewLocal(auth.Dependencies{
		Clock: invocation.clock, Logger: invocation.logger, Policies: a.blueprint.policyCopy(),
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

// invocationConfigurationBindings 补齐同一配置文件中由长期运行入口拥有的配置节。
func (blueprint *applicationBlueprint) invocationConfigurationBindings() []config.Binding {
	return append([]config.Binding{
		kernelcomposition.HTTPConfiguration(), scheduleapp.Configuration(), messagingapp.Configuration(),
	}, blueprint.configurationBindings()...)
}

func newInvocationSupervisor(coordinator supervisor.Participant, participants []supervisor.Participant) (*supervisor.Supervisor, error) {
	ordered := make([]supervisor.Participant, 0, len(participants)+1)
	ordered = append(ordered, coordinator)
	ordered = append(ordered, participants...)
	return supervisor.New(supervisor.Config{}, ordered...)
}

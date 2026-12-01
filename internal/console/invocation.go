package console

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/reina0721/neoc/internal/assembly"
	"github.com/reina0721/neoc/internal/console/extensionapi"
	"github.com/reina0721/neoc/internal/console/modules/auth"
	authmodel "github.com/reina0721/neoc/internal/console/modules/auth/model"
	databaseapp "github.com/reina0721/neoc/internal/kernel/app/database"
	executionapp "github.com/reina0721/neoc/internal/kernel/app/execution"
	loggerapp "github.com/reina0721/neoc/internal/kernel/app/logger"
	"github.com/reina0721/neoc/internal/kernel/composition"
	"github.com/reina0721/neoc/internal/kernel/config"
	"github.com/reina0721/neoc/pkg/clock"
	"github.com/reina0721/neoc/pkg/idgen"
	"github.com/reina0721/neoc/pkg/logger"
)

// 命令收到取消后仍要排空已打开的资源，清理顺序与打开顺序相反。
const commandCleanupTimeout = 10 * time.Second

type commandCleanup []func(context.Context) error

func (cleanup commandCleanup) close(ctx context.Context) error {
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), commandCleanupTimeout)
	defer cancel()
	var joined error
	for i := len(cleanup) - 1; i >= 0; i-- {
		joined = errors.Join(joined, cleanup[i](stopCtx))
	}
	return joined
}

type businessInvocation struct {
	commandConfiguration
	database databaseAccessAdapter
	logger   logger.Logger
}

type commandConfiguration struct {
	snapshot config.Snapshot
	selected generationSelection
	clock    clock.Clock
	ids      idgen.Generator
}

// prepareCommandConfiguration 只加载配置和解析选集，帮助、离线声明和被禁用命令都无需打开数据库。
func (a *Application) prepareCommandConfiguration(ctx context.Context) (commandConfiguration, error) {
	bindings, err := composition.ConfigurationBindings(a.blueprint.configurationBindings()...)
	if err != nil {
		return commandConfiguration{}, err
	}
	loader := config.New(config.FileSource(a.config.ConfigPath), config.EnvSource(a.config.EnvironmentPrefix))
	snapshot, err := loader.Load(ctx)
	if err != nil {
		return commandConfiguration{}, fmt.Errorf("load command configuration: %w", err)
	}
	if err := config.ValidateCandidate(snapshot, bindings...); err != nil {
		return commandConfiguration{}, fmt.Errorf("validate command configuration: %w", err)
	}
	selected, err := a.blueprint.selectExtensions(snapshot)
	if err != nil {
		return commandConfiguration{}, err
	}
	a.config.Logging.Logger().Info("application CLI configuration selected",
		logger.String("config_path", a.config.ConfigPath), logger.String("config_digest", snapshot.Digest()),
		logger.Any("enabled_extensions", selected.IDs()))
	return commandConfiguration{snapshot: snapshot, selected: selected, clock: a.config.Clock, ids: a.config.IDGenerator}, nil
}

// runBusiness 让命令在借用期内构造和使用业务对象，构造失败时也由宿主释放资源。
func (scope commandScope) runBusiness(ctx context.Context, owner assembly.ID, operation func(context.Context, businessInvocation) error) (resultErr error) {
	command, err := scope.forExtension(owner)
	if err != nil {
		return err
	}
	databaseConfig, err := databaseapp.Decode(command.snapshot)
	if err != nil {
		return err
	}
	migrations, err := applicationMigrationService(command.snapshot, databaseConfig.PackageConfig())
	if err != nil {
		return err
	}
	var cleanup commandCleanup
	defer func() { resultErr = errors.Join(resultErr, cleanup.close(ctx)) }()
	log, closeLog, err := loggerapp.Open(ctx, command.snapshot)
	if err != nil {
		return fmt.Errorf("open command logger: %w", err)
	}
	cleanup = append(cleanup, closeLog)
	db, closeDB, err := databaseapp.Open(ctx, command.snapshot)
	if err != nil {
		return fmt.Errorf("open command database: %w", err)
	}
	cleanup = append(cleanup, closeDB)
	if err := migrations.Compatible(ctx); err != nil {
		return fmt.Errorf("verify application migration compatibility: %w", err)
	}
	access, err := adaptDatabaseAccess(db)
	if err != nil {
		return err
	}
	return operation(ctx, businessInvocation{commandConfiguration: command, database: access, logger: log})
}

func (scope commandScope) openInvocationFor(owner assembly.ID) extensionapi.OpenInvocation {
	return func(ctx context.Context, subject string, scopes []authmodel.Scope, operation func(context.Context, extensionapi.Invocation) error) error {
		if operation == nil {
			return fmt.Errorf("application invocation operation is nil")
		}
		return scope.runBusiness(ctx, owner, func(ctx context.Context, invocation businessInvocation) (resultErr error) {
			localAuth, err := auth.NewLocal(auth.Dependencies{
				Clock: invocation.clock, Logger: invocation.logger, Policies: invocation.selected.policyCopy(),
			})
			if err != nil {
				return fmt.Errorf("compose local auth module: %w", err)
			}
			principal, err := localAuth.Service.LocalPrincipal(ctx, subject, scopes)
			if err != nil {
				return fmt.Errorf("construct CLI actor: %w", err)
			}
			executor, closeExecutor, err := executionapp.Open(ctx, invocation.snapshot, invocation.logger)
			if err != nil {
				return fmt.Errorf("open command execution: %w", err)
			}
			defer func() { resultErr = errors.Join(resultErr, commandCleanup{closeExecutor}.close(ctx)) }()
			return operation(authmodel.WithPrincipal(ctx, principal), extensionapi.Invocation{
				Snapshot: invocation.snapshot, Database: invocation.database, Clock: invocation.clock, IDGenerator: invocation.ids,
				Execution: executor, AuthorizeAction: localAuth.Service.EnforceAction,
			})
		})
	}
}

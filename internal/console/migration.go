package console

import (
	"context"
	"errors"
	"fmt"

	"github.com/reina0721/neoc/internal/console/modules/migration"
	migrationconfig "github.com/reina0721/neoc/internal/console/modules/migration/binding/config"
	"github.com/reina0721/neoc/internal/console/wiring"
	databaseapp "github.com/reina0721/neoc/internal/kernel/app/database"
	"github.com/reina0721/neoc/internal/kernel/config"
	pkgdatabase "github.com/reina0721/neoc/pkg/database"
	"github.com/reina0721/neoc/pkg/logger"
)

type migrationExecutor struct {
	scope   commandScope
	logging logger.Logger
}

func (e migrationExecutor) MigrationStatus(ctx context.Context) (migration.Status, error) {
	return e.executeMigration(ctx, "db.migrate.status", func(ctx context.Context, service *migration.Service) (migration.Status, error) {
		return service.Status(ctx)
	})
}

func (e migrationExecutor) MigrationUp(ctx context.Context) (migration.Status, error) {
	return e.executeMigration(ctx, "db.migrate.up", func(ctx context.Context, service *migration.Service) (migration.Status, error) {
		return service.Up(ctx)
	})
}

func applicationMigrationCatalog() (migration.Catalog, error) {
	// 这些表标记已退休的产品基线，预检独立于可摘除功能的选择。
	return migration.BuildCatalog([]string{"schema_migrations", "webui_sessions", "webui_users"}, wiring.MigrationRegistrations()...)
}

func applicationMigrationService(snapshot config.Snapshot, databaseConfig pkgdatabase.Config) (*migration.Service, error) {
	moduleConfig, err := migrationconfig.Decode(snapshot)
	if err != nil {
		return nil, err
	}
	catalog, err := applicationMigrationCatalog()
	if err != nil {
		return nil, err
	}
	module, err := migration.NewModule(databaseConfig, moduleConfig, catalog, migration.NewDefaultFactory, migration.DefaultPreflight)
	if err != nil {
		return nil, err
	}
	return module.Service, nil
}

func (e migrationExecutor) executeMigration(
	ctx context.Context,
	operationName string,
	operation func(context.Context, *migration.Service) (migration.Status, error),
) (migration.Status, error) {
	if ctx == nil {
		return migration.Status{}, fmt.Errorf("migration application context is nil")
	}
	if operationName == "" {
		return migration.Status{}, fmt.Errorf("migration application operation name is empty")
	}
	if operation == nil {
		return migration.Status{}, fmt.Errorf("migration application operation is nil")
	}
	logging := e.logging
	logMigrationStarted(logging, operationName)
	command, err := e.scope.load()
	if err != nil {
		logMigrationFailed(logging, operationName, "prepare-config", err)
		return migration.Status{}, fmt.Errorf("prepare migration configuration: %w", err)
	}
	snapshot := command.snapshot
	databaseConfig, err := databaseapp.Decode(snapshot)
	if err != nil {
		logMigrationFailed(logging, operationName, "decode-database", err)
		return migration.Status{}, fmt.Errorf("decode migration database configuration: %w", err)
	}
	service, err := applicationMigrationService(snapshot, databaseConfig.PackageConfig())
	if err != nil {
		logMigrationFailed(logging, operationName, "compose-service", err)
		return migration.Status{}, err
	}
	status, err := operation(ctx, service)
	if err != nil {
		logMigrationFailed(logging, operationName, "run", err)
		return status, err
	}
	logMigrationCompleted(logging, operationName, status)
	return status, nil
}

func logMigrationStarted(logging logger.Logger, operation string) {
	if logging == nil {
		return
	}
	logging.Debug("migration operation started",
		logger.String("owner", "migration"),
		logger.String("phase", "start"),
		logger.String("operation", operation),
	)
}

func logMigrationCompleted(logging logger.Logger, operation string, status migration.Status) {
	if logging == nil {
		return
	}
	fields := []logger.Field{
		logger.String("owner", "migration"),
		logger.String("phase", "completed"),
		logger.String("operation", operation),
		logger.Any("set_count", len(status.Sets)),
		logger.Bool("compatible", status.Compatible),
	}
	if !status.Compatible {
		logging.Warn("migration operation completed with action required", fields...)
		return
	}
	logging.Info("migration operation completed", fields...)
}

func logMigrationFailed(logging logger.Logger, operation string, phase string, err error) {
	if logging == nil || err == nil {
		return
	}
	logging.Error("migration operation failed",
		logger.String("owner", "migration"),
		logger.String("phase", phase),
		logger.String("operation", operation),
		logger.String("error_type", migrationErrorType(err)),
		logger.String("cause_type", fmt.Sprintf("%T", err)),
	)
}

func migrationErrorType(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.Canceled):
		return "context_canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "context_deadline_exceeded"
	case errors.Is(err, migration.ErrCompletionRequired):
		return "migration_completion_required"
	case errors.Is(err, migration.ErrPreReleaseBaselineResetRequired):
		return "migration_baseline_reset_required"
	default:
		return fmt.Sprintf("%T", err)
	}
}

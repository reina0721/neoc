package console

import (
	"context"
	"fmt"

	kernelalerting "github.com/reina0721/neoc/internal/kernel/app/alerting"
	cacheapp "github.com/reina0721/neoc/internal/kernel/app/cache"
	databaseapp "github.com/reina0721/neoc/internal/kernel/app/database"
	executionapp "github.com/reina0721/neoc/internal/kernel/app/execution"
	i18napp "github.com/reina0721/neoc/internal/kernel/app/i18n"
	loggerapp "github.com/reina0721/neoc/internal/kernel/app/logger"
	messagingapp "github.com/reina0721/neoc/internal/kernel/app/messaging"
	observabilityapp "github.com/reina0721/neoc/internal/kernel/app/observability"
	storageapp "github.com/reina0721/neoc/internal/kernel/app/storage"
	"github.com/reina0721/neoc/internal/kernel/config"
	"github.com/reina0721/neoc/pkg/i18n"
)

func (generation *applicationGeneration) prepareSharedResources(ctx context.Context) error {
	f := generation.factory
	var err error
	generation.logger, err = acquireConfiguredResource(ctx, generation, f.loggerPool, loggerapp.ConfigPath, loggerapp.Open)
	if err != nil {
		return err
	}
	generation.database, err = acquireConfiguredResource(ctx, generation, f.databasePool, databaseapp.ConfigPath, databaseapp.Open)
	if err != nil {
		return err
	}
	generation.cache, err = acquireConfiguredResource(ctx, generation, f.cachePool, cacheapp.ConfigPath, cacheapp.Open)
	if err != nil {
		return err
	}
	generation.i18n, err = acquireConfiguredResource(ctx, generation, f.i18nPool, i18napp.ConfigPath, func(ctx context.Context, snapshot config.Snapshot) (i18n.Translator, func(context.Context) error, error) {
		translator, err := i18napp.Open(ctx, snapshot, f.blueprint.messages)
		return translator, nil, err
	})
	if err != nil {
		return err
	}
	generation.storage, err = acquireConfiguredResource(ctx, generation, f.storagePool, storageapp.ConfigPath, storageapp.Open)
	if err != nil {
		return err
	}
	var reused bool
	generation.metrics, reused, err = f.metricsPool.acquire(ctx, "process", observabilityapp.OpenMetrics)
	if err != nil {
		return err
	}
	generation.recordResource(string(observabilityapp.MetricsID), reused)
	generation.telemetry, err = generationOwns(observabilityapp.OpenTelemetry(ctx, generation.snapshot, generation.metrics.value()))
	if err != nil {
		return err
	}
	generation.recordResource(string(observabilityapp.TelemetryID), false)
	generation.alerting, err = generationOwns(kernelalerting.Open(ctx, generation.snapshot, kernelalerting.Dependencies{Logger: generation.logger.value()}))
	if err != nil {
		return err
	}
	generation.recordResource(string(kernelalerting.AlertingID), false)
	return nil
}

func (generation *applicationGeneration) prepareExecutionAndMessaging(ctx context.Context) error {
	f := generation.factory
	var err error
	generation.execution, err = acquireConfiguredResource(ctx, generation, f.executionPool, executionapp.ConfigPath, func(ctx context.Context, snapshot config.Snapshot) (executionapp.Access, func(context.Context) error, error) {
		return executionapp.Open(ctx, snapshot, f.logging.Logger())
	})
	if err != nil {
		return err
	}
	generation.messaging, err = generationOwns(messagingapp.Open(ctx, generation.snapshot, messagingapp.Dependencies{
		Generation: generation.id, Logger: generation.logger.value(), Clock: f.clock, Execution: generation.execution.value(), ExecutionHealth: generation.execution.value().Health,
		Telemetry: generation.telemetry.output, Factories: f.messagingFactories, InactiveRoutes: generation.selected.inactiveRoutes,
	}))
	if err != nil {
		return fmt.Errorf("start messaging candidate: %w", err)
	}
	generation.recordResource(string(messagingapp.ID), false)
	return nil
}

package console

import (
	"context"
	"fmt"

	kernelalerting "github.com/reina0721/neoc/internal/kernel/app/alerting"
	messagingapp "github.com/reina0721/neoc/internal/kernel/app/messaging"
	observabilityapp "github.com/reina0721/neoc/internal/kernel/app/observability"
	"github.com/reina0721/neoc/pkg/logger"
)

func (generation *applicationGeneration) prepareSharedResources(ctx context.Context) error {
	f := generation.factory
	snapshot := generation.snapshot
	loggerDigest, err := snapshot.SectionDigest("logger")
	if err != nil {
		return err
	}
	var reused bool
	generation.logger, reused, err = f.loggerPool.acquire(ctx, loggerDigest, func(ctx context.Context) (logger.Logger, func(context.Context) error, error) {
		component, buildErr := startImmutableLogger(ctx, snapshot, f.logging)
		if buildErr != nil {
			return nil, nil, buildErr
		}
		return component.output, component.close, nil
	})
	if err != nil {
		return err
	}
	generation.recordResource("logger", reused)

	generation.database, err = acquireConfiguredResource(ctx, generation, f.databasePool, f.resources.Database)
	if err != nil {
		return err
	}

	generation.cache, err = acquireConfiguredResource(ctx, generation, f.cachePool, f.resources.Cache)
	if err != nil {
		return err
	}

	generation.i18n, err = acquireConfiguredResource(ctx, generation, f.i18nPool, f.resources.I18n)
	if err != nil {
		return err
	}

	generation.storage, err = acquireConfiguredResource(ctx, generation, f.storagePool, f.resources.Storage)
	if err != nil {
		return err
	}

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
	generation.execution, err = acquireConfiguredResource(ctx, generation, f.executionPool, f.resources.Execution)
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

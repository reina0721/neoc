package console

import (
	"context"
	"fmt"

	kernelalerting "github.com/reina0721/neoc/internal/kernel/app/alerting"
	messagingapp "github.com/reina0721/neoc/internal/kernel/app/messaging"
	kernelcomposition "github.com/reina0721/neoc/internal/kernel/composition"
	"github.com/reina0721/neoc/pkg/logger"
	pkgobservability "github.com/reina0721/neoc/pkg/observability"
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

	generation.metrics, reused, err = f.metricsPool.acquire(ctx, "process", func(ctx context.Context) (pkgobservability.Metrics, func(context.Context) error, error) {
		definition, buildErr := kernelcomposition.ObservabilityMetricsDefinition()
		if buildErr != nil {
			return nil, nil, buildErr
		}
		component, buildErr := startFixedComponent(ctx, f.logging, definition)
		if buildErr != nil {
			return nil, nil, buildErr
		}
		return component.output, component.close, nil
	})
	if err != nil {
		return err
	}
	generation.recordResource("observability.metrics", reused)
	telemetryDefinition, err := kernelcomposition.ObservabilityTelemetryDefinition(generation.metrics.value())
	if err != nil {
		return err
	}
	generation.telemetry, err = startImmutableComponent(ctx, snapshot, f.logging, telemetryDefinition)
	if err != nil {
		return err
	}
	generation.resourceStats.Built = append(generation.resourceStats.Built, "observability.telemetry")
	alertingDefinition, err := kernelcomposition.AlertingDefinition(kernelalerting.Dependencies{Logger: generation.logger.value()})
	if err != nil {
		return err
	}
	generation.alerting, err = startImmutableComponent(ctx, snapshot, f.logging, alertingDefinition)
	if err != nil {
		return err
	}
	generation.resourceStats.Built = append(generation.resourceStats.Built, "application.alerting")

	return nil
}

func (generation *applicationGeneration) prepareExecutionAndMessaging(ctx context.Context) error {
	f := generation.factory
	snapshot := generation.snapshot
	var err error
	generation.execution, err = acquireConfiguredResource(ctx, generation, f.executionPool, f.resources.Execution)
	if err != nil {
		return err
	}

	messagingDefinition, err := messagingapp.Definition(messagingapp.Dependencies{
		Generation: generation.id, Logger: generation.logger.value(), Clock: f.clock,
		Execution: generation.execution.value(), ExecutionHealth: generation.execution.value().Health,
		Telemetry: generation.telemetry.output,
		Factories: f.messagingFactories, InactiveRoutes: generation.selected.inactiveRoutes,
	})
	if err != nil {
		return fmt.Errorf("define messaging app: %w", err)
	}
	generation.messaging, err = startImmutableComponent(ctx, snapshot, f.logging, messagingDefinition)
	if err != nil {
		return fmt.Errorf("start messaging candidate: %w", err)
	}
	generation.resourceStats.Built = append(generation.resourceStats.Built, "messaging")

	return nil
}

// Package observability 封装进程级 Prometheus 与每代持有的 OpenTelemetry 实现。
package observability

import (
	"context"
	"errors"

	"github.com/reina0721/neoc/internal/kernel/app"
	"github.com/reina0721/neoc/internal/kernel/app/owned"
	"github.com/reina0721/neoc/internal/kernel/config"
	pkgobservability "github.com/reina0721/neoc/pkg/observability"
)

const (
	MetricsID   app.ID = "observability.metrics"
	TelemetryID app.ID = "observability.telemetry"
)

// OpenMetrics 创建进程共享的指标注册表。
func OpenMetrics(ctx context.Context) (pkgobservability.Metrics, func(context.Context) error, error) {
	instance, err := buildMetrics(ctx)
	if err != nil {
		return nil, nil, err
	}
	owner := owned.New(instance, nil)
	return &metricsAccess{delegate: owner}, owner.Close, nil
}

// OpenTelemetry 启动本代的追踪处理器并返回用于排空导出的终结入口。
func OpenTelemetry(ctx context.Context, snapshot config.Snapshot, metrics pkgobservability.Metrics) (pkgobservability.Telemetry, func(context.Context) error, error) {
	recorder, ok := metrics.(metricsRecorder)
	if !ok || recorder == nil {
		return nil, nil, errors.New("telemetry requires metrics recorder")
	}
	cfg, err := decode(snapshot)
	if err != nil {
		return nil, nil, err
	}
	instance, err := buildTelemetry(ctx, cfg, recorder)
	if err != nil {
		return nil, nil, err
	}
	if err := startTelemetry(ctx, instance); err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.Tracing.ShutdownTimeout)
		defer cancel()
		return nil, nil, errors.Join(err, stopTelemetry(cleanup, instance))
	}
	owner := owned.New(instance, stopTelemetry)
	return &telemetryAccess{delegate: owner}, owner.Close, nil
}

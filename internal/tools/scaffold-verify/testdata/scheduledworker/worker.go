// Package scheduledworker 演示独立工程显式选择由 Supervisor 托管的本地调度。
package scheduledworker

import (
	"context"
	"errors"
	"time"

	"github.com/reina0721/neoc/components/scheduler"
	"github.com/reina0721/neoc/pkg/clock"
	"github.com/reina0721/neoc/pkg/execution"
	"github.com/reina0721/neoc/pkg/logger"
	"github.com/reina0721/neoc/pkg/observability"
	"github.com/reina0721/neoc/pkg/schedule"
	"github.com/reina0721/neoc/pkg/supervisor"
)

type scheduledWorker struct {
	host    *supervisor.Supervisor
	runtime *scheduler.Runtime
}

func prepareWorker(ctx context.Context, binding schedule.Binding, log logger.Logger, reportFailure func(error)) (*scheduledWorker, error) {
	config := scheduler.DefaultConfig()
	config.Enabled = true
	config.ShutdownTimeout = 2 * time.Second
	runtime, err := scheduler.Prepare(ctx, config, scheduler.Dependencies{
		Clock: clock.System(), Logger: log, Execution: execution.NewExecutor(execution.NewMemoryStore()),
		Bindings: []schedule.Binding{binding}, Telemetry: workObserver{}, ReportFailure: reportFailure,
	})
	if err != nil {
		return nil, err
	}
	worker := &scheduledWorker{runtime: runtime}
	worker.host, err = supervisor.New(supervisor.Config{ShutdownTimeout: 5 * time.Second}, worker)
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), config.ShutdownTimeout)
		defer cancel()
		return nil, errors.Join(err, worker.Stop(cleanup))
	}
	return worker, nil
}

func (*scheduledWorker) Name() string { return "local-scheduler" }

func (w *scheduledWorker) Start(ctx context.Context) error {
	return w.runtime.Activate(ctx, nil)
}

func (w *scheduledWorker) Stop(ctx context.Context) error { return w.runtime.Stop(ctx) }

type workObserver struct{}

func (workObserver) Observe(ctx context.Context, _ observability.Work, run observability.WorkFunc) error {
	return run(ctx)
}

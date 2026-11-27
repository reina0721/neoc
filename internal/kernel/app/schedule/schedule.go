// Package schedule 为 Kernel 托管的调度资源提供配置、租约和代际准入接线。
package schedule

import (
	"context"
	"errors"
	"fmt"

	"github.com/reina0721/neoc/components/scheduler"
	"github.com/reina0721/neoc/internal/kernel/app"
	"github.com/reina0721/neoc/internal/kernel/config"
	"github.com/reina0721/neoc/pkg/health"
	pkgschedule "github.com/reina0721/neoc/pkg/schedule"
)

// Access 只向 Application Generation 暴露受控准入、停止和诊断，不向业务模块暴露。
type Access interface {
	// Activate 校验候选并持有其租约，再执行旧代切换回调。回调成功后开放候选准入。
	Activate(ctx context.Context, beforeActivation func() error) error
	Deactivate(context.Context) error
	// WaitStop 请求终结并在保有租约时等待结果。等待超时后可通过同一访问端口继续等待。
	WaitStop(context.Context) error
	Diagnostics(context.Context) (pkgschedule.Diagnostics, error)
	Health(context.Context) (health.Result, error)
}

type access struct{ delegate app.Lease[*scheduler.Runtime] }

// Definition 构造由 Application Generation 持有的 Scheduler Component 声明。
func Definition(dependencies scheduler.Dependencies, inactiveTasks []string) (app.Definition[Access], error) {
	source, err := app.Configured(ConfigPath, func(snapshot config.Snapshot) (scheduler.Config, error) {
		value, err := decode(snapshot)
		if err != nil {
			return scheduler.Config{}, err
		}
		// 配置文件保留停用业务的覆盖项，当前候选只绑定已启用的任务。
		for _, id := range inactiveTasks {
			delete(value.Tasks, id)
		}
		return value, nil
	}, defaults{})
	if err != nil {
		return app.Definition[Access]{}, err
	}
	return app.ManagedConfigured(
		ID, source, app.FixedDependencies(dependencies), scheduler.Prepare, app.Leased(newAccess), app.RestartRequired,
		app.WithReady(func(ctx context.Context, runtime *scheduler.Runtime) error {
			_, err := runtime.Diagnostics(ctx)
			return err
		}),
		app.WithTerminalFinalizer(func(ctx context.Context, runtime *scheduler.Runtime) error {
			// Kernel 只缓存实际终结结果，不能把一次等待超时当作资源收尾结束。
			settle := context.WithoutCancel(ctx)
			if err := runtime.Stop(settle); !errors.Is(err, scheduler.ErrStopPending) {
				return err
			}
			<-runtime.Done()
			return runtime.Stop(settle)
		}),
	)
}

func newAccess(delegate app.Lease[*scheduler.Runtime]) (Access, error) {
	if delegate == nil {
		return nil, fmt.Errorf("scheduler lease is nil")
	}
	return &access{delegate: delegate}, nil
}

func (a *access) Activate(ctx context.Context, beforeActivation func() error) error {
	return a.delegate.Use(ctx, func(current *scheduler.Runtime) error { return current.Activate(ctx, beforeActivation) })
}

func (a *access) Deactivate(ctx context.Context) error {
	return a.delegate.Use(ctx, func(current *scheduler.Runtime) error { return current.Deactivate(ctx) })
}

func (a *access) WaitStop(ctx context.Context) error {
	return a.delegate.Use(ctx, func(current *scheduler.Runtime) error { return current.Stop(ctx) })
}

func (a *access) Diagnostics(ctx context.Context) (pkgschedule.Diagnostics, error) {
	var diagnostics pkgschedule.Diagnostics
	err := a.delegate.Use(ctx, func(current *scheduler.Runtime) error {
		var err error
		diagnostics, err = current.Diagnostics(ctx)
		return err
	})
	return diagnostics, err
}

func (a *access) Health(ctx context.Context) (health.Result, error) {
	var result health.Result
	err := a.delegate.Use(ctx, func(current *scheduler.Runtime) error {
		var err error
		result, err = current.Health(ctx)
		return err
	})
	return result, err
}

var _ Access = (*access)(nil)

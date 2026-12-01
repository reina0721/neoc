// Package schedule 为 Console 管理调度资源的配置、借用和代际准入。
package schedule

import (
	"context"

	"github.com/reina0721/neoc/components/scheduler"
	"github.com/reina0721/neoc/internal/kernel/app"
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

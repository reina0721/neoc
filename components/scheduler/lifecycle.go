package scheduler

import (
	"context"
	"errors"
	"fmt"

	"github.com/rin721/go-scaffold-template/pkg/health"
	"github.com/rin721/go-scaffold-template/pkg/logger"
	pkgschedule "github.com/rin721/go-scaffold-template/pkg/schedule"
)

// Activate 开放已准备实例的任务准入。宿主可先撤销旧代，回调失败时当前候选仍可撤销。
// 回调应有界且不得重新进入当前实例的生命周期操作。
func (r *Runtime) Activate(ctx context.Context, beforeActivation func() error) error {
	if err := r.checkContext(ctx); err != nil {
		return err
	}
	if err := r.enter(ctx); err != nil {
		return err
	}
	defer r.leave()
	if r.stopping() {
		return ErrStopped
	}
	if r.active {
		if beforeActivation != nil {
			return fmt.Errorf("scheduler generation %d is already active", r.dependencies.Generation)
		}
		return nil
	}
	if beforeActivation != nil {
		if err := beforeActivation(); err != nil {
			return err
		}
	}
	r.active = true
	if !r.config.Enabled {
		return nil
	}
	r.engine.Start()
	for _, task := range r.tasks {
		if !task.enabled {
			continue
		}
		if task.coordination.Distributed() {
			task.setState(pkgschedule.StateContending, "")
			r.wg.Add(1)
			// #nosec G118 -- Runtime 负责取消并等待该协调器退出。
			go func(current *taskRuntime) {
				defer r.wg.Done()
				r.coordinate(current)
			}(task)
		} else {
			task.setState(pkgschedule.StateLocal, "")
		}
	}
	r.dependencies.Logger.Info("application scheduler started",
		logger.String("owner", schedulerName), logger.String("phase", "active"),
		logger.Any("generation", r.dependencies.Generation), logger.Any("tasks", len(r.tasks)),
	)
	return nil
}

// Deactivate 永久关闭任务准入并取消在途工作。资源仍由 Stop 回收。
func (r *Runtime) Deactivate(ctx context.Context) error {
	if err := r.checkContext(ctx); err != nil {
		return err
	}
	if err := r.enter(ctx); err != nil {
		return err
	}
	defer r.leave()
	r.deactivateLocked()
	return nil
}

func (r *Runtime) deactivateLocked() {
	if r.ctx.Err() != nil {
		return
	}
	r.cancel()
	for _, task := range r.tasks {
		if task.enabled {
			task.setState(pkgschedule.StateStopping, "")
		}
	}
	if r.config.Enabled {
		r.dependencies.Logger.Info("application scheduler draining",
			logger.String("owner", schedulerName), logger.String("phase", "drain"),
			logger.Any("generation", r.dependencies.Generation),
		)
	}
}

// Stop 请求一次由 Runtime 持有的终结。等待受调用方期限和 ShutdownTimeout 共同限制。
// 等待结束时仍未终结会返回 ErrStopPending 和等待原因，后续调用可继续等待同一结果。
func (r *Runtime) Stop(ctx context.Context) error {
	if err := r.checkContext(ctx); err != nil {
		return err
	}
	r.stopOnce.Do(func() {
		r.stopRequested.Store(true)
		// #nosec G118 -- Runtime 持有停止预算和 stopDone，调用方取消只结束等待。
		go r.finalize(context.WithoutCancel(ctx))
	})
	waitCtx, cancel := context.WithTimeout(ctx, r.config.ShutdownTimeout)
	defer cancel()
	return r.waitStop(waitCtx)
}

// Done 在终结完成后关闭。终结期间宿主仍需保留注入的能力，终结结果可通过 Stop 读取。
func (r *Runtime) Done() <-chan struct{} { return r.stopDone }

func (r *Runtime) finalize(ctx context.Context) {
	defer close(r.stopDone)
	// 先接管有界的激活操作。一旦取得所有权，就必须执行一次终结，避免竞态留下已创建的引擎。
	r.lifecycle <- struct{}{}
	r.deactivateLocked()
	r.leave()
	r.stopErr = r.finishStop(ctx)
}

func (r *Runtime) waitStop(ctx context.Context) error {
	select {
	case <-r.stopDone:
		return r.stopErr
	default:
	}
	select {
	case <-r.stopDone:
		return r.stopErr
	case <-ctx.Done():
		return errors.Join(ErrStopPending, ctx.Err())
	}
}

func (r *Runtime) finishStop(ctx context.Context) error {
	// 协调循环返回前借用的 Manager 仍需可用，包括其独立的续租和释放预算。
	r.wg.Wait()
	shutdownCtx, cancel := context.WithTimeout(ctx, r.config.ShutdownTimeout)
	defer cancel()
	closeErr := r.engine.Shutdown(shutdownCtx)
	// 引擎等待超时后，在途调用仍可能使用注入的依赖。等这些调用交回后才发布实际结果。
	r.workMu.Lock()
	r.workMu.Unlock()
	r.work.Wait()
	r.cleanupMu.Lock()
	coordinationErr := r.cleanupErr
	r.cleanupMu.Unlock()
	result := errors.Join(coordinationErr, closeErr)
	if result == nil && r.config.Enabled {
		r.dependencies.Logger.Info("application scheduler stopped",
			logger.String("owner", schedulerName), logger.String("phase", "stopped"),
			logger.Any("generation", r.dependencies.Generation),
		)
	}
	return result
}

func (r *Runtime) recordCleanup(err error) {
	if err == nil {
		return
	}
	r.cleanupMu.Lock()
	r.cleanupErr = errors.Join(r.cleanupErr, err)
	r.cleanupMu.Unlock()
}

func (r *Runtime) checkContext(ctx context.Context) error {
	if ctx == nil {
		return errNilContext
	}
	if r == nil || r.lifecycle == nil {
		return fmt.Errorf("scheduler runtime is not prepared")
	}
	return nil
}

func (r *Runtime) enter(ctx context.Context) error {
	select {
	case r.lifecycle <- struct{}{}:
		if err := ctx.Err(); err != nil {
			r.leave()
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *Runtime) leave() { <-r.lifecycle }

func (r *Runtime) stopping() bool { return r.stopRequested.Load() || r.ctx.Err() != nil }

func (r *Runtime) beginWork() bool {
	r.workMu.Lock()
	defer r.workMu.Unlock()
	if r.stopping() {
		return false
	}
	r.work.Add(1)
	return true
}

// Diagnostics 返回线程安全的任务与准入快照。
func (r *Runtime) Diagnostics(ctx context.Context) (pkgschedule.Diagnostics, error) {
	if err := r.checkContext(ctx); err != nil {
		return pkgschedule.Diagnostics{}, err
	}
	if err := ctx.Err(); err != nil {
		return pkgschedule.Diagnostics{}, err
	}
	return r.diagnostics(), nil
}

// Health 根据已声明任务策略返回当前就绪状态。
func (r *Runtime) Health(ctx context.Context) (health.Result, error) {
	if err := r.checkContext(ctx); err != nil {
		return health.Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return health.Result{}, err
	}
	return r.health(), nil
}

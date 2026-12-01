package console

import (
	"context"
	"errors"
	"fmt"

	"github.com/reina0721/neoc/components/reload"
	"github.com/reina0721/neoc/components/scheduler"
	"github.com/reina0721/neoc/internal/kernel/app/owned"
	"github.com/reina0721/neoc/internal/kernel/config"
	"github.com/reina0721/neoc/pkg/httpx"
)

func (g *applicationGeneration) Abort(ctx context.Context) error { return g.abort(ctx) }

func (g *applicationGeneration) abort(ctx context.Context) error {
	if g == nil {
		return nil
	}
	g.settleMu.Lock()
	defer g.settleMu.Unlock()
	g.mu.Lock()
	if g.committed {
		g.mu.Unlock()
		return fmt.Errorf("cannot abort committed application generation %d", g.id)
	}
	if g.settled {
		terminalErr := g.terminalErr
		g.mu.Unlock()
		return terminalErr
	}
	g.stopping.Store(true)
	previous := g.messagingPrevious
	g.mu.Unlock()
	if g.releaseStarted {
		return g.finishRelease(ctx)
	}
	if previous != nil && previous.stopping.Load() {
		// 停机重试时旧代已经开始收口，候选负责关闭自己的消息准入。
		g.mu.Lock()
		g.messagingPrevious = nil
		g.mu.Unlock()
		previous = nil
	}
	var joined error
	if g.scheduler != nil {
		joined = errors.Join(joined, g.factory.scheduleHub.Retire(ctx, g.scheduler.output))
	}
	if previous != nil {
		if err := g.factory.messagingHub.Restore(ctx, previous.messaging.output.Control); err != nil {
			joined = errors.Join(joined, err)
		} else {
			g.mu.Lock()
			g.messagingPrevious = nil
			g.mu.Unlock()
		}
	}
	var messagingErr error
	if g.messaging != nil {
		messagingErr = g.messaging.output.Control.Deactivate(ctx)
	}
	var transportErr error
	if g.managementServer != nil {
		transportErr = errors.Join(transportErr, abortHTTPServer(ctx, g.managementServer, g.managementRunDone, g.managementServerRunError))
	}
	if g.server != nil {
		transportErr = errors.Join(transportErr, abortHTTPServer(ctx, g.server, g.runDone, g.serverRunError))
	}
	if g.route != nil {
		transportErr = errors.Join(transportErr, g.factory.hub.Abort(g.route))
	}
	if g.managementRoute != nil {
		transportErr = errors.Join(transportErr, g.factory.managementHub.Abort(g.managementRoute))
	}
	if transportErr != nil || messagingErr != nil || g.messagingPrevious != nil {
		return errors.Join(joined, transportErr, messagingErr)
	}
	joined = errors.Join(joined, g.stopParticipants(ctx))
	drained, drainErr := g.waitForScheduler(ctx)
	joined = errors.Join(joined, drainErr)
	if !drained {
		return joined
	}
	g.beforeReleaseErr = joined
	return g.finishRelease(ctx)
}

func (g *applicationGeneration) Retire(ctx context.Context) error {
	return g.stop(ctx, false)
}

func (g *applicationGeneration) Stop(ctx context.Context) error {
	return g.stop(ctx, true)
}

func (g *applicationGeneration) stop(ctx context.Context, retireCurrentRoute bool) error {
	if g == nil {
		return nil
	}
	g.settleMu.Lock()
	defer g.settleMu.Unlock()
	g.mu.Lock()
	if !g.committed {
		g.mu.Unlock()
		return fmt.Errorf("application generation %d is not committed", g.id)
	}
	if g.settled {
		terminalErr := g.terminalErr
		g.mu.Unlock()
		return terminalErr
	}
	wasCurrent := g.current.Load()
	g.stopping.Store(true)
	g.mu.Unlock()
	if g.releaseStarted {
		return g.finishRelease(ctx)
	}
	var joined error
	if g.messaging != nil {
		joined = errors.Join(joined, g.factory.messagingHub.Retire(ctx, g.messaging.output.Control))
	}
	if g.scheduler != nil {
		joined = errors.Join(joined, g.factory.scheduleHub.Retire(ctx, g.scheduler.output))
	}
	if retireCurrentRoute && wasCurrent {
		joined = errors.Join(joined, g.factory.hub.Retire(g.route))
		joined = errors.Join(joined, g.factory.managementHub.Retire(g.managementRoute))
	}
	if g.route != nil {
		joined = errors.Join(joined, g.route.WaitDrained(ctx))
	}
	if g.managementRoute != nil {
		joined = errors.Join(joined, g.managementRoute.WaitDrained(ctx))
	}
	if joined == nil {
		joined = errors.Join(g.route.WaitRequests(ctx), g.managementRoute.WaitRequests(ctx))
	}
	if joined == nil && g.server != nil {
		joined = errors.Join(joined, g.server.Stop(ctx), g.waitRun(ctx))
	}
	if joined == nil && g.managementServer != nil {
		joined = errors.Join(joined, g.managementServer.Stop(ctx), g.waitManagementRun(ctx))
	}
	if joined == nil && g.route != nil {
		joined = errors.Join(joined, g.factory.hub.Release(g.route))
	}
	if joined == nil && g.managementRoute != nil {
		joined = errors.Join(joined, g.factory.managementHub.Release(g.managementRoute))
	}
	if joined == nil {
		joined = errors.Join(joined, g.stopParticipants(ctx))
	}
	if joined != nil {
		return joined
	}
	return g.finishStop(ctx, wasCurrent)
}

func (g *applicationGeneration) ForceStop(ctx context.Context) error {
	if g == nil {
		return nil
	}
	g.settleMu.Lock()
	defer g.settleMu.Unlock()
	g.mu.Lock()
	if !g.committed {
		g.mu.Unlock()
		return fmt.Errorf("application generation %d is not committed", g.id)
	}
	if g.settled {
		terminalErr := g.terminalErr
		g.mu.Unlock()
		return terminalErr
	}
	wasCurrent := g.current.Load()
	g.stopping.Store(true)
	g.mu.Unlock()
	if g.releaseStarted {
		return g.finishRelease(ctx)
	}
	var joined error
	if g.messaging != nil {
		joined = errors.Join(joined, g.factory.messagingHub.Retire(ctx, g.messaging.output.Control))
	}
	if g.scheduler != nil {
		joined = errors.Join(joined, g.factory.scheduleHub.Retire(ctx, g.scheduler.output))
	}
	joined = errors.Join(joined, g.factory.hub.Retire(g.route))
	joined = errors.Join(joined, g.factory.managementHub.Retire(g.managementRoute))
	if g.server != nil {
		joined = errors.Join(joined, g.server.ForceStop(ctx), g.waitRun(ctx))
	}
	if g.managementServer != nil {
		joined = errors.Join(joined, g.managementServer.ForceStop(ctx), g.waitManagementRun(ctx))
	}
	if joined == nil {
		joined = errors.Join(g.route.WaitRequests(ctx), g.managementRoute.WaitRequests(ctx))
	}
	if joined == nil && g.route != nil {
		joined = errors.Join(joined, g.factory.hub.Release(g.route))
	}
	if joined == nil && g.managementRoute != nil {
		joined = errors.Join(joined, g.factory.managementHub.Release(g.managementRoute))
	}
	if joined == nil {
		joined = errors.Join(joined, g.stopParticipants(ctx))
	}
	if joined != nil {
		return joined
	}
	return g.finishStop(ctx, wasCurrent)
}

// finishStop 在持有 settleMu 时调用。调用方等待超时后仍保留整个资源组，供下一次停止继续回收。
func (g *applicationGeneration) finishStop(ctx context.Context, wasCurrent bool) error {
	drained, drainErr := g.waitForScheduler(ctx)
	if !drained {
		return drainErr
	}
	if wasCurrent {
		g.factory.logging.Restore()
	}
	g.beforeReleaseErr = drainErr
	return g.finishRelease(ctx)
}

func (g *applicationGeneration) finishRelease(ctx context.Context) error {
	g.releaseStarted = true
	joined := errors.Join(g.beforeReleaseErr, g.releaseResources(ctx))
	if errors.Is(joined, owned.ErrDrainPending) {
		return joined
	}
	if g.committed {
		g.factory.clearCurrent(g)
	}
	g.mu.Lock()
	g.settled = true
	g.terminalErr = joined
	g.mu.Unlock()
	return joined
}

func (g *applicationGeneration) waitForScheduler(ctx context.Context) (bool, error) {
	if g.scheduler == nil {
		return true, nil
	}
	err := g.scheduler.output.WaitStop(ctx)
	if errors.Is(err, scheduler.ErrStopPending) {
		return false, err
	}
	if ctx.Err() != nil {
		return false, errors.Join(err, ctx.Err())
	}
	return true, err
}

func (g *applicationGeneration) releaseResources(ctx context.Context) error {
	var joined error
	if g.scheduler != nil {
		joined = errors.Join(joined, g.scheduler.close(ctx))
	}
	if g.messaging != nil {
		joined = errors.Join(joined, g.messaging.close(ctx))
	}
	// 尚有后台借用的实例可能正在使用下面的遥测、执行或数据库依赖。
	if errors.Is(joined, owned.ErrDrainPending) {
		return joined
	}
	if g.telemetry != nil {
		joined = errors.Join(joined, g.telemetry.close(ctx))
	}
	if g.alerting != nil {
		joined = errors.Join(joined, g.alerting.close(ctx))
	}
	if errors.Is(joined, owned.ErrDrainPending) {
		return joined
	}
	if g.metrics != nil {
		joined = errors.Join(joined, g.metrics.release(ctx))
	}
	joined = errors.Join(joined, releaseGenerationResources(ctx, g.storage, g.i18n, g.cache, g.database, g.logger, g.execution))
	return joined
}

func (g *applicationGeneration) reportScheduleFailure(err error) {
	if err == nil {
		return
	}
	// 调度在 Commit 持锁期间开放准入。首个致命错误必须等到发布结果确定后再判断归属。
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.current.Load() || g.stopping.Load() {
		return
	}
	select {
	case g.factory.failures <- fmt.Errorf("run scheduler generation %d: %w", g.id, err):
	default:
	}
}

func (g *applicationGeneration) stopParticipants(ctx context.Context) error {
	if g.participantStopDone {
		return g.participantStopErr
	}
	g.participantStopDone = true
	var joined error
	for index := len(g.participants) - 1; index >= 0; index-- {
		participant := g.participants[index]
		if participant == nil {
			continue
		}
		if err := participant.Stop(ctx); err != nil {
			joined = errors.Join(joined, fmt.Errorf("stop generation participant %s: %w", participant.Name(), err))
		}
	}
	g.participantStopErr = joined
	return g.participantStopErr
}

var _ reload.Factory[config.Snapshot] = (*applicationGenerationFactory)(nil)
var _ reload.PreparedGeneration[config.Snapshot] = (*applicationGeneration)(nil)
var _ reload.ActiveGeneration[config.Snapshot] = (*applicationGeneration)(nil)

func abortHTTPServer(ctx context.Context, server *httpx.Server, done <-chan struct{}, runError func() error) error {
	stopErr := server.Stop(ctx)
	select {
	case <-done:
		// 候选 Serve 自身的错误属于准备或提交失败。Serve 已退出时，重复的错误不表示清理仍未完成。
		if failure := runError(); failure != nil && errors.Is(stopErr, failure) {
			return nil
		}
		return stopErr
	case <-ctx.Done():
		return errors.Join(stopErr, ctx.Err())
	}
}

func (g *applicationGeneration) waitRun(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-g.runDone:
		return g.serverRunError()
	}
}

func (g *applicationGeneration) serverRunError() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.runErr
}

func (g *applicationGeneration) waitManagementRun(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-g.managementRunDone:
		return g.managementServerRunError()
	}
}

func (g *applicationGeneration) managementServerRunError() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.managementRunErr
}

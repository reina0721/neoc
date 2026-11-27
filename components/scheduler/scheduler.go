// Package scheduler 提供可由独立应用显式管理的任务调度运行时。
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	pkgclock "github.com/rin721/go-scaffold-template/pkg/clock"
	"github.com/rin721/go-scaffold-template/pkg/coordination"
	pkgexecution "github.com/rin721/go-scaffold-template/pkg/execution"
	"github.com/rin721/go-scaffold-template/pkg/health"
	"github.com/rin721/go-scaffold-template/pkg/logger"
	pkgobservability "github.com/rin721/go-scaffold-template/pkg/observability"
	pkgschedule "github.com/rin721/go-scaffold-template/pkg/schedule"
)

const (
	schedulerName     = "scheduler"
	scheduledWorkKind = "scheduled-task"
)

var (
	errNilContext = errors.New("scheduler context is nil")
	// ErrMissingCoordination 表示启用的分布式任务缺少应用身份或协调器。
	ErrMissingCoordination = errors.New("distributed scheduler dependencies are incomplete")
	// ErrStopped 表示调度已永久撤销准入。
	ErrStopped = errors.New("scheduler is stopped")
	// ErrStopPending 表示本次等待已结束，实际收尾仍持有资源。调用方可继续等待 Stop。
	ErrStopPending = errors.New("scheduler stop is pending")
)

// WorkObserver 观察一次后台任务执行。
type WorkObserver interface {
	Observe(context.Context, pkgobservability.Work, pkgobservability.WorkFunc) error
}

// Dependencies 明确当前调度实例借用的能力，不转移这些能力的关闭权。
// 启用的分布式任务要求 ApplicationName 与 Coordination。Generation 仅标识宿主诊断。
type Dependencies struct {
	ApplicationName string
	Generation      uint64
	Logger          logger.Logger
	Clock           pkgclock.Clock
	Execution       pkgexecution.OperationExecutor
	Coordination    coordination.Manager
	Telemetry       WorkObserver
	Bindings        []pkgschedule.Binding
	// ReportFailure 向宿主交付需要处理的任务故障。回调须及时返回，且不得直接调用当前 Runtime 的生命周期方法。
	ReportFailure func(error)
	engineFactory func(Config) (triggerEngine, error)
}

// Runtime 拥有引擎、任务准入和终结结果。调用方应持有 Prepare 返回的指针。
type Runtime struct {
	config       Config
	dependencies Dependencies
	engine       triggerEngine
	ctx          context.Context
	cancel       context.CancelFunc

	// lifecycle 串行登记任务、启动、撤销和安排终结。诊断可并发读取任务状态。
	lifecycle     chan struct{}
	active        bool
	tasks         []*taskRuntime
	globalSlots   chan struct{}
	wg            sync.WaitGroup
	stopOnce      sync.Once
	stopRequested atomic.Bool
	stopDone      chan struct{}
	stopErr       error
	cleanupMu     sync.Mutex
	cleanupErr    error
	workMu        sync.Mutex
	work          sync.WaitGroup
}

type taskRuntime struct {
	owner        *Runtime
	binding      pkgschedule.Binding
	coordination pkgschedule.CoordinationPolicy
	enabled      bool
	slots        chan struct{}
	queue        chan struct{}
	fatalOnce    sync.Once

	mu        sync.Mutex
	jobID     engineJobID
	jobCancel context.CancelFunc
	snapshot  pkgschedule.TaskSnapshot
}

// Prepare 校验并构造暂停的任务。准备成功后，调用方负责 Stop 返回的 Runtime。
func Prepare(ctx context.Context, cfg Config, dependencies Dependencies) (*Runtime, error) {
	if ctx == nil {
		return nil, errNilContext
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if missing(dependencies.Logger) || missing(dependencies.Clock) || missing(dependencies.Execution) ||
		missing(dependencies.Telemetry) || dependencies.ReportFailure == nil {
		return nil, fmt.Errorf("scheduler dependencies are incomplete")
	}
	resolved, err := cfg.Normalize()
	if err != nil {
		return nil, err
	}
	cfg = resolved
	bindings := append([]pkgschedule.Binding(nil), dependencies.Bindings...)
	sort.Slice(bindings, func(left, right int) bool { return bindings[left].ID() < bindings[right].ID() })
	seen := make(map[pkgschedule.TaskID]struct{}, len(bindings))
	tasks := make([]*taskRuntime, 0, len(bindings))
	for _, binding := range bindings {
		if err := binding.Validate(); err != nil {
			return nil, fmt.Errorf("validate schedule %s: %w", binding.ID(), err)
		}
		if _, exists := seen[binding.ID()]; exists {
			return nil, fmt.Errorf("schedule task %q is duplicated", binding.ID())
		}
		seen[binding.ID()] = struct{}{}
		policy, enabled, err := resolveTask(cfg, binding)
		if err != nil {
			return nil, err
		}
		if enabled && policy.Distributed() && (strings.TrimSpace(dependencies.ApplicationName) == "" || missing(dependencies.Coordination)) {
			return nil, fmt.Errorf("schedule task %q: %w", binding.ID(), ErrMissingCoordination)
		}
		concurrency := binding.Concurrency()
		task := &taskRuntime{
			binding: binding, coordination: policy, enabled: enabled,
			slots: make(chan struct{}, concurrency.MaxConcurrent()),
			snapshot: pkgschedule.TaskSnapshot{
				ID: binding.ID(), Trigger: binding.Trigger().Kind(), Coordination: policy.Mode(),
				Unavailable: policy.OnUnavailable(), State: pkgschedule.StateDisabled, Ready: true,
			},
		}
		if concurrency.Congestion() == pkgschedule.CongestionWait {
			task.queue = make(chan struct{}, concurrency.QueueLimit())
		}
		tasks = append(tasks, task)
	}
	for taskID := range cfg.Tasks {
		if _, exists := seen[pkgschedule.TaskID(taskID)]; !exists {
			return nil, fmt.Errorf("scheduler task override %q has no module binding", taskID)
		}
	}
	engineFactory := dependencies.engineFactory
	if engineFactory == nil {
		engineFactory = newGocronEngine
	}
	engine, err := engineFactory(cfg)
	if err != nil {
		return nil, err
	}
	ownedCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	result := &Runtime{
		config: cfg, dependencies: dependencies, engine: engine, ctx: ownedCtx, cancel: cancel,
		tasks: tasks, lifecycle: make(chan struct{}, 1), stopDone: make(chan struct{}),
		globalSlots: make(chan struct{}, cfg.MaxConcurrency),
	}
	abort := func(cause error) (*Runtime, error) {
		return nil, errors.Join(cause, result.Stop(context.WithoutCancel(ctx)))
	}
	for _, task := range tasks {
		task.owner = result
	}
	for _, task := range tasks {
		if err := ctx.Err(); err != nil {
			return abort(err)
		}
		if err := engine.Validate(task.binding, cfg.Timezone); err != nil {
			return abort(fmt.Errorf("validate scheduler task %s: %w", task.binding.ID(), err))
		}
		if task.enabled {
			task.setState(pkgschedule.StatePrepared, "")
			if !task.coordination.Distributed() {
				if err := task.installJob(ownedCtx, nil); err != nil {
					return abort(err)
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return abort(err)
	}
	return result, nil
}

func resolveTask(cfg Config, binding pkgschedule.Binding) (pkgschedule.CoordinationPolicy, bool, error) {
	enabled := cfg.Enabled
	policy := binding.Coordination()
	override, exists := cfg.Tasks[string(binding.ID())]
	if !exists {
		return policy, enabled, nil
	}
	if override.Enabled != nil {
		enabled = cfg.Enabled && *override.Enabled
	}
	if override.UnavailablePolicy == "" {
		return policy, enabled, nil
	}
	if !policy.Distributed() {
		return pkgschedule.CoordinationPolicy{}, false, fmt.Errorf("local scheduler task %q cannot override coordination unavailable policy", binding.ID())
	}
	strict := policy.Mode() == pkgschedule.CoordinationDistributedStrict
	resolved, err := pkgschedule.DistributedSingleton(strict, override.UnavailablePolicy)
	if err != nil {
		return pkgschedule.CoordinationPolicy{}, false, fmt.Errorf("resolve scheduler task %s coordination: %w", binding.ID(), err)
	}
	return resolved, enabled, nil
}

func (r *Runtime) coordinate(task *taskRuntime) {
	attempt := 0
	for {
		if r.stopping() {
			r.recordCleanup(task.removeJob())
			return
		}
		acquireStarted := time.Now()
		acquireCtx, cancel := context.WithTimeout(r.ctx, r.config.Coordination.AcquireTimeout)
		lease, err := r.dependencies.Coordination.Acquire(acquireCtx, r.coordinationKey(task.binding.ID()), coordination.LeaseOptions{TTL: r.config.Coordination.LeaseTTL})
		cancel()
		if err == nil {
			if missing(lease) {
				task.fail(errors.New("scheduler coordination returned no lease"))
				return
			}
			attempt = 0
			result := r.runLeader(task, lease, acquireStarted.Add(r.config.Coordination.LeaseTTL))
			if r.stopping() {
				if errors.Is(result.taskErr, context.Canceled) {
					result.taskErr = nil
				}
				if errors.Is(result.releaseErr, coordination.ErrLeaseLost) {
					result.releaseErr = nil
				}
				r.recordCleanup(errors.Join(result.taskErr, result.releaseErr))
				return
			}
			if result.taskErr != nil {
				task.fail(errors.Join(result.taskErr, result.releaseErr))
				return
			}
			if result.releaseErr != nil && !errors.Is(result.releaseErr, coordination.ErrLeaseLost) {
				r.logCoordination("release", task, result.releaseErr)
			}
			if result.renewErr != nil {
				r.logCoordination("lost", task, result.renewErr)
			}
			task.setState(pkgschedule.StateContending, errorType(result.renewErr))
			if !waitFor(r.ctx, retryDelay(task.binding.ID(), attempt, r.config.Coordination)) {
				return
			}
			attempt++
			continue
		}
		if errors.Is(err, coordination.ErrNotAcquired) {
			attempt = 0
			if removeErr := task.removeJob(); removeErr != nil {
				task.fail(fmt.Errorf("remove weakened scheduler job while standing by: %w", removeErr))
				return
			}
			task.setState(pkgschedule.StateStandby, "")
			if !waitFor(r.ctx, r.config.Coordination.RetryMin) {
				return
			}
			continue
		}
		if r.stopping() {
			return
		}
		if !r.handleUnavailable(task, err) {
			return
		}
		if !waitFor(r.ctx, retryDelay(task.binding.ID(), attempt, r.config.Coordination)) {
			return
		}
		attempt++
	}
}

type leadershipResult struct {
	taskErr    error
	renewErr   error
	releaseErr error
}

func (r *Runtime) runLeader(task *taskRuntime, lease coordination.Lease, trustedUntil time.Time) (result leadershipResult) {
	// 获取成功即拥有释放责任，包括进入主节点前撤销或登记任务失败。
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(r.ctx), r.config.Coordination.AcquireTimeout)
		defer cancel()
		result.releaseErr = lease.Release(releaseCtx)
	}()
	if r.stopping() {
		return result
	}
	if err := task.removeJob(); err != nil {
		result.taskErr = fmt.Errorf("remove weakened scheduler job: %w", err)
		return result
	}
	// 从请求发出时起算，避免把后端往返耗时误算为租约的剩余有效期。
	if !time.Now().Before(trustedUntil) {
		result.renewErr = coordination.ErrLeaseLost
		return result
	}
	window := &atomic.Pointer[time.Time]{}
	window.Store(&trustedUntil)
	if err := task.installJob(r.ctx, window); err != nil {
		result.taskErr = err
		return result
	}
	task.setState(pkgschedule.StateLeader, "")
	result.renewErr = r.renew(task, lease, window)
	if err := task.removeJob(); err != nil {
		result.taskErr = fmt.Errorf("remove scheduler leader job: %w", err)
	}
	return result
}

func (r *Runtime) renew(task *taskRuntime, lease coordination.Lease, window *atomic.Pointer[time.Time]) error {
	config := r.config.Coordination
	timer := time.NewTimer(min(config.RenewInterval, time.Until(*window.Load())))
	defer timer.Stop()
	for {
		select {
		case <-r.ctx.Done():
			return r.ctx.Err()
		case <-timer.C:
			startedAt := time.Now()
			trustedUntil := *window.Load()
			if !startedAt.Before(trustedUntil) {
				return coordination.ErrLeaseLost
			}
			deadline := startedAt.Add(config.AcquireTimeout)
			if trustedUntil.Before(deadline) {
				deadline = trustedUntil
			}
			renewCtx, cancel := context.WithDeadline(r.ctx, deadline)
			err := lease.Renew(renewCtx, coordination.LeaseOptions{TTL: config.LeaseTTL})
			if err == nil {
				err = renewCtx.Err()
			}
			cancel()
			if err != nil {
				return err
			}
			nextWindow := startedAt.Add(config.LeaseTTL)
			window.Store(&nextWindow)
			task.setState(pkgschedule.StateLeader, "")
			timer.Reset(min(time.Until(startedAt.Add(config.RenewInterval)), time.Until(nextWindow)))
		}
	}
}

func (r *Runtime) handleUnavailable(task *taskRuntime, err error) bool {
	errorName := errorType(err)
	switch task.coordination.OnUnavailable() {
	case pkgschedule.UnavailableSkip:
		if removeErr := task.removeJob(); removeErr != nil {
			task.fail(fmt.Errorf("remove scheduler job while coordination is unavailable: %w", removeErr))
			return false
		}
		task.setState(pkgschedule.StateDegraded, errorName)
		r.logCoordination("skip", task, err)
		return true
	case pkgschedule.UnavailablePause:
		if removeErr := task.removeJob(); removeErr != nil {
			task.fail(fmt.Errorf("remove scheduler job while coordination is unavailable: %w", removeErr))
			return false
		}
		task.setState(pkgschedule.StatePaused, errorName)
		r.logCoordination("pause", task, err)
		return true
	case pkgschedule.UnavailableFail:
		if removeErr := task.removeJob(); removeErr != nil {
			err = errors.Join(err, removeErr)
		}
		task.fail(fmt.Errorf("scheduler coordination unavailable: %w", err))
		return false
	case pkgschedule.UnavailableLocal:
		if installErr := task.installJob(r.ctx, nil); installErr != nil {
			task.fail(installErr)
			return false
		}
		task.setState(pkgschedule.StateWeakened, errorName)
		r.logCoordination("weaken", task, err)
		return true
	default:
		task.fail(fmt.Errorf("unsupported unavailable policy %q", task.coordination.OnUnavailable()))
		return false
	}
}

func (r *Runtime) coordinationKey(taskID pkgschedule.TaskID) coordination.Key {
	application := strings.NewReplacer(":", "-", " ", "-").Replace(strings.TrimSpace(r.dependencies.ApplicationName))
	return coordination.Key(r.config.Coordination.Namespace + ":" + application + ":" + string(taskID))
}

func (r *Runtime) logCoordination(phase string, task *taskRuntime, err error) {
	if err == nil {
		return
	}
	r.dependencies.Logger.Warn("scheduled task coordination state changed",
		logger.String("owner", "scheduler"), logger.String("phase", phase),
		logger.String("task", string(task.binding.ID())), logger.Any("generation", r.dependencies.Generation),
		logger.String("error_type", errorType(err)),
	)
}

func (r *Runtime) diagnostics() pkgschedule.Diagnostics {
	result := pkgschedule.Diagnostics{
		Enabled: r.config.Enabled, Ready: true, Generation: r.dependencies.Generation,
		Tasks: make([]pkgschedule.TaskSnapshot, 0, len(r.tasks)),
	}
	for _, task := range r.tasks {
		snapshot := task.copySnapshot()
		result.Tasks = append(result.Tasks, snapshot)
		if !snapshot.Ready {
			result.Ready = false
		}
		if snapshot.State == pkgschedule.StateDegraded || snapshot.State == pkgschedule.StateWeakened {
			result.Degraded = true
		}
	}
	return result
}

func (r *Runtime) health() health.Result {
	diagnostics := r.diagnostics()
	result := health.Result{Name: schedulerName, Kind: health.KindReadiness, Status: health.StatusPass, Message: "scheduler ready"}
	if !diagnostics.Ready {
		result.Status = health.StatusFail
		result.Message = "scheduler task policy paused or failed"
		return result
	}
	if diagnostics.Degraded {
		result.Status = health.StatusWarn
		result.Message = "scheduler running with degraded task policy"
	}
	return result
}

func (t *taskRuntime) installJob(parent context.Context, window *atomic.Pointer[time.Time]) error {
	if err := t.owner.enter(parent); err != nil {
		return err
	}
	defer t.owner.leave()
	if err := t.owner.ctx.Err(); err != nil {
		return err
	}
	if t.owner.stopRequested.Load() {
		return context.Canceled
	}
	t.mu.Lock()
	if t.jobID != "" {
		t.mu.Unlock()
		return nil
	}
	jobCtx, cancel := context.WithCancel(parent)
	id, err := t.owner.engine.Add(t.binding, t.owner.config.Timezone, jobCtx, func(ctx context.Context) error {
		return t.invoke(ctx, window)
	})
	if err != nil {
		cancel()
		t.mu.Unlock()
		return fmt.Errorf("install scheduler task %s: %w", t.binding.ID(), err)
	}
	t.jobID = id
	t.jobCancel = cancel
	t.mu.Unlock()
	return nil
}

func (t *taskRuntime) removeJob() error {
	t.mu.Lock()
	id, cancel := t.jobID, t.jobCancel
	t.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if id == "" {
		return nil
	}
	if err := t.owner.engine.Remove(id); err != nil {
		return err
	}
	t.mu.Lock()
	if t.jobID == id {
		t.jobID, t.jobCancel = "", nil
	}
	t.mu.Unlock()
	return nil
}

func (t *taskRuntime) invoke(ctx context.Context, window *atomic.Pointer[time.Time]) (runErr error) {
	if ctx == nil || ctx.Err() != nil || !withinWindow(window) || !t.owner.beginWork() {
		return nil
	}
	defer t.owner.work.Done()
	now := t.owner.dependencies.Clock.Now()
	t.mu.Lock()
	t.snapshot.LastScheduledAt = now
	t.mu.Unlock()
	release, admitted := t.acquire(ctx)
	if !admitted {
		t.mu.Lock()
		t.snapshot.Skipped++
		t.mu.Unlock()
		return nil
	}
	defer release()
	if ctx.Err() != nil || t.owner.stopping() || !withinWindow(window) {
		return nil
	}
	t.mu.Lock()
	t.snapshot.Active++
	t.snapshot.Runs++
	t.snapshot.LastStartedAt = now
	t.mu.Unlock()
	defer func() {
		if recover() != nil {
			runErr = taskPanicError{}
		}
		t.mu.Lock()
		t.snapshot.Active--
		t.snapshot.LastCompletedAt = t.owner.dependencies.Clock.Now()
		t.snapshot.LastErrorType = errorType(runErr)
		t.mu.Unlock()
	}()
	t.owner.dependencies.Logger.Debug("scheduled task started",
		logger.String("owner", "scheduler"), logger.String("phase", "execute"),
		logger.String("task", string(t.binding.ID())), logger.Any("generation", t.owner.dependencies.Generation),
	)
	runErr = t.execute(ctx, now)
	if runErr != nil && !errors.Is(runErr, context.Canceled) && !errors.Is(runErr, context.DeadlineExceeded) {
		t.owner.dependencies.Logger.Warn("scheduled task failed",
			logger.String("owner", "scheduler"), logger.String("phase", "execute"),
			logger.String("task", string(t.binding.ID())), logger.Any("generation", t.owner.dependencies.Generation),
			logger.String("error_type", errorType(runErr)),
		)
	} else if runErr == nil {
		t.owner.dependencies.Logger.Debug("scheduled task completed",
			logger.String("owner", "scheduler"), logger.String("phase", "execute"),
			logger.String("task", string(t.binding.ID())), logger.Any("generation", t.owner.dependencies.Generation),
		)
	}
	return runErr
}

func withinWindow(window *atomic.Pointer[time.Time]) bool {
	return window == nil || time.Now().Before(*window.Load())
}

func (t *taskRuntime) execute(ctx context.Context, scheduledAt time.Time) (runErr error) {
	defer func() {
		if recover() != nil {
			runErr = taskPanicError{}
		}
	}()
	return t.owner.dependencies.Telemetry.Observe(ctx, pkgobservability.Work{
		Name: "schedule." + string(t.binding.ID()), Kind: scheduledWorkKind,
	}, func(observed context.Context) error {
		observed = pkgexecution.WithTrace(observed, pkgobservability.TraceIDFrom(observed))
		_, err := t.owner.dependencies.Execution.Execute(observed, pkgexecution.Execution{
			Key:          pkgexecution.Key(occurrenceKey(t.binding, scheduledAt)),
			LeaseTTL:     t.owner.config.OccurrenceRetention,
			RetentionTTL: t.owner.config.OccurrenceRetention,
			Trigger:      "schedule." + string(t.binding.Trigger().Kind()), PolicyName: t.binding.ExecutionPolicy(),
			Operation: func(operationCtx context.Context) (any, error) {
				return nil, t.binding.Run(operationCtx)
			},
		})
		return err
	})
}

func (t *taskRuntime) acquire(ctx context.Context) (func(), bool) {
	acquireImmediately := func() (func(), bool) {
		select {
		case t.slots <- struct{}{}:
		default:
			return func() {}, false
		}
		select {
		case t.owner.globalSlots <- struct{}{}:
			return func() {
				<-t.owner.globalSlots
				<-t.slots
			}, true
		default:
			<-t.slots
			return func() {}, false
		}
	}
	if release, acquired := acquireImmediately(); acquired {
		return release, true
	}
	if t.binding.Concurrency().Congestion() == pkgschedule.CongestionSkip {
		return func() {}, false
	}
	select {
	case t.queue <- struct{}{}:
		t.mu.Lock()
		t.snapshot.Queued++
		t.mu.Unlock()
	default:
		return func() {}, false
	}
	dequeue := func() {
		<-t.queue
		t.mu.Lock()
		t.snapshot.Queued--
		t.mu.Unlock()
	}
	select {
	case t.slots <- struct{}{}:
	case <-ctx.Done():
		dequeue()
		return func() {}, false
	case <-t.owner.ctx.Done():
		dequeue()
		return func() {}, false
	}
	select {
	case t.owner.globalSlots <- struct{}{}:
		dequeue()
		return func() {
			<-t.owner.globalSlots
			<-t.slots
		}, true
	case <-ctx.Done():
		<-t.slots
		dequeue()
		return func() {}, false
	case <-t.owner.ctx.Done():
		<-t.slots
		dequeue()
		return func() {}, false
	}
}

func (t *taskRuntime) setState(state pkgschedule.RuntimeState, errorName string) {
	t.mu.Lock()
	if t.owner.ctx.Err() != nil && state != pkgschedule.StateStopping {
		t.mu.Unlock()
		return
	}
	t.snapshot.State = state
	t.snapshot.LastErrorType = errorName
	switch state {
	case pkgschedule.StatePaused, pkgschedule.StateFailed, pkgschedule.StateStopping, pkgschedule.StatePrepared:
		t.snapshot.Ready = false
	default:
		t.snapshot.Ready = true
	}
	t.mu.Unlock()
}

func (t *taskRuntime) fail(err error) {
	t.fatalOnce.Do(func() {
		if t.owner.stopping() {
			t.owner.recordCleanup(err)
			return
		}
		t.setState(pkgschedule.StateFailed, errorType(err))
		t.owner.dependencies.Logger.Error("scheduled task entered fatal state",
			logger.String("owner", "scheduler"), logger.String("phase", "fatal"),
			logger.String("task", string(t.binding.ID())), logger.Any("generation", t.owner.dependencies.Generation),
			logger.String("error_type", errorType(err)),
		)
		t.owner.dependencies.ReportFailure(fmt.Errorf("scheduler task %s: %w", t.binding.ID(), err))
	})
}

func (t *taskRuntime) copySnapshot() pkgschedule.TaskSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.snapshot
}

func occurrenceKey(binding pkgschedule.Binding, started time.Time) string {
	resolved := started.UTC()
	if binding.Trigger().Kind() == pkgschedule.TriggerCron {
		_, _, withSeconds, _ := binding.Trigger().CronValues()
		if withSeconds {
			resolved = resolved.Truncate(time.Second)
		} else {
			resolved = resolved.Truncate(time.Minute)
		}
	}
	return "schedule:" + string(binding.ID()) + ":" + resolved.Format("20060102T150405.000000000Z")
}

func retryDelay(taskID pkgschedule.TaskID, attempt int, cfg CoordinationConfig) time.Duration {
	delay := cfg.RetryMin
	for index := 0; index < attempt && delay < cfg.RetryMax/2; index++ {
		delay *= 2
	}
	if delay > cfg.RetryMax {
		delay = cfg.RetryMax
	}
	window := delay / 5
	if window <= 0 {
		return delay
	}
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(fmt.Sprintf("%s:%d", taskID, attempt)))
	// 在基准值的 90%-110% 内产生稳定抖动，避免实例同频争抢且便于测试。
	offset := time.Duration(hash.Sum64()%uint64(window*2+1)) - window
	resolved := delay + offset/2
	if resolved > cfg.RetryMax {
		return cfg.RetryMax
	}
	if resolved <= 0 {
		return cfg.RetryMin
	}
	return resolved
}

func waitFor(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func errorType(err error) string {
	if err == nil {
		return ""
	}
	classifications := []struct {
		target error
		name   string
	}{
		{context.Canceled, "context_canceled"},
		{context.DeadlineExceeded, "context_deadline_exceeded"},
		{coordination.ErrNotAcquired, "coordination_not_acquired"},
		{coordination.ErrUnavailable, "coordination_unavailable"},
		{coordination.ErrLeaseLost, "coordination_lease_lost"},
		{pkgexecution.ErrBackend, "execution_backend_unavailable"},
		{pkgexecution.ErrAlreadyRunning, "execution_already_running"},
		{pkgexecution.ErrRetryExhausted, "execution_retry_exhausted"},
	}
	for _, classification := range classifications {
		if errors.Is(err, classification.target) {
			return classification.name
		}
	}
	var panicErr taskPanicError
	if errors.As(err, &panicErr) {
		return "task_panic"
	}
	return reflect.TypeOf(err).String()
}

func missing(value any) bool {
	if value == nil {
		return true
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}

type taskPanicError struct{}

func (taskPanicError) Error() string { return "scheduled task panicked" }

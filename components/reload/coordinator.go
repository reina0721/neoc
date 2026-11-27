// Package reload 协调可替换的应用代际和资源退役。
package reload

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"

	pkglogger "github.com/reina0721/neoc/pkg/logger"
)

// ActiveGeneration 是已发布的代际。所有结束操作必须尊重上下文并保留终结结果。
type ActiveGeneration[S any] interface {
	ID() uint64
	Snapshot() S
	Retire(context.Context) error
	Stop(context.Context) error
}

// ResourceStats 描述当前代际显式复用和新建的资源所有者。
type ResourceStats struct {
	Reused []string
	Built  []string
}

type resourceReporter interface{ ResourceStats() ResourceStats }

// PreparedGeneration 是构造和预检完成的候选。Commit 失败时，Abort 负责清理候选及撤销部分切换。
// Abort 允许再次请求未完成的清理。资源所有者负责保证不可重复的终结动作只执行一次。
type PreparedGeneration[S any] interface {
	ID() uint64
	Commit(context.Context, ActiveGeneration[S]) (ActiveGeneration[S], error)
	Abort(context.Context) error
}

// Factory 从一份不可变快照构造候选。构造失败时，Factory 清理由其保留的资源，或交回候选供 Coordinator 撤销。
type Factory[S any] interface {
	Prepare(context.Context, S, ActiveGeneration[S]) (PreparedGeneration[S], error)
}

type factoryStopper interface{ Stop(context.Context) error }
type failureSource interface{ Failures() <-chan error }
type forceStopper interface{ ForceStop(context.Context) error }

// State 表示协调器处于的代际生命周期状态。
type State string

const (
	LifecycleNew       State = "new"
	LifecycleStarting  State = "starting"
	LifecycleRunning   State = "running"
	LifecycleReloading State = "reloading"
	LifecycleDraining  State = "draining"
	LifecycleDegraded  State = "degraded"
	LifecycleFailed    State = "failed"
	LifecycleStopped   State = "stopped"
)

const (
	defaultTimeout  = 30 * time.Second
	coordinatorName = "application-generation"
)

// Diagnostics 是代际协调的低敏诊断，不含宿主或传输层数据。
type Diagnostics struct {
	State               State
	Ready               bool
	Attempt             uint64
	CurrentGeneration   uint64
	CandidateGeneration uint64
	RetiringGeneration  uint64
	ConfigDigest        string
	ConfigProvenance    []string
	ChangedSections     []string
	Phase               string
	ResourceReused      []string
	ResourceBuilt       []string
	CleanupRequired     bool
	LastFailurePhase    string
	LastFailureOwner    string
	LastFailureType     string
	LastRejectionReason string
	Since               time.Time
}

// Result 描述候选是否发布。Applied 为真时，退役失败也保留新代。
type Result struct {
	Applied            bool
	PreviousGeneration uint64
	CurrentGeneration  uint64
	PreviousDigest     string
	CurrentDigest      string
	ChangedSections    []string
}

// Options 由宿主提供配置快照、候选工厂与日志。
// Load 应返回已校验的不可变快照。Digest 相同的快照视为同一配置。
// Provenance、ChangedSections 可选，返回值只用于结果和低敏诊断。
type Options[S any] struct {
	Load            func(context.Context) (S, error)
	Digest          func(S) string
	Factory         Factory[S]
	Logger          pkglogger.Logger
	Timeout         time.Duration
	Provenance      func(S) []string
	ChangedSections func(S, S) ([]string, error)
	// RejectionReason 将本产品可公开的拒绝原因投影为低敏诊断；原始错误仅沿调用链返回。
	RejectionReason func(error) string
}

// Coordinator 串行协调快照加载、候选发布、退役和停止。
type Coordinator[S any] struct {
	options Options[S]

	operation   chan struct{}
	mu          sync.Mutex
	current     ActiveGeneration[S]
	retiring    ActiveGeneration[S]
	aborting    PreparedGeneration[S]
	diagnostics Diagnostics
}

// New 创建尚未启动的候选协调器。Timeout 为零时采用默认的阶段预算。
func New[S any](options Options[S]) (*Coordinator[S], error) {
	if options.Load == nil || options.Digest == nil || isNilInterface(options.Factory) || isNilInterface(options.Logger) {
		return nil, fmt.Errorf("generation configuration, factory and logger are required")
	}
	if options.Timeout < 0 {
		return nil, fmt.Errorf("generation timeout must be non-negative")
	}
	if options.Timeout == 0 {
		options.Timeout = defaultTimeout
	}
	return &Coordinator[S]{
		options: options, operation: make(chan struct{}, 1),
		diagnostics: Diagnostics{State: LifecycleNew, Phase: "idle", Since: time.Now()},
	}, nil
}

// Name 返回 Supervisor 使用的稳定 owner ID。
func (*Coordinator[S]) Name() string { return coordinatorName }

// Start 构造并提交第一代应用对象图。
func (c *Coordinator[S]) Start(ctx context.Context) error {
	if ctx == nil {
		return ErrNilContext
	}
	if err := c.acquire(ctx); err != nil {
		return err
	}
	defer c.release()
	c.mu.Lock()
	if c.diagnostics.State != LifecycleNew {
		state := c.diagnostics.State
		c.mu.Unlock()
		return fmt.Errorf("generation coordinator cannot start from state %s", state)
	}
	c.beginAttemptLocked(LifecycleStarting, "load")
	attempt := c.diagnostics.Attempt
	c.mu.Unlock()
	c.options.Logger.Debug("application generation load started",
		pkglogger.String("owner", c.Name()),
		pkglogger.String("phase", "load"),
		pkglogger.Any("attempt", attempt),
	)

	snapshot, err := c.loadCandidate(ctx)
	if err != nil {
		wrapped := generationOperationError("load", 0, err)
		c.fail(LifecycleFailed, "load", wrapped)
		return wrapped
	}
	c.options.Logger.Debug("application generation prepare started",
		pkglogger.String("owner", c.Name()),
		pkglogger.String("phase", "prepare"),
		pkglogger.Any("attempt", attempt),
	)
	prepared, err := c.prepare(ctx, snapshot, nil)
	if err != nil {
		return c.candidateFailed(ctx, prepared, "prepare", err, true)
	}
	c.setCandidate(prepared.ID())
	c.options.Logger.Debug("application generation candidate ready",
		pkglogger.String("owner", c.Name()),
		pkglogger.String("phase", "ready"),
		pkglogger.Any("attempt", attempt),
		pkglogger.Any("generation", prepared.ID()),
	)
	active, err := c.commit(ctx, prepared, nil)
	if err != nil {
		return c.candidateFailed(ctx, prepared, "commit", err, true)
	}
	stats := resourceStats(active)
	id := active.ID()
	digest, provenance := c.metadata(active.Snapshot())
	c.mu.Lock()
	c.current = active
	c.publishLocked(id, digest, provenance, nil, stats)
	c.mu.Unlock()
	c.options.Logger.Debug("application generation committed",
		pkglogger.String("owner", c.Name()),
		pkglogger.String("phase", "commit"),
		pkglogger.Any("attempt", attempt),
		pkglogger.Any("generation", active.ID()),
		pkglogger.Any("built_resources", stats.Built),
		pkglogger.Any("reused_resources", stats.Reused),
	)
	c.options.Logger.Info("application generation started",
		pkglogger.Any("generation", active.ID()),
		pkglogger.Any("built_resources", stats.Built),
		pkglogger.Any("reused_resources", stats.Reused),
	)
	return nil
}

// Reload 加载、准备并提交一份完整应用候选。
func (c *Coordinator[S]) Reload(ctx context.Context) (Result, error) {
	if ctx == nil {
		return Result{}, ErrNilContext
	}
	if err := c.acquire(ctx); err != nil {
		return Result{}, err
	}
	defer c.release()
	c.mu.Lock()
	if c.diagnostics.State == LifecycleStopped {
		c.mu.Unlock()
		return Result{}, ErrStopped
	}
	if c.diagnostics.State != LifecycleRunning {
		c.mu.Unlock()
		return Result{}, ErrNotRunning
	}
	if c.diagnostics.CleanupRequired {
		c.mu.Unlock()
		return Result{}, fmt.Errorf("application generation reload blocked by cleanup debt")
	}
	previous := c.current
	c.beginAttemptLocked(LifecycleReloading, "load")
	attempt := c.diagnostics.Attempt
	c.mu.Unlock()
	c.options.Logger.Debug("application generation reload load started",
		pkglogger.String("owner", c.Name()),
		pkglogger.String("phase", "load"),
		pkglogger.Any("attempt", attempt),
		pkglogger.Any("generation", previous.ID()),
	)

	snapshot, err := c.loadCandidate(ctx)
	if err != nil {
		wrapped := generationOperationError("load", 0, err)
		c.reject("load", wrapped)
		return Result{}, wrapped
	}
	previousSnapshot := previous.Snapshot()
	changed, err := c.changedSections(previousSnapshot, snapshot)
	if err != nil {
		wrapped := generationOperationError("diff", previous.ID(), err)
		c.reject("diff", wrapped)
		return Result{}, wrapped
	}
	result := Result{
		PreviousGeneration: previous.ID(), CurrentGeneration: previous.ID(),
		PreviousDigest: c.options.Digest(previousSnapshot), CurrentDigest: c.options.Digest(previousSnapshot),
		ChangedSections: append([]string(nil), changed...),
	}
	if c.options.Digest(snapshot) == c.options.Digest(previousSnapshot) {
		c.mu.Lock()
		c.diagnostics.State = LifecycleRunning
		c.diagnostics.Ready = true
		c.diagnostics.Phase = "no-op"
		c.diagnostics.CandidateGeneration = 0
		c.diagnostics.ChangedSections = nil
		c.diagnostics.LastFailurePhase = ""
		c.diagnostics.LastFailureOwner = ""
		c.diagnostics.LastFailureType = ""
		c.diagnostics.Since = time.Now()
		c.mu.Unlock()
		c.options.Logger.Debug("application generation reload unchanged",
			pkglogger.String("owner", c.Name()),
			pkglogger.String("phase", "no-op"),
			pkglogger.Any("attempt", attempt),
			pkglogger.Any("generation", previous.ID()),
		)
		return result, nil
	}

	c.setPhase("prepare", changed)
	c.options.Logger.Debug("application generation reload prepare started",
		pkglogger.String("owner", c.Name()),
		pkglogger.String("phase", "prepare"),
		pkglogger.Any("attempt", attempt),
		pkglogger.Any("changed_sections", changed),
	)
	prepared, err := c.prepare(ctx, snapshot, previous)
	if err != nil {
		return result, c.candidateFailed(ctx, prepared, "prepare", err, false)
	}
	c.setCandidate(prepared.ID())
	active, err := c.commit(ctx, prepared, previous)
	if err != nil {
		return result, c.candidateFailed(ctx, prepared, "commit", err, false)
	}
	stats := resourceStats(active)
	id := active.ID()
	digest, provenance := c.metadata(active.Snapshot())
	c.mu.Lock()
	c.current = active
	c.retiring = previous
	c.diagnostics.RetiringGeneration = previous.ID()
	c.publishLocked(id, digest, provenance, changed, stats)
	c.diagnostics.Phase = "retire"
	c.mu.Unlock()
	result.Applied = true
	result.CurrentGeneration = active.ID()
	result.CurrentDigest = c.options.Digest(snapshot)

	retireCtx, cancelRetire := context.WithTimeout(context.WithoutCancel(ctx), c.options.Timeout)
	err = previous.Retire(retireCtx)
	cancelRetire()
	if err != nil {
		committed := &CommittedCleanupError{Err: generationOperationError("retire", previous.ID(), err)}
		c.mu.Lock()
		c.diagnostics.State = LifecycleDegraded
		c.diagnostics.Ready = false
		c.diagnostics.CleanupRequired = true
		c.diagnostics.LastFailurePhase = "retire"
		c.diagnostics.LastFailureOwner = coordinatorName
		c.diagnostics.LastFailureType = failureType(err)
		c.diagnostics.Phase = "cleanup-debt"
		c.diagnostics.Since = time.Now()
		c.mu.Unlock()
		return result, committed
	}
	c.mu.Lock()
	c.retiring = nil
	c.diagnostics.RetiringGeneration = 0
	c.diagnostics.Phase = "active"
	c.diagnostics.Since = time.Now()
	c.mu.Unlock()
	c.options.Logger.Info("application generation reload completed",
		pkglogger.Any("generation", active.ID()),
		pkglogger.Any("changed_sections", changed),
		pkglogger.Any("built_resources", stats.Built),
		pkglogger.Any("reused_resources", stats.Reused),
	)
	return result, nil
}

// Stop 停止当前代际及 Factory 的进程级 owner。
func (c *Coordinator[S]) Stop(ctx context.Context) error {
	if ctx == nil {
		return ErrNilContext
	}
	ctx, cancel := context.WithTimeout(ctx, c.options.Timeout)
	defer cancel()
	if err := c.acquire(ctx); err != nil {
		return err
	}
	defer c.release()
	c.mu.Lock()
	if c.diagnostics.State == LifecycleStopped {
		c.mu.Unlock()
		return nil
	}
	current := c.current
	retiring := c.retiring
	aborting := c.aborting
	c.diagnostics.State = LifecycleDraining
	c.diagnostics.Ready = false
	c.diagnostics.Phase = "shutdown"
	c.diagnostics.Since = time.Now()
	c.mu.Unlock()
	c.options.Logger.Debug("application generation stopping",
		pkglogger.String("owner", c.Name()),
		pkglogger.String("phase", "shutdown"),
	)
	var joined error
	if aborting != nil {
		joined = aborting.Abort(ctx)
		if joined == nil {
			aborting = nil
		}
	}
	if current != nil {
		if err := current.Stop(ctx); err != nil {
			joined = errors.Join(joined, err)
		} else {
			current = nil
		}
	}
	if retiring != nil {
		if err := retiring.Stop(ctx); err != nil {
			joined = errors.Join(joined, err)
		} else {
			retiring = nil
		}
	}
	if joined == nil {
		if stopper, ok := c.options.Factory.(factoryStopper); ok {
			joined = errors.Join(joined, stopper.Stop(ctx))
		}
	}
	c.mu.Lock()
	c.aborting, c.current, c.retiring = aborting, current, retiring
	if joined != nil {
		c.diagnostics.State = LifecycleFailed
		c.diagnostics.CleanupRequired = true
		c.diagnostics.LastFailurePhase = "shutdown"
		c.diagnostics.LastFailureOwner = coordinatorName
		c.diagnostics.LastFailureType = failureType(joined)
		c.diagnostics.Phase = "shutdown-failed"
	} else {
		c.current = nil
		c.retiring = nil
		c.diagnostics.State = LifecycleStopped
		c.diagnostics.CleanupRequired = false
		c.diagnostics.Phase = "stopped"
	}
	c.diagnostics.Since = time.Now()
	c.mu.Unlock()
	if joined == nil {
		c.options.Logger.Debug("application generation stopped",
			pkglogger.String("owner", c.Name()),
			pkglogger.String("phase", "stopped"),
		)
	}
	return joined
}

// ForceStop 在 Supervisor 的剩余预算内显式强制终结未完成 generation。
func (c *Coordinator[S]) ForceStop(ctx context.Context) error {
	if ctx == nil {
		return ErrNilContext
	}
	ctx, cancel := context.WithTimeout(ctx, c.options.Timeout)
	defer cancel()
	if err := c.acquire(ctx); err != nil {
		return err
	}
	defer c.release()
	c.mu.Lock()
	if c.diagnostics.State == LifecycleStopped {
		c.mu.Unlock()
		return nil
	}
	current := c.current
	retiring := c.retiring
	aborting := c.aborting
	c.diagnostics.State = LifecycleDraining
	c.diagnostics.Ready = false
	c.diagnostics.Phase = "force-stop"
	c.diagnostics.Since = time.Now()
	c.mu.Unlock()
	var joined error
	if aborting != nil {
		joined = aborting.Abort(ctx)
		if joined == nil {
			aborting = nil
		}
	}
	if current != nil {
		if err := forceStop(ctx, current); err != nil {
			joined = errors.Join(joined, err)
		} else {
			current = nil
		}
	}
	if retiring != nil {
		if err := forceStop(ctx, retiring); err != nil {
			joined = errors.Join(joined, err)
		} else {
			retiring = nil
		}
	}
	if joined == nil {
		if stopper, ok := c.options.Factory.(factoryStopper); ok {
			joined = stopper.Stop(ctx)
		}
	}
	c.mu.Lock()
	c.aborting, c.current, c.retiring = aborting, current, retiring
	if joined != nil {
		c.diagnostics.State = LifecycleFailed
		c.diagnostics.CleanupRequired = true
		c.diagnostics.LastFailurePhase = "force-stop"
		c.diagnostics.LastFailureOwner = coordinatorName
		c.diagnostics.LastFailureType = failureType(joined)
		c.diagnostics.Phase = "force-stop-failed"
	} else {
		c.current = nil
		c.retiring = nil
		c.diagnostics.State = LifecycleStopped
		c.diagnostics.CleanupRequired = false
		c.diagnostics.Phase = "stopped"
	}
	c.diagnostics.Since = time.Now()
	c.mu.Unlock()
	return joined
}

// Monitor 把当前 generation 的意外 Serve 退出提升为进程级 runner 失败。
func (c *Coordinator[S]) Monitor(ctx context.Context) error {
	if ctx == nil {
		return ErrNilContext
	}
	source, ok := c.options.Factory.(failureSource)
	if !ok {
		<-ctx.Done()
		return nil
	}
	select {
	case <-ctx.Done():
		return nil
	case err := <-source.Failures():
		if err == nil {
			return fmt.Errorf("application generation failure channel closed")
		}
		return err
	}
}

// Diagnostics 返回完整应用代际的独立诊断快照。
func (c *Coordinator[S]) Diagnostics() Diagnostics {
	if c == nil {
		return Diagnostics{State: LifecycleFailed}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	result := c.diagnostics
	result.ConfigProvenance = append([]string(nil), result.ConfigProvenance...)
	result.ChangedSections = append([]string(nil), result.ChangedSections...)
	result.ResourceReused = append([]string(nil), result.ResourceReused...)
	result.ResourceBuilt = append([]string(nil), result.ResourceBuilt...)
	return result
}

func (c *Coordinator[S]) acquire(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, c.options.Timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case c.operation <- struct{}{}:
		if err := ctx.Err(); err != nil {
			c.release()
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Coordinator[S]) release() { <-c.operation }

func (c *Coordinator[S]) loadCandidate(ctx context.Context) (S, error) {
	operationCtx, cancel := context.WithTimeout(ctx, c.options.Timeout)
	defer cancel()
	return c.options.Load(operationCtx)
}

func (c *Coordinator[S]) changedSections(previous, next S) ([]string, error) {
	if c.options.ChangedSections == nil {
		return nil, nil
	}
	return c.options.ChangedSections(previous, next)
}

func (c *Coordinator[S]) prepare(ctx context.Context, snapshot S, previous ActiveGeneration[S]) (PreparedGeneration[S], error) {
	operationCtx, cancel := context.WithTimeout(ctx, c.options.Timeout)
	defer cancel()
	prepared, err := c.options.Factory.Prepare(operationCtx, snapshot, previous)
	if isNilInterface(prepared) {
		if err == nil {
			err = fmt.Errorf("generation factory returned no candidate")
		}
		return nil, err
	}
	return prepared, err
}

func (c *Coordinator[S]) commit(ctx context.Context, prepared PreparedGeneration[S], previous ActiveGeneration[S]) (ActiveGeneration[S], error) {
	operationCtx, cancel := context.WithTimeout(ctx, c.options.Timeout)
	defer cancel()
	if err := operationCtx.Err(); err != nil {
		return nil, err
	}
	active, err := prepared.Commit(operationCtx, previous)
	if err == nil && isNilInterface(active) {
		return nil, fmt.Errorf("generation candidate returned no active generation")
	}
	return active, err
}

func (c *Coordinator[S]) abortPrepared(ctx context.Context, prepared PreparedGeneration[S]) error {
	if prepared == nil {
		return nil
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.options.Timeout)
	defer cancel()
	return prepared.Abort(cleanupCtx)
}

func (c *Coordinator[S]) candidateFailed(ctx context.Context, prepared PreparedGeneration[S], phase string, cause error, starting bool) error {
	var id uint64
	if prepared != nil {
		id = prepared.ID()
	}
	abortErr := c.abortPrepared(ctx, prepared)
	if abortErr != nil {
		operationErr := generationOperationError(phase, id, errors.Join(cause, abortErr))
		cleanupErr := &CandidateCleanupError{Err: operationErr}
		c.mu.Lock()
		c.aborting = prepared
		c.diagnostics.CleanupRequired = true
		c.failLocked(LifecycleDegraded, phase, cleanupErr)
		c.mu.Unlock()
		return cleanupErr
	}
	operationErr := generationOperationError(phase, id, cause)
	if starting {
		c.fail(LifecycleFailed, phase, operationErr)
	} else {
		c.reject(phase, operationErr)
	}
	return operationErr
}

func forceStop[S any](ctx context.Context, generation ActiveGeneration[S]) error {
	if stopper, ok := generation.(forceStopper); ok {
		return stopper.ForceStop(ctx)
	}
	return fmt.Errorf("generation %d: %w", generation.ID(), ErrForceStopUnavailable)
}

func resourceStats[S any](generation ActiveGeneration[S]) ResourceStats {
	if reporter, ok := generation.(resourceReporter); ok {
		return reporter.ResourceStats()
	}
	return ResourceStats{}
}

func isNilInterface(value any) bool {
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

func (c *Coordinator[S]) beginAttemptLocked(state State, phase string) {
	c.diagnostics.Attempt++
	c.diagnostics.State = state
	c.diagnostics.Ready = state == LifecycleReloading
	c.diagnostics.Phase = phase
	c.diagnostics.Since = time.Now()
}

func (c *Coordinator[S]) metadata(snapshot S) (string, []string) {
	digest := c.options.Digest(snapshot)
	if c.options.Provenance == nil {
		return digest, nil
	}
	return digest, append([]string(nil), c.options.Provenance(snapshot)...)
}

func (c *Coordinator[S]) publishLocked(id uint64, digest string, provenance, changed []string, stats ResourceStats) {
	c.diagnostics.State = LifecycleRunning
	c.diagnostics.Ready = true
	c.diagnostics.CurrentGeneration = id
	c.diagnostics.CandidateGeneration = 0
	c.diagnostics.ConfigDigest = digest
	c.diagnostics.ConfigProvenance = provenance
	c.diagnostics.ChangedSections = append([]string(nil), changed...)
	c.diagnostics.ResourceReused = append([]string(nil), stats.Reused...)
	c.diagnostics.ResourceBuilt = append([]string(nil), stats.Built...)
	c.diagnostics.CleanupRequired = false
	c.diagnostics.LastFailurePhase = ""
	c.diagnostics.LastFailureOwner = ""
	c.diagnostics.LastFailureType = ""
	c.diagnostics.Phase = "active"
	c.diagnostics.Since = time.Now()
}

func (c *Coordinator[S]) setCandidate(id uint64) {
	c.mu.Lock()
	c.diagnostics.CandidateGeneration = id
	c.mu.Unlock()
}

func (c *Coordinator[S]) setPhase(phase string, changed []string) {
	c.mu.Lock()
	c.diagnostics.Phase = phase
	c.diagnostics.ChangedSections = append([]string(nil), changed...)
	c.diagnostics.Since = time.Now()
	c.mu.Unlock()
}

func (c *Coordinator[S]) reject(phase string, err error) {
	reason := phase
	if c.options.RejectionReason != nil {
		if specific := c.options.RejectionReason(err); specific != "" {
			reason = specific
		}
	}
	c.mu.Lock()
	c.diagnostics.State = LifecycleRunning
	c.diagnostics.Ready = true
	c.diagnostics.Phase = "rejected:" + phase
	c.diagnostics.LastRejectionReason = reason
	c.diagnostics.CandidateGeneration = 0
	c.diagnostics.LastFailurePhase = phase
	c.diagnostics.LastFailureOwner = coordinatorName
	c.diagnostics.LastFailureType = failureType(err)
	c.diagnostics.Since = time.Now()
	c.mu.Unlock()
}

func (c *Coordinator[S]) fail(state State, phase string, err error) {
	c.mu.Lock()
	c.failLocked(state, phase, err)
	c.mu.Unlock()
}

func (c *Coordinator[S]) failLocked(state State, phase string, err error) {
	c.diagnostics.State = state
	c.diagnostics.Ready = false
	c.diagnostics.Phase = phase
	c.diagnostics.CandidateGeneration = 0
	c.diagnostics.LastFailurePhase = phase
	c.diagnostics.LastFailureOwner = coordinatorName
	c.diagnostics.LastFailureType = failureType(err)
	c.diagnostics.Since = time.Now()
}

// failureType 在错误链合并后仍让运维区分排空超时、主动取消和其它故障。
func failureType(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "context_deadline_exceeded"
	case errors.Is(err, context.Canceled):
		return "context_canceled"
	default:
		return fmt.Sprintf("%T", err)
	}
}

func generationOperationError(phase string, generation uint64, err error) error {
	if err == nil {
		return nil
	}
	return &GenerationOperationError{
		Phase: phase, Owner: coordinatorName, Generation: generation, Err: err,
	}
}

var _ interface {
	Name() string
	Start(context.Context) error
	Stop(context.Context) error
	ForceStop(context.Context) error
} = (*Coordinator[struct{}])(nil)

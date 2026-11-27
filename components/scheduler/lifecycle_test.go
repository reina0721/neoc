package scheduler

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pkgclock "github.com/rin721/go-scaffold-template/pkg/clock"
	"github.com/rin721/go-scaffold-template/pkg/coordination"
	"github.com/rin721/go-scaffold-template/pkg/logger"
	pkgschedule "github.com/rin721/go-scaffold-template/pkg/schedule"
)

func TestPrepareClosesPartialEngineAndKeepsBothErrors(t *testing.T) {
	validationErr := errors.New("trigger validation failed")
	closeErr := errors.New("trigger shutdown failed")
	engine := newFakeEngine()
	engine.validateErr = validationErr
	engine.shutdownHook = func(context.Context) error { return closeErr }
	binding := fixedDelayBinding(t, "local.validation", pkgschedule.Local(), func(context.Context) error { return nil })
	runtime, err := Prepare(t.Context(), testConfig(), localTestDependencies(engine, binding))
	if runtime != nil || !errors.Is(err, validationErr) || !errors.Is(err, closeErr) || engine.shutdownCalls.Load() != 1 {
		t.Fatalf("Prepare() = %v, %v, shutdown calls=%d", runtime != nil, err, engine.shutdownCalls.Load())
	}
}

func TestPrepareRequiresCoordinationOnlyForEnabledDistributedTasks(t *testing.T) {
	distributed, err := pkgschedule.DistributedSingleton(true, pkgschedule.UnavailableSkip)
	if err != nil {
		t.Fatal(err)
	}
	run := func(context.Context) error { return nil }
	engine := newFakeEngine()
	local := fixedDelayBinding(t, "local.works", pkgschedule.Local(), run)
	remote := fixedDelayBinding(t, "remote.requires-manager", distributed, run)
	for _, tc := range []struct {
		name    string
		binding pkgschedule.Binding
		enabled bool
		want    error
	}{
		{name: "local", binding: local, enabled: true},
		{name: "disabled distributed", binding: remote},
		{name: "enabled distributed", binding: remote, enabled: true, want: ErrMissingCoordination},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.Enabled = tc.enabled
			dependencies := localTestDependencies(engine, tc.binding)
			var allocations int
			dependencies.engineFactory = func(Config) (triggerEngine, error) {
				allocations++
				return newFakeEngine(), nil
			}
			runtime, err := Prepare(t.Context(), cfg, dependencies)
			if tc.want != nil {
				if runtime != nil || !errors.Is(err, tc.want) || allocations != 0 {
					t.Fatalf("Prepare() = %v, %v, allocations=%d", runtime != nil, err, allocations)
				}
				return
			}
			if err != nil {
				t.Fatalf("Prepare() error = %v", err)
			}
			defer stopTestResource(t, runtime)
			if diagnostics, err := runtime.Diagnostics(t.Context()); err != nil || diagnostics.Generation != 0 {
				t.Fatalf("Diagnostics() = %+v, %v", diagnostics, err)
			}
		})
	}
}

func TestStopCannotOverlapActivationAndOnlyShutsDownOnce(t *testing.T) {
	engine := newFakeEngine()
	engineStarted := make(chan struct{})
	allowStart := make(chan struct{})
	var release sync.Once
	defer release.Do(func() { close(allowStart) })
	engine.startHook = func() {
		close(engineStarted)
		<-allowStart
	}
	cfg := testConfig()
	cfg.ShutdownTimeout = 20 * time.Millisecond
	runtime, err := Prepare(t.Context(), cfg, localTestDependencies(engine))
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	activateDone := make(chan error, 1)
	go func() { activateDone <- runtime.Activate(t.Context(), nil) }()
	select {
	case <-engineStarted:
	case <-time.After(time.Second):
		t.Fatal("activation did not reach engine")
	}
	if err := runtime.Stop(t.Context()); !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, ErrStopPending) || engine.shutdownCalls.Load() != 0 {
		t.Fatalf("Stop() during activation error = %v, shutdown calls=%d", err, engine.shutdownCalls.Load())
	}
	select {
	case <-runtime.stopDone:
		t.Fatal("terminal result was published while activation still owned the engine")
	case <-time.After(cfg.ShutdownTimeout):
	}
	release.Do(func() { close(allowStart) })
	select {
	case err := <-activateDone:
		if err != nil {
			t.Fatalf("Activate() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("activation did not finish")
	}
	waitForStopResult(t, runtime)
	for range 2 {
		if err := runtime.Stop(t.Context()); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
	}
	if err := runtime.Activate(t.Context(), nil); !errors.Is(err, ErrStopped) || engine.shutdownCalls.Load() != 1 {
		t.Fatalf("Activate() after Stop() error = %v, shutdown calls=%d", err, engine.shutdownCalls.Load())
	}
}

func TestConcurrentStopSharesTerminalErrorAndHonorsWaiterBudget(t *testing.T) {
	engine := newFakeEngine()
	closeErr := errors.New("engine shutdown failed")
	shutdownStarted := make(chan struct{})
	allowShutdown := make(chan struct{})
	var release sync.Once
	defer release.Do(func() { close(allowShutdown) })
	engine.shutdownHook = func(ctx context.Context) error {
		close(shutdownStarted)
		select {
		case <-allowShutdown:
			return closeErr
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	runtime, err := Prepare(t.Context(), testConfig(), localTestDependencies(engine))
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	first := make(chan error, 1)
	go func() { first <- runtime.Stop(t.Context()) }()
	select {
	case <-shutdownStarted:
	case <-time.After(time.Second):
		t.Fatal("prepared engine did not begin shutdown")
	}
	waiterCtx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := runtime.Stop(waiterCtx); !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, ErrStopPending) {
		t.Fatalf("concurrent Stop() error = %v, want pending with waiter deadline", err)
	}
	second := make(chan error, 1)
	go func() { second <- runtime.Stop(t.Context()) }()
	release.Do(func() { close(allowShutdown) })
	select {
	case firstErr := <-first:
		select {
		case secondErr := <-second:
			if !errors.Is(firstErr, closeErr) || firstErr != secondErr || runtime.Stop(t.Context()) != firstErr || engine.shutdownCalls.Load() != 1 {
				t.Fatalf("Stop() errors = %v, %v, shutdown calls=%d", firstErr, secondErr, engine.shutdownCalls.Load())
			}
		case <-time.After(time.Second):
			t.Fatal("concurrent Stop() did not see terminal result")
		}
	case <-time.After(time.Second):
		t.Fatal("first Stop() did not complete")
	}
}

func TestStopAppliesConfiguredBudgetToEngineShutdown(t *testing.T) {
	engine := newFakeEngine()
	engine.shutdownHook = func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}
	cfg := testConfig()
	cfg.ShutdownTimeout = 20 * time.Millisecond
	runtime, err := Prepare(t.Context(), cfg, localTestDependencies(engine))
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	if err := runtime.Stop(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first Stop() error = %v, want configured deadline", err)
	}
	waitForStopResult(t, runtime)
	if err := runtime.Stop(t.Context()); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrStopPending) || runtime.Stop(t.Context()) != err || engine.shutdownCalls.Load() != 1 {
		t.Fatalf("terminal Stop() error = %v, shutdown calls=%d", err, engine.shutdownCalls.Load())
	}
}

func TestFirstStopTimeoutDoesNotBecomeTerminalResult(t *testing.T) {
	engine := newFakeEngine()
	allowShutdown := make(chan struct{})
	var release sync.Once
	defer release.Do(func() { close(allowShutdown) })
	engine.shutdownHook = func(ctx context.Context) error {
		select {
		case <-allowShutdown:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	runtime, err := Prepare(t.Context(), testConfig(), localTestDependencies(engine))
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	firstCtx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := runtime.Stop(firstCtx); !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, ErrStopPending) {
		t.Fatalf("first Stop() error = %v, want pending with waiter deadline", err)
	}
	release.Do(func() { close(allowShutdown) })
	if err := runtime.Stop(t.Context()); err != nil || engine.shutdownCalls.Load() != 1 {
		t.Fatalf("second Stop() error = %v, shutdown calls=%d", err, engine.shutdownCalls.Load())
	}
}

func TestFailedLeaderInstallOrReplaceReleasesLeaseExactlyOnce(t *testing.T) {
	for _, replace := range []bool{false, true} {
		name := "install"
		if replace {
			name = "replace"
		}
		t.Run(name, func(t *testing.T) {
			taskErr := errors.New("gocron registration failed")
			leaseErr := errors.New("coordination release failed")
			lease := &countedLease{releaseErr: leaseErr}
			manager := &countedManager{lease: lease}
			engine := newFakeEngine()
			if replace {
				engine.removeErr = taskErr
			} else {
				engine.addErr = taskErr
				manager.available.Store(true)
			}
			policy, err := pkgschedule.DistributedSingleton(false, pkgschedule.UnavailableLocal)
			if err != nil {
				t.Fatal(err)
			}
			binding := fixedDelayBinding(t, "leased.failure", policy, func(context.Context) error { return nil })
			failures := make(chan error, 1)
			dependencies := localTestDependencies(engine, binding)
			dependencies.ApplicationName = "tests"
			dependencies.Coordination = manager
			dependencies.ReportFailure = func(err error) { failures <- err }
			runtime, err := Prepare(t.Context(), testConfig(), dependencies)
			if err != nil {
				t.Fatalf("Prepare() error = %v", err)
			}
			defer stopTestResource(t, runtime)
			if err := runtime.Activate(t.Context(), nil); err != nil {
				t.Fatalf("Activate() error = %v", err)
			}
			if replace {
				waitTaskState(t, runtime, binding.ID(), pkgschedule.StateWeakened)
				manager.available.Store(true)
			}
			select {
			case err := <-failures:
				if !errors.Is(err, taskErr) || !errors.Is(err, leaseErr) || lease.releases.Load() != 1 || !lease.hadLiveDeadline.Load() {
					t.Fatalf("failure = %v, releases=%d, bounded cleanup=%v", err, lease.releases.Load(), lease.hadLiveDeadline.Load())
				}
			case <-time.After(time.Second):
				t.Fatal("scheduler did not report registration failure")
			}
		})
	}
}

func TestStopReleasesLateLeaseWithoutRegisteringTask(t *testing.T) {
	acquiring := make(chan struct{})
	lease := &countedLease{}
	manager := managerFunc(func(ctx context.Context, _ coordination.Key, _ coordination.LeaseOptions) (coordination.Lease, error) {
		close(acquiring)
		// 模拟服务端完成获取与本地取消同时发生。
		<-ctx.Done()
		return lease, nil
	})
	engine := newFakeEngine()
	policy, err := pkgschedule.DistributedSingleton(true, pkgschedule.UnavailablePause)
	if err != nil {
		t.Fatal(err)
	}
	binding := fixedDelayBinding(t, "leased.late", policy, func(context.Context) error { return nil })
	dependencies := localTestDependencies(engine, binding)
	dependencies.ApplicationName = "tests"
	dependencies.Coordination = manager
	cfg := testConfig()
	cfg.Coordination.AcquireTimeout = 2 * time.Second
	cfg.Coordination.LeaseTTL = 3 * time.Second
	runtime, err := Prepare(t.Context(), cfg, dependencies)
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	defer stopTestResource(t, runtime)
	if err := runtime.Activate(t.Context(), nil); err != nil {
		t.Fatalf("Activate() error = %v", err)
	}
	select {
	case <-acquiring:
	case <-time.After(time.Second):
		t.Fatal("scheduler did not request a lease")
	}
	if err := runtime.Stop(t.Context()); err != nil || engine.jobCount() != 0 || lease.releases.Load() != 1 || !lease.hadLiveDeadline.Load() {
		t.Fatalf("Stop() error = %v, jobs=%d, releases=%d, bounded cleanup=%v", err, engine.jobCount(), lease.releases.Load(), lease.hadLiveDeadline.Load())
	}
}

func TestRenewDeadlineAndAdmissionFitRemainingLeaseWindow(t *testing.T) {
	engine := newFakeEngine()
	acquired := make(chan time.Time, 1)
	renewDeadline := make(chan time.Time, 1)
	renewExpired := make(chan struct{})
	allowRenewExit := make(chan struct{})
	var release sync.Once
	defer release.Do(func() { close(allowRenewExit) })
	lease := &countedLease{renewHook: func(ctx context.Context) error {
		deadline, _ := ctx.Deadline()
		renewDeadline <- deadline
		<-ctx.Done()
		close(renewExpired)
		// 模拟收到取消后尚需完成部分清理的协调后端。
		<-allowRenewExit
		return ctx.Err()
	}}
	var leaseOffered atomic.Bool
	manager := managerFunc(func(_ context.Context, _ coordination.Key, _ coordination.LeaseOptions) (coordination.Lease, error) {
		if !leaseOffered.CompareAndSwap(false, true) {
			return nil, coordination.ErrNotAcquired
		}
		acquired <- time.Now()
		return lease, nil
	})
	policy, err := pkgschedule.DistributedSingleton(true, pkgschedule.UnavailablePause)
	if err != nil {
		t.Fatal(err)
	}
	var runs atomic.Int32
	binding := fixedDelayBinding(t, "leased.expiry", policy, func(context.Context) error {
		runs.Add(1)
		return nil
	})
	dependencies := localTestDependencies(engine, binding)
	dependencies.ApplicationName = "tests"
	dependencies.Coordination = manager
	cfg := testConfig()
	cfg.Coordination.LeaseTTL = 300 * time.Millisecond
	cfg.Coordination.RenewInterval = 100 * time.Millisecond
	cfg.Coordination.AcquireTimeout = 299 * time.Millisecond
	runtime, err := Prepare(t.Context(), cfg, dependencies)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stopTestResource(t, runtime) })
	if err := runtime.Activate(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	waitTaskState(t, runtime, binding.ID(), pkgschedule.StateLeader)
	if err := engine.trigger(binding.ID()); err != nil || runs.Load() != 1 {
		t.Fatalf("trigger while holding lease = %v, runs=%d", err, runs.Load())
	}
	select {
	case deadline := <-renewDeadline:
		if acquiredAt := <-acquired; deadline.After(acquiredAt.Add(cfg.Coordination.LeaseTTL)) {
			t.Fatalf("renew deadline %s exceeds first lease window from %s", deadline, acquiredAt)
		}
	case <-time.After(time.Second):
		t.Fatal("renewal did not start")
	}
	select {
	case <-renewExpired:
	case <-time.After(time.Second):
		t.Fatal("renewal did not reach the expiry window")
	}
	if err := engine.trigger(binding.ID()); err != nil || runs.Load() != 1 {
		t.Fatalf("trigger after expiry = %v, runs=%d", err, runs.Load())
	}
	release.Do(func() { close(allowRenewExit) })
	if err := runtime.Stop(t.Context()); err != nil || lease.releases.Load() != 1 {
		t.Fatalf("Stop() error = %v, lease releases=%d", err, lease.releases.Load())
	}
}

func TestStopReturnsPendingWhileBorrowedLeaseIsBeingReleased(t *testing.T) {
	releasing := make(chan struct{})
	allowRelease := make(chan struct{})
	var release sync.Once
	defer release.Do(func() { close(allowRelease) })
	lease := &countedLease{releaseHook: func(ctx context.Context) error {
		close(releasing)
		select {
		case <-allowRelease:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	manager := &countedManager{lease: lease}
	manager.available.Store(true)
	engine := newFakeEngine()
	policy, err := pkgschedule.DistributedSingleton(true, pkgschedule.UnavailablePause)
	if err != nil {
		t.Fatal(err)
	}
	binding := fixedDelayBinding(t, "leased.draining", policy, func(context.Context) error { return nil })
	dependencies := localTestDependencies(engine, binding)
	dependencies.ApplicationName = "tests"
	dependencies.Coordination = manager
	cfg := testConfig()
	cfg.Coordination.LeaseTTL = 2 * time.Second
	cfg.Coordination.AcquireTimeout = time.Second
	runtime, err := Prepare(t.Context(), cfg, dependencies)
	if err != nil {
		t.Fatal(err)
	}
	if err := runtime.Activate(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	waitTaskState(t, runtime, binding.ID(), pkgschedule.StateLeader)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first := make(chan error, 1)
	go func() { first <- runtime.Stop(ctx) }()
	select {
	case <-releasing:
	case <-time.After(time.Second):
		t.Fatal("borrowed lease release did not start")
	}
	cancel()
	if err := <-first; !errors.Is(err, ErrStopPending) || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Stop() error = %v, want pending with waiter cancellation", err)
	}
	select {
	case <-runtime.stopDone:
		t.Fatal("terminal result was published while the lease release was in flight")
	default:
	}
	release.Do(func() { close(allowRelease) })
	if err := runtime.Stop(t.Context()); err != nil || lease.releases.Load() != 1 || engine.shutdownCalls.Load() != 1 {
		t.Fatalf("settled Stop() error = %v, lease releases=%d, shutdown calls=%d", err, lease.releases.Load(), engine.shutdownCalls.Load())
	}
}

func TestStopReturnsPendingUntilAdmittedWorkFinishes(t *testing.T) {
	engine := newFakeEngine()
	workStarted := make(chan struct{})
	allowWorkExit := make(chan struct{})
	var release sync.Once
	defer release.Do(func() { close(allowWorkExit) })
	binding := fixedDelayBinding(t, "local.draining", pkgschedule.Local(), func(ctx context.Context) error {
		close(workStarted)
		<-ctx.Done()
		<-allowWorkExit
		return ctx.Err()
	})
	runtime, err := Prepare(t.Context(), testConfig(), localTestDependencies(engine, binding))
	if err != nil {
		t.Fatal(err)
	}
	if err := runtime.Activate(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	work := make(chan error, 1)
	go func() { work <- engine.trigger(binding.ID()) }()
	select {
	case <-workStarted:
	case <-time.After(time.Second):
		t.Fatal("task did not start")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := runtime.Stop(ctx); !errors.Is(err, ErrStopPending) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first Stop() error = %v, want pending with waiter deadline", err)
	}
	release.Do(func() { close(allowWorkExit) })
	if err := <-work; !errors.Is(err, context.Canceled) {
		t.Fatalf("admitted work error = %v, want cancellation", err)
	}
	if err := runtime.Stop(t.Context()); err != nil || engine.shutdownCalls.Load() != 1 {
		t.Fatalf("settled Stop() error = %v, shutdown calls=%d", err, engine.shutdownCalls.Load())
	}
}

func waitForStopResult(t *testing.T, runtime *Runtime) {
	t.Helper()
	select {
	case <-runtime.stopDone:
	case <-time.After(time.Second):
		t.Fatal("physical scheduler stop did not finish")
	}
}

func localTestDependencies(engine *fakeEngine, bindings ...pkgschedule.Binding) Dependencies {
	return Dependencies{
		Clock: pkgclock.System(), Logger: logger.Noop(), Execution: &recordingExecutor{},
		Telemetry: &recordingTelemetry{}, Bindings: bindings, ReportFailure: func(error) {},
		engineFactory: func(Config) (triggerEngine, error) { return engine, nil },
	}
}

type countedManager struct {
	available atomic.Bool
	lease     *countedLease
}

type managerFunc func(context.Context, coordination.Key, coordination.LeaseOptions) (coordination.Lease, error)

func (f managerFunc) Acquire(ctx context.Context, key coordination.Key, options coordination.LeaseOptions) (coordination.Lease, error) {
	return f(ctx, key, options)
}

func (m *countedManager) Acquire(ctx context.Context, _ coordination.Key, _ coordination.LeaseOptions) (coordination.Lease, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !m.available.Load() {
		return nil, coordination.ErrUnavailable
	}
	return m.lease, nil
}

type countedLease struct {
	releases        atomic.Int32
	hadLiveDeadline atomic.Bool
	releaseErr      error
	releaseHook     func(context.Context) error
	renewHook       func(context.Context) error
}

func (l *countedLease) Renew(ctx context.Context, _ coordination.LeaseOptions) error {
	if l.renewHook != nil {
		return l.renewHook(ctx)
	}
	return nil
}

func (l *countedLease) Release(ctx context.Context) error {
	_, bounded := ctx.Deadline()
	l.hadLiveDeadline.Store(bounded && ctx.Err() == nil)
	l.releases.Add(1)
	if l.releaseHook != nil {
		return l.releaseHook(ctx)
	}
	return l.releaseErr
}

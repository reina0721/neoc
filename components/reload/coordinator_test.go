package reload

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	pkglogger "github.com/rin721/go-scaffold-template/pkg/logger"
)

type testGenerationFactory struct {
	mu         sync.Mutex
	nextID     uint64
	prepareErr error
	prepared   []*testGeneration
	stopCalls  int
	onPrepare  func(*testGeneration)
}

func (f *testGenerationFactory) Prepare(
	_ context.Context,
	snapshot string,
	_ ActiveGeneration[string],
) (PreparedGeneration[string], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.prepareErr != nil {
		return nil, f.prepareErr
	}
	f.nextID++
	generation := &testGeneration{id: f.nextID, snapshot: snapshot}
	if f.onPrepare != nil {
		f.onPrepare(generation)
	}
	f.prepared = append(f.prepared, generation)
	return generation, nil
}

func (f *testGenerationFactory) Stop(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopCalls++
	return nil
}

func (f *testGenerationFactory) generation(index int) *testGeneration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.prepared[index]
}

func (f *testGenerationFactory) preparedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.prepared)
}

type testGeneration struct {
	mu             sync.Mutex
	id             uint64
	snapshot       string
	retireErr      error
	stopErr        error
	commitErr      error
	abortErr       error
	retireCalls    int
	stopCalls      int
	forceStopCalls int
	abortCalls     int
}

func (g *testGeneration) ID() uint64       { return g.id }
func (g *testGeneration) Snapshot() string { return g.snapshot }

func (*testGeneration) ResourceStats() ResourceStats {
	return ResourceStats{Built: []string{"test"}}
}

func (g *testGeneration) Commit(context.Context, ActiveGeneration[string]) (ActiveGeneration[string], error) {
	if g.commitErr != nil {
		return nil, g.commitErr
	}
	return g, nil
}

func (g *testGeneration) Abort(context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.abortCalls++
	return g.abortErr
}

func (g *testGeneration) Retire(context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.retireCalls++
	return g.retireErr
}

func (g *testGeneration) Stop(context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.stopCalls++
	return g.stopErr
}

func (g *testGeneration) ForceStop(context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.forceStopCalls++
	return nil
}

func TestCoordinatorRejectsTypedNilDependencies(t *testing.T) {
	options := Options[string]{
		Load:    func(context.Context) (string, error) { return "v1", nil },
		Digest:  func(snapshot string) string { return snapshot },
		Factory: &testGenerationFactory{},
		Logger:  pkglogger.Noop(),
	}
	var missingFactory *testGenerationFactory
	options.Factory = missingFactory
	if coordinator, err := New(options); coordinator != nil || err == nil {
		t.Fatalf("New(typed nil factory) = %#v, %v", coordinator, err)
	}
	var missingLogger *struct{ pkglogger.Logger }
	options.Factory = &testGenerationFactory{}
	options.Logger = missingLogger
	if coordinator, err := New(options); coordinator != nil || err == nil {
		t.Fatalf("New(typed nil logger) = %#v, %v", coordinator, err)
	}
}

func TestGenerationCoordinatorNoOpDoesNotPrepare(t *testing.T) {
	coordinator, _, factory := newTestGenerationCoordinator(t)
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	result, err := coordinator.Reload(t.Context())
	if err != nil {
		t.Fatalf("Reload() error = %v", err)
	}
	if result.Applied || factory.preparedCount() != 1 {
		t.Fatalf("no-op result = %+v, prepared = %d", result, factory.preparedCount())
	}
	if diagnostics := coordinator.Diagnostics(); diagnostics.Phase != "no-op" || !diagnostics.Ready {
		t.Fatalf("Diagnostics() = %+v", diagnostics)
	}
}

func TestGenerationCoordinatorLogsLifecycleMilestones(t *testing.T) {
	log := pkglogger.NewTestLogger()
	coordinator, _, _ := newTestGenerationCoordinatorWithLogging(t, log)
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if _, err := coordinator.Reload(t.Context()); err != nil {
		t.Fatalf("Reload() error = %v", err)
	}
	if err := coordinator.Stop(t.Context()); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	entries := log.Entries()
	want := []struct{ level, message string }{
		{"debug", "application generation load started"},
		{"debug", "application generation prepare started"},
		{"debug", "application generation candidate ready"},
		{"debug", "application generation committed"},
		{"info", "application generation started"},
		{"debug", "application generation reload load started"},
		{"debug", "application generation reload unchanged"},
		{"debug", "application generation stopping"},
		{"debug", "application generation stopped"},
	}
	if len(entries) != len(want) {
		t.Fatalf("entries = %#v", entries)
	}
	for index := range want {
		if entries[index].Level != want[index].level || entries[index].Message != want[index].message {
			t.Fatalf("entry %d = %#v, want %#v", index, entries[index], want[index])
		}
	}
}

func TestGenerationCoordinatorLogsSuccessfulReload(t *testing.T) {
	log := pkglogger.NewTestLogger()
	coordinator, source, _ := newTestGenerationCoordinatorWithLogging(t, log)
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() {
		if err := coordinator.Stop(context.Background()); err != nil {
			t.Errorf("Stop() error = %v", err)
		}
	})
	*source = "v2"
	result, err := coordinator.Reload(t.Context())
	if err != nil || !result.Applied {
		t.Fatalf("Reload() = %#v, %v", result, err)
	}
	entries := log.Entries()
	if len(entries) == 0 || entries[len(entries)-1].Level != "info" || entries[len(entries)-1].Message != "application generation reload completed" {
		t.Fatalf("entries = %#v", entries)
	}
}

func TestGenerationCoordinatorPrepareFailurePreservesCurrent(t *testing.T) {
	coordinator, source, factory := newTestGenerationCoordinator(t)
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	factory.prepareErr = errors.New("candidate is not ready")
	*source = "v2"
	if _, err := coordinator.Reload(t.Context()); err == nil {
		t.Fatal("Reload() error = nil, want prepare failure")
	} else {
		var operationErr *GenerationOperationError
		if !errors.As(err, &operationErr) || operationErr.Phase != "prepare" || operationErr.Owner != "application-generation" || !errors.Is(err, factory.prepareErr) {
			t.Fatalf("Reload() error = %#v", err)
		}
	}
	diagnostics := coordinator.Diagnostics()
	if diagnostics.CurrentGeneration != 1 || diagnostics.ConfigDigest != factory.generation(0).snapshot {
		t.Fatalf("Diagnostics() changed active generation: %+v", diagnostics)
	}
	if diagnostics.State != LifecycleRunning || !diagnostics.Ready || diagnostics.Phase != "rejected:prepare" {
		t.Fatalf("Diagnostics() = %+v", diagnostics)
	}
}

func TestGenerationCoordinatorRetireFailureCreatesCleanupDebt(t *testing.T) {
	coordinator, source, factory := newTestGenerationCoordinator(t)
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	oldGeneration := factory.generation(0)
	oldGeneration.retireErr = errors.New("old requests did not drain")
	*source = "v2"
	result, err := coordinator.Reload(t.Context())
	var cleanupErr *CommittedCleanupError
	if !errors.As(err, &cleanupErr) {
		t.Fatalf("Reload() error = %v, want CommittedCleanupError", err)
	}
	if !result.Applied || result.CurrentGeneration != 2 {
		t.Fatalf("Reload() result = %+v", result)
	}
	diagnostics := coordinator.Diagnostics()
	if diagnostics.State != LifecycleDegraded || diagnostics.Ready || !diagnostics.CleanupRequired || diagnostics.RetiringGeneration != 1 ||
		diagnostics.LastFailurePhase != "retire" || diagnostics.LastFailureOwner != "application-generation" {
		t.Fatalf("Diagnostics() = %+v", diagnostics)
	}
	if _, err := coordinator.Reload(t.Context()); err == nil {
		t.Fatal("second Reload() error = nil, want cleanup-debt rejection")
	}
	if factory.preparedCount() != 2 {
		t.Fatalf("prepared generations = %d, want 2", factory.preparedCount())
	}
}

func TestGenerationCoordinatorForceStopFinishesFailedShutdown(t *testing.T) {
	coordinator, _, factory := newTestGenerationCoordinator(t)
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	generation := factory.generation(0)
	generation.stopErr = errors.New("graceful shutdown timed out")
	if err := coordinator.Stop(t.Context()); err == nil {
		t.Fatal("Stop() error = nil, want graceful shutdown failure")
	}
	if err := coordinator.ForceStop(t.Context()); err != nil {
		t.Fatalf("ForceStop() error = %v", err)
	}
	if generation.stopCalls != 1 || generation.forceStopCalls != 1 || factory.stopCalls != 1 {
		t.Fatalf("shutdown calls: stop=%d force=%d factory=%d", generation.stopCalls, generation.forceStopCalls, factory.stopCalls)
	}
	if diagnostics := coordinator.Diagnostics(); diagnostics.State != LifecycleStopped || diagnostics.CleanupRequired {
		t.Fatalf("Diagnostics() = %+v", diagnostics)
	}
}

func TestGenerationCoordinatorFailedRollbackKeepsCandidateForShutdown(t *testing.T) {
	coordinator, source, factory := newTestGenerationCoordinator(t)
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	commitErr := errors.New("publish failed")
	abortErr := errors.New("rollback failed")
	factory.onPrepare = func(candidate *testGeneration) {
		candidate.commitErr = commitErr
		candidate.abortErr = abortErr
	}
	*source = "v2"
	result, err := coordinator.Reload(t.Context())
	var cleanupErr *CandidateCleanupError
	if result.Applied || !errors.As(err, &cleanupErr) || !errors.Is(err, commitErr) || !errors.Is(err, abortErr) {
		t.Fatalf("Reload() = %#v, %v", result, err)
	}
	old := factory.generation(0)
	candidate := factory.generation(1)
	if status := coordinator.Diagnostics(); status.Ready || !status.CleanupRequired || status.CurrentGeneration != old.ID() || old.retireCalls != 0 {
		t.Fatalf("Diagnostics() = %#v, retire calls = %d", status, old.retireCalls)
	}
	if _, err := coordinator.Reload(t.Context()); err == nil {
		t.Fatal("Reload() accepted a new candidate before cleanup")
	}
	candidate.abortErr = nil
	if err := coordinator.Stop(t.Context()); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if candidate.abortCalls != 2 || old.stopCalls != 1 || factory.stopCalls != 1 {
		t.Fatalf("shutdown calls: candidate=%d old=%d factory=%d", candidate.abortCalls, old.stopCalls, factory.stopCalls)
	}
}

func TestGenerationCoordinatorStopObeysDeadlineWhileReloadOwnsLifecycle(t *testing.T) {
	coordinator, source, factory := newTestGenerationCoordinator(t)
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	entered := make(chan struct{})
	continuePrepare := make(chan struct{})
	var proceed sync.Once
	defer proceed.Do(func() { close(continuePrepare) })
	factory.onPrepare = func(*testGeneration) {
		close(entered)
		<-continuePrepare
	}
	*source = "v2"
	reloadDone := make(chan error, 1)
	go func() {
		_, err := coordinator.Reload(t.Context())
		reloadDone <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("reload did not reach prepare")
	}
	stopCtx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if err := coordinator.Stop(stopCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Stop() error = %v, want deadline exceeded", err)
	}
	proceed.Do(func() { close(continuePrepare) })
	select {
	case err := <-reloadDone:
		if err != nil {
			t.Fatalf("Reload() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("reload did not complete")
	}
	if err := coordinator.Stop(t.Context()); err != nil {
		t.Fatalf("Stop() after reload error = %v", err)
	}
}

func TestGenerationCoordinatorDoesNotRepeatSuccessfulResourceStop(t *testing.T) {
	coordinator, source, factory := newTestGenerationCoordinator(t)
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	old := factory.generation(0)
	old.retireErr = errors.New("old generation is still draining")
	old.stopErr = old.retireErr
	*source = "v2"
	if result, err := coordinator.Reload(t.Context()); !result.Applied || err == nil {
		t.Fatalf("Reload() = %#v, %v", result, err)
	}
	if err := coordinator.Stop(t.Context()); !errors.Is(err, old.stopErr) {
		t.Fatalf("first Stop() error = %v", err)
	}
	old.stopErr = nil
	if err := coordinator.Stop(t.Context()); err != nil {
		t.Fatalf("second Stop() error = %v", err)
	}
	if next := factory.generation(1); old.retireCalls != 1 || old.stopCalls != 2 || next.stopCalls != 1 || factory.stopCalls != 1 {
		t.Fatalf("cleanup calls: retire=%d old=%d current=%d factory=%d", old.retireCalls, old.stopCalls, next.stopCalls, factory.stopCalls)
	}
}

func newTestGenerationCoordinator(t *testing.T) (*Coordinator[string], *string, *testGenerationFactory) {
	t.Helper()
	return newTestGenerationCoordinatorWithLogging(t, pkglogger.Noop())
}

func newTestGenerationCoordinatorWithLogging(t *testing.T, logging pkglogger.Logger) (*Coordinator[string], *string, *testGenerationFactory) {
	t.Helper()
	source := "v1"
	factory := &testGenerationFactory{}
	coordinator, err := New(Options[string]{
		Load:    func(context.Context) (string, error) { return source, nil },
		Digest:  func(snapshot string) string { return snapshot },
		Factory: factory,
		Logger:  logging,
		Timeout: time.Second,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return coordinator, &source, factory
}

var _ PreparedGeneration[string] = (*testGeneration)(nil)
var _ ActiveGeneration[string] = (*testGeneration)(nil)

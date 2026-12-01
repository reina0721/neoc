package messaging

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/neoc/pkg/health"
	pkgmessaging "github.com/reina0721/neoc/pkg/messaging"
)

func TestHubRestoresPreviousAdmissionWhenCandidateActivationFails(t *testing.T) {
	hub := NewHub()
	previous := &recordingControl{}
	if err := hub.Commit(t.Context(), previous); err != nil {
		t.Fatal(err)
	}
	candidate := &recordingControl{activateErr: errors.New("candidate unavailable")}
	if err := hub.Commit(t.Context(), candidate); err == nil {
		t.Fatal("Commit() error = nil")
	}
	if previous.activations != 2 || previous.deactivations != 1 {
		t.Fatalf("previous activations=%d deactivations=%d", previous.activations, previous.deactivations)
	}
	if hub.current != previous {
		t.Fatal("candidate 失败后 Hub 未保留旧代")
	}
}

func TestHubRestoresPreviousAdmissionWhenHandoffTimesOut(t *testing.T) {
	hub := NewHub()
	previous := &recordingControl{}
	if err := hub.Commit(t.Context(), previous); err != nil {
		t.Fatal(err)
	}
	previous.deactivateErr = context.DeadlineExceeded
	if err := hub.Commit(t.Context(), &recordingControl{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Commit() error = %v", err)
	}
	if previous.activations != 2 || previous.deactivations != 1 {
		t.Fatalf("previous activations=%d deactivations=%d", previous.activations, previous.deactivations)
	}
	if hub.current != previous {
		t.Fatal("handoff 失败后 Hub 未保留旧代")
	}
}

func TestHubPublishesConsumersOnlyAfterPublicationSucceeds(t *testing.T) {
	hub := NewHub()
	previous := &recordingControl{}
	if err := hub.Commit(t.Context(), previous); err != nil {
		t.Fatal(err)
	}
	candidate := &recordingControl{}
	candidateFailure := errors.New("candidate route publication failed")
	if err := hub.CommitWith(t.Context(), candidate, defaultHandoffTimeout, func() error {
		if candidate.publications != 0 {
			t.Fatal("candidate accepted before route publication")
		}
		return candidateFailure
	}); !errors.Is(err, candidateFailure) {
		t.Fatalf("CommitWith() error = %v", err)
	}
	if candidate.publications != 0 || candidate.deactivations != 1 || hub.current != previous || previous.publications != 2 {
		t.Fatalf("candidate=%+v previous=%+v current=%p", candidate, previous, hub.current)
	}
	if err := hub.CommitWith(t.Context(), candidate, defaultHandoffTimeout, func() error {
		if candidate.publications != 0 {
			t.Fatal("candidate accepted before route publication")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if candidate.publications != 1 || hub.current != candidate {
		t.Fatalf("candidate=%+v current=%p", candidate, hub.current)
	}
}

func TestHubRetireRetainsFailedQuiescenceForRetry(t *testing.T) {
	hub := NewHub()
	candidate := &recordingControl{}
	if err := hub.Commit(t.Context(), candidate); err != nil {
		t.Fatal(err)
	}
	candidate.deactivateErr = context.DeadlineExceeded
	if err := hub.Retire(t.Context(), candidate); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Retire() error = %v", err)
	}
	if hub.current != candidate {
		t.Fatal("failed retirement lost ownership")
	}
	candidate.deactivateErr = nil
	if err := hub.Retire(t.Context(), candidate); err != nil || hub.current != nil {
		t.Fatalf("Retire() retry = %v, current = %p", err, hub.current)
	}
}

type recordingControl struct {
	activations   int
	deactivations int
	publications  int
	activateErr   error
	deactivateErr error
	onActivate    func(context.Context) error
}

func (*recordingControl) Freeze(pkgmessaging.Catalog) error   { return nil }
func (*recordingControl) OpenPublisher(context.Context) error { return nil }
func (c *recordingControl) PrepareConsumers(context.Context) (func(), error) {
	c.activations++
	if c.activateErr != nil {
		return nil, c.activateErr
	}
	return func() { c.publications++ }, nil
}
func (c *recordingControl) Activate(ctx context.Context) error {
	if c.onActivate != nil {
		return c.onActivate(ctx)
	}
	publish, err := c.PrepareConsumers(ctx)
	if err != nil {
		return err
	}
	publish()
	return nil
}
func (c *recordingControl) Deactivate(context.Context) error {
	c.deactivations++
	return c.deactivateErr
}
func (*recordingControl) Diagnostics(context.Context) (pkgmessaging.Diagnostics, error) {
	return pkgmessaging.Diagnostics{}, nil
}
func (*recordingControl) Health(context.Context) (health.Result, error) {
	return health.Result{}, nil
}

var _ Control = (*recordingControl)(nil)

func TestHandoffRecoveryHasIndependentDeadline(t *testing.T) {
	hub := NewHub()
	previous := &recordingControl{}
	if err := hub.Commit(t.Context(), previous); err != nil {
		t.Fatal(err)
	}
	commit, cancelCommit := context.WithCancel(t.Context())
	defer cancelCommit()
	previous.onActivate = func(ctx context.Context) error {
		if ctx.Err() != nil {
			t.Fatal("旧代恢复继承了已经取消的提交上下文")
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("旧代恢复缺少截止时间")
		}
		<-ctx.Done()
		return ctx.Err()
	}
	cause := errors.New("candidate publication rejected")
	err := hub.CommitWith(commit, &recordingControl{}, 20*time.Millisecond, func() error {
		cancelCommit()
		return cause
	})
	if !errors.Is(err, cause) || !errors.Is(err, context.DeadlineExceeded) || hub.current != previous {
		t.Fatalf("恢复失败后丢失候选错误、超时或旧代责任: %v", err)
	}
}

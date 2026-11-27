package schedule

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/rin721/go-scaffold-template/pkg/health"
	pkgschedule "github.com/rin721/go-scaffold-template/pkg/schedule"
)

func TestHubCommitClosesOldAdmissionBeforeOpeningCandidate(t *testing.T) {
	var mu sync.Mutex
	sequence := make([]string, 0, 3)
	record := func(value string) {
		mu.Lock()
		sequence = append(sequence, value)
		mu.Unlock()
	}
	first := &fakeAccess{name: "first", generation: 1, record: record}
	second := &fakeAccess{name: "second", generation: 2, record: record}
	hub := NewHub()
	if err := hub.Commit(context.Background(), first); err != nil {
		t.Fatalf("commit first: %v", err)
	}
	if err := hub.Commit(context.Background(), second); err != nil {
		t.Fatalf("commit second: %v", err)
	}
	if got := fmt.Sprint(sequence); got != "[activate:first deactivate:first activate:second]" {
		t.Fatalf("sequence=%s", got)
	}
	diagnostics, err := hub.Diagnostics(context.Background())
	if err != nil {
		t.Fatalf("diagnostics: %v", err)
	}
	if diagnostics.Generation != 2 {
		t.Fatalf("current generation=%d want 2", diagnostics.Generation)
	}
	if err := hub.Retire(context.Background(), first); err != nil {
		t.Fatalf("retire old generation: %v", err)
	}
	if second.deactivated {
		t.Fatal("retiring an old generation must not close current admission")
	}
	if err := hub.Retire(context.Background(), second); err != nil {
		t.Fatalf("retire current generation: %v", err)
	}
	if !second.deactivated {
		t.Fatal("current generation should be deactivated")
	}
}

func TestHubRejectedOrCanceledCandidateKeepsCurrentAdmission(t *testing.T) {
	hub := NewHub()
	var transitions []string
	record := func(event string) { transitions = append(transitions, event) }
	current := &fakeAccess{name: "current", generation: 1, record: record}
	if err := hub.Commit(t.Context(), current); err != nil {
		t.Fatal(err)
	}
	if err := hub.Commit(t.Context(), current); err != nil {
		t.Fatal(err)
	}
	candidateFailure := errors.New("candidate failed before admission")
	failed := &fakeAccess{name: "failed", generation: 2, record: record, activateErr: candidateFailure}
	if err := hub.Commit(t.Context(), failed); !errors.Is(err, candidateFailure) {
		t.Fatalf("Commit() error = %v, want candidate failure", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	canceled := &fakeAccess{name: "canceled", generation: 3, record: record, prepare: cancel}
	if err := hub.Commit(ctx, canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("Commit() error = %v, want context canceled", err)
	}
	if current.deactivated || fmt.Sprint(transitions) != "[activate:current]" {
		t.Fatalf("failed cutover touched current admission: %v", transitions)
	}
}

type fakeAccess struct {
	name        string
	generation  uint64
	record      func(string)
	deactivated bool
	activateErr error
	prepare     func()
}

func (a *fakeAccess) Activate(_ context.Context, beforeActivation func() error) error {
	if a.activateErr != nil {
		return a.activateErr
	}
	if a.prepare != nil {
		a.prepare()
	}
	if err := beforeActivation(); err != nil {
		return err
	}
	a.record("activate:" + a.name)
	a.deactivated = false
	return nil
}

func (a *fakeAccess) Deactivate(context.Context) error {
	a.record("deactivate:" + a.name)
	a.deactivated = true
	return nil
}

func (*fakeAccess) WaitStop(context.Context) error { return nil }

func (a *fakeAccess) Diagnostics(context.Context) (pkgschedule.Diagnostics, error) {
	return pkgschedule.Diagnostics{Ready: true, Generation: a.generation}, nil
}

func (*fakeAccess) Health(context.Context) (health.Result, error) {
	return health.Result{Status: health.StatusPass}, nil
}

var _ Access = (*fakeAccess)(nil)

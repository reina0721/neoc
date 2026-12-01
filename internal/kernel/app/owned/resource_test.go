package owned

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/reina0721/neoc/internal/kernel/app"
)

func TestClosePreservesBorrowerAndTerminalResult(t *testing.T) {
	terminal := errors.New("close failed")
	var attempts atomic.Int32
	resource := New(7, func(context.Context, int) error {
		attempts.Add(1)
		return terminal
	})
	entered, release := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	go func() {
		result <- resource.Use(t.Context(), func(int) error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	first := resource.Close(cancelled)
	rejected := resource.Use(t.Context(), func(int) error { return nil })
	earlyAttempts := attempts.Load()
	close(release)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if !errors.Is(first, ErrDrainPending) || !errors.Is(first, context.Canceled) || !errors.Is(rejected, app.ErrStopped) || earlyAttempts != 0 {
		t.Fatalf("排空中 close=%v, use=%v, 终结次数=%d", first, rejected, earlyAttempts)
	}
	for range 2 {
		if err := resource.Close(t.Context()); !errors.Is(err, terminal) {
			t.Fatalf("终结结果 = %v", err)
		}
	}
	if attempts.Load() != 1 {
		t.Fatalf("终结动作执行 %d 次", attempts.Load())
	}
}

package console

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestResourcePoolBuildsOnceAndAllowsCanceledWaiter(t *testing.T) {
	pool := newResourcePool[int]("example")
	entered, allow := make(chan struct{}), make(chan struct{})
	var opens, closes atomic.Int32
	build := func(ctx context.Context) (int, func(context.Context) error, error) {
		if opens.Add(1) == 1 {
			close(entered)
		}
		select {
		case <-allow:
		case <-ctx.Done():
			return 0, nil, ctx.Err()
		}
		return 7, func(context.Context) error { closes.Add(1); return nil }, nil
	}
	type result struct {
		handle *resourceHandle[int]
		reused bool
		err    error
	}
	acquire := func(ch chan<- result) {
		h, reused, err := pool.acquire(t.Context(), "same", build)
		ch <- result{h, reused, err}
	}
	results := make(chan result, 2)
	go acquire(results)
	<-entered
	go acquire(results)
	timeout, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	_, _, waitErr := pool.acquire(timeout, "same", build)
	cancel()
	close(allow)
	first, second := <-results, <-results
	if !errors.Is(waitErr, context.DeadlineExceeded) || first.err != nil || second.err != nil || first.reused == second.reused || first.handle.entry != second.handle.entry || opens.Load() != 1 {
		t.Fatalf("等候=%v；构造=%d；复用=%t/%t；错误=%v/%v", waitErr, opens.Load(), first.reused, second.reused, first.err, second.err)
	}
	if err := first.handle.release(t.Context()); err != nil || closes.Load() != 0 {
		t.Fatalf("首个借用归还: %v", err)
	}
	if err := second.handle.release(t.Context()); err != nil || closes.Load() != 1 || pool.remaining() != 0 {
		t.Fatalf("最后借用归还: %v", err)
	}
}

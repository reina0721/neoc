// Package owned 管理一个固定实例的借用与终结。上层拥有者决定何时发布和排空。
package owned

import (
	"context"
	"errors"
	"math"
	"sync/atomic"

	"github.com/reina0721/neoc/internal/kernel/app"
	"golang.org/x/sync/semaphore"
)

// ErrDrainPending 表示借用或后台工作尚未排空，拥有者需保留句柄并继续等待。
var ErrDrainPending = errors.New("resource drain pending")

// Resource 在终结前拒绝新借用，并等待正在执行的调用归还实例。
type Resource[T any] struct {
	value       T
	users       *semaphore.Weighted
	closing     atomic.Bool
	finalize    func(context.Context, T) error
	finished    bool
	terminalErr error
}

// New 接管固定实例；没有外部资源的实例可以省略终结动作。
func New[T any](value T, closeResource func(context.Context, T) error) *Resource[T] {
	return &Resource[T]{value: value, users: semaphore.NewWeighted(math.MaxInt64), finalize: closeResource}
}

// Use 把借用限定在回调内。停机后持有旧端口的调用方会收到错误。
func (r *Resource[T]) Use(ctx context.Context, use func(T) error) error {
	if ctx == nil {
		return app.ErrNilContext
	}
	if use == nil {
		return errors.New("resource use requires callback")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.closing.Load() || !r.users.TryAcquire(1) {
		return app.ErrStopped
	}
	defer r.users.Release(1)
	if r.closing.Load() {
		return app.ErrStopped
	}
	return use(r.value)
}

// Close 在排空后终结实例。排空等待可重试，已经完成的终结动作只返回首次结果。
func (r *Resource[T]) Close(ctx context.Context) error {
	if ctx == nil {
		return app.ErrNilContext
	}
	r.closing.Store(true)
	if !r.users.TryAcquire(math.MaxInt64) {
		if err := r.users.Acquire(ctx, math.MaxInt64); err != nil {
			return errors.Join(ErrDrainPending, err)
		}
	}
	defer r.users.Release(math.MaxInt64)
	if !r.finished {
		if r.finalize != nil {
			r.terminalErr = r.finalize(ctx, r.value)
		}
		r.finished = !errors.Is(r.terminalErr, ErrDrainPending)
	}
	return r.terminalErr
}

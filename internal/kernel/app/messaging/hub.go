package messaging

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/reina0721/neoc/pkg/health"
	pkgmessaging "github.com/reina0721/neoc/pkg/messaging"
)

// Hub 是进程稳定的 Application Generation 消息准入切换点。
type Hub struct {
	mu      sync.RWMutex
	current Control
}

// NewHub 创建空的进程级消息准入点。
func NewHub() *Hub { return &Hub{} }

// Commit 先关闭旧代准入再开放候选，确保同 Consumer ID 在单进程内不跨代重叠。
func (h *Hub) Commit(ctx context.Context, candidate Control) error {
	return h.CommitWith(ctx, candidate, defaultHandoffTimeout, nil)
}

// CommitWith 暂停旧消费者并准备候选订阅。发布回调成功后才开放候选消息。
// 回调不访问消息 Hub，失败时恢复旧代并取消候选订阅。
func (h *Hub) CommitWith(ctx context.Context, candidate Control, recoveryTimeout time.Duration, publish func() error) error {
	if ctx == nil {
		return fmt.Errorf("messaging hub commit context is nil")
	}
	if candidate == nil {
		return fmt.Errorf("messaging hub candidate is nil")
	}
	if recoveryTimeout <= 0 {
		return fmt.Errorf("messaging handoff recovery timeout must be positive")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	previous := h.current
	if previous != nil {
		if err := previous.Deactivate(ctx); err != nil {
			joined := fmt.Errorf("deactivate previous messaging generation: %w", err)
			recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), recoveryTimeout)
			defer cancel()
			if restoreErr := previous.Activate(recovery); restoreErr != nil {
				joined = errors.Join(joined, fmt.Errorf("restore previous messaging generation: %w", restoreErr))
			}
			return joined
		}
	}
	accept, err := candidate.PrepareConsumers(ctx)
	if err != nil {
		return h.rollback(ctx, recoveryTimeout, previous, candidate, fmt.Errorf("prepare candidate messaging consumers: %w", err))
	}
	if accept == nil {
		return h.rollback(ctx, recoveryTimeout, previous, candidate, fmt.Errorf("candidate messaging admission has no publish operation"))
	}
	if err := ctx.Err(); err != nil {
		return h.rollback(ctx, recoveryTimeout, previous, candidate, err)
	}
	if publish != nil {
		if err := publish(); err != nil {
			return h.rollback(ctx, recoveryTimeout, previous, candidate, err)
		}
	}
	h.current = candidate
	accept()
	return nil
}

func (h *Hub) rollback(ctx context.Context, timeout time.Duration, previous, candidate Control, cause error) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	if err := candidate.Deactivate(cleanup); err != nil {
		cause = errors.Join(cause, fmt.Errorf("deactivate unpublished messaging generation: %w", err))
	}
	if previous != nil {
		if err := previous.Activate(cleanup); err != nil {
			cause = errors.Join(cause, fmt.Errorf("restore previous messaging generation: %w", err))
		}
	}
	return cause
}

// Restore 重试失败发布的消息恢复，仅重开仍是当前代的准入。
func (h *Hub) Restore(ctx context.Context, previous Control) error {
	if ctx == nil || previous == nil {
		return fmt.Errorf("messaging restore context or previous generation is nil")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.current != previous {
		return fmt.Errorf("previous messaging generation is no longer current")
	}
	return previous.Activate(ctx)
}

// Retire 只撤销仍为当前候选的消息准入。
func (h *Hub) Retire(ctx context.Context, candidate Control) error {
	if ctx == nil {
		return fmt.Errorf("messaging hub retire context is nil")
	}
	if candidate == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.current != candidate {
		return nil
	}
	err := candidate.Deactivate(ctx)
	if err == nil {
		h.current = nil
	}
	return err
}

// Diagnostics 返回当前已提交 Generation 的消息快照。
func (h *Hub) Diagnostics(ctx context.Context) (pkgmessaging.Diagnostics, error) {
	h.mu.RLock()
	current := h.current
	h.mu.RUnlock()
	if current == nil {
		return pkgmessaging.Diagnostics{}, nil
	}
	return current.Diagnostics(ctx)
}

// Health 返回当前已提交 Generation 的聚合健康状态。
func (h *Hub) Health(ctx context.Context) (health.Result, error) {
	h.mu.RLock()
	current := h.current
	h.mu.RUnlock()
	if current == nil {
		return health.Result{Name: string(ID), Kind: health.KindReadiness, Status: health.StatusPass, Message: "messaging inactive"}, nil
	}
	return current.Health(ctx)
}

// Stop 撤销遗留 current；正常路径由 Generation Stop 先完成 Retire。
func (h *Hub) Stop(ctx context.Context) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.current == nil {
		return nil
	}
	err := h.current.Deactivate(ctx)
	if err == nil {
		h.current = nil
	}
	return err
}

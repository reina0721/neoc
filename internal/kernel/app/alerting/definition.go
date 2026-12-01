package alerting

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/reina0721/neoc/internal/kernel/app"
	"github.com/reina0721/neoc/internal/kernel/app/owned"
	pkgalerting "github.com/reina0721/neoc/pkg/alerting"
	"github.com/reina0721/neoc/pkg/logger"
)

// AlertingID 是 alerting App 组件的稳定 ID。
const AlertingID app.ID = "application.alerting"

// Dependencies 是 alerting 组件消费的稳定能力。
type Dependencies struct {
	Logger logger.Logger
}

// alertInstance 是 generation-local 的告警组件实例：有界队列 + 单 worker。
type alertInstance struct {
	notifier  pkgalerting.Notifier
	queue     chan pkgalerting.Event
	cancel    context.CancelFunc
	closeOnce sync.Once
	done      chan struct{}
	logger    logger.Logger
}

// ErrQueueFull 表示入队缓冲已满（事件被丢弃以避免阻塞业务）。
var ErrQueueFull = errors.New("alerting queue is full")

func build(ctx context.Context, config Config, dependencies Dependencies) (*alertInstance, error) {
	if ctx == nil {
		return nil, errors.New("alerting build context is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	instance := &alertInstance{done: make(chan struct{}), logger: dependencies.Logger}
	if !config.Enabled {
		return instance, nil
	}
	notifier, err := pkgalerting.NewWebhookNotifier(pkgalerting.WebhookConfig{URL: config.WebhookURL, SigningKey: config.SigningKey, Timeout: config.Timeout, Retries: config.Retries, RetryDelay: config.RetryDelay})
	if err != nil {
		return nil, fmt.Errorf("build alerting webhook notifier: %w", err)
	}
	instance.notifier = notifier
	instance.queue = make(chan pkgalerting.Event, config.QueueSize)
	return instance, nil
}

// startWorker 启动 worker goroutine（仅在启用且队列非 nil 时）。
func startWorker(ctx context.Context, instance *alertInstance) error {
	if instance == nil {
		return errors.New("alerting instance is nil")
	}
	if instance.queue == nil || instance.notifier == nil {
		return nil
	}
	// 配置准备的取消信号只约束启动；提交后的 worker 由本实例关闭。
	workerCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	instance.cancel = cancel
	go func() {
		defer close(instance.done)
		defer cancel()
		for event := range instance.queue {
			if workerCtx.Err() != nil {
				return
			}
			instance.post(workerCtx, event)
		}
	}()
	return nil
}

// stopWorker 关闭 worker 并等待排空退出。
func stopWorker(ctx context.Context, instance *alertInstance) error {
	if instance == nil {
		return errors.New("alerting instance is nil")
	}
	if instance.queue == nil {
		return nil
	}
	// owned.Resource 已阻止新的 Notify，并且所有入队调用都已归还。
	instance.closeOnce.Do(func() { close(instance.queue) })
	select {
	case <-instance.done:
		return nil
	case <-ctx.Done():
		instance.cancel()
		return errors.Join(owned.ErrDrainPending, ctx.Err())
	}
}

// post 发送单条事件并低敏记录失败（不阻断 worker）。
func (i *alertInstance) post(ctx context.Context, event pkgalerting.Event) {
	if i == nil || i.notifier == nil {
		return
	}
	if err := i.notifier.Notify(ctx, event); err != nil {
		if i.logger != nil {
			i.logger.Warn("alerting event delivery failed", logger.String("event_type", event.Type), logger.String("failure", "webhook_delivery_failed"))
		}
	}
}

type alertAccess struct {
	lease app.Lease[*alertInstance]
}

func (access alertAccess) Notify(ctx context.Context, event pkgalerting.Event) error {
	return access.lease.Use(ctx, func(instance *alertInstance) error {
		if instance.queue == nil || instance.notifier == nil {
			return nil // 禁用：零行为
		}
		select {
		case instance.queue <- event:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		default:
			return ErrQueueFull
		}
	})
}

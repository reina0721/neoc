package alerting

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/neoc/internal/kernel/app/owned"
	pkgalerting "github.com/reina0721/neoc/pkg/alerting"
)

type blockingNotifier struct{ entered chan struct{} }

func (n blockingNotifier) Notify(ctx context.Context, _ pkgalerting.Event) error {
	close(n.entered)
	<-ctx.Done()
	return ctx.Err()
}

func TestWorkerSurvivesPreparationAndHonorsStopDeadline(t *testing.T) {
	notifier := blockingNotifier{entered: make(chan struct{})}
	instance := &alertInstance{notifier: notifier, queue: make(chan pkgalerting.Event, 1), done: make(chan struct{})}
	preparing, cancelPrepare := context.WithCancel(t.Context())
	defer cancelPrepare()
	if err := startWorker(preparing, instance); err != nil {
		t.Fatal(err)
	}
	cancelPrepare()
	instance.queue <- pkgalerting.Event{Type: "lifecycle-test"}
	select {
	case <-notifier.entered:
	case <-time.After(time.Second):
		t.Fatal("配置准备结束后告警 worker 未能投递")
	}
	owner := owned.New(instance, stopWorker)
	expired, cancel := context.WithCancel(t.Context())
	cancel()
	if err := owner.Close(expired); !errors.Is(err, owned.ErrDrainPending) || !errors.Is(err, context.Canceled) {
		t.Fatalf("未排空的投递应保留收尾责任: %v", err)
	}
	retry, finish := context.WithTimeout(t.Context(), time.Second)
	defer finish()
	if err := owner.Close(retry); err != nil {
		t.Fatalf("等待投递取消后退出: %v", err)
	}
}

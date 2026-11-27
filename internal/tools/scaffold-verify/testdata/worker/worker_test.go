package worker

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/rin721/go-scaffold-template/pkg/supervisor"
)

func TestWorkerRunsSelectedTask(t *testing.T) {
	jobs := make(chan func(context.Context) error, 1)
	host, err := newWorker(jobs)
	if err != nil {
		t.Fatal(err)
	}
	stop := startWorker(t, host)
	completed := make(chan struct{})
	jobs <- func(context.Context) error { close(completed); return nil }
	select {
	case <-completed:
	case <-time.After(5 * time.Second):
		t.Fatal("工作队列没有执行任务")
	}
	stop()
}

func startWorker(t *testing.T, host *supervisor.Supervisor) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- host.Run(ctx); close(done) }()
	stop := sync.OnceFunc(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("Worker 未在取消后退出")
			return
		}
		if state := host.Snapshot().State; state != supervisor.StateStopped {
			t.Errorf("停止后状态为 %s", state)
		}
	})
	t.Cleanup(stop)
	select {
	case <-host.Ready():
	case err := <-done:
		t.Fatalf("任务就绪前进程退出 %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("Worker 未在期限内就绪")
	}
	if !host.Snapshot().Ready {
		t.Fatal("工作队列尚未就绪")
	}
	return stop
}

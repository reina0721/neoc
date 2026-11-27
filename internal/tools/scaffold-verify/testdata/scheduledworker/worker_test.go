package scheduledworker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rin721/go-scaffold-template/pkg/logger"
	"github.com/rin721/go-scaffold-template/pkg/schedule"
	"github.com/rin721/go-scaffold-template/pkg/supervisor"
)

const (
	recurrenceDelay  = 120 * time.Millisecond
	workerTestBudget = 5 * time.Second
)

func TestWorkerSchedulesFileOutputAndStopsAdmission(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schedule.log")
	const output = "completed first occurrence\n"
	trigger, err := schedule.FixedDelay(recurrenceDelay, 0)
	if err != nil {
		t.Fatal(err)
	}
	var admitted atomic.Uint64
	starts := make(chan time.Time, 3)
	completeFirst := make(chan struct{})
	completed := make(chan time.Time, 1)
	secondCancellation := make(chan error, 1)
	failures := make(chan error, 1)
	reportFailure := func(err error) {
		select {
		case failures <- err:
		default:
		}
	}
	binding, err := schedule.Bind(schedule.Spec{
		ID: "worker.write-output", Trigger: trigger, Concurrency: schedule.SerialSkip(), Coordination: schedule.Local(),
	}, func(ctx context.Context) error {
		occurrence := admitted.Add(1)
		if occurrence <= 3 {
			starts <- time.Now()
		}
		switch occurrence {
		case 1:
			select {
			case <-completeFirst:
			case <-ctx.Done():
				return ctx.Err()
			}
			if err := os.WriteFile(path, []byte(output), 0o600); err != nil {
				reportFailure(err)
				return err
			}
			completed <- time.Now()
			return nil
		case 2:
			<-ctx.Done()
			secondCancellation <- ctx.Err()
			return ctx.Err()
		default:
			return fmt.Errorf("意外准入第 %d 次执行", occurrence)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	worker, err := prepareWorker(t.Context(), binding, logger.NewTestLogger(), reportFailure)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// 也覆盖尚未交给 Supervisor 的 prepared 实例和已终结实例的重复停止。
		ctx, cancel := context.WithTimeout(context.Background(), workerTestBudget)
		defer cancel()
		if err := worker.Stop(ctx); err != nil {
			t.Errorf("清理调度实例失败：%v", err)
		}
	})

	assertNoStart(t, starts, failures, recurrenceDelay+recurrenceDelay/2, "准备之后尚未启动")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("启动前应没有任务文件，stat 返回 %v", err)
	}
	stop := startScheduledWorker(t, worker.host)
	awaitScheduleEvent(t, starts, failures, "第一轮开始")
	// 阻塞超过两个触发间隔，让开始时刻和完成时刻对应不同的下次触发时机。
	assertNoStart(t, starts, failures, 2*recurrenceDelay+recurrenceDelay/2, "第一轮仍在运行")
	close(completeFirst)
	finished := awaitScheduleEvent(t, completed, failures, "第一轮写入完成")
	content, err := os.ReadFile(path)
	if err != nil || string(content) != output {
		t.Fatalf("任务输出 = %q, %v；期望 %q", content, err, output)
	}
	secondStart := awaitScheduleEvent(t, starts, failures, "第二轮开始")
	if elapsed := secondStart.Sub(finished); elapsed < recurrenceDelay {
		t.Fatalf("第二轮在首轮完成后 %s 开始，早于 fixedDelay %s", elapsed, recurrenceDelay)
	}

	if err := stop(); err != nil {
		t.Fatalf("托管停止失败：%v", err)
	}
	if err := awaitScheduleEvent(t, secondCancellation, failures, "第二轮收到停止取消"); !errors.Is(err, context.Canceled) {
		t.Fatalf("运行中的任务收到 %v；期望 context.Canceled", err)
	}
	if state := worker.host.Snapshot().State; state != supervisor.StateStopped {
		t.Fatalf("停止后 Supervisor 状态为 %s", state)
	}
	assertNoStart(t, starts, failures, 2*recurrenceDelay, "Supervisor 完成停止后")
	if got := admitted.Load(); got != 2 {
		t.Fatalf("停止后共准入 %d 次；期望 2 次", got)
	}
}

func startScheduledWorker(t *testing.T, host *supervisor.Supervisor) func() error {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- host.Run(ctx)
		close(done)
	}()
	stop := sync.OnceValue(func() error {
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(workerTestBudget):
			return fmt.Errorf("Supervisor 未在 %s 内终结，状态为 %s", workerTestBudget, host.Snapshot().State)
		}
	})
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Errorf("停止托管进程失败：%v", err)
		}
	})
	select {
	case <-host.Ready():
	case err := <-done:
		t.Fatalf("调度 Worker 就绪前退出：%v", err)
	case <-time.After(workerTestBudget):
		t.Fatalf("调度 Worker 就绪超时，状态为 %s", host.Snapshot().State)
	}
	return stop
}

func awaitScheduleEvent[T any](t *testing.T, events <-chan T, failures <-chan error, phase string) T {
	t.Helper()
	select {
	case event := <-events:
		return event
	case err := <-failures:
		t.Fatalf("等待%s期间任务失败：%v", phase, err)
	case <-time.After(workerTestBudget):
		t.Fatalf("等待%s超时", phase)
	}
	var zero T
	return zero
}

func assertNoStart(t *testing.T, starts <-chan time.Time, failures <-chan error, duration time.Duration, phase string) {
	t.Helper()
	select {
	case at := <-starts:
		t.Fatalf("%s不应准入新任务，实际开始时刻为 %v", phase, at)
	case err := <-failures:
		t.Fatalf("%s期间任务失败：%v", phase, err)
	case <-time.After(duration):
	}
}

package console

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	redisserver "github.com/alicebob/miniredis/v2/server"
	"github.com/reina0721/neoc/components/scheduler"
	"github.com/reina0721/neoc/internal/assembly"
	"github.com/reina0721/neoc/internal/console/extensionapi"
	"github.com/reina0721/neoc/internal/console/modules"
	"github.com/reina0721/neoc/internal/console/wiring"
	cacheapp "github.com/reina0721/neoc/internal/kernel/app/cache"
	"github.com/reina0721/neoc/pkg/cache"
	"github.com/reina0721/neoc/pkg/extension"
	"github.com/reina0721/neoc/pkg/schedule"
)

func TestSchedulerFailureDuringCommitUsesPublishedGeneration(t *testing.T) {
	cause := errors.New("首次竞争执行权失败")
	factory := &applicationGenerationFactory{failures: make(chan error, 1)}
	candidate := &applicationGeneration{factory: factory, id: 1}
	// Commit 在同一把锁内激活任务并公布 current。模拟激活后立即失败的协调 goroutine。
	candidate.mu.Lock()
	started, reported := make(chan struct{}), make(chan struct{})
	go func() {
		close(started)
		candidate.reportScheduleFailure(cause)
		close(reported)
	}()
	<-started
	select {
	case <-reported:
		candidate.mu.Unlock()
		t.Fatal("发布尚未完成，调度故障已被丢弃或提前上报")
	case <-time.After(20 * time.Millisecond):
	}
	candidate.current.Store(true)
	candidate.mu.Unlock()
	select {
	case err := <-factory.Failures():
		if !errors.Is(err, cause) {
			t.Fatalf("发布后未保留首次执行权故障的原因 %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("已发布代的首次故障未到达宿主")
	}
	<-reported
}

// TestSchedulerRetiresBeforeSharedRedis 验证产品候选被拒后旧任务仍接单，最终由宿主在归还执行权后关闭共享池。
func TestSchedulerRetiresBeforeSharedRedis(t *testing.T) {
	server := miniredis.RunT(t)
	directory := t.TempDir()
	configPath := filepath.Join(directory, "config.yaml")
	payload := generationConfig(directory, 120, 1<<20, filepath.Join(directory, "work.db"))
	payload = strings.Replace(payload, "driver: disabled\n  redis:", "driver: redis\n  redis:\n    address: "+server.Addr(), 1)
	const coordinationNamespace = "test:scheduler"
	payload = strings.Replace(payload, "scheduler:\n  enabled: false", "scheduler:\n  enabled: true\n  shutdownTimeout: 250ms\n  coordination:\n    namespace: "+coordinationNamespace+"\n    acquireTimeout: 5s", 1)
	writeGenerationConfig(t, configPath, payload)
	coordinator, factory := newGenerationTestCoordinator(t, configPath)

	const taskID = "reports.rollup"
	addTestExtension(t, factory, assembly.Module{Module: extension.Module{ID: "reports", DefaultEnabled: true}, ScheduleTasks: []string{taskID}})
	trigger, err := schedule.FixedDelay(25*time.Millisecond, 0)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := schedule.DistributedSingleton(true, schedule.UnavailablePause)
	if err != nil {
		t.Fatal(err)
	}
	runs := make(chan struct{})
	binding, err := schedule.Bind(schedule.Spec{
		ID: taskID, Trigger: trigger, Coordination: policy, Concurrency: schedule.SerialSkip(),
	}, func(context.Context) error {
		select {
		case runs <- struct{}{}:
		default:
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	factory.runtimeExtensions = func(selection assembly.Selection, deps wiring.RuntimeDependencies) ([]extensionapi.Runtime, error) {
		selected, err := wiring.OptionalRuntimes(selection, deps)
		if err != nil {
			return nil, err
		}
		return append(selected, extensionapi.Runtime{Contribution: module.Contribution{
			ID: "reports", Schedules: []schedule.Binding{binding},
		}}), nil
	}
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := coordinator.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	awaitRun := func() {
		t.Helper()
		select {
		case <-runs:
		case <-time.After(5 * time.Second):
			t.Fatalf("未观察到已提交代的任务执行，当前 Redis 键 %v", server.Keys())
		}
	}
	awaitRun()

	const leaseKey = coordinationNamespace + ":test:" + taskID
	firstToken, err := server.Get(leaseKey)
	if err != nil {
		t.Fatal(err)
	}
	// 加入无业务声明的配置覆盖使新候选在准备时被拒。
	invalid := strings.Replace(payload, "maxConcurrency: 32", "maxConcurrency: 32\n  tasks:\n    reports.unknown:\n      enabled: true", 1)
	writeGenerationConfig(t, configPath, invalid)
	previous := factory.currentGeneration()
	if result, err := coordinator.Reload(t.Context()); err == nil || !strings.Contains(err.Error(), "reports.unknown") || result.Applied || factory.currentGeneration() != previous {
		t.Fatalf("候选拒绝结果为 %+v，错误 %v", result, err)
	}
	awaitRun()

	valid := strings.Replace(payload, "maxConcurrency: 32", "maxConcurrency: 31", 1)
	writeGenerationConfig(t, configPath, valid)
	if result, err := coordinator.Reload(t.Context()); err != nil || !result.Applied {
		t.Fatalf("有效候选未发布，结果 %+v，错误 %v", result, err)
	}
	awaitRun()
	current := factory.currentGeneration()
	newToken, err := server.Get(leaseKey)
	if err != nil || newToken == firstToken || current == previous || current.cache.entry != previous.cache.entry {
		t.Fatalf("新代应通过同一 Redis 池取得新的执行权，读取键的错误 %v", err)
	}
	cacheConfig := cache.DefaultConfig()
	cacheConfig.DefaultTTL = time.Minute
	client, err := cacheapp.NewClient[string](current.cache.value(), &cacheConfig)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Set(t.Context(), "reports.last", "complete"); err != nil {
		t.Fatal(err)
	}
	closePool := current.cache.entry.close
	closes := 0
	current.cache.entry.close = func(ctx context.Context) error {
		closes++
		var orderErr error
		if server.Exists(leaseKey) {
			orderErr = errors.New("共享 Redis 关闭前调度尚未归还执行权")
		}
		value, readErr := client.Get(ctx, "reports.last")
		if readErr == nil && value != "complete" {
			readErr = errors.New("共享 Redis 关闭前无法读回缓存值")
		}
		return errors.Join(orderErr, readErr, closePool(ctx))
	}
	// 延迟 Redis 释放应答，让 HTTP 正常排空，直到宿主等待调度终结的预算耗尽。
	releasing, resume := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(resume) })
	defer unblock()
	markRelease := sync.OnceFunc(func() { close(releasing) })
	server.Server().SetPreHook(func(_ *redisserver.Peer, command string, args ...string) bool {
		if (strings.EqualFold(command, "evalsha") || strings.EqualFold(command, "eval")) && len(args) == 4 && args[2] == leaseKey {
			markRelease()
			<-resume
		}
		return false
	})
	stopped := make(chan error, 1)
	go func() { stopped <- coordinator.Stop(t.Context()) }()
	select {
	case <-releasing:
	case err := <-stopped:
		t.Fatalf("释放执行权期间宿主已经结束等待 %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("未进入调度与共享池的退役交接")
	}
	select {
	case err := <-stopped:
		if !errors.Is(err, scheduler.ErrStopPending) || !errors.Is(err, context.DeadlineExceeded) || closes != 0 || factory.cachePool.remaining() != 1 {
			t.Fatalf("调度等待预算耗尽后共享池状态异常，关闭次数 %d，错误 %v", closes, err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("超过调度等待预算后第一次 Stop 未返回")
	}
	// HTTP 此时已经终结。缩短调用方的等待预算，确认重试同一次收尾仍保留共享池。
	shortWait, cancel := context.WithTimeout(t.Context(), 75*time.Millisecond)
	defer cancel()
	if err := coordinator.Stop(shortWait); !errors.Is(err, scheduler.ErrStopPending) || !errors.Is(err, context.DeadlineExceeded) || closes != 0 || factory.cachePool.remaining() != 1 {
		t.Fatalf("调用方等待超时后共享池应保留，关闭次数 %d，错误 %v", closes, err)
	}
	unblock()
	for range 2 {
		if err := coordinator.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if closes != 1 || factory.cachePool.remaining() != 0 {
		t.Fatalf("共享池关闭了 %d 次，剩余 %d 个引用条目", closes, factory.cachePool.remaining())
	}
}

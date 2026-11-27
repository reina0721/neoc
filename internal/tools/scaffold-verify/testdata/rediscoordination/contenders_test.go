package rediscoordination

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/rin721/go-scaffold-template/pkg/coordination"
)

func TestIndependentManagersCompeteAndRecover(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{
		Addr: server.Addr(), MaxRetries: -1, DialerRetries: 1,
		DialTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second,
	})
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("调用方关闭 Redis 客户端失败：%v", err)
		}
	})
	first, second, err := newContenders(client)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	const key coordination.Key = "independent-worker:lease"
	options := coordination.LeaseOptions{TTL: time.Second}
	acquire := func(owner coordination.Manager, phase string) coordination.Lease {
		t.Helper()
		lease, err := owner.Acquire(ctx, key, options)
		if err != nil || lease == nil {
			t.Fatalf("%s应获取租约，实际得到 %T, %v", phase, lease, err)
		}
		return lease
	}
	assertContended := func(owner coordination.Manager, phase string) {
		t.Helper()
		if lease, err := owner.Acquire(ctx, key, options); lease != nil || !errors.Is(err, coordination.ErrNotAcquired) {
			t.Fatalf("%s应报告竞争失败，实际得到 %T, %v", phase, lease, err)
		}
	}

	original := acquire(first, "首个 Manager")
	assertContended(second, "租约有效期内")
	server.FastForward(3 * options.TTL / 4)
	if err := original.Renew(ctx, options); err != nil {
		t.Fatalf("当前持有者续期失败：%v", err)
	}
	server.FastForward(3 * options.TTL / 4)
	assertContended(second, "原始 TTL 已过且续期 TTL 尚有效")
	server.FastForward(options.TTL / 2)
	current := acquire(second, "续期也已过期后")
	if err := original.Renew(ctx, options); !errors.Is(err, coordination.ErrLeaseLost) {
		t.Fatalf("旧持有者续期应报告失权，实际得到 %v", err)
	}
	if err := original.Release(ctx); !errors.Is(err, coordination.ErrLeaseLost) {
		t.Fatalf("旧持有者释放应报告失权，实际得到 %v", err)
	}
	assertContended(first, "旧持有者释放不应改变新租约")
	if err := current.Release(ctx); err != nil {
		t.Fatalf("新持有者释放失败：%v", err)
	}

	canceled, cancelOperation := context.WithCancel(ctx)
	cancelOperation()
	if _, err := first.Acquire(canceled, key, options); !errors.Is(err, context.Canceled) || errors.Is(err, coordination.ErrUnavailable) {
		t.Fatalf("获取操作的取消原因应保留，实际得到 %v", err)
	}
	server.Close()
	if _, err := first.Acquire(ctx, key, options); !errors.Is(err, coordination.ErrUnavailable) {
		t.Fatalf("断连应报告协调后端不可用，实际得到 %v", err)
	}
	if err := server.Restart(); err != nil {
		t.Fatalf("恢复模拟 Redis 失败：%v", err)
	}
	if err := acquire(first, "后端恢复后").Release(ctx); err != nil {
		t.Fatalf("恢复后无法释放租约：%v", err)
	}
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatalf("装配方的 Redis 客户端不再可用：%v", err)
	}
}

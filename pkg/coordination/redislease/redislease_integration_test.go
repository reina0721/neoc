//go:build integration

package redislease_test

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/rin721/go-scaffold-template/pkg/coordination"
	"github.com/rin721/go-scaffold-template/pkg/coordination/redislease"
)

func TestRedisLeaseIntegration(t *testing.T) {
	socket := os.Getenv("REDISLEASE_TEST_SOCKET")
	if socket == "" {
		t.Skip("REDISLEASE_TEST_SOCKET 未指定临时 Redis 的 Unix socket")
	}
	firstClient := newUnixRedisClient(t, socket)
	secondClient := newUnixRedisClient(t, socket)
	first, err := redislease.New(firstClient)
	if err != nil {
		t.Fatal(err)
	}
	second, err := redislease.New(secondClient)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	key := coordination.Key("redislease:integration:" + rand.Text())
	initial := coordination.LeaseOptions{TTL: time.Second}
	extended := coordination.LeaseOptions{TTL: 2 * time.Second}
	replacement := coordination.LeaseOptions{TTL: 5 * time.Second}
	old, err := first.Acquire(ctx, key, initial)
	if err != nil {
		t.Fatalf("acquire initial lease: %v", err)
	}
	if _, err := second.Acquire(ctx, key, replacement); !errors.Is(err, coordination.ErrNotAcquired) {
		t.Fatalf("compete with first Redis client: %v", err)
	}
	canceledCtx, cancelOperation := context.WithCancel(ctx)
	cancelOperation()
	if _, err := second.Acquire(canceledCtx, key, replacement); !errors.Is(err, context.Canceled) || errors.Is(err, coordination.ErrUnavailable) {
		t.Fatalf("canceled acquire: %v", err)
	}
	if err := old.Renew(canceledCtx, extended); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled renew: %v", err)
	}
	if err := old.Release(canceledCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled release: %v", err)
	}
	if err := old.Renew(ctx, extended); err != nil {
		t.Fatalf("renew initial lease: %v", err)
	}
	if remaining, err := secondClient.PTTL(ctx, string(key)).Result(); err != nil || remaining <= initial.TTL || remaining > extended.TTL {
		t.Fatalf("extended TTL observed by independent client = %v, error = %v", remaining, err)
	}
	current := acquireAfterExpiry(t, ctx, second, key, replacement)
	if err := old.Renew(ctx, initial); !errors.Is(err, coordination.ErrLeaseLost) {
		t.Fatalf("renew with stale Redis token: %v", err)
	}
	if err := old.Release(ctx); !errors.Is(err, coordination.ErrLeaseLost) {
		t.Fatalf("release with stale Redis token: %v", err)
	}
	if err := current.Renew(ctx, replacement); err != nil {
		t.Fatalf("renew current lease after stale attempts: %v", err)
	}
	if err := current.Release(ctx); err != nil {
		t.Fatalf("release current lease: %v", err)
	}
	if remaining, err := firstClient.Exists(ctx, string(key)).Result(); err != nil || remaining != 0 {
		t.Fatalf("released key presence = %d, error = %v", remaining, err)
	}
	if err := secondClient.Ping(ctx).Err(); err != nil {
		t.Fatalf("borrowed manager closed caller-owned client: %v", err)
	}
}

func newUnixRedisClient(t *testing.T, socket string) *redis.Client {
	t.Helper()
	client := redis.NewClient(&redis.Options{Network: "unix", Addr: socket, MaxRetries: -1})
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	return client
}

func acquireAfterExpiry(t *testing.T, ctx context.Context, manager coordination.Manager, key coordination.Key, options coordination.LeaseOptions) coordination.Lease {
	t.Helper()
	retry := time.NewTicker(20 * time.Millisecond)
	defer retry.Stop()
	for {
		lease, err := manager.Acquire(ctx, key, options)
		if err == nil {
			return lease
		}
		if !errors.Is(err, coordination.ErrNotAcquired) {
			t.Fatalf("acquire after expiration: %v", err)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("Redis lease did not expire: %v", ctx.Err())
		case <-retry.C:
		}
	}
}

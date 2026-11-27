package redislease_test

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/rin721/go-scaffold-template/pkg/coordination"
	"github.com/rin721/go-scaffold-template/pkg/coordination/redislease"
)

func TestNewRejectsMissingClient(t *testing.T) {
	var missing *redis.Client
	for _, client := range []redis.UniversalClient{nil, missing} {
		if manager, err := redislease.New(client); manager != nil || !errors.Is(err, coordination.ErrUnavailable) {
			t.Fatalf("New(%T) = %v, %v, want unavailable", client, manager, err)
		}
	}
}

func TestManagersShareBorrowedClientAndProtectReplacementLease(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	first, err := redislease.New(client)
	if err != nil {
		t.Fatal(err)
	}
	second, err := redislease.New(client)
	if err != nil {
		t.Fatal(err)
	}
	if count := server.TotalConnectionCount(); count != 0 {
		t.Fatalf("New dialed Redis %d times", count)
	}
	if _, ok := first.(io.Closer); ok {
		t.Fatal("Manager exposes client Close")
	}
	ctx := t.Context()
	const key coordination.Key = "scheduler:test:reconcile"
	options := coordination.LeaseOptions{TTL: time.Second}
	previous, err := first.Acquire(ctx, key, options)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := previous.(io.Closer); ok {
		t.Fatal("Lease exposes client Close")
	}
	if _, err := second.Acquire(ctx, key, options); !errors.Is(err, coordination.ErrNotAcquired) {
		t.Fatalf("Acquire() conflict = %v, want ErrNotAcquired", err)
	}
	server.FastForward(600 * time.Millisecond)
	if err := previous.Renew(ctx, options); err != nil {
		t.Fatalf("Renew() error = %v", err)
	}
	server.FastForward(600 * time.Millisecond)
	if _, err := second.Acquire(ctx, key, options); !errors.Is(err, coordination.ErrNotAcquired) {
		t.Fatalf("Acquire() before renewed TTL expired = %v, want ErrNotAcquired", err)
	}
	server.FastForward(500 * time.Millisecond)
	current, err := second.Acquire(ctx, key, options)
	if err != nil {
		t.Fatalf("Acquire() after renewed TTL expired = %v", err)
	}
	if err := previous.Renew(ctx, options); !errors.Is(err, coordination.ErrLeaseLost) {
		t.Fatalf("stale Renew() error = %v, want ErrLeaseLost", err)
	}
	if err := previous.Release(ctx); !errors.Is(err, coordination.ErrLeaseLost) {
		t.Fatalf("stale Release() error = %v, want ErrLeaseLost", err)
	}
	if err := current.Renew(ctx, options); err != nil {
		t.Fatalf("new holder Renew() after stale operations error = %v", err)
	}
	if err := current.Release(ctx); err != nil {
		t.Fatalf("new holder Release() error = %v", err)
	}
	reacquired, err := first.Acquire(ctx, key, options)
	if err != nil {
		t.Fatalf("Acquire() after release = %v", err)
	}
	if err := reacquired.Release(ctx); err != nil {
		t.Fatal(err)
	}
	if err := client.Ping(ctx).Err(); err != nil {
		t.Fatalf("lease operations closed caller client: %v", err)
	}
}

func TestLeaseValidationAndProviderErrorsStayDistinguishable(t *testing.T) {
	for _, test := range []struct {
		name        string
		cause       error
		unavailable bool
	}{
		{name: "outage", cause: errors.New("provider I/O failed"), unavailable: true},
		{name: "cancellation", cause: context.Canceled},
		{name: "deadline", cause: context.DeadlineExceeded},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager, err := redislease.New(setNXFailure{cause: test.cause})
			if err != nil {
				t.Fatal(err)
			}
			_, err = manager.Acquire(t.Context(), "execution", coordination.LeaseOptions{TTL: time.Second})
			if !errors.Is(err, test.cause) || errors.Is(err, coordination.ErrUnavailable) != test.unavailable {
				t.Fatalf("Acquire() error = %v, want cause %v with unavailable=%t", err, test.cause, test.unavailable)
			}
		})
	}

	manager, err := redislease.New(setNXFailure{cause: errors.New("unexpected Redis I/O")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Acquire(t.Context(), "execution", coordination.LeaseOptions{TTL: time.Microsecond}); !errors.Is(err, coordination.ErrInvalidTTL) {
		t.Fatalf("Acquire() error = %v, want ErrInvalidTTL", err)
	}
}

type setNXFailure struct {
	redis.UniversalClient
	cause error
}

func (c setNXFailure) SetNX(context.Context, string, any, time.Duration) *redis.BoolCmd {
	return redis.NewBoolResult(false, c.cause)
}

// Package redislease 使用调用方持有的 Redis client 提供分布式执行权租约。
package redislease

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/rin721/go-scaffold-template/pkg/coordination"
)

const minimumLeaseTTL = time.Millisecond

var (
	renewLeaseScript = redis.NewScript(`
if redis.call("get", KEYS[1]) == ARGV[1] then
  return redis.call("pexpire", KEYS[1], ARGV[2])
end
return 0
`)
	releaseLeaseScript = redis.NewScript(`
if redis.call("get", KEYS[1]) == ARGV[1] then
  return redis.call("del", KEYS[1])
end
return 0
`)
)

// redisCommands 只保留租约所需的命令，Manager 与 Lease 均不持有连接关闭权。
type redisCommands interface {
	redis.Scripter
	SetNX(context.Context, string, any, time.Duration) *redis.BoolCmd
}

type manager struct{ client redisCommands }

// New 以调用方持有的 client 构造 Manager。构造不执行网络 I/O，调用方须在租约停止使用后关闭 client。
func New(client redis.UniversalClient) (coordination.Manager, error) {
	if nilClient(client) {
		return nil, fmt.Errorf("%w: redis lease client is nil", coordination.ErrUnavailable)
	}
	return &manager{client: client}, nil
}

func (m *manager) Acquire(ctx context.Context, key coordination.Key, options coordination.LeaseOptions) (coordination.Lease, error) {
	if err := validateLease(ctx, key, options); err != nil {
		return nil, err
	}
	token := uuid.NewString()
	acquired, err := m.client.SetNX(ctx, string(key), token, options.TTL).Result()
	if err != nil {
		return nil, backendError("acquire", err)
	}
	if !acquired {
		return nil, coordination.ErrNotAcquired
	}
	return &lease{client: m.client, key: string(key), token: token}, nil
}

type lease struct {
	client redisCommands
	key    string
	token  string
}

func (l *lease) Renew(ctx context.Context, options coordination.LeaseOptions) error {
	if err := validateLease(ctx, coordination.Key(l.key), options); err != nil {
		return err
	}
	updated, err := renewLeaseScript.Run(ctx, l.client, []string{l.key}, l.token, options.TTL.Milliseconds()).Int64()
	if err != nil {
		return backendError("renew", err)
	}
	if updated != 1 {
		return coordination.ErrLeaseLost
	}
	return nil
}

func (l *lease) Release(ctx context.Context) error {
	if ctx == nil {
		return coordination.ErrNilContext
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	released, err := releaseLeaseScript.Run(ctx, l.client, []string{l.key}, l.token).Int64()
	if err != nil {
		return backendError("release", err)
	}
	if released != 1 {
		return coordination.ErrLeaseLost
	}
	return nil
}

func validateLease(ctx context.Context, key coordination.Key, options coordination.LeaseOptions) error {
	if err := coordination.ValidateAcquire(ctx, key, options); err != nil {
		return err
	}
	if options.TTL < minimumLeaseTTL {
		return fmt.Errorf("%w: ttl must be at least %s", coordination.ErrInvalidTTL, minimumLeaseTTL)
	}
	return nil
}

func backendError(operation string, err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return fmt.Errorf("%w: redis lease %s: %w", coordination.ErrUnavailable, operation, err)
}

func nilClient(client redis.UniversalClient) bool {
	value := reflect.ValueOf(client)
	switch value.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

var _ coordination.Manager = (*manager)(nil)
var _ coordination.Lease = (*lease)(nil)

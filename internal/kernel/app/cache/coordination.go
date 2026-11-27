package cache

import (
	"context"
	"errors"
	"fmt"

	"github.com/rin721/go-scaffold-template/pkg/coordination"
)

type coordinationAccess struct{ backend Access }

func (a *coordinationAccess) Acquire(ctx context.Context, key coordination.Key, options coordination.LeaseOptions) (coordination.Lease, error) {
	if err := coordination.ValidateAcquire(ctx, key, options); err != nil {
		return nil, err
	}
	var acquired coordination.Lease
	err := a.backend.useCoordination(ctx, func(manager coordination.Manager) error {
		var err error
		acquired, err = manager.Acquire(ctx, key, options)
		return err
	})
	if err != nil {
		return nil, normalizeAccessError("acquire", err)
	}
	return &coordinationLeaseAccess{backend: a.backend, lease: acquired, key: key}, nil
}

type coordinationLeaseAccess struct {
	backend Access
	lease   coordination.Lease
	key     coordination.Key
}

func (l *coordinationLeaseAccess) Renew(ctx context.Context, options coordination.LeaseOptions) error {
	if err := coordination.ValidateAcquire(ctx, l.key, options); err != nil {
		return err
	}
	err := l.backend.useCoordination(ctx, func(coordination.Manager) error {
		return l.lease.Renew(ctx, options)
	})
	return normalizeAccessError("renew", err)
}

func (l *coordinationLeaseAccess) Release(ctx context.Context) error {
	if ctx == nil {
		return coordination.ErrNilContext
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	err := l.backend.useCoordination(ctx, func(coordination.Manager) error {
		return l.lease.Release(ctx)
	})
	return normalizeAccessError("release", err)
}

func normalizeAccessError(operation string, err error) error {
	if err == nil || errors.Is(err, coordination.ErrNotAcquired) || errors.Is(err, coordination.ErrLeaseLost) ||
		errors.Is(err, coordination.ErrInvalidKey) || errors.Is(err, coordination.ErrInvalidTTL) ||
		errors.Is(err, coordination.ErrNilContext) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return fmt.Errorf("%w: cache coordination %s: %w", coordination.ErrUnavailable, operation, err)
}

var _ coordination.Manager = (*coordinationAccess)(nil)
var _ coordination.Lease = (*coordinationLeaseAccess)(nil)

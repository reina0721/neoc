package cache

import (
	"context"
	"errors"

	"github.com/reina0721/neoc/internal/kernel/app/owned"
	"github.com/reina0721/neoc/internal/kernel/config"
)

// Open 打开缓存和执行权客户端，并保留禁用状态的语义。
func Open(ctx context.Context, snapshot config.Snapshot) (Access, func(context.Context) error, error) {
	cfg, err := decode(snapshot)
	if err != nil {
		return nil, nil, err
	}
	instance, err := build(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	if err := ready(ctx, instance); err != nil {
		return nil, nil, errors.Join(err, stop(ctx, instance))
	}
	owner := owned.New(instance, stop)
	return &access{delegate: owner}, owner.Close, nil
}

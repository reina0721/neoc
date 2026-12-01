package messaging

import (
	"context"
	"errors"
	"slices"

	"github.com/reina0721/neoc/internal/kernel/app/owned"
	"github.com/reina0721/neoc/internal/kernel/config"
)

// Open 准备尚未开放消费准入的消息资源。提交与回退由 Hub 协调。
func Open(ctx context.Context, snapshot config.Snapshot, dependencies Dependencies) (Output, func(context.Context) error, error) {
	cfg, err := decode(snapshot)
	if err != nil {
		return Output{}, nil, err
	}
	dependencies.InactiveRoutes = slices.Clone(dependencies.InactiveRoutes)
	instance, err := build(ctx, cfg, dependencies)
	if err != nil {
		return Output{}, nil, err
	}
	if err := ready(ctx, instance); err != nil {
		return Output{}, nil, errors.Join(err, stop(context.WithoutCancel(ctx), instance))
	}
	owner := owned.New(instance, stop)
	return Output{Publisher: &publisher{delegate: owner}, Control: &control{delegate: owner}, HandoffTimeout: cfg.HandoffTimeout}, owner.Close, nil
}

package alerting

import (
	"context"

	"github.com/reina0721/neoc/internal/kernel/app/owned"
	"github.com/reina0721/neoc/internal/kernel/config"
	pkgalerting "github.com/reina0721/neoc/pkg/alerting"
)

// Open 启动本代的告警队列。拥有者关闭队列时等待 worker 排空。
func Open(ctx context.Context, snapshot config.Snapshot, dependencies Dependencies) (pkgalerting.Notifier, func(context.Context) error, error) {
	cfg, err := decode(snapshot)
	if err != nil {
		return nil, nil, err
	}
	instance, err := build(ctx, cfg, dependencies)
	if err != nil {
		return nil, nil, err
	}
	if err := startWorker(ctx, instance); err != nil {
		return nil, nil, err
	}
	owner := owned.New(instance, stopWorker)
	return alertAccess{lease: owner}, owner.Close, nil
}

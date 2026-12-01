package execution

import (
	"context"
	"errors"

	"github.com/reina0721/neoc/internal/kernel/app/owned"
	"github.com/reina0721/neoc/internal/kernel/config"
	pkglogger "github.com/reina0721/neoc/pkg/logger"
)

// Open 创建一次调用或一个运行代可复用的执行后端。
func Open(ctx context.Context, snapshot config.Snapshot, logger pkglogger.Logger) (Access, func(context.Context) error, error) {
	if logger == nil {
		return nil, nil, errors.New("execution logger is nil")
	}
	cfg, err := decode(snapshot)
	if err != nil {
		return nil, nil, err
	}
	instance, err := build(ctx, cfg, logger)
	if err != nil {
		return nil, nil, err
	}
	if err := ready(ctx, instance); err != nil {
		return nil, nil, err
	}
	owner := owned.New(instance, nil)
	return &access{delegate: owner}, owner.Close, nil
}

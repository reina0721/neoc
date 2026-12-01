package storage

import (
	"context"
	"errors"

	"github.com/reina0721/neoc/internal/kernel/app/owned"
	"github.com/reina0721/neoc/internal/kernel/config"
	pkgstorage "github.com/reina0721/neoc/pkg/storage"
)

// Open 创建当前配置选定的存储端口。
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
		return nil, nil, errors.Join(err, instance.Close())
	}
	owner := owned.New(instance, func(_ context.Context, manager *pkgstorage.StorageManager) error { return manager.Close() })
	return &access{delegate: owner}, owner.Close, nil
}

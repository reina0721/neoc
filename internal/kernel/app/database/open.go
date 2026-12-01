package database

import (
	"context"
	"errors"
	"fmt"

	"github.com/reina0721/neoc/internal/kernel/app/owned"
	"github.com/reina0721/neoc/internal/kernel/config"
	pkgdatabase "github.com/reina0721/neoc/pkg/database"
)

// Open 打开并检查连接池，关闭权仅归调用方。
func Open(ctx context.Context, snapshot config.Snapshot) (Access, func(context.Context) error, error) {
	cfg, err := Decode(snapshot)
	if err != nil {
		return nil, nil, err
	}
	options := cfg.PackageConfig()
	instance, err := pkgdatabase.NewGORM(ctx, &options)
	if err != nil {
		return nil, nil, err
	}
	if err := instance.Ping(ctx); err != nil {
		return nil, nil, errors.Join(fmt.Errorf("verify database readiness: %w", err), instance.Close())
	}
	owner := owned.New(instance, func(_ context.Context, resource pkgdatabase.Resource) error { return resource.Close() })
	return &access{delegate: owner}, owner.Close, nil
}

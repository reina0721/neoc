package i18n

import (
	"context"

	"github.com/reina0721/neoc/internal/kernel/config"
	pkgi18n "github.com/reina0721/neoc/pkg/i18n"
)

// Open 根据快照和当前编译目录创建只读译者。
func Open(ctx context.Context, snapshot config.Snapshot, catalog pkgi18n.Catalog) (pkgi18n.Translator, error) {
	cfg, err := decode(snapshot)
	if err != nil {
		return nil, err
	}
	return build(ctx, cfg, catalog)
}

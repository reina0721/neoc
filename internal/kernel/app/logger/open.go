package logger

import (
	"context"
	"github.com/reina0721/neoc/internal/kernel/app"
	"github.com/reina0721/neoc/internal/kernel/config"
	pkglogger "github.com/reina0721/neoc/pkg/logger"
)

// Configuration 返回日志段的静态契约，供默认值生成与启动前校验使用。
func Configuration() (config.Binding, error) {
	source, err := app.Configured(ConfigPath, decode, defaults{})
	if err != nil {
		return config.Binding{}, err
	}
	return source.Binding(ID), nil
}

// Open 打开当前配置的日志输出。拥有者完成提交后切换日志目标。
func Open(ctx context.Context, snapshot config.Snapshot) (pkglogger.Logger, func(context.Context) error, error) {
	if ctx == nil {
		return nil, nil, app.ErrNilContext
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	cfg, err := decode(snapshot)
	if err != nil {
		return nil, nil, err
	}
	options := cfg.packageConfig()
	resource, err := pkglogger.New(&options)
	if err != nil {
		return nil, nil, err
	}
	return resource, func(context.Context) error { return resource.Close() }, nil
}

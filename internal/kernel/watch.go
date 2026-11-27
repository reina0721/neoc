package kernel

import (
	"context"
	"fmt"

	"github.com/reina0721/neoc/internal/kernel/config"
)

// Watch 持续监听 FileSource，并由唯一 Coordinator 加载每个候选。
func (c *Coordinator) Watch(ctx context.Context, onReloadError func(error)) error {
	return c.watch(ctx, onReloadError, nil)
}

func (c *Coordinator) watch(ctx context.Context, onReloadError func(error), ready chan<- struct{}) error {
	if ctx == nil {
		return ErrNilContext
	}
	if onReloadError == nil {
		return fmt.Errorf("kernel reload error callback is nil")
	}
	c.runtime.mu.Lock()
	state := c.runtime.state
	c.runtime.mu.Unlock()
	if state != kernelRunning {
		if state == kernelStopped {
			return ErrStopped
		}
		return ErrNotRunning
	}
	paths := c.loader.FilePaths()
	if len(paths) == 0 {
		return fmt.Errorf("kernel has no file config source")
	}

	return config.WatchReload(ctx, paths, c.runtime.options.Debounce, config.ReloadWatchCallbacks{
		Ready: ready,
		Reload: func(ctx context.Context) error {
			_, err := c.Reload(ctx)
			return err
		},
		OnReloadError: onReloadError,
	})
}

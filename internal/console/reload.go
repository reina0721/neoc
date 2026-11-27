package console

import (
	"context"
	"fmt"
	"time"

	"github.com/rin721/go-scaffold-template/components/httpserver"
	"github.com/rin721/go-scaffold-template/components/reload"
	"github.com/rin721/go-scaffold-template/internal/kernel"
	"github.com/rin721/go-scaffold-template/internal/kernel/config"
)

// consoleGenerationCoordinator 连接通用代际协调器和 Console 的配置与 HTTP 诊断。
type consoleGenerationCoordinator struct {
	*reload.Coordinator[config.Snapshot]
	loader   *config.Loader
	debounce time.Duration
	factory  *applicationGenerationFactory
}

func newConsoleGenerationCoordinator(loader *config.Loader, bindings []config.Binding, factory *applicationGenerationFactory, options kernel.Options) (*consoleGenerationCoordinator, error) {
	if loader == nil || factory == nil || options.Logging == nil {
		return nil, fmt.Errorf("console generation loader, factory and logging are required")
	}
	if options.Debounce < 0 {
		return nil, fmt.Errorf("console generation debounce must be non-negative")
	}
	debounce := options.Debounce
	if debounce == 0 {
		debounce = kernel.DefaultDebounce
	}
	bindings = append([]config.Binding(nil), bindings...)
	if err := config.ValidateRegistrations(bindings...); err != nil {
		return nil, fmt.Errorf("validate generation config bindings: %w", err)
	}
	core, err := reload.New(reload.Options[config.Snapshot]{
		Load: func(ctx context.Context) (config.Snapshot, error) {
			snapshot, err := loader.Load(ctx)
			if err == nil {
				err = config.ValidateCandidate(snapshot, bindings...)
			}
			return snapshot, err
		},
		Digest: config.Snapshot.Digest, Provenance: config.Snapshot.Provenance,
		ChangedSections: func(previous, candidate config.Snapshot) ([]string, error) {
			return changedConfigSections(previous, candidate, bindings)
		},
		Factory: factory, Logger: options.Logging.Logger(), Timeout: options.ReloadTimeout,
	})
	if err != nil {
		return nil, err
	}
	return &consoleGenerationCoordinator{Coordinator: core, loader: loader, debounce: debounce, factory: factory}, nil
}

type consoleGenerationDiagnostics struct {
	reload.Diagnostics
	httpserver.Snapshot
	ManagementBoundAddress string
	RetiringAddress        string
	RetiringConnections    int64
	RetiringRequests       int64
}

func (c *consoleGenerationCoordinator) Diagnostics() consoleGenerationDiagnostics {
	diagnostics := c.Coordinator.Diagnostics()
	result := consoleGenerationDiagnostics{Diagnostics: diagnostics}
	current, retiring := c.factory.diagnosticGenerations(diagnostics.CurrentGeneration, diagnostics.RetiringGeneration)
	if current != nil {
		result.Snapshot = current.route.Snapshot()
		result.ManagementBoundAddress = current.managementRoute.Snapshot().BoundAddress
	}
	if retiring != nil {
		status := retiring.route.Snapshot()
		result.RetiringAddress = status.BoundAddress
		result.RetiringConnections = status.ActiveConnections
		result.RetiringRequests = status.ActiveRequests
	}
	return result
}

// Watch 监听配置文件并以容量一的 latest-wins 通知串行触发完整 reload。
func (c *consoleGenerationCoordinator) Watch(ctx context.Context, onReloadError func(error), ready chan<- struct{}) error {
	if ctx == nil {
		return reload.ErrNilContext
	}
	if onReloadError == nil {
		return fmt.Errorf("application generation reload error callback is nil")
	}
	paths := c.loader.FilePaths()
	if len(paths) == 0 {
		return fmt.Errorf("application generation has no file config source")
	}
	changes := make(chan struct{}, 1)
	notify := func() {
		select {
		case changes <- struct{}{}:
		default:
		}
	}
	watchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	watchDone := make(chan error, 1)
	go func() {
		watchDone <- config.WatchFiles(watchCtx, paths, c.debounce, config.WatchCallbacks{
			OnReady: func() {
				notify()
				if ready != nil {
					close(ready)
					ready = nil
				}
			},
			OnChange: notify,
		})
	}()
	for {
		select {
		case <-ctx.Done():
			cancel()
			return <-watchDone
		case err := <-watchDone:
			if ctx.Err() != nil {
				return nil
			}
			if err == nil {
				return fmt.Errorf("application generation watcher stopped unexpectedly")
			}
			return err
		case <-changes:
			if _, err := c.Reload(ctx); err != nil && ctx.Err() == nil {
				onReloadError(err)
			}
		}
	}
}

func changedConfigSections(previous, candidate config.Snapshot, bindings []config.Binding) ([]string, error) {
	seen := make(map[string]struct{}, len(bindings))
	changed := make([]string, 0, len(bindings))
	for _, binding := range bindings {
		if _, exists := seen[binding.ConfigPath]; exists {
			continue
		}
		seen[binding.ConfigPath] = struct{}{}
		before, err := previous.SectionDigest(binding.ConfigPath)
		if err != nil {
			return nil, err
		}
		after, err := candidate.SectionDigest(binding.ConfigPath)
		if err != nil {
			return nil, err
		}
		if before != after {
			changed = append(changed, binding.ConfigPath)
		}
	}
	return changed, nil
}

package console

import (
	"context"
	"errors"
	"fmt"
	"github.com/reina0721/neoc/internal/kernel/app/owned"
	"golang.org/x/sync/semaphore"
	"strings"
	"sync"

	"github.com/reina0721/neoc/internal/kernel"
	"github.com/reina0721/neoc/internal/kernel/app"
	cacheapp "github.com/reina0721/neoc/internal/kernel/app/cache"
	databaseapp "github.com/reina0721/neoc/internal/kernel/app/database"
	executionapp "github.com/reina0721/neoc/internal/kernel/app/execution"
	loggerapp "github.com/reina0721/neoc/internal/kernel/app/logger"
	storageapp "github.com/reina0721/neoc/internal/kernel/app/storage"
	"github.com/reina0721/neoc/internal/kernel/config"
	kernellogging "github.com/reina0721/neoc/internal/kernel/logging"
	pkgi18n "github.com/reina0721/neoc/pkg/i18n"
	pkglogger "github.com/reina0721/neoc/pkg/logger"
)

// resourceBuilder 返回实例及其终结动作。完全由内存承载的值可省略终结动作。
type resourceBuilder[T any] func(context.Context) (T, func(context.Context) error, error)

type resourcePool[T any] struct {
	name      string
	mu        sync.Mutex
	byID      map[string]*resourceEntry[T]
	buildGate *semaphore.Weighted
}

type resourceEntry[T any] struct {
	value T
	close func(context.Context) error
	refs  int
}

type resourceHandle[T any] struct {
	pool   *resourcePool[T]
	digest string
	entry  *resourceEntry[T]

	mu       sync.Mutex
	released bool
	closeErr error
}

func newResourcePool[T any](name string) *resourcePool[T] {
	return &resourcePool[T]{name: name, byID: make(map[string]*resourceEntry[T]), buildGate: semaphore.NewWeighted(1)}
}

func (p *resourcePool[T]) acquire(ctx context.Context, digest string, build resourceBuilder[T]) (*resourceHandle[T], bool, error) {
	if p == nil || p.name == "" {
		return nil, false, fmt.Errorf("resource pool is invalid")
	}
	if ctx == nil {
		return nil, false, fmt.Errorf("resource pool %s context is nil", p.name)
	}
	if digest == "" {
		return nil, false, fmt.Errorf("resource pool %s digest is empty", p.name)
	}
	if build == nil {
		return nil, false, fmt.Errorf("resource pool %s builder is nil", p.name)
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if existing := p.borrowExisting(digest); existing != nil {
		return existing, true, nil
	}
	// 同类资源的构造串行；已有摘要的借用和归还不等待构造 I/O。
	if err := p.buildGate.Acquire(ctx, 1); err != nil {
		return nil, false, err
	}
	defer p.buildGate.Release(1)
	if existing := p.borrowExisting(digest); existing != nil {
		return existing, true, nil
	}
	value, closeResource, err := build(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("build %s resource: %w", p.name, err)
	}
	entry := &resourceEntry[T]{value: value, close: closeResource, refs: 1}
	p.mu.Lock()
	p.byID[digest] = entry
	p.mu.Unlock()
	return &resourceHandle[T]{pool: p, digest: digest, entry: entry}, false, nil
}

func (p *resourcePool[T]) borrowExisting(digest string) *resourceHandle[T] {
	p.mu.Lock()
	defer p.mu.Unlock()
	entry := p.byID[digest]
	if entry == nil {
		return nil
	}
	entry.refs++
	return &resourceHandle[T]{pool: p, digest: digest, entry: entry}
}

func (h *resourceHandle[T]) value() T {
	return h.entry.value
}

func (h *resourceHandle[T]) release(ctx context.Context) error {
	if h == nil || h.pool == nil || h.entry == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.released {
		if errors.Is(h.closeErr, owned.ErrDrainPending) {
			h.closeErr = h.entry.close(ctx)
		}
		return h.closeErr
	}
	h.released = true
	p := h.pool
	p.mu.Lock()
	current := p.byID[h.digest]
	if current != h.entry || current.refs <= 0 {
		p.mu.Unlock()
		return fmt.Errorf("resource pool %s reference invariant failed", p.name)
	}
	current.refs--
	if current.refs > 0 {
		p.mu.Unlock()
		return nil
	}
	delete(p.byID, h.digest)
	closeResource := current.close
	p.mu.Unlock()
	if closeResource == nil {
		return nil
	}
	if err := closeResource(ctx); err != nil {
		h.closeErr = fmt.Errorf("close %s resource: %w", p.name, err)
		return h.closeErr
	}
	return nil
}

func (p *resourcePool[T]) remaining() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.byID)
}

// generationResource 保有每代独占的运行端口和终结责任。
type generationResource[T any] struct {
	output T
	close  func(context.Context) error
}

func generationOwns[T any](output T, close func(context.Context) error, err error) (*generationResource[T], error) {
	if err != nil {
		return nil, err
	}
	return &generationResource[T]{output: output, close: close}, nil
}

type immutableComponent[T any] struct {
	coordinator *kernel.Coordinator
	output      T
}

// acquireConfiguredResource 只按声明自己的配置节复用资源。
// 此入口用于依赖在工厂生命周期内固定的定义，避免跨代复用时捕获旧代对象。
func acquireConfiguredResource[T any](
	ctx context.Context,
	generation *applicationGeneration,
	pool *resourcePool[T],
	definition app.Definition[T],
) (*resourceHandle[T], error) {
	binding, configured := app.Configuration(definition)
	if !configured {
		return nil, fmt.Errorf("pooled component %s has no configuration binding", pool.name)
	}
	digest, err := generation.snapshot.SectionDigest(binding.ConfigPath)
	if err != nil {
		return nil, fmt.Errorf("digest component %s configuration: %w", binding.CapabilityID, err)
	}
	handle, reused, err := pool.acquire(ctx, digest, func(ctx context.Context) (T, func(context.Context) error, error) {
		component, err := startConfiguredComponent(ctx, generation.snapshot, generation.factory.logging, definition, binding)
		if err != nil {
			var zero T
			return zero, nil, err
		}
		return component.output, component.close, nil
	})
	if err != nil {
		return nil, err
	}
	generation.recordResource(binding.CapabilityID, reused)
	return handle, nil
}

func startImmutableComponent[T any](
	ctx context.Context,
	snapshot config.Snapshot,
	logging *kernellogging.Manager,
	definition app.Definition[T],
) (*immutableComponent[T], error) {
	binding, configured := app.Configuration(definition)
	if !configured {
		return nil, fmt.Errorf("immutable component has no configuration binding")
	}
	return startConfiguredComponent(ctx, snapshot, logging, definition, binding)
}

func startConfiguredComponent[T any](
	ctx context.Context,
	snapshot config.Snapshot,
	logging *kernellogging.Manager,
	definition app.Definition[T],
	binding config.Binding,
) (*immutableComponent[T], error) {
	isolated, err := isolateComponentSnapshot(ctx, snapshot, binding.ConfigPath)
	if err != nil {
		return nil, fmt.Errorf("isolate component %s configuration: %w", binding.CapabilityID, err)
	}
	loader := config.New(config.MapSource("application-generation", isolated.Data()))
	return startComponent(ctx, loader, logging, definition)
}

func startFixedComponent[T any](
	ctx context.Context,
	logging *kernellogging.Manager,
	definition app.Definition[T],
) (*immutableComponent[T], error) {
	loader := config.New(config.MapSource("application-generation-fixed", map[string]any{}))
	return startComponent(ctx, loader, logging, definition)
}

func startComponent[T any](
	ctx context.Context,
	loader *config.Loader,
	logging *kernellogging.Manager,
	definition app.Definition[T],
) (*immutableComponent[T], error) {
	runtime, err := kernel.New(loader, kernel.Options{Logging: logging})
	if err != nil {
		return nil, err
	}
	plan := app.NewPlan()
	added, err := app.Add(plan, definition)
	if err != nil {
		return nil, err
	}
	frozen, err := plan.Freeze()
	if err != nil {
		return nil, err
	}
	if err := runtime.Install(frozen); err != nil {
		return nil, err
	}
	coordinator, err := kernel.NewCoordinator(runtime)
	if err != nil {
		return nil, err
	}
	if err := coordinator.Start(ctx); err != nil {
		return nil, err
	}
	return &immutableComponent[T]{coordinator: coordinator, output: added.Output}, nil
}

func (c *immutableComponent[T]) close(ctx context.Context) error {
	if c == nil || c.coordinator == nil {
		return nil
	}
	return c.coordinator.Stop(ctx)
}

func startImmutableLogger(
	ctx context.Context,
	snapshot config.Snapshot,
	baseline *kernellogging.Manager,
) (*immutableComponent[pkglogger.Logger], error) {
	local, err := kernellogging.New(baseline.Logger())
	if err != nil {
		return nil, err
	}
	replacement, err := loggerapp.Replacement()
	if err != nil {
		return nil, err
	}
	binding, configured := app.ReplacementConfiguration(replacement)
	if !configured {
		return nil, fmt.Errorf("configured logger replacement has no configuration binding")
	}
	isolated, err := isolateComponentSnapshot(ctx, snapshot, binding.ConfigPath)
	if err != nil {
		return nil, fmt.Errorf("isolate configured logger replacement: %w", err)
	}
	loader := config.New(config.MapSource("application-generation", isolated.Data()))
	runtime, err := kernel.New(loader, kernel.Options{Logging: local})
	if err != nil {
		return nil, err
	}
	plan := app.NewPlan()
	builtin, err := app.Value[kernellogging.Target](kernel.BuiltinLoggerID, local)
	if err != nil {
		return nil, err
	}
	added, err := app.Add(plan, builtin)
	if err != nil {
		return nil, err
	}
	if err := app.Replace(plan, added.Binding, replacement); err != nil {
		return nil, err
	}
	frozen, err := plan.Freeze()
	if err != nil {
		return nil, err
	}
	if err := runtime.Install(frozen); err != nil {
		return nil, err
	}
	coordinator, err := kernel.NewCoordinator(runtime)
	if err != nil {
		return nil, err
	}
	if err := coordinator.Start(ctx); err != nil {
		return nil, err
	}
	return &immutableComponent[pkglogger.Logger]{coordinator: coordinator, output: local.Logger()}, nil
}

// isolateComponentSnapshot 只保留目标 binding 所属的顶层配置对象。
// 独立 immutable component 仍执行自己的严格未知字段校验，但不会把同一
// Application Generation 中由其他 owner 管理的配置节误判为未知配置。
func isolateComponentSnapshot(ctx context.Context, snapshot config.Snapshot, path string) (config.Snapshot, error) {
	if ctx == nil {
		return config.Snapshot{}, fmt.Errorf("component snapshot context is nil")
	}
	trimmed := strings.Trim(path, ".")
	if trimmed == "" {
		return config.Snapshot{}, fmt.Errorf("component config path is empty")
	}
	root := strings.SplitN(trimmed, ".", 2)[0]
	values := make(map[string]any, 1)
	if value, exists := snapshot.Value(root); exists {
		values[root] = value
	}
	return config.New(config.MapSource("application-generation-section", values)).Load(ctx)
}

func releaseGenerationResources(
	ctx context.Context,
	storage *resourceHandle[storageapp.Access],
	i18n *resourceHandle[pkgi18n.Translator],
	cache *resourceHandle[cacheapp.Access],
	database *resourceHandle[databaseapp.Access],
	logging *resourceHandle[pkglogger.Logger],
	execution *resourceHandle[executionapp.Access],
) error {
	executionErr := execution.release(ctx)
	if errors.Is(executionErr, owned.ErrDrainPending) {
		return executionErr
	}
	return errors.Join(executionErr, storage.release(ctx), i18n.release(ctx), cache.release(ctx), database.release(ctx), logging.release(ctx))
}

package console

import (
	"context"
	"errors"
	"fmt"
	"sync"

	cacheapp "github.com/reina0721/neoc/internal/kernel/app/cache"
	databaseapp "github.com/reina0721/neoc/internal/kernel/app/database"
	executionapp "github.com/reina0721/neoc/internal/kernel/app/execution"
	"github.com/reina0721/neoc/internal/kernel/app/owned"
	storageapp "github.com/reina0721/neoc/internal/kernel/app/storage"
	"github.com/reina0721/neoc/internal/kernel/config"
	pkgi18n "github.com/reina0721/neoc/pkg/i18n"
	pkglogger "github.com/reina0721/neoc/pkg/logger"
	"golang.org/x/sync/semaphore"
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

func acquireConfiguredResource[T any](ctx context.Context, generation *applicationGeneration, pool *resourcePool[T], path string, open func(context.Context, config.Snapshot) (T, func(context.Context) error, error)) (*resourceHandle[T], error) {
	digest, err := generation.snapshot.SectionDigest(path)
	if err != nil {
		return nil, fmt.Errorf("digest %s configuration: %w", path, err)
	}
	handle, reused, err := pool.acquire(ctx, digest, func(ctx context.Context) (T, func(context.Context) error, error) {
		return open(ctx, generation.snapshot)
	})
	if err != nil {
		return nil, err
	}
	generation.recordResource(pool.name, reused)
	return handle, nil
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

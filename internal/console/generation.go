package console

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/rin721/go-scaffold-template/components/httpserver"
	"github.com/rin721/go-scaffold-template/components/reload"
	"github.com/rin721/go-scaffold-template/internal/console/extensionapi"
	"github.com/rin721/go-scaffold-template/internal/console/modules/auth"
	authconfig "github.com/rin721/go-scaffold-template/internal/console/modules/auth/binding/config"
	"github.com/rin721/go-scaffold-template/internal/console/modules/iam"
	"github.com/rin721/go-scaffold-template/internal/console/modules/navigation"
	"github.com/rin721/go-scaffold-template/internal/console/modules/ops"
	opsmodel "github.com/rin721/go-scaffold-template/internal/console/modules/ops/model"
	"github.com/rin721/go-scaffold-template/internal/console/modules/organization"
	"github.com/rin721/go-scaffold-template/internal/console/wiring"
	cacheapp "github.com/rin721/go-scaffold-template/internal/kernel/app/cache"
	databaseapp "github.com/rin721/go-scaffold-template/internal/kernel/app/database"
	executionapp "github.com/rin721/go-scaffold-template/internal/kernel/app/execution"
	messagingapp "github.com/rin721/go-scaffold-template/internal/kernel/app/messaging"
	scheduleapp "github.com/rin721/go-scaffold-template/internal/kernel/app/schedule"
	storageapp "github.com/rin721/go-scaffold-template/internal/kernel/app/storage"
	kernelcomposition "github.com/rin721/go-scaffold-template/internal/kernel/composition"
	"github.com/rin721/go-scaffold-template/internal/kernel/config"
	kernellogging "github.com/rin721/go-scaffold-template/internal/kernel/logging"
	"github.com/rin721/go-scaffold-template/internal/webuihost"
	pkgalerting "github.com/rin721/go-scaffold-template/pkg/alerting"
	"github.com/rin721/go-scaffold-template/pkg/clock"
	"github.com/rin721/go-scaffold-template/pkg/httpx"
	"github.com/rin721/go-scaffold-template/pkg/i18n"
	"github.com/rin721/go-scaffold-template/pkg/idgen"
	"github.com/rin721/go-scaffold-template/pkg/logger"
	pkgobservability "github.com/rin721/go-scaffold-template/pkg/observability"
	"github.com/rin721/go-scaffold-template/pkg/supervisor"
)

type applicationGenerationFactory struct {
	logging           *kernellogging.Manager
	clock             clock.Clock
	idGenerator       idgen.Generator
	blueprint         *applicationBlueprint
	hub               *httpserver.ListenerHub
	managementHub     *httpserver.ListenerHub
	scheduleHub       *scheduleapp.Hub
	messagingHub      *messagingapp.Hub
	opsRuntime        *opsRuntimeSource
	applicationName   string
	runtimeExtensions func(wiring.RuntimeDependencies) ([]extensionapi.Runtime, error)

	loggerPool    *resourcePool[logger.Logger]
	databasePool  *resourcePool[databaseapp.Access]
	cachePool     *resourcePool[cacheapp.Access]
	i18nPool      *resourcePool[i18n.Translator]
	storagePool   *resourcePool[storageapp.Access]
	executionPool *resourcePool[executionapp.Access]
	metricsPool   *resourcePool[pkgobservability.Metrics]

	nextID    atomic.Uint64
	failures  chan error
	currentMu sync.RWMutex
	current   *applicationGeneration
	retiring  *applicationGeneration
	build     opsmodel.BuildInfo

	// webUIBuild 记录托管前构建是否已在本进程尝试过；reload 不重复构建。
	webUIBuildMu   sync.Mutex
	webUIBuildDone bool
}

type applicationGeneration struct {
	factory   *applicationGenerationFactory
	blueprint *applicationBlueprint
	id        uint64
	snapshot  config.Snapshot

	logger    *resourceHandle[logger.Logger]
	database  *resourceHandle[databaseapp.Access]
	cache     *resourceHandle[cacheapp.Access]
	i18n      *resourceHandle[i18n.Translator]
	storage   *resourceHandle[storageapp.Access]
	execution *resourceHandle[executionapp.Access]
	metrics   *resourceHandle[pkgobservability.Metrics]
	telemetry *immutableComponent[pkgobservability.Telemetry]
	alerting  *immutableComponent[pkgalerting.Notifier]
	scheduler *immutableComponent[scheduleapp.Access]
	messaging *immutableComponent[messagingapp.Output]

	authModule         auth.Module
	iamModule          iam.HTTPModule
	organizationModule organization.HTTPModule
	navigationModule   navigation.HTTPModule
	opsModule          ops.Module
	participants       []supervisor.Participant
	route              *httpserver.PreparedRoute
	server             *httpx.Server
	runDone            chan struct{}
	runErr             error
	managementRoute    *httpserver.PreparedRoute
	managementServer   *httpx.Server
	managementRunDone  chan struct{}
	managementRunErr   error

	resourceStats       reload.ResourceStats
	stopping            atomic.Bool
	settleMu            sync.Mutex
	participantStopDone bool
	participantStopErr  error
	mu                  sync.Mutex
	committed           bool
	current             atomic.Bool
	settled             bool
	terminalErr         error
	messagingPrevious   *applicationGeneration
}

func newApplicationGenerationFactory(logging *kernellogging.Manager, applicationName string, currentClock clock.Clock, ids idgen.Generator, provided ...*applicationBlueprint) (*applicationGenerationFactory, error) {
	if logging == nil {
		return nil, fmt.Errorf("application generation logging manager is nil")
	}
	if applicationName == "" {
		return nil, fmt.Errorf("application generation application name is empty")
	}
	if nilDependency(currentClock) {
		return nil, fmt.Errorf("application generation clock is nil")
	}
	if nilDependency(ids) {
		return nil, fmt.Errorf("application generation id generator is nil")
	}
	var blueprint *applicationBlueprint
	if len(provided) > 1 {
		return nil, fmt.Errorf("application generation accepts at most one blueprint")
	}
	if len(provided) == 1 {
		blueprint = provided[0]
	}
	if blueprint == nil {
		var err error
		blueprint, err = newApplicationBlueprint()
		if err != nil {
			return nil, err
		}
	}
	hub, err := httpserver.NewListenerHub(0)
	if err != nil {
		return nil, err
	}
	managementHub, err := httpserver.NewListenerHub(0)
	if err != nil {
		return nil, err
	}
	factory := &applicationGenerationFactory{
		logging: logging, clock: currentClock, idGenerator: ids, blueprint: blueprint, hub: hub, managementHub: managementHub,
		scheduleHub: scheduleapp.NewHub(), messagingHub: messagingapp.NewHub(), applicationName: applicationName,
		runtimeExtensions: wiring.RuntimeExtensions,
		build:             opsmodel.BuildInfo{Version: "test", Commit: "unknown", BuildTime: "unknown", GoVersion: runtime.Version(), Dirty: true},
		loggerPool:        newResourcePool[logger.Logger]("logger"),
		databasePool:      newResourcePool[databaseapp.Access]("database"),
		cachePool:         newResourcePool[cacheapp.Access]("cache"),
		i18nPool:          newResourcePool[i18n.Translator]("i18n"),
		storagePool:       newResourcePool[storageapp.Access]("storage"),
		executionPool:     newResourcePool[executionapp.Access]("execution"),
		metricsPool:       newResourcePool[pkgobservability.Metrics]("observability.metrics"),
		failures:          make(chan error, 8),
	}
	factory.opsRuntime = &opsRuntimeSource{}
	return factory, nil
}

func (f *applicationGenerationFactory) Prepare(
	ctx context.Context,
	snapshot config.Snapshot,
	previous reload.ActiveGeneration[config.Snapshot],
) (reload.PreparedGeneration[config.Snapshot], error) {
	if ctx == nil {
		return nil, fmt.Errorf("application generation prepare context is nil")
	}
	generation := &applicationGeneration{
		factory: f, blueprint: f.blueprint, id: f.nextID.Add(1), snapshot: snapshot, runDone: make(chan struct{}), managementRunDone: make(chan struct{}),
	}
	// 返回已构造的候选以便换代协调器在失败时调用 Abort，统一清理部分成功的资源。

	webUIHostConfig, err := webuihost.Decode(snapshot)
	if err != nil {
		return generation, err
	}
	if err := f.ensureWebUIHostAssets(ctx, webUIHostConfig, snapshot); err != nil {
		return generation, err
	}
	// 托管模式下目录必须可用；在候选资源与参与者启动前快速失败，
	// 避免生产环境在缺失产物时继续申请资源或访问外部依赖。
	if webUIHostConfig.Hosting.Enabled {
		if err := webuihost.ValidateDir(webUIHostConfig.Hosting.Dir); err != nil {
			return generation, fmt.Errorf("webui hosting assets are unavailable: %w; run `go run ./cmd/app webui build` first or configure webui.hosting.dir", err)
		}
	}

	if err := generation.prepareSharedResources(ctx); err != nil {
		return generation, err
	}
	authConfig, err := authconfig.Decode(snapshot, f.blueprint.developmentGrants...)
	if err != nil {
		return generation, err
	}
	httpConfig, err := kernelcomposition.HTTPServerConfig(snapshot)
	if err != nil {
		return generation, err
	}
	identity, databaseAccess, err := generation.prepareRequiredModules(ctx, authConfig, httpConfig)
	if err != nil {
		return generation, err
	}
	if err := generation.prepareExecutionAndMessaging(ctx); err != nil {
		return generation, err
	}
	apiRoutes, err := generation.prepareModuleRoutesAndTasks(ctx, authConfig, identity, databaseAccess)
	if err != nil {
		return generation, err
	}
	if err := generation.prepareHTTP(ctx, webUIHostConfig, httpConfig, apiRoutes); err != nil {
		return generation, err
	}
	return generation, nil
}

func (f *applicationGenerationFactory) Failures() <-chan error { return f.failures }

func (f *applicationGenerationFactory) Stop(ctx context.Context) error {
	var joined error
	joined = errors.Join(joined, f.messagingHub.Stop(ctx))
	joined = errors.Join(joined, f.scheduleHub.Stop(ctx))
	joined = errors.Join(joined, f.hub.Stop(ctx))
	joined = errors.Join(joined, f.managementHub.Stop(ctx))
	remaining := map[string]int{
		"logger": f.loggerPool.remaining(), "database": f.databasePool.remaining(),
		"cache": f.cachePool.remaining(), "i18n": f.i18nPool.remaining(), "storage": f.storagePool.remaining(),
		"execution": f.executionPool.remaining(), "observability.metrics": f.metricsPool.remaining(),
	}
	for owner, count := range remaining {
		if count != 0 {
			joined = errors.Join(joined, fmt.Errorf("resource pool %s retains %d entries", owner, count))
		}
	}
	return joined
}

func (f *applicationGenerationFactory) currentGeneration() *applicationGeneration {
	f.currentMu.RLock()
	defer f.currentMu.RUnlock()
	return f.current
}

func (f *applicationGenerationFactory) setCurrent(generation, previous *applicationGeneration) {
	f.currentMu.Lock()
	f.current = generation
	f.retiring = previous
	f.currentMu.Unlock()
}

func (f *applicationGenerationFactory) clearCurrent(generation *applicationGeneration) {
	f.currentMu.Lock()
	if f.current == generation {
		f.current = nil
	}
	if f.retiring == generation {
		f.retiring = nil
	}
	f.currentMu.Unlock()
}

func (f *applicationGenerationFactory) diagnosticGenerations(currentID, retiringID uint64) (current, retiring *applicationGeneration) {
	f.currentMu.RLock()
	defer f.currentMu.RUnlock()
	for _, generation := range []*applicationGeneration{f.current, f.retiring} {
		if generation == nil {
			continue
		}
		if generation.id == currentID {
			current = generation
		}
		if generation.id == retiringID {
			retiring = generation
		}
	}
	return current, retiring
}

func (g *applicationGeneration) ID() uint64 { return g.id }

func (g *applicationGeneration) Snapshot() config.Snapshot { return g.snapshot }

func (g *applicationGeneration) BoundAddress() string {
	return g.route.Snapshot().BoundAddress
}

func (g *applicationGeneration) ResourceStats() reload.ResourceStats {
	return reload.ResourceStats{
		Reused: append([]string(nil), g.resourceStats.Reused...),
		Built:  append([]string(nil), g.resourceStats.Built...),
	}
}

func (g *applicationGeneration) recordResource(owner string, reused bool) {
	if reused {
		g.resourceStats.Reused = append(g.resourceStats.Reused, owner)
		return
	}
	g.resourceStats.Built = append(g.resourceStats.Built, owner)
}

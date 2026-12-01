package console

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/reina0721/neoc/components/httpserver"
	"github.com/reina0721/neoc/components/reload"
	"github.com/reina0721/neoc/internal/assembly"
	"github.com/reina0721/neoc/internal/console/extensionapi"
	"github.com/reina0721/neoc/internal/console/modules/auth"
	authconfig "github.com/reina0721/neoc/internal/console/modules/auth/binding/config"
	"github.com/reina0721/neoc/internal/console/modules/iam"
	"github.com/reina0721/neoc/internal/console/modules/navigation"
	"github.com/reina0721/neoc/internal/console/modules/ops"
	opsmodel "github.com/reina0721/neoc/internal/console/modules/ops/model"
	"github.com/reina0721/neoc/internal/console/modules/organization"
	"github.com/reina0721/neoc/internal/console/wiring"
	cacheapp "github.com/reina0721/neoc/internal/kernel/app/cache"
	databaseapp "github.com/reina0721/neoc/internal/kernel/app/database"
	executionapp "github.com/reina0721/neoc/internal/kernel/app/execution"
	i18napp "github.com/reina0721/neoc/internal/kernel/app/i18n"
	messagingapp "github.com/reina0721/neoc/internal/kernel/app/messaging"
	rabbitmqapp "github.com/reina0721/neoc/internal/kernel/app/messaging/rabbitmq"
	scheduleapp "github.com/reina0721/neoc/internal/kernel/app/schedule"
	storageapp "github.com/reina0721/neoc/internal/kernel/app/storage"
	kernelcomposition "github.com/reina0721/neoc/internal/kernel/composition"
	"github.com/reina0721/neoc/internal/kernel/config"
	kernellogging "github.com/reina0721/neoc/internal/kernel/logging"
	"github.com/reina0721/neoc/internal/webuihost"
	pkgalerting "github.com/reina0721/neoc/pkg/alerting"
	"github.com/reina0721/neoc/pkg/clock"
	"github.com/reina0721/neoc/pkg/httpx"
	"github.com/reina0721/neoc/pkg/i18n"
	"github.com/reina0721/neoc/pkg/idgen"
	"github.com/reina0721/neoc/pkg/logger"
	pkgobservability "github.com/reina0721/neoc/pkg/observability"
	"github.com/reina0721/neoc/pkg/supervisor"
)

type applicationGenerationFactory struct {
	logging            *kernellogging.Manager
	clock              clock.Clock
	idGenerator        idgen.Generator
	blueprint          *applicationBlueprint
	hub                *httpserver.ListenerHub
	managementHub      *httpserver.ListenerHub
	scheduleHub        *scheduleapp.Hub
	messagingHub       *messagingapp.Hub
	messagingFactories []messagingapp.Factory
	opsRuntime         *opsRuntimeSource
	applicationName    string
	runtimeExtensions  func(assembly.Selection, wiring.RuntimeDependencies) ([]extensionapi.Runtime, error)
	resources          kernelcomposition.ResourceDefinitions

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
	selected  generationSelection

	logger    *resourceHandle[logger.Logger]
	database  *resourceHandle[databaseapp.Access]
	cache     *resourceHandle[cacheapp.Access]
	i18n      *resourceHandle[i18n.Translator]
	storage   *resourceHandle[storageapp.Access]
	execution *resourceHandle[executionapp.Access]
	metrics   *resourceHandle[pkgobservability.Metrics]
	telemetry *generationResource[pkgobservability.Telemetry]
	alerting  *generationResource[pkgalerting.Notifier]
	scheduler *generationResource[scheduleapp.Access]
	messaging *generationResource[messagingapp.Output]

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
	releaseStarted      bool // settleMu 保护；排空超时后只重试尚未终结的资源。
	beforeReleaseErr    error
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
	resources, err := kernelcomposition.DefineResources(logging.Logger(), blueprint.messages)
	if err != nil {
		return nil, fmt.Errorf("define generation resources: %w", err)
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
		messagingFactories: []messagingapp.Factory{rabbitmqapp.Factory()},
		runtimeExtensions:  wiring.OptionalRuntimes,
		resources:          resources,
		build:              opsmodel.BuildInfo{Version: "test", Commit: "unknown", BuildTime: "unknown", GoVersion: runtime.Version(), Dirty: true},
		loggerPool:         newResourcePool[logger.Logger]("logger"),
		databasePool:       newResourcePool[databaseapp.Access](string(databaseapp.ID)),
		cachePool:          newResourcePool[cacheapp.Access](string(cacheapp.ID)),
		i18nPool:           newResourcePool[i18n.Translator](string(i18napp.ID)),
		storagePool:        newResourcePool[storageapp.Access](string(storageapp.ID)),
		executionPool:      newResourcePool[executionapp.Access](string(executionapp.ID)),
		metricsPool:        newResourcePool[pkgobservability.Metrics]("observability.metrics"),
		failures:           make(chan error, 8),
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

	selected, err := f.blueprint.selectExtensions(snapshot)
	if err != nil {
		return generation, fmt.Errorf("resolve generation extensions: %w", err)
	}
	generation.selected = selected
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
	apiRoutes, err := generation.bindExtensions(ctx, authConfig, identity, databaseAccess)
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

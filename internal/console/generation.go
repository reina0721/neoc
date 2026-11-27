package console

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/rin721/go-scaffold-template/components/httpserver"
	"github.com/rin721/go-scaffold-template/components/reload"
	"github.com/rin721/go-scaffold-template/components/scheduler"
	kernelalerting "github.com/rin721/go-scaffold-template/internal/kernel/app/alerting"
	cacheapp "github.com/rin721/go-scaffold-template/internal/kernel/app/cache"
	databaseapp "github.com/rin721/go-scaffold-template/internal/kernel/app/database"
	executionapp "github.com/rin721/go-scaffold-template/internal/kernel/app/execution"
	messagingapp "github.com/rin721/go-scaffold-template/internal/kernel/app/messaging"
	rabbitmqapp "github.com/rin721/go-scaffold-template/internal/kernel/app/messaging/rabbitmq"
	scheduleapp "github.com/rin721/go-scaffold-template/internal/kernel/app/schedule"
	storageapp "github.com/rin721/go-scaffold-template/internal/kernel/app/storage"
	kernelcomposition "github.com/rin721/go-scaffold-template/internal/kernel/composition"
	"github.com/rin721/go-scaffold-template/internal/kernel/config"
	kernellogging "github.com/rin721/go-scaffold-template/internal/kernel/logging"
	"github.com/rin721/go-scaffold-template/internal/module"
	"github.com/rin721/go-scaffold-template/internal/module/auth"
	authconfig "github.com/rin721/go-scaffold-template/internal/module/auth/binding/config"
	authhttp "github.com/rin721/go-scaffold-template/internal/module/auth/binding/http"
	"github.com/rin721/go-scaffold-template/internal/module/iam"
	iamconfig "github.com/rin721/go-scaffold-template/internal/module/iam/binding/config"
	iamhttp "github.com/rin721/go-scaffold-template/internal/module/iam/binding/http"
	"github.com/rin721/go-scaffold-template/internal/module/navigation"
	navigationhttp "github.com/rin721/go-scaffold-template/internal/module/navigation/binding/http"
	"github.com/rin721/go-scaffold-template/internal/module/ops"
	opsconfig "github.com/rin721/go-scaffold-template/internal/module/ops/binding/config"
	opsmodel "github.com/rin721/go-scaffold-template/internal/module/ops/model"
	"github.com/rin721/go-scaffold-template/internal/module/organization"
	organizationhttp "github.com/rin721/go-scaffold-template/internal/module/organization/binding/http"
	httptransport "github.com/rin721/go-scaffold-template/internal/transport/http"
	"github.com/rin721/go-scaffold-template/internal/transport/http/humabinding"
	"github.com/rin721/go-scaffold-template/internal/webuihost"
	pkgalerting "github.com/rin721/go-scaffold-template/pkg/alerting"
	"github.com/rin721/go-scaffold-template/pkg/clock"
	"github.com/rin721/go-scaffold-template/pkg/httpx"
	"github.com/rin721/go-scaffold-template/pkg/i18n"
	"github.com/rin721/go-scaffold-template/pkg/idgen"
	"github.com/rin721/go-scaffold-template/pkg/logger"
	pkgobservability "github.com/rin721/go-scaffold-template/pkg/observability"
	"github.com/rin721/go-scaffold-template/pkg/supervisor"
	"github.com/rin721/go-scaffold-template/pkg/validation"
)

type applicationGenerationFactory struct {
	logging         *kernellogging.Manager
	clock           clock.Clock
	blueprint       *applicationBlueprint
	hub             *httpserver.ListenerHub
	managementHub   *httpserver.ListenerHub
	scheduleHub     *scheduleapp.Hub
	messagingHub    *messagingapp.Hub
	opsRuntime      *opsRuntimeSource
	applicationName string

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

func newApplicationGenerationFactory(logging *kernellogging.Manager, applicationName string, currentClock clock.Clock, provided ...*applicationBlueprint) (*applicationGenerationFactory, error) {
	if logging == nil {
		return nil, fmt.Errorf("application generation logging manager is nil")
	}
	if applicationName == "" {
		return nil, fmt.Errorf("application generation application name is empty")
	}
	if nilDependency(currentClock) {
		return nil, fmt.Errorf("application generation clock is nil")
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
		logging: logging, clock: currentClock, blueprint: blueprint, hub: hub, managementHub: managementHub,
		scheduleHub: scheduleapp.NewHub(), messagingHub: messagingapp.NewHub(), applicationName: applicationName,
		build:         opsmodel.BuildInfo{Version: "test", Commit: "unknown", BuildTime: "unknown", GoVersion: runtime.Version(), Dirty: true},
		loggerPool:    newResourcePool[logger.Logger]("logger"),
		databasePool:  newResourcePool[databaseapp.Access]("database"),
		cachePool:     newResourcePool[cacheapp.Access]("cache"),
		i18nPool:      newResourcePool[i18n.Translator]("i18n"),
		storagePool:   newResourcePool[storageapp.Access]("storage"),
		executionPool: newResourcePool[executionapp.Access]("execution"),
		metricsPool:   newResourcePool[pkgobservability.Metrics]("observability.metrics"),
		failures:      make(chan error, 8),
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
	abort := func(cause error) (reload.PreparedGeneration[config.Snapshot], error) {
		return generation, cause
	}

	webUIHostConfig, err := webuihost.Decode(snapshot)
	if err != nil {
		return abort(err)
	}
	if err := f.ensureWebUIHostAssets(ctx, webUIHostConfig, snapshot); err != nil {
		return abort(err)
	}
	// 托管模式下目录必须可用；在候选资源与参与者启动前快速失败，
	// 避免生产环境在缺失产物时继续申请资源或访问外部依赖。
	if webUIHostConfig.Hosting.Enabled {
		if err := webuihost.ValidateDir(webUIHostConfig.Hosting.Dir); err != nil {
			return abort(fmt.Errorf("webui hosting assets are unavailable: %w; run `go run ./cmd/app webui build` first or configure webui.hosting.dir", err))
		}
	}

	loggerDigest, err := snapshot.SectionDigest("logger")
	if err != nil {
		return abort(err)
	}
	var reused bool
	generation.logger, reused, err = f.loggerPool.acquire(ctx, loggerDigest, func(ctx context.Context) (logger.Logger, func(context.Context) error, error) {
		component, buildErr := startImmutableLogger(ctx, snapshot, f.logging)
		if buildErr != nil {
			return nil, nil, buildErr
		}
		return component.output, component.close, nil
	})
	if err != nil {
		return abort(err)
	}
	generation.recordResource("logger", reused)

	databaseDigest, err := snapshot.SectionDigest("database")
	if err != nil {
		return abort(err)
	}
	generation.database, reused, err = f.databasePool.acquire(ctx, databaseDigest, func(ctx context.Context) (databaseapp.Access, func(context.Context) error, error) {
		definition, buildErr := databaseDefinition()
		if buildErr != nil {
			return nil, nil, buildErr
		}
		component, buildErr := startImmutableComponent(ctx, snapshot, f.logging, definition)
		if buildErr != nil {
			return nil, nil, buildErr
		}
		return component.output, component.close, nil
	})
	if err != nil {
		return abort(err)
	}
	generation.recordResource("database", reused)

	cacheDigest, err := snapshot.SectionDigest("cache")
	if err != nil {
		return abort(err)
	}
	generation.cache, reused, err = f.cachePool.acquire(ctx, cacheDigest, func(ctx context.Context) (cacheapp.Access, func(context.Context) error, error) {
		definition, buildErr := cacheDefinition()
		if buildErr != nil {
			return nil, nil, buildErr
		}
		component, buildErr := startImmutableComponent(ctx, snapshot, f.logging, definition)
		if buildErr != nil {
			return nil, nil, buildErr
		}
		return component.output, component.close, nil
	})
	if err != nil {
		return abort(err)
	}
	generation.recordResource("cache", reused)

	i18nDigest, err := snapshot.SectionDigest("i18n")
	if err != nil {
		return abort(err)
	}
	generation.i18n, reused, err = f.i18nPool.acquire(ctx, i18nDigest, func(ctx context.Context) (i18n.Translator, func(context.Context) error, error) {
		definition, buildErr := i18nDefinition()
		if buildErr != nil {
			return nil, nil, buildErr
		}
		component, buildErr := startImmutableComponent(ctx, snapshot, f.logging, definition)
		if buildErr != nil {
			return nil, nil, buildErr
		}
		return component.output, component.close, nil
	})
	if err != nil {
		return abort(err)
	}
	generation.recordResource("i18n", reused)

	storageDigest, err := snapshot.SectionDigest("storage")
	if err != nil {
		return abort(err)
	}
	generation.storage, reused, err = f.storagePool.acquire(ctx, storageDigest, func(ctx context.Context) (storageapp.Access, func(context.Context) error, error) {
		definition, buildErr := storageDefinition()
		if buildErr != nil {
			return nil, nil, buildErr
		}
		component, buildErr := startImmutableComponent(ctx, snapshot, f.logging, definition)
		if buildErr != nil {
			return nil, nil, buildErr
		}
		return component.output, component.close, nil
	})
	if err != nil {
		return abort(err)
	}
	generation.recordResource("storage", reused)

	generation.metrics, reused, err = f.metricsPool.acquire(ctx, "process", func(ctx context.Context) (pkgobservability.Metrics, func(context.Context) error, error) {
		definition, buildErr := kernelcomposition.ObservabilityMetricsDefinition()
		if buildErr != nil {
			return nil, nil, buildErr
		}
		component, buildErr := startFixedComponent(ctx, f.logging, definition)
		if buildErr != nil {
			return nil, nil, buildErr
		}
		return component.output, component.close, nil
	})
	if err != nil {
		return abort(err)
	}
	generation.recordResource("observability.metrics", reused)
	telemetryDefinition, err := kernelcomposition.ObservabilityTelemetryDefinition(generation.metrics.value())
	if err != nil {
		return abort(err)
	}
	generation.telemetry, err = startImmutableComponent(ctx, snapshot, f.logging, telemetryDefinition)
	if err != nil {
		return abort(err)
	}
	generation.resourceStats.Built = append(generation.resourceStats.Built, "observability.telemetry")
	alertingDefinition, err := kernelcomposition.AlertingDefinition(kernelalerting.Dependencies{Logger: generation.logger.value()})
	if err != nil {
		return abort(err)
	}
	generation.alerting, err = startImmutableComponent(ctx, snapshot, f.logging, alertingDefinition)
	if err != nil {
		return abort(err)
	}
	generation.resourceStats.Built = append(generation.resourceStats.Built, "application.alerting")

	authConfig, err := authconfig.Decode(snapshot, developmentGrants(f.blueprint.features)...)
	if err != nil {
		return abort(err)
	}
	httpConfig, err := kernelcomposition.HTTPServerConfig(snapshot)
	if err != nil {
		return abort(err)
	}
	databaseAccess, err := adaptDatabaseAccess(generation.database.value())
	if err != nil {
		return abort(err)
	}
	databaseConfig, err := databaseapp.Decode(snapshot)
	if err != nil {
		return abort(err)
	}
	migrationService, err := applicationMigrationService(snapshot, databaseConfig.PackageConfig(), f.blueprint.features)
	if err != nil {
		return abort(err)
	}
	if err := migrationService.Compatible(ctx); err != nil {
		return abort(fmt.Errorf("verify application migration compatibility: %w", err))
	}
	iamConfig, err := iamconfig.Decode(snapshot)
	if err != nil {
		return abort(err)
	}
	identity, err := composeIdentityAccess(ctx, identityAccessInput{
		Database: databaseAccess, Logger: generation.logger.value(), Clock: f.clock,
		IAMConfig: iamConfig, AuthConfig: authConfig,
		Permissions: generation.blueprint.permissions, Policies: generation.blueprint.policyCopy(),
		AllowedOrigins: httpConfig.CORS.AllowedOrigins,
		AlertNotifier:  generation.alerting.output,
	})
	if err != nil {
		return abort(err)
	}
	generation.iamModule = identity.IAM
	generation.authModule = identity.Auth
	operationGate := identity.OperationGate
	mutationGuard := identity.MutationGuard

	generation.organizationModule, err = organization.NewHTTP(organization.Dependencies{Database: databaseAccess, Clock: f.clock, IDGenerator: idgen.UUID(), AccountDirectory: identity.AccountDirectory})
	if err != nil {
		return abort(err)
	}
	generation.organizationModule.Service.WithOperationAudit(organizationOperationAuditAdapter{writer: identity.Auth.OperationAudit})
	navigationCatalog, err := newNavigationCatalogAdapter(generation.blueprint.webuiCatalog)
	if err != nil {
		return abort(err)
	}
	generation.navigationModule, err = navigation.NewHTTP(navigation.Dependencies{Database: databaseAccess, Clock: f.clock, Catalog: navigationCatalog})
	if err != nil {
		return abort(err)
	}
	generation.navigationModule.Service.WithOperationAudit(navigationOperationAuditAdapter{writer: identity.Auth.OperationAudit})
	if err := generation.navigationModule.Service.Compatible(ctx); err != nil {
		return abort(fmt.Errorf("verify navigation catalog compatibility: %w", err))
	}

	executionDigest, err := snapshot.SectionDigest("execution")
	if err != nil {
		return abort(err)
	}
	generation.execution, reused, err = f.executionPool.acquire(ctx, executionDigest, func(ctx context.Context) (executionapp.Access, func(context.Context) error, error) {
		component, buildErr := startImmutableExecution(ctx, snapshot, f.logging)
		if buildErr != nil {
			return nil, nil, buildErr
		}
		return component.output, component.close, nil
	})
	if err != nil {
		return abort(err)
	}
	generation.recordResource("execution", reused)

	messagingDefinition, err := messagingapp.Definition(messagingapp.Dependencies{
		Generation: generation.id, Logger: generation.logger.value(), Clock: f.clock,
		Execution: generation.execution.value(), ExecutionHealth: generation.execution.value().Health,
		Telemetry: generation.telemetry.output,
		Factories: []messagingapp.Factory{rabbitmqapp.Factory()},
	})
	if err != nil {
		return abort(fmt.Errorf("define messaging app: %w", err))
	}
	generation.messaging, err = startImmutableComponent(ctx, snapshot, f.logging, messagingDefinition)
	if err != nil {
		return abort(fmt.Errorf("start messaging candidate: %w", err))
	}
	generation.resourceStats.Built = append(generation.resourceStats.Built, "messaging")

	features := generation.blueprint.features
	contributions := make([]module.Contribution, 0, len(features)+5)
	registrations := make([]humabinding.Registration, 0, len(features)+4)
	registrations = append(registrations,
		authhttp.HumaRegistration(generation.authModule.AuditHandler),
		iamhttp.HumaRegistration(generation.iamModule.Handler),
	)
	featureInput := applicationFeatureRuntimeInput{
		Snapshot: snapshot, Database: databaseAccess, Clock: f.clock, IDGenerator: idgen.UUID(),
		Execution: generation.execution.value(), Translator: generation.i18n.value(),
		AuthorizeAction: generation.authModule.Service.EnforceAction,
	}
	for _, feature := range features {
		if feature.build == nil {
			continue
		}
		completed, err := feature.build(featureInput)
		if err != nil {
			return abort(fmt.Errorf("compose %s runtime: %w", feature.id, err))
		}
		if completed.Contribution.ID != feature.id {
			return abort(fmt.Errorf("feature %q runtime contribution has module ID %q", feature.id, completed.Contribution.ID))
		}
		contributions = append(contributions, completed.Contribution)
		if completed.HTTP != nil {
			registrations = append(registrations, completed.HTTP)
		}
		generation.resourceStats.Built = append(generation.resourceStats.Built, string(feature.id))
	}

	opsConfig, err := opsconfig.Decode(snapshot)
	if err != nil {
		return abort(err)
	}
	if authConfig.Mode == authconfig.ModeDevelopmentAnonymous && !opsconfig.ManagementIsLoopback(opsConfig.Management.Addr) {
		return abort(fmt.Errorf("development anonymous auth requires loopback management HTTP"))
	}
	generation.opsModule, err = ops.New(ctx, ops.Dependencies{
		Runtime: generationOpsSource{process: f.opsRuntime, generation: generation}, Build: f.build, Config: opsConfig,
		Logger:        generation.logger.value(),
		Observability: pkgobservability.Capabilities{Metrics: generation.metrics.value(), Telemetry: generation.telemetry.output},
		Access:        opsAccessAdapter{auth: generation.authModule}, Operations: generation.blueprint.operationCopy(),
	})
	if err != nil {
		return abort(err)
	}

	contributions = append(contributions,
		generation.authModule.Contribution, generation.iamModule.Contribution,
		generation.organizationModule.Contribution, generation.navigationModule.Contribution, generation.opsModule.Contribution,
	)
	if err := module.ValidateContributions(contributions...); err != nil {
		return abort(fmt.Errorf("validate application module contributions: %w", err))
	}
	messages, err := module.MessageBindings(contributions...)
	if err != nil {
		return abort(fmt.Errorf("collect application module messages: %w", err))
	}
	if err := generation.messaging.output.Control.Freeze(messages); err != nil {
		return abort(fmt.Errorf("freeze messaging candidate: %w", err))
	}
	schedules, err := module.ScheduleBindings(contributions...)
	if err != nil {
		return abort(fmt.Errorf("collect application module schedules: %w", err))
	}
	coordinationManager, err := cacheapp.Coordination(generation.cache.value())
	if err != nil {
		return abort(fmt.Errorf("compose scheduler coordination: %w", err))
	}
	schedulerDefinition, err := scheduleapp.Definition(scheduler.Dependencies{
		ApplicationName: f.applicationName, Generation: generation.id,
		Logger: generation.logger.value(), Clock: f.clock, Execution: generation.execution.value(), Coordination: coordinationManager,
		Telemetry: generation.telemetry.output, Bindings: schedules,
		ReportFailure: generation.reportScheduleFailure,
	})
	if err != nil {
		return abort(fmt.Errorf("define scheduler app: %w", err))
	}
	generation.scheduler, err = startImmutableComponent(ctx, snapshot, f.logging, schedulerDefinition)
	if err != nil {
		return abort(fmt.Errorf("start scheduler candidate: %w", err))
	}
	generation.resourceStats.Built = append(generation.resourceStats.Built, "scheduler")
	generation.resourceStats.Built = append(generation.resourceStats.Built, "auth")
	generation.resourceStats.Built = append(generation.resourceStats.Built, "iam")
	generation.resourceStats.Built = append(generation.resourceStats.Built, "organization")
	generation.resourceStats.Built = append(generation.resourceStats.Built, "navigation")
	generation.resourceStats.Built = append(generation.resourceStats.Built, "ops")
	for _, contribution := range contributions {
		for _, participant := range contribution.Participants {
			if err := participant.Start(ctx); err != nil {
				return abort(fmt.Errorf("start generation participant %s: %w", participant.Name(), err))
			}
			generation.participants = append(generation.participants, participant)
		}
	}

	registrations = append(registrations,
		organizationhttp.HumaRegistration(generation.organizationModule.Operations, mutationGuard),
		navigationhttp.HumaRegistration(generation.navigationModule.Operations, mutationGuard),
	)
	apiRoutes, err := httptransport.NewRouteBinding(operationGate, registrations...)
	if err != nil {
		return abort(err)
	}
	manifestHandler, err := newWebUIManifestHandler(generation.blueprint.webuiCatalog, navigationPolicyProvider(generation.navigationModule.Service, generation.blueprint.webuiCatalog), generation.authModule.Service, applicationWebUIAvailability)
	if err != nil {
		return abort(err)
	}
	webuiHandler := http.NewServeMux()
	manifestHandler = withOptionalAuthentication(generation.authModule.SessionSource, manifestHandler)
	webuiHandler.Handle("/manifest", manifestHandler)
	var staticHandler http.Handler
	var managementFacade http.Handler
	if webUIHostConfig.Hosting.Enabled {
		staticHandler, err = webuihost.NewSPAHandler(webUIHostConfig.Hosting.Dir, []string{apiPrefix, managementHTTPPrefix}, []string{webUIImmutablePrefix})
		if err != nil {
			return abort(err)
		}
		// 模式 B：托管 WebUI 需要同源读取 management 数据，把受保护 facade 挂到业务
		// listener（复用与 management listener 相同的 handler、预算与鉴别/授权语义）。
		managementFacade = generation.opsModule.ManagementHTTP
	}
	router, err := applicationRouter(kernelcomposition.Capabilities{
		Logger: generation.logger.value(), Clock: f.clock, IDGenerator: idgen.UUID(), Validator: validation.New(),
		Database: generation.database.value(), Cache: generation.cache.value(),
		I18n: generation.i18n.value(), Storage: generation.storage.value(),
	}, httpConfig, webuiHandler, apiRoutes, staticHandler, managementFacade)
	if err != nil {
		return abort(err)
	}
	observedAPIRouter := generation.opsModule.HTTPMiddleware(router)
	generation.route, err = f.hub.Prepare(ctx, httpConfig.Addr)
	if err != nil {
		return abort(err)
	}
	generation.server, err = httpx.NewServer(&httpConfig, generation.route.TrackRequests(observedAPIRouter))
	if err != nil {
		return abort(err)
	}
	generation.resourceStats.Built = append(generation.resourceStats.Built, "http")
	if err := generation.server.StartWithListener(ctx, generation.route.Listener()); err != nil {
		generation.server = nil
		return abort(err)
	}
	// #nosec G118 -- generation 拥有 server、停止信号和 runDone，ctx 仅治理候选构造窗口。
	go generation.runServer()
	generation.managementRoute, err = f.managementHub.Prepare(ctx, generation.opsModule.Management.Addr)
	if err != nil {
		return abort(err)
	}
	generation.managementServer, err = httpx.NewServer(&generation.opsModule.Management, generation.opsModule.ManagementHTTP)
	if err != nil {
		return abort(err)
	}
	if err := generation.managementServer.StartWithListener(ctx, generation.managementRoute.Listener()); err != nil {
		generation.managementServer = nil
		return abort(err)
	}
	// #nosec G118 -- management server 由同一 generation Stop/Wait 生命周期回收。
	go generation.runManagementServer()
	select {
	case <-ctx.Done():
		return abort(ctx.Err())
	case <-generation.server.Running():
		select {
		case <-ctx.Done():
			return abort(ctx.Err())
		case <-generation.managementServer.Running():
			return generation, nil
		case <-generation.managementRunDone:
			return abort(fmt.Errorf("candidate management HTTP server exited before ready: %w", generation.managementServerRunError()))
		}
	case <-generation.runDone:
		return abort(fmt.Errorf("candidate HTTP server exited before ready: %w", generation.serverRunError()))
	case <-generation.managementRunDone:
		return abort(fmt.Errorf("candidate management HTTP server exited before ready: %w", generation.managementServerRunError()))
	}
}

func (f *applicationGenerationFactory) Failures() <-chan error { return f.failures }

// ensureWebUIHostAssets 在托管模式下按需补齐 WebUI 构建产物，每进程至多执行一次。
//
// 只有托管启用且托管目录无效时才可能构建：development 环境允许在首次 generation
// 前执行一次托管前构建脚本（reload 不重复构建）；production 环境不执行脚本，
// 由后续目录校验快速失败并给出修复指引。
func (f *applicationGenerationFactory) ensureWebUIHostAssets(ctx context.Context, hostConfig webuihost.Config, snapshot config.Snapshot) error {
	f.webUIBuildMu.Lock()
	defer f.webUIBuildMu.Unlock()
	if f.webUIBuildDone {
		return nil
	}
	f.webUIBuildDone = true
	if !hostConfig.Hosting.Enabled {
		return nil
	}
	if err := webuihost.ValidateDir(hostConfig.Hosting.Dir); err == nil {
		return nil
	}
	if !environmentIsDevelopment(snapshot) {
		return nil
	}
	logging := f.logging.Logger()
	logging.Debug("webui hosting assets are missing; running pre-hosting build script",
		logger.String("script", hostConfig.Hosting.BuildScript),
		logger.String("runtime", string(hostConfig.Hosting.BuildRuntime)),
	)
	snippet := webuihost.NewSnippetBuffer(4096)
	if err := webuihost.RunBuild(ctx, hostConfig.Hosting.BuildRuntime, hostConfig.Hosting.BuildScript, hostConfig.Hosting.BuildTimeout, snippet); err != nil {
		return fmt.Errorf("auto build webui hosting assets: %w; output: %s", err, snippet.Snippet())
	}
	if err := webuihost.ValidateDir(hostConfig.Hosting.Dir); err != nil {
		return fmt.Errorf("webui hosting assets missing after build script: %w; output: %s", err, snippet.Snippet())
	}
	logging.Debug("webui hosting assets are ready")
	return nil
}

// environmentIsDevelopment 按 logger 配置返回是否处于 development 环境；
// 未显式配置时沿用 pkg/logger 的默认值 development。
func environmentIsDevelopment(snapshot config.Snapshot) bool {
	value, ok := snapshot.Value("logger.environment")
	if !ok {
		return true
	}
	environment, ok := value.(string)
	return ok && strings.EqualFold(environment, "development")
}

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

func (g *applicationGeneration) Commit(ctx context.Context, previous reload.ActiveGeneration[config.Snapshot]) (reload.ActiveGeneration[config.Snapshot], error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.committed || g.settled {
		return nil, fmt.Errorf("application generation %d is already settled", g.id)
	}
	var previousGeneration *applicationGeneration
	if previous != nil {
		var ok bool
		previousGeneration, ok = previous.(*applicationGeneration)
		if !ok || previousGeneration.factory != g.factory {
			return nil, fmt.Errorf("previous application generation is incompatible")
		}
	}
	var previousRoute *httpserver.PreparedRoute
	var previousManagementRoute *httpserver.PreparedRoute
	if previousGeneration != nil {
		previousRoute = previousGeneration.route
		previousManagementRoute = previousGeneration.managementRoute
	}
	if g.messaging == nil || g.scheduler == nil {
		return nil, fmt.Errorf("application generation %d is missing admission resources", g.id)
	}
	if err := g.checkHTTPRunningLocked(); err != nil {
		return nil, err
	}
	if err := g.messaging.output.Control.OpenPublisher(ctx); err != nil {
		return nil, fmt.Errorf("open messaging publisher admission: %w", err)
	}
	// 消息准入可恢复。调度旧代撤销后不能重新激活，因此放在两个 HTTP 入口验证后的发布边界。
	g.messagingPrevious = previousGeneration
	if err := g.factory.messagingHub.Commit(ctx, g.messaging.output.Control); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := g.checkHTTPRunningLocked(); err != nil {
		return nil, err
	}
	if err := httpserver.CommitTogether(
		func() error { return g.factory.scheduleHub.Commit(ctx, g.scheduler.output) },
		httpserver.Handoff{Next: g.route, Previous: previousRoute},
		httpserver.Handoff{Next: g.managementRoute, Previous: previousManagementRoute},
	); err != nil {
		return nil, err
	}
	g.factory.logging.Replace(g.logger.value())
	g.committed = true
	g.current.Store(true)
	if previousGeneration != nil {
		previousGeneration.current.Store(false)
	}
	g.messagingPrevious = nil
	g.factory.setCurrent(g, previousGeneration)
	g.logger.value().Info("application HTTP admission committed",
		logger.Any("generation", g.id),
		logger.String("bound_address", g.route.Snapshot().BoundAddress),
		logger.String("management_bound_address", g.managementRoute.Snapshot().BoundAddress),
	)
	return g, nil
}

func (g *applicationGeneration) checkHTTPRunningLocked() error {
	select {
	case <-g.runDone:
		return errors.Join(errors.New("candidate HTTP server exited before publication"), g.runErr)
	case <-g.managementRunDone:
		return errors.Join(errors.New("candidate management HTTP server exited before publication"), g.managementRunErr)
	default:
		return nil
	}
}

func (g *applicationGeneration) Abort(ctx context.Context) error { return g.abort(ctx) }

func (g *applicationGeneration) abort(ctx context.Context) error {
	if g == nil {
		return nil
	}
	g.settleMu.Lock()
	defer g.settleMu.Unlock()
	g.mu.Lock()
	if g.committed {
		g.mu.Unlock()
		return fmt.Errorf("cannot abort committed application generation %d", g.id)
	}
	if g.settled {
		terminalErr := g.terminalErr
		g.mu.Unlock()
		return terminalErr
	}
	g.stopping.Store(true)
	previous := g.messagingPrevious
	g.mu.Unlock()
	if previous != nil && previous.stopping.Load() {
		// 停机重试时旧代已经开始收口，候选负责关闭自己的消息准入。
		g.mu.Lock()
		g.messagingPrevious = nil
		g.mu.Unlock()
		previous = nil
	}
	var joined error
	if g.scheduler != nil {
		joined = errors.Join(joined, g.factory.scheduleHub.Retire(ctx, g.scheduler.output))
	}
	if previous != nil {
		if err := g.factory.messagingHub.Commit(ctx, previous.messaging.output.Control); err != nil {
			joined = errors.Join(joined, err)
		} else {
			g.mu.Lock()
			g.messagingPrevious = nil
			g.mu.Unlock()
		}
	} else if g.messaging != nil {
		joined = errors.Join(joined, g.factory.messagingHub.Retire(ctx, g.messaging.output.Control))
	}
	var transportErr error
	if g.managementServer != nil {
		transportErr = errors.Join(transportErr, abortHTTPServer(ctx, g.managementServer, g.managementRunDone, g.managementServerRunError))
	}
	if g.server != nil {
		transportErr = errors.Join(transportErr, abortHTTPServer(ctx, g.server, g.runDone, g.serverRunError))
	}
	if g.route != nil {
		transportErr = errors.Join(transportErr, g.factory.hub.Abort(g.route))
	}
	if g.managementRoute != nil {
		transportErr = errors.Join(transportErr, g.factory.managementHub.Abort(g.managementRoute))
	}
	if transportErr != nil {
		return errors.Join(joined, transportErr)
	}
	joined = errors.Join(joined, g.stopParticipants(ctx))
	drained, drainErr := g.waitForScheduler(ctx)
	joined = errors.Join(joined, drainErr)
	if !drained {
		return joined
	}
	joined = errors.Join(joined, g.releaseResources(ctx))
	g.mu.Lock()
	g.settled = g.messagingPrevious == nil && (ctx.Err() == nil || !errors.Is(joined, ctx.Err()))
	g.terminalErr = joined
	g.mu.Unlock()
	return joined
}

func (g *applicationGeneration) Retire(ctx context.Context) error {
	return g.stop(ctx, false)
}

func (g *applicationGeneration) Stop(ctx context.Context) error {
	return g.stop(ctx, true)
}

func (g *applicationGeneration) stop(ctx context.Context, retireCurrentRoute bool) error {
	if g == nil {
		return nil
	}
	g.settleMu.Lock()
	defer g.settleMu.Unlock()
	g.mu.Lock()
	if !g.committed {
		g.mu.Unlock()
		return fmt.Errorf("application generation %d is not committed", g.id)
	}
	if g.settled {
		terminalErr := g.terminalErr
		g.mu.Unlock()
		return terminalErr
	}
	wasCurrent := g.current.Load()
	g.stopping.Store(true)
	g.mu.Unlock()
	var joined error
	if g.messaging != nil {
		joined = errors.Join(joined, g.factory.messagingHub.Retire(ctx, g.messaging.output.Control))
	}
	if g.scheduler != nil {
		joined = errors.Join(joined, g.factory.scheduleHub.Retire(ctx, g.scheduler.output))
	}
	if retireCurrentRoute && wasCurrent {
		joined = errors.Join(joined, g.factory.hub.Retire(g.route))
		joined = errors.Join(joined, g.factory.managementHub.Retire(g.managementRoute))
	}
	if g.route != nil {
		joined = errors.Join(joined, g.route.WaitDrained(ctx))
	}
	if g.managementRoute != nil {
		joined = errors.Join(joined, g.managementRoute.WaitDrained(ctx))
	}
	if joined == nil && g.server != nil {
		joined = errors.Join(joined, g.server.Stop(ctx), g.waitRun(ctx))
	}
	if joined == nil && g.managementServer != nil {
		joined = errors.Join(joined, g.managementServer.Stop(ctx), g.waitManagementRun(ctx))
	}
	if joined == nil && g.route != nil {
		joined = errors.Join(joined, g.factory.hub.Release(g.route))
	}
	if joined == nil && g.managementRoute != nil {
		joined = errors.Join(joined, g.factory.managementHub.Release(g.managementRoute))
	}
	if joined == nil {
		joined = errors.Join(joined, g.stopParticipants(ctx))
	}
	if joined != nil {
		return joined
	}
	return g.finishStop(ctx, wasCurrent)
}

func (g *applicationGeneration) ForceStop(ctx context.Context) error {
	if g == nil {
		return nil
	}
	g.settleMu.Lock()
	defer g.settleMu.Unlock()
	g.mu.Lock()
	if !g.committed {
		g.mu.Unlock()
		return fmt.Errorf("application generation %d is not committed", g.id)
	}
	if g.settled {
		terminalErr := g.terminalErr
		g.mu.Unlock()
		return terminalErr
	}
	wasCurrent := g.current.Load()
	g.stopping.Store(true)
	g.mu.Unlock()
	var joined error
	if g.messaging != nil {
		joined = errors.Join(joined, g.factory.messagingHub.Retire(ctx, g.messaging.output.Control))
	}
	if g.scheduler != nil {
		joined = errors.Join(joined, g.factory.scheduleHub.Retire(ctx, g.scheduler.output))
	}
	joined = errors.Join(joined, g.factory.hub.Retire(g.route))
	joined = errors.Join(joined, g.factory.managementHub.Retire(g.managementRoute))
	if g.server != nil {
		joined = errors.Join(joined, g.server.ForceStop(ctx), g.waitRun(ctx))
	}
	if g.managementServer != nil {
		joined = errors.Join(joined, g.managementServer.ForceStop(ctx), g.waitManagementRun(ctx))
	}
	if joined == nil && g.route != nil {
		joined = errors.Join(joined, g.factory.hub.Release(g.route))
	}
	if joined == nil && g.managementRoute != nil {
		joined = errors.Join(joined, g.factory.managementHub.Release(g.managementRoute))
	}
	if joined == nil {
		joined = errors.Join(joined, g.stopParticipants(ctx))
	}
	if joined != nil {
		return joined
	}
	return g.finishStop(ctx, wasCurrent)
}

// finishStop 在持有 settleMu 时调用。调用方等待超时后仍保留整个资源组，供下一次停止继续回收。
func (g *applicationGeneration) finishStop(ctx context.Context, wasCurrent bool) error {
	drained, drainErr := g.waitForScheduler(ctx)
	if !drained {
		return drainErr
	}
	g.factory.clearCurrent(g)
	if wasCurrent {
		g.factory.logging.Restore()
	}
	joined := errors.Join(drainErr, g.releaseResources(ctx))
	g.mu.Lock()
	g.settled = true
	g.terminalErr = joined
	g.mu.Unlock()
	return joined
}

func (g *applicationGeneration) waitForScheduler(ctx context.Context) (bool, error) {
	if g.scheduler == nil {
		return true, nil
	}
	err := g.scheduler.output.WaitStop(ctx)
	if errors.Is(err, scheduler.ErrStopPending) {
		return false, err
	}
	if ctx.Err() != nil {
		return false, errors.Join(err, ctx.Err())
	}
	return true, err
}

func (g *applicationGeneration) runServer() {
	err := g.server.Run(context.Background())
	g.mu.Lock()
	g.runErr = err
	close(g.runDone)
	g.mu.Unlock()
	if err != nil && g.current.Load() && !g.stopping.Load() {
		select {
		case g.factory.failures <- fmt.Errorf("run HTTP generation %d: %w", g.id, err):
		default:
		}
	}
}

func (g *applicationGeneration) runManagementServer() {
	err := g.managementServer.Run(context.Background())
	g.mu.Lock()
	g.managementRunErr = err
	close(g.managementRunDone)
	g.mu.Unlock()
	if err != nil && g.current.Load() && !g.stopping.Load() {
		select {
		case g.factory.failures <- fmt.Errorf("run management HTTP generation %d: %w", g.id, err):
		default:
		}
	}
}

func abortHTTPServer(ctx context.Context, server *httpx.Server, done <-chan struct{}, runError func() error) error {
	stopErr := server.Stop(ctx)
	select {
	case <-done:
		// 候选 Serve 自身的错误属于准备或提交失败。Serve 已退出时，重复的错误不表示清理仍未完成。
		if failure := runError(); failure != nil && errors.Is(stopErr, failure) {
			return nil
		}
		return stopErr
	case <-ctx.Done():
		return errors.Join(stopErr, ctx.Err())
	}
}

func (g *applicationGeneration) waitRun(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-g.runDone:
		return g.serverRunError()
	}
}

func (g *applicationGeneration) serverRunError() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.runErr
}

func (g *applicationGeneration) waitManagementRun(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-g.managementRunDone:
		return g.managementServerRunError()
	}
}

func (g *applicationGeneration) managementServerRunError() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.managementRunErr
}

func (g *applicationGeneration) releaseResources(ctx context.Context) error {
	var joined error
	if g.scheduler != nil {
		joined = errors.Join(joined, g.scheduler.close(ctx))
	}
	if g.messaging != nil {
		joined = errors.Join(joined, g.messaging.close(ctx))
	}
	if g.telemetry != nil {
		joined = errors.Join(joined, g.telemetry.close(ctx))
	}
	if g.alerting != nil {
		joined = errors.Join(joined, g.alerting.close(ctx))
	}
	if g.metrics != nil {
		joined = errors.Join(joined, g.metrics.release(ctx))
	}
	joined = errors.Join(joined, releaseGenerationResources(ctx, g.storage, g.i18n, g.cache, g.database, g.logger, g.execution))
	return joined
}

func (g *applicationGeneration) reportScheduleFailure(err error) {
	if err == nil {
		return
	}
	// 调度在 Commit 持锁期间开放准入。首个致命错误必须等到发布结果确定后再判断归属。
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.current.Load() || g.stopping.Load() {
		return
	}
	select {
	case g.factory.failures <- fmt.Errorf("run scheduler generation %d: %w", g.id, err):
	default:
	}
}

func (g *applicationGeneration) stopParticipants(ctx context.Context) error {
	if g.participantStopDone {
		return g.participantStopErr
	}
	g.participantStopDone = true
	var joined error
	for index := len(g.participants) - 1; index >= 0; index-- {
		participant := g.participants[index]
		if participant == nil {
			continue
		}
		if err := participant.Stop(ctx); err != nil {
			joined = errors.Join(joined, fmt.Errorf("stop generation participant %s: %w", participant.Name(), err))
		}
	}
	g.participantStopErr = joined
	return g.participantStopErr
}

var _ reload.Factory[config.Snapshot] = (*applicationGenerationFactory)(nil)
var _ reload.PreparedGeneration[config.Snapshot] = (*applicationGeneration)(nil)
var _ reload.ActiveGeneration[config.Snapshot] = (*applicationGeneration)(nil)

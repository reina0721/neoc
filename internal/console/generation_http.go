package console

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/reina0721/neoc/internal/kernel/config"
	"github.com/reina0721/neoc/internal/webuihost"
	"github.com/reina0721/neoc/pkg/httpx"
	"github.com/reina0721/neoc/pkg/logger"
)

func (generation *applicationGeneration) prepareHTTP(
	ctx context.Context,
	webUIHostConfig webuihost.Config,
	httpConfig httpx.ServerConfig,
	apiRoutes http.Handler,
) error {
	f := generation.factory
	manifestHandler, err := newWebUIManifestHandler(generation.blueprint.webuiCatalog, generation.selected.moduleEnabled, navigationPolicyProvider(generation.navigationModule.Service, generation.blueprint.webuiCatalog), generation.authModule.Service, applicationWebUIAvailability)
	if err != nil {
		return err
	}
	webuiHandler := http.NewServeMux()
	manifestHandler = withOptionalAuthentication(generation.authModule.SessionSource, manifestHandler)
	webuiHandler.Handle("/manifest", manifestHandler)
	var staticHandler http.Handler
	var managementFacade http.Handler
	if webUIHostConfig.Hosting.Enabled {
		staticHandler, err = webuihost.NewSPAHandler(webUIHostConfig.Hosting.Dir, []string{apiPrefix, managementHTTPPrefix}, []string{webUIImmutablePrefix})
		if err != nil {
			return err
		}
		// 模式 B：托管 WebUI 需要同源读取 management 数据，把受保护 facade 挂到业务
		// listener（复用与 management listener 相同的 handler、预算与鉴别/授权语义）。
		managementFacade = generation.opsModule.ManagementHTTP
	}
	router, err := applicationRouter(generation.logger.value(), f.idGenerator, httpConfig, webuiHandler, apiRoutes, staticHandler, managementFacade)
	if err != nil {
		return err
	}
	observedAPIRouter := generation.opsModule.HTTPMiddleware(router)
	generation.route, err = f.hub.Prepare(ctx, httpConfig.Addr)
	if err != nil {
		return err
	}
	businessHandler, err := generation.route.DispatchRequests(observedAPIRouter)
	if err != nil {
		return err
	}
	generation.server, err = httpx.NewServer(&httpConfig, businessHandler)
	if err != nil {
		return err
	}
	generation.resourceStats.Built = append(generation.resourceStats.Built, "http")
	if err := generation.server.StartWithListener(ctx, generation.route.Listener()); err != nil {
		generation.server = nil
		return err
	}
	// #nosec G118 -- generation 拥有 server、停止信号和 runDone，ctx 仅治理候选构造窗口。
	go generation.runServer()
	generation.managementRoute, err = f.managementHub.Prepare(ctx, generation.opsModule.Management.Addr)
	if err != nil {
		return err
	}
	managementHandler, err := generation.managementRoute.DispatchRequests(generation.opsModule.ManagementHTTP)
	if err != nil {
		return err
	}
	generation.managementServer, err = httpx.NewServer(&generation.opsModule.Management, managementHandler)
	if err != nil {
		return err
	}
	if err := generation.managementServer.StartWithListener(ctx, generation.managementRoute.Listener()); err != nil {
		generation.managementServer = nil
		return err
	}
	// #nosec G118 -- management server 由同一 generation Stop/Wait 生命周期回收。
	go generation.runManagementServer()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-generation.server.Running():
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-generation.managementServer.Running():
			return nil
		case <-generation.managementRunDone:
			return fmt.Errorf("candidate management HTTP server exited before ready: %w", generation.managementServerRunError())
		}
	case <-generation.runDone:
		return fmt.Errorf("candidate HTTP server exited before ready: %w", generation.serverRunError())
	case <-generation.managementRunDone:
		return fmt.Errorf("candidate management HTTP server exited before ready: %w", generation.managementServerRunError())
	}
}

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

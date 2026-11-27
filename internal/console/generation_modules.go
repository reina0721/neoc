package console

import (
	"context"
	"fmt"
	"net/http"

	"github.com/rin721/go-scaffold-template/components/scheduler"
	module "github.com/rin721/go-scaffold-template/internal/console/modules"
	authconfig "github.com/rin721/go-scaffold-template/internal/console/modules/auth/binding/config"
	authhttp "github.com/rin721/go-scaffold-template/internal/console/modules/auth/binding/http"
	iamconfig "github.com/rin721/go-scaffold-template/internal/console/modules/iam/binding/config"
	iamhttp "github.com/rin721/go-scaffold-template/internal/console/modules/iam/binding/http"
	"github.com/rin721/go-scaffold-template/internal/console/modules/navigation"
	navigationhttp "github.com/rin721/go-scaffold-template/internal/console/modules/navigation/binding/http"
	"github.com/rin721/go-scaffold-template/internal/console/modules/ops"
	opsconfig "github.com/rin721/go-scaffold-template/internal/console/modules/ops/binding/config"
	"github.com/rin721/go-scaffold-template/internal/console/modules/organization"
	organizationhttp "github.com/rin721/go-scaffold-template/internal/console/modules/organization/binding/http"
	"github.com/rin721/go-scaffold-template/internal/console/wiring"
	cacheapp "github.com/rin721/go-scaffold-template/internal/kernel/app/cache"
	databaseapp "github.com/rin721/go-scaffold-template/internal/kernel/app/database"
	scheduleapp "github.com/rin721/go-scaffold-template/internal/kernel/app/schedule"
	httptransport "github.com/rin721/go-scaffold-template/internal/transport/http"
	"github.com/rin721/go-scaffold-template/internal/transport/http/humabinding"
	"github.com/rin721/go-scaffold-template/pkg/httpx"
	pkgobservability "github.com/rin721/go-scaffold-template/pkg/observability"
)

func (generation *applicationGeneration) prepareRequiredModules(
	ctx context.Context,
	authConfig authconfig.Config,
	httpConfig httpx.ServerConfig,
) (identityAccess, databaseAccessAdapter, error) {
	f := generation.factory
	snapshot := generation.snapshot
	databaseAccess, err := adaptDatabaseAccess(generation.database.value())
	if err != nil {
		return identityAccess{}, databaseAccessAdapter{}, err
	}
	databaseConfig, err := databaseapp.Decode(snapshot)
	if err != nil {
		return identityAccess{}, databaseAccessAdapter{}, err
	}
	migrationService, err := applicationMigrationService(snapshot, databaseConfig.PackageConfig())
	if err != nil {
		return identityAccess{}, databaseAccessAdapter{}, err
	}
	if err := migrationService.Compatible(ctx); err != nil {
		return identityAccess{}, databaseAccessAdapter{}, fmt.Errorf("verify application migration compatibility: %w", err)
	}
	iamConfig, err := iamconfig.Decode(snapshot)
	if err != nil {
		return identityAccess{}, databaseAccessAdapter{}, err
	}
	identity, err := composeIdentityAccess(ctx, identityAccessInput{
		Database: databaseAccess, Logger: generation.logger.value(), Clock: f.clock, IDGenerator: f.idGenerator,
		IAMConfig: iamConfig, AuthConfig: authConfig,
		Permissions: generation.blueprint.permissions, Policies: generation.blueprint.policyCopy(),
		AllowedOrigins: httpConfig.CORS.AllowedOrigins,
		AlertNotifier:  generation.alerting.output,
	})
	if err != nil {
		return identityAccess{}, databaseAccessAdapter{}, err
	}
	generation.iamModule = identity.IAM
	generation.authModule = identity.Auth

	generation.organizationModule, err = organization.NewHTTP(organization.Dependencies{Database: databaseAccess, Clock: f.clock, IDGenerator: f.idGenerator, AccountDirectory: identity.AccountDirectory})
	if err != nil {
		return identityAccess{}, databaseAccessAdapter{}, err
	}
	generation.organizationModule.Service.WithOperationAudit(organizationOperationAuditAdapter{writer: identity.Auth.OperationAudit})
	navigationCatalog, err := newNavigationCatalogAdapter(generation.blueprint.webuiCatalog)
	if err != nil {
		return identityAccess{}, databaseAccessAdapter{}, err
	}
	generation.navigationModule, err = navigation.NewHTTP(navigation.Dependencies{Database: databaseAccess, Clock: f.clock, Catalog: navigationCatalog})
	if err != nil {
		return identityAccess{}, databaseAccessAdapter{}, err
	}
	generation.navigationModule.Service.WithOperationAudit(navigationOperationAuditAdapter{writer: identity.Auth.OperationAudit})
	if err := generation.navigationModule.Service.Compatible(ctx); err != nil {
		return identityAccess{}, databaseAccessAdapter{}, fmt.Errorf("verify navigation catalog compatibility: %w", err)
	}

	return identity, databaseAccess, nil
}

func (generation *applicationGeneration) prepareModuleRoutesAndTasks(
	ctx context.Context,
	authConfig authconfig.Config,
	identity identityAccess,
	databaseAccess databaseAccessAdapter,
) (http.Handler, error) {
	f := generation.factory
	snapshot := generation.snapshot
	extensions, err := f.runtimeExtensions(wiring.RuntimeDependencies{
		Snapshot: snapshot, Database: databaseAccess, Clock: f.clock, IDGenerator: f.idGenerator,
		Execution: generation.execution.value(), Translator: generation.i18n.value(),
		AuthorizeAction: generation.authModule.Service.EnforceAction,
	})
	if err != nil {
		return nil, err
	}
	contributions := make([]module.Contribution, 0, len(extensions)+5)
	registrations := make([]humabinding.Registration, 0, len(extensions)+4)
	registrations = append(registrations,
		authhttp.HumaRegistration(generation.authModule.AuditHandler),
		iamhttp.HumaRegistration(generation.iamModule.Handler),
	)
	for _, completed := range extensions {
		contributions = append(contributions, completed.Contribution)
		if completed.HTTP != nil {
			registrations = append(registrations, completed.HTTP)
		}
		generation.resourceStats.Built = append(generation.resourceStats.Built, string(completed.Contribution.ID))
	}
	registrations = append(registrations,
		organizationhttp.HumaRegistration(generation.organizationModule.Operations, identity.MutationGuard),
		navigationhttp.HumaRegistration(generation.navigationModule.Operations, identity.MutationGuard),
	)
	apiRoutes, err := httptransport.NewRouteBinding(identity.OperationGate, generation.blueprint.httpDefinitions, registrations...)
	if err != nil {
		return nil, err
	}

	opsConfig, err := opsconfig.Decode(snapshot)
	if err != nil {
		return nil, err
	}
	if authConfig.Mode == authconfig.ModeDevelopmentAnonymous && !opsconfig.ManagementIsLoopback(opsConfig.Management.Addr) {
		return nil, fmt.Errorf("development anonymous auth requires loopback management HTTP")
	}
	generation.opsModule, err = ops.New(ctx, ops.Dependencies{
		Runtime: generationOpsSource{process: f.opsRuntime, generation: generation}, Build: f.build, Config: opsConfig,
		Logger:        generation.logger.value(),
		Observability: pkgobservability.Capabilities{Metrics: generation.metrics.value(), Telemetry: generation.telemetry.output},
		Access:        opsAccessAdapter{auth: generation.authModule}, Operations: generation.blueprint.operationCopy(),
	})
	if err != nil {
		return nil, err
	}

	contributions = append(contributions,
		generation.authModule.Contribution, generation.iamModule.Contribution,
		generation.organizationModule.Contribution, generation.navigationModule.Contribution, generation.opsModule.Contribution,
	)
	if err := module.ValidateContributions(contributions...); err != nil {
		return nil, fmt.Errorf("validate application module contributions: %w", err)
	}
	messages, err := module.MessageBindings(contributions...)
	if err != nil {
		return nil, fmt.Errorf("collect application module messages: %w", err)
	}
	if err := generation.messaging.output.Control.Freeze(messages); err != nil {
		return nil, fmt.Errorf("freeze messaging candidate: %w", err)
	}
	schedules, err := module.ScheduleBindings(contributions...)
	if err != nil {
		return nil, fmt.Errorf("collect application module schedules: %w", err)
	}
	coordinationManager, err := cacheapp.Coordination(generation.cache.value())
	if err != nil {
		return nil, fmt.Errorf("compose scheduler coordination: %w", err)
	}
	schedulerDefinition, err := scheduleapp.Definition(scheduler.Dependencies{
		ApplicationName: f.applicationName, Generation: generation.id,
		Logger: generation.logger.value(), Clock: f.clock, Execution: generation.execution.value(), Coordination: coordinationManager,
		Telemetry: generation.telemetry.output, Bindings: schedules,
		ReportFailure: generation.reportScheduleFailure,
	})
	if err != nil {
		return nil, fmt.Errorf("define scheduler app: %w", err)
	}
	generation.scheduler, err = startImmutableComponent(ctx, snapshot, f.logging, schedulerDefinition)
	if err != nil {
		return nil, fmt.Errorf("start scheduler candidate: %w", err)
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
				return nil, fmt.Errorf("start generation participant %s: %w", participant.Name(), err)
			}
			generation.participants = append(generation.participants, participant)
		}
	}

	return apiRoutes, nil
}

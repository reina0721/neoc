package console

import (
	"context"
	"fmt"
	"net/http"

	module "github.com/reina0721/neoc/internal/console/modules"
	authconfig "github.com/reina0721/neoc/internal/console/modules/auth/binding/config"
	iamconfig "github.com/reina0721/neoc/internal/console/modules/iam/binding/config"
	"github.com/reina0721/neoc/internal/console/modules/navigation"
	"github.com/reina0721/neoc/internal/console/modules/organization"
	"github.com/reina0721/neoc/internal/console/wiring"
	databaseapp "github.com/reina0721/neoc/internal/kernel/app/database"
	httptransport "github.com/reina0721/neoc/internal/transport/http"
	"github.com/reina0721/neoc/internal/transport/http/humabinding"
	"github.com/reina0721/neoc/pkg/httpx"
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
		Permissions: generation.blueprint.permissions, Policies: generation.selected.policyCopy(),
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

func (generation *applicationGeneration) bindExtensions(
	ctx context.Context,
	authConfig authconfig.Config,
	identity identityAccess,
	databaseAccess databaseAccessAdapter,
) (http.Handler, error) {
	f := generation.factory
	snapshot := generation.snapshot
	var err error
	generation.opsModule, err = generation.prepareOps(ctx, authConfig)
	if err != nil {
		return nil, err
	}
	extensions, err := f.runtimeExtensions(generation.selected.Selection, wiring.RuntimeDependencies{
		Snapshot: snapshot, Database: databaseAccess, Clock: f.clock, IDGenerator: f.idGenerator,
		Execution: generation.execution.value(), Translator: generation.i18n.value(),
		AuthorizeAction: generation.authModule.Service.EnforceAction, MutationGuard: identity.MutationGuard,
		Auth: generation.authModule, IAM: generation.iamModule, Organization: generation.organizationModule,
		Navigation: generation.navigationModule, Ops: generation.opsModule,
	})
	if err != nil {
		return nil, err
	}
	contributions := make([]module.Contribution, 0, len(extensions))
	registrations := make([]humabinding.Registration, 0, len(extensions))
	for _, completed := range extensions {
		contributions = append(contributions, completed.Contribution)
		if completed.HTTP != nil {
			registrations = append(registrations, completed.HTTP)
		}
		generation.recordResource(string(completed.Contribution.ID), false)
	}
	apiRoutes, err := httptransport.NewRouteBinding(identity.OperationGate, generation.selected.httpDefinitions, registrations...)
	if err != nil {
		return nil, err
	}
	if err := generation.prepareBackground(ctx, contributions); err != nil {
		return nil, err
	}
	return apiRoutes, nil
}

package console

import (
	"context"
	"fmt"

	"github.com/reina0721/neoc/internal/assembly"
	"github.com/reina0721/neoc/internal/console/modules/iam"
	iamconfig "github.com/reina0721/neoc/internal/console/modules/iam/binding/config"
	"github.com/reina0721/neoc/internal/console/modules/iam/service"
)

type iamExecutor struct {
	application *Application
	scope       commandScope
}

func (e iamExecutor) run(ctx context.Context, operation func(context.Context, iam.Administration) error) error {
	invocation, err := e.scope.prepareBusinessInvocation(assembly.ID(iam.ID))
	if err != nil {
		return err
	}
	return invocation.run(ctx, nil, func(ctx context.Context) error {
		config, err := iamconfig.Decode(invocation.snapshot)
		if err != nil {
			return err
		}
		module, err := iam.New(iam.Dependencies{
			Database: invocation.database, Clock: invocation.clock, IDGenerator: invocation.ids,
			Config: config, Permissions: e.application.blueprint.permissions,
		})
		if err != nil {
			return fmt.Errorf("compose local iam module: %w", err)
		}
		return operation(ctx, module.Administration)
	})
}

func (e iamExecutor) ResetPassword(ctx context.Context, username, password string) error {
	return e.run(ctx, func(ctx context.Context, admin iam.Administration) error {
		if err := admin.Compatible(ctx); err != nil {
			return fmt.Errorf("verify iam catalog compatibility: %w", err)
		}
		return admin.ResetPasswordByUsername(ctx, username, password)
	})
}

func (e iamExecutor) CatalogStatus(ctx context.Context) (service.CatalogStatus, error) {
	var status service.CatalogStatus
	err := e.run(ctx, func(ctx context.Context, admin iam.Administration) error {
		var err error
		status, err = admin.CatalogStatus(ctx)
		return err
	})
	return status, err
}

func (e iamExecutor) SyncOwnerCatalog(ctx context.Context) (service.CatalogSyncResult, error) {
	var result service.CatalogSyncResult
	err := e.run(ctx, func(ctx context.Context, admin iam.Administration) error {
		var err error
		result, err = admin.SyncOwnerCatalog(ctx)
		return err
	})
	return result, err
}

package console

import (
	"context"
	"fmt"

	"github.com/reina0721/neoc/internal/assembly"
	"github.com/reina0721/neoc/internal/console/modules/iam"
	iamconfig "github.com/reina0721/neoc/internal/console/modules/iam/binding/config"
)

type iamExecutor struct {
	application *Application
	scope       commandScope
}

func (e iamExecutor) ResetPassword(ctx context.Context, username, password string) error {
	invocation, err := e.scope.prepareBusinessInvocation(assembly.ID(iam.ID))
	if err != nil {
		return err
	}
	iamConfig, err := iamconfig.Decode(invocation.snapshot)
	if err != nil {
		return err
	}
	iamModule, err := iam.New(iam.Dependencies{
		Database: invocation.database, Clock: invocation.clock, IDGenerator: invocation.ids,
		Config: iamConfig, Permissions: e.application.blueprint.permissions,
	})
	if err != nil {
		return fmt.Errorf("compose local iam module: %w", err)
	}
	if err := invocation.run(ctx, nil, func(operationCtx context.Context) error {
		if err := iamModule.Administration.ReconcileOwnerCatalog(operationCtx); err != nil {
			return fmt.Errorf("reconcile iam owner catalog: %w", err)
		}
		if err := iamModule.Administration.Compatible(operationCtx); err != nil {
			return fmt.Errorf("verify iam catalog compatibility: %w", err)
		}
		return iamModule.Administration.ResetPasswordByUsername(operationCtx, username, password)
	}); err != nil {
		return fmt.Errorf("execute iam password reset: %w", err)
	}
	return nil
}

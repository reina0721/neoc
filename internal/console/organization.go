package console

import (
	"context"
	"errors"
	"fmt"

	"github.com/rin721/go-scaffold-template/internal/console/modules/iam"
	organizationmodel "github.com/rin721/go-scaffold-template/internal/console/modules/organization/model"
	organizationservice "github.com/rin721/go-scaffold-template/internal/console/modules/organization/service"
	"github.com/rin721/go-scaffold-template/pkg/database"
)

// organizationAccountDirectoryAdapter 是 Organization 到 IAM AccountDirectory
// facet 的唯一装配适配器。
type organizationAccountDirectoryAdapter struct{ accounts iam.AccountDirectory }

func newOrganizationAccountDirectory(accounts iam.AccountDirectory) (organizationservice.AccountDirectory, error) {
	if accounts == nil {
		return nil, fmt.Errorf("organization account directory IAM facet is nil")
	}
	return organizationAccountDirectoryAdapter{accounts: accounts}, nil
}

func (adapter organizationAccountDirectoryAdapter) RequireAssignableAccount(ctx context.Context, accountID string) error {
	err := adapter.accounts.RequireAssignableAccount(ctx, accountID)
	if errors.Is(err, database.ErrNotFound) {
		return fmt.Errorf("%w: %w", organizationmodel.ErrNotFound, err)
	}
	return err
}

var _ organizationservice.AccountDirectory = organizationAccountDirectoryAdapter{}

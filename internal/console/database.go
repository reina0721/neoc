package console

import (
	"context"
	"fmt"

	iamrepo "github.com/rin721/go-scaffold-template/internal/console/modules/iam/repo"
	databaseapp "github.com/rin721/go-scaffold-template/internal/kernel/app/database"
	"github.com/rin721/go-scaffold-template/pkg/database"
)

// databaseAccessAdapter 把 Kernel 租约转换成各业务模块的数据库访问契约。
type databaseAccessAdapter struct{ access databaseapp.Access }

func adaptDatabaseAccess(access databaseapp.Access) (databaseAccessAdapter, error) {
	if access == nil {
		return databaseAccessAdapter{}, fmt.Errorf("application database access is nil")
	}
	return databaseAccessAdapter{access: access}, nil
}

func (a databaseAccessAdapter) Use(ctx context.Context, use func(database.Client) error) error {
	if use == nil {
		return database.ErrNilClientFunc
	}
	return a.access.Use(ctx, func(client databaseapp.Client) error { return use(client) })
}

func (a databaseAccessAdapter) WithinTx(
	ctx context.Context,
	use func(context.Context, database.Client, database.Tx) error,
) error {
	if use == nil {
		return database.ErrNilTransactionFunc
	}
	return a.access.WithinTx(ctx, func(txCtx context.Context, client databaseapp.Client, tx database.Tx) error {
		return use(txCtx, client, tx)
	})
}

var _ iamrepo.Access = databaseAccessAdapter{}

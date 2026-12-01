package extensionapi

import (
	"context"

	authmodel "github.com/reina0721/neoc/internal/console/modules/auth/model"
	"github.com/reina0721/neoc/internal/kernel/config"
	"github.com/reina0721/neoc/pkg/clock"
	"github.com/reina0721/neoc/pkg/database"
	"github.com/reina0721/neoc/pkg/execution"
	"github.com/reina0721/neoc/pkg/idgen"
)

// OpenInvocation 在已授权的命令作用域内借出资源，回调返回后由宿主统一关闭。
type OpenInvocation func(ctx context.Context, subject string, scopes []authmodel.Scope, operation func(context.Context, Invocation) error) error

// DatabaseAccess 借出组合根管理的数据库访问能力，连接的关闭权仍归宿主。
type DatabaseAccess interface {
	Use(context.Context, func(database.Client) error) error
	WithinTx(context.Context, func(context.Context, database.Client, database.Tx) error) error
}

// Invocation 是通过兼容性检查的命令能力，仅在本次回调内有效。
type Invocation struct {
	Snapshot        config.Snapshot
	Database        DatabaseAccess
	Clock           clock.Clock
	IDGenerator     idgen.Generator
	Execution       execution.OperationExecutor
	AuthorizeAction AuthorizeAction
}

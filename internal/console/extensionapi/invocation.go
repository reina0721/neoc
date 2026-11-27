package extensionapi

import (
	"context"

	authmodel "github.com/rin721/go-scaffold-template/internal/console/modules/auth/model"
	"github.com/rin721/go-scaffold-template/internal/kernel/config"
	"github.com/rin721/go-scaffold-template/pkg/clock"
	"github.com/rin721/go-scaffold-template/pkg/database"
	"github.com/rin721/go-scaffold-template/pkg/execution"
	"github.com/rin721/go-scaffold-template/pkg/idgen"
	"github.com/rin721/go-scaffold-template/pkg/supervisor"
)

// OpenInvocation 加载单次命令的配置并提供能力句柄，资源由 Run 启停。
type OpenInvocation func(context.Context) (Invocation, error)

// DatabaseAccess 借出组合根管理的数据库访问能力，连接的关闭权仍归宿主。
type DatabaseAccess interface {
	Use(context.Context, func(database.Client) error) error
	WithinTx(context.Context, func(context.Context, database.Client, database.Tx) error) error
}

// Invocation 是经过准备的单次命令，运行前须由宿主检查数据库兼容性并建立调用者身份。
type Invocation struct {
	Snapshot        config.Snapshot
	Database        DatabaseAccess
	Clock           clock.Clock
	IDGenerator     idgen.Generator
	Execution       execution.OperationExecutor
	AuthorizeAction AuthorizeAction
	Run             func(ctx context.Context, subject string, scopes []authmodel.Scope, participants []supervisor.Participant, operation func(context.Context) error) error
}

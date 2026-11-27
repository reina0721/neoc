package extensionapi

import (
	"context"

	"github.com/rin721/go-scaffold-template/internal/kernel/config"
	authmodel "github.com/rin721/go-scaffold-template/internal/module/auth/model"
	"github.com/rin721/go-scaffold-template/pkg/clock"
	"github.com/rin721/go-scaffold-template/pkg/database"
	"github.com/rin721/go-scaffold-template/pkg/execution"
	"github.com/rin721/go-scaffold-template/pkg/idgen"
	"github.com/rin721/go-scaffold-template/pkg/supervisor"
)

// OpenInvocation 加载单次命令的配置并提供能力句柄，资源由 Run 启停。
type OpenInvocation func(context.Context) (Invocation, error)

// InvocationDatabase 借出单次命令的数据库访问能力，连接由宿主关闭。
type InvocationDatabase interface {
	Use(context.Context, func(database.Client) error) error
	WithinTx(context.Context, func(context.Context, database.Client, database.Tx) error) error
}

// Invocation 是经过准备的单次命令，运行前须由宿主检查数据库兼容性并建立调用者身份。
type Invocation struct {
	Snapshot        config.Snapshot
	Database        InvocationDatabase
	Clock           clock.Clock
	IDGenerator     idgen.Generator
	Execution       execution.OperationExecutor
	AuthorizeAction AuthorizeAction
	Run             func(ctx context.Context, subject string, scopes []authmodel.Scope, participants []supervisor.Participant, operation func(context.Context) error) error
}

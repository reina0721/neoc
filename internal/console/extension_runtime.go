package console

import (
	"github.com/rin721/go-scaffold-template/internal/console/extensionapi"
	"github.com/rin721/go-scaffold-template/internal/kernel/config"
	"github.com/rin721/go-scaffold-template/pkg/clock"
	"github.com/rin721/go-scaffold-template/pkg/execution"
	"github.com/rin721/go-scaffold-template/pkg/i18n"
	"github.com/rin721/go-scaffold-template/pkg/idgen"
)

// extensionRuntimeDependencies 仅供生成接线获取当前代的具名依赖。
// 各扩展工厂接收自己显式声明的参数，资源仍由当前代持有。
type extensionRuntimeDependencies struct {
	Snapshot        config.Snapshot
	Database        databaseAccessAdapter
	Clock           clock.Clock
	IDGenerator     idgen.Generator
	Execution       execution.OperationExecutor
	Translator      i18n.Translator
	AuthorizeAction extensionapi.AuthorizeAction
}

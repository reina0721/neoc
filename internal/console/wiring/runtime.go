// Package wiring 连接所选模块的声明和组合根显式提供的生产依赖。
package wiring

import (
	"github.com/rin721/go-scaffold-template/internal/console/extensionapi"
	"github.com/rin721/go-scaffold-template/internal/kernel/config"
	"github.com/rin721/go-scaffold-template/pkg/clock"
	"github.com/rin721/go-scaffold-template/pkg/execution"
	"github.com/rin721/go-scaffold-template/pkg/i18n"
	"github.com/rin721/go-scaffold-template/pkg/idgen"
)

// RuntimeDependencies 提供生成接线可借用的具名能力。
// 工厂只收到声明需要的参数，资源仍由当前代持有。
type RuntimeDependencies struct {
	Snapshot        config.Snapshot
	Database        extensionapi.DatabaseAccess
	Clock           clock.Clock
	IDGenerator     idgen.Generator
	Execution       execution.OperationExecutor
	Translator      i18n.Translator
	AuthorizeAction extensionapi.AuthorizeAction
}

// Package wiring 连接所选模块的声明和组合根显式提供的生产依赖。
package wiring

import (
	"github.com/reina0721/neoc/internal/console/extensionapi"
	"github.com/reina0721/neoc/internal/kernel/config"
	"github.com/reina0721/neoc/pkg/clock"
	"github.com/reina0721/neoc/pkg/execution"
	"github.com/reina0721/neoc/pkg/i18n"
	"github.com/reina0721/neoc/pkg/idgen"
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

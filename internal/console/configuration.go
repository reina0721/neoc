package console

import (
	"github.com/rin721/go-scaffold-template/internal/console/wiring"
	composed "github.com/rin721/go-scaffold-template/internal/kernel/composition"
	"github.com/rin721/go-scaffold-template/internal/kernel/config"
	"github.com/rin721/go-scaffold-template/internal/webuihost"
)

// configurationBindings 返回统一正式配置中由应用模块拥有的 section。
// Bootstrap、Service 与 one-shot CLI 必须调用本函数，避免各入口复制集合后发生漂移。
func (blueprint *applicationBlueprint) configurationBindings() []config.Binding {
	return append(wiring.ConfigurationBindings(blueprint.developmentGrants),
		composed.ObservabilityConfiguration(),
		composed.AlertingConfiguration(),
		webuihost.Binding(),
	)
}

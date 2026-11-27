package console

import (
	"github.com/reina0721/neoc/internal/console/wiring"
	composed "github.com/reina0721/neoc/internal/kernel/composition"
	"github.com/reina0721/neoc/internal/kernel/config"
	"github.com/reina0721/neoc/internal/webuihost"
)

// configurationBindings 返回统一正式配置中由应用模块拥有的 section。
// Bootstrap、Service 与 one-shot CLI 必须调用本函数，避免各入口复制集合后发生漂移。
func (blueprint *applicationBlueprint) configurationBindings() []config.Binding {
	return append(wiring.ConfigurationBindings(blueprint.developmentGrants),
		blueprint.extensions.Configuration(),
		composed.ObservabilityConfiguration(),
		composed.AlertingConfiguration(),
		webuihost.Binding(),
	)
}

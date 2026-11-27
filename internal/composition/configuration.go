package composition

import (
	composed "github.com/rin721/go-scaffold-template/internal/kernel/composition"
	"github.com/rin721/go-scaffold-template/internal/kernel/config"
	authconfig "github.com/rin721/go-scaffold-template/internal/module/auth/binding/config"
	iamconfig "github.com/rin721/go-scaffold-template/internal/module/iam/binding/config"
	migrationconfig "github.com/rin721/go-scaffold-template/internal/module/migration/binding/config"
	opsconfig "github.com/rin721/go-scaffold-template/internal/module/ops/binding/config"
	"github.com/rin721/go-scaffold-template/internal/webuihost"
)

// applicationOwnedConfigurationBindings 返回统一正式配置中由应用模块拥有的 section。
// Bootstrap、Service 与 one-shot CLI 必须调用本函数，避免各入口复制集合后发生漂移。
func applicationOwnedConfigurationBindings(features []applicationFeature) []config.Binding {
	bindings := []config.Binding{
		authconfig.Binding(developmentGrants(features)...),
		iamconfig.Binding(),
		migrationconfig.Binding(),
	}
	for _, feature := range features {
		bindings = append(bindings, feature.configuration...)
	}
	return append(bindings,
		opsconfig.Binding(),
		composed.ObservabilityConfiguration(),
		composed.AlertingConfiguration(),
		webuihost.Binding(),
	)
}

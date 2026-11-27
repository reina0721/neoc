package composition

import (
	kernelcli "github.com/rin721/go-scaffold-template/internal/kernel/cli"
	"github.com/rin721/go-scaffold-template/internal/kernel/config"
	"github.com/rin721/go-scaffold-template/internal/module"
	"github.com/rin721/go-scaffold-template/internal/module/migration"
	"github.com/rin721/go-scaffold-template/internal/permission"
	"github.com/rin721/go-scaffold-template/internal/transport/http/humabinding"
)

// applicationFeature 连接本产品可摘除的业务接线。声明在启动前可用，工厂只在构造对应入口时调用。
type applicationFeature struct {
	id                module.ID
	configuration     []config.Binding
	permissions       []permission.Definition
	developmentGrants []string
	migrations        []migration.Registration
	http              humabinding.Registration
	command           func(*Application) (kernelcli.Contract, error)
	build             func(applicationFeatureRuntimeInput) (applicationFeatureRuntime, error)
}

// applicationFeatures 是产品选择可摘除业务的唯一清单。
func applicationFeatures() []applicationFeature {
	return []applicationFeature{
		todoFeature(),
	}
}

func developmentGrants(features []applicationFeature) []string {
	var grants []string
	for _, feature := range features {
		grants = append(grants, feature.developmentGrants...)
	}
	return grants
}

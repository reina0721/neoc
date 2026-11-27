package console

import (
	"fmt"

	"github.com/rin721/go-scaffold-template/internal/console/catalog"
	kernelcli "github.com/rin721/go-scaffold-template/internal/kernel/cli"
	"github.com/rin721/go-scaffold-template/internal/kernel/config"
	"github.com/rin721/go-scaffold-template/internal/module"
	"github.com/rin721/go-scaffold-template/internal/module/migration"
	"github.com/rin721/go-scaffold-template/internal/permission"
)

// applicationFeature 连接本产品可摘除的业务接线。声明在启动前可用，工厂只在构造对应入口时调用。
type applicationFeature struct {
	id                module.ID
	configuration     []config.Binding
	permissions       []permission.Definition
	developmentGrants []string
	migrations        []migration.Registration
	command           func(*Application) (kernelcli.Contract, error)
	build             func(applicationFeatureRuntimeInput) (applicationFeatureRuntime, error)
}

// applicationFeatures 只为产品已选的模块构建运行接线。工厂表声明可用实现。
func applicationFeatures(selection []catalog.Feature) ([]applicationFeature, error) {
	factories := map[catalog.FeatureID]func() applicationFeature{
		catalog.Todo: todoFeature,
	}
	features := make([]applicationFeature, 0, len(selection))
	for _, selected := range selection {
		build := factories[selected.ID]
		if build == nil {
			return nil, fmt.Errorf("selected feature %q has no runtime factory", selected.ID)
		}
		feature := build()
		if feature.id != module.ID(selected.ID) {
			return nil, fmt.Errorf("runtime feature %q does not match selection %q", feature.id, selected.ID)
		}
		features = append(features, feature)
	}
	return features, nil
}

func developmentGrants(features []applicationFeature) []string {
	var grants []string
	for _, feature := range features {
		grants = append(grants, feature.developmentGrants...)
	}
	return grants
}

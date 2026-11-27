package composition

import (
	"fmt"

	"github.com/reina0721/neoc/internal/kernel/app"
	cacheapp "github.com/reina0721/neoc/internal/kernel/app/cache"
	databaseapp "github.com/reina0721/neoc/internal/kernel/app/database"
	executionapp "github.com/reina0721/neoc/internal/kernel/app/execution"
	i18napp "github.com/reina0721/neoc/internal/kernel/app/i18n"
	storageapp "github.com/reina0721/neoc/internal/kernel/app/storage"
	"github.com/reina0721/neoc/internal/kernel/config"
	pkgi18n "github.com/reina0721/neoc/pkg/i18n"
	pkglogger "github.com/reina0721/neoc/pkg/logger"
)

// ResourceDefinitions 是一次性调用与 Service 候选代共享的底层构造声明。
// 每次加入 Plan 都建立新的租约与运行节点，声明本身没有资源。
type ResourceDefinitions struct {
	Database  app.Definition[databaseapp.Access]
	Cache     app.Definition[cacheapp.Access]
	I18n      app.Definition[pkgi18n.Translator]
	Storage   app.Definition[storageapp.Access]
	Execution app.Definition[executionapp.Access]
}

type resourceInputs struct {
	logger   pkglogger.Logger
	messages pkgi18n.Catalog
}

type resourceDeclaration struct {
	id            app.ID
	configuration func() (config.Binding, error)
	define        func(resourceInputs, *ResourceDefinitions) error
}

func typedResource[O any](
	id app.ID,
	configuration func() (config.Binding, error),
	define func(resourceInputs) (app.Definition[O], error),
	output func(*ResourceDefinitions) *app.Definition[O],
) resourceDeclaration {
	return resourceDeclaration{
		id: id, configuration: configuration,
		define: func(inputs resourceInputs, definitions *ResourceDefinitions) error {
			definition, err := define(inputs)
			if err != nil {
				return err
			}
			*output(definitions) = definition
			return nil
		},
	}
}

func independentResource[O any](
	id app.ID,
	configuration func() (config.Binding, error),
	define func() (app.Definition[O], error),
	output func(*ResourceDefinitions) *app.Definition[O],
) resourceDeclaration {
	return typedResource(id, configuration, func(resourceInputs) (app.Definition[O], error) { return define() }, output)
}

// resourceCatalog 是默认配置与运行构造共同使用的底层组件清单。
// 只读取配置时无需提供运行依赖。
func resourceCatalog() []resourceDeclaration {
	return []resourceDeclaration{
		independentResource(databaseapp.ID, databaseapp.Configuration, databaseapp.Definition,
			func(out *ResourceDefinitions) *app.Definition[databaseapp.Access] { return &out.Database }),
		independentResource(cacheapp.ID, cacheapp.Configuration, cacheapp.Definition,
			func(out *ResourceDefinitions) *app.Definition[cacheapp.Access] { return &out.Cache }),
		typedResource(i18napp.ID, i18napp.Configuration,
			func(inputs resourceInputs) (app.Definition[pkgi18n.Translator], error) {
				return i18napp.Definition(inputs.messages)
			},
			func(out *ResourceDefinitions) *app.Definition[pkgi18n.Translator] { return &out.I18n }),
		independentResource(storageapp.ID, storageapp.Configuration, storageapp.Definition,
			func(out *ResourceDefinitions) *app.Definition[storageapp.Access] { return &out.Storage }),
		typedResource(executionapp.ID, executionapp.Configuration,
			func(inputs resourceInputs) (app.Definition[executionapp.Access], error) {
				return executionapp.Definition(inputs.logger)
			},
			func(out *ResourceDefinitions) *app.Definition[executionapp.Access] { return &out.Execution }),
	}
}

// DefineResources 从产品选定的只读 Logger 和内嵌消息目录构造底层声明。
func DefineResources(logger pkglogger.Logger, messages pkgi18n.Catalog) (ResourceDefinitions, error) {
	var definitions ResourceDefinitions
	inputs := resourceInputs{logger: logger, messages: messages}
	for _, declaration := range resourceCatalog() {
		if err := declaration.define(inputs, &definitions); err != nil {
			return ResourceDefinitions{}, fmt.Errorf("define %s app: %w", declaration.id, err)
		}
	}
	return definitions, nil
}

func appendResourceConfigurations(bindings []config.Binding) ([]config.Binding, error) {
	for _, declaration := range resourceCatalog() {
		binding, err := declaration.configuration()
		if err != nil {
			return nil, fmt.Errorf("define %s configuration: %w", declaration.id, err)
		}
		bindings = append(bindings, binding)
	}
	return bindings, nil
}

func addResource[O any](plan *app.Plan, definition app.Definition[O]) (O, error) {
	added, err := app.Add(plan, definition)
	return added.Output, err
}

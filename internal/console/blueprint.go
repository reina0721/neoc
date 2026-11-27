package console

import (
	"fmt"

	"github.com/rin721/go-scaffold-template/internal/console/catalog"
	authmodel "github.com/rin721/go-scaffold-template/internal/module/auth/model"
	permissioncatalog "github.com/rin721/go-scaffold-template/internal/permission"
	httptransport "github.com/rin721/go-scaffold-template/internal/transport/http"
	"github.com/rin721/go-scaffold-template/internal/transport/http/humabinding"
	webuicontract "github.com/rin721/go-scaffold-template/internal/webui"
	pkgobservability "github.com/rin721/go-scaffold-template/pkg/observability"
)

// applicationBlueprint 冻结只依赖代码声明的应用目录；它不持有配置、资源或运行期 Handler。
type applicationBlueprint struct {
	features        []applicationFeature
	permissions     permissioncatalog.Catalog
	webuiCatalog    webuicontract.Catalog
	policies        []authmodel.Policy
	httpDefinitions []humabinding.Definition
	operations      []pkgobservability.Operation
}

func newApplicationBlueprint() (*applicationBlueprint, error) {
	selection := catalog.SelectedFeatures()
	features, err := applicationFeatures(selection)
	if err != nil {
		return nil, fmt.Errorf("compose application runtime features: %w", err)
	}
	definitions, err := httptransport.BuildHumaOperationCatalog(catalog.HTTPRegistrations(selection)...)
	if err != nil {
		return nil, fmt.Errorf("compose application HTTP catalog: %w", err)
	}
	permissions, err := applicationPermissionCatalog(features)
	if err != nil {
		return nil, fmt.Errorf("compose application permission catalog: %w", err)
	}
	policies, err := operationPoliciesFromDefinitions(definitions)
	if err != nil {
		return nil, fmt.Errorf("compose application operation policies: %w", err)
	}
	webuiCatalog, err := buildApplicationWebUICatalog(definitions, permissions, policies)
	if err != nil {
		return nil, fmt.Errorf("compose application WebUI catalog: %w", err)
	}
	operations := make([]pkgobservability.Operation, len(definitions))
	for index, operation := range definitions {
		operations[index] = pkgobservability.Operation{ID: operation.ID, Method: operation.Method, Path: operation.Path}
	}
	return &applicationBlueprint{
		features:    features,
		permissions: permissions, webuiCatalog: webuiCatalog,
		policies:        append([]authmodel.Policy(nil), policies...),
		httpDefinitions: append([]humabinding.Definition(nil), definitions...),
		operations:      append([]pkgobservability.Operation(nil), operations...),
	}, nil
}

func (blueprint *applicationBlueprint) policyCopy() []authmodel.Policy {
	return append([]authmodel.Policy(nil), blueprint.policies...)
}

func (blueprint *applicationBlueprint) operationCopy() []pkgobservability.Operation {
	return append([]pkgobservability.Operation(nil), blueprint.operations...)
}

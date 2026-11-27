package console

import (
	"fmt"

	"github.com/reina0721/neoc/internal/console/httpcatalog"
	authmodel "github.com/reina0721/neoc/internal/console/modules/auth/model"
	"github.com/reina0721/neoc/internal/console/wiring"
	permissioncatalog "github.com/reina0721/neoc/internal/permission"
	httptransport "github.com/reina0721/neoc/internal/transport/http"
	"github.com/reina0721/neoc/internal/transport/http/humabinding"
	webuicontract "github.com/reina0721/neoc/internal/webui"
	pkgi18n "github.com/reina0721/neoc/pkg/i18n"
	pkgobservability "github.com/reina0721/neoc/pkg/observability"
)

// applicationBlueprint 冻结只依赖代码声明的应用目录；它不持有配置、资源或运行期 Handler。
type applicationBlueprint struct {
	permissions       permissioncatalog.Catalog
	developmentGrants []string
	webuiCatalog      webuicontract.Catalog
	policies          []authmodel.Policy
	httpDefinitions   []humabinding.Definition
	operations        []pkgobservability.Operation
	messages          pkgi18n.Catalog
}

func newApplicationBlueprint() (*applicationBlueprint, error) {
	definitions, err := httptransport.BuildHumaOperationCatalog(httpcatalog.Registrations()...)
	if err != nil {
		return nil, fmt.Errorf("compose application HTTP catalog: %w", err)
	}
	permissions, grants, err := applicationPermissions(wiring.Permissions())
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
	messages, err := pkgi18n.BuildCatalog(wiring.I18nSources()...)
	if err != nil {
		return nil, fmt.Errorf("compose application message catalog: %w", err)
	}
	operations := make([]pkgobservability.Operation, len(definitions))
	for index, operation := range definitions {
		operations[index] = pkgobservability.Operation{ID: operation.ID, Method: operation.Method, Path: operation.Path}
	}
	return &applicationBlueprint{
		permissions: permissions, developmentGrants: grants, webuiCatalog: webuiCatalog,
		policies:        append([]authmodel.Policy(nil), policies...),
		httpDefinitions: append([]humabinding.Definition(nil), definitions...),
		operations:      append([]pkgobservability.Operation(nil), operations...),
		messages:        messages,
	}, nil
}

func (blueprint *applicationBlueprint) policyCopy() []authmodel.Policy {
	return append([]authmodel.Policy(nil), blueprint.policies...)
}

func (blueprint *applicationBlueprint) operationCopy() []pkgobservability.Operation {
	return append([]pkgobservability.Operation(nil), blueprint.operations...)
}

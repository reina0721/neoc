package console

import (
	"fmt"

	"github.com/reina0721/neoc/internal/assembly"
	"github.com/reina0721/neoc/internal/console/httpcatalog"
	authmodel "github.com/reina0721/neoc/internal/console/modules/auth/model"
	"github.com/reina0721/neoc/internal/console/wiring"
	"github.com/reina0721/neoc/internal/kernel/config"
	permissioncatalog "github.com/reina0721/neoc/internal/permission"
	httptransport "github.com/reina0721/neoc/internal/transport/http"
	"github.com/reina0721/neoc/internal/transport/http/humabinding"
	webuicontract "github.com/reina0721/neoc/internal/webui"
	pkgi18n "github.com/reina0721/neoc/pkg/i18n"
	pkgobservability "github.com/reina0721/neoc/pkg/observability"
)

// applicationBlueprint 冻结只依赖代码声明的应用目录；它不持有配置、资源或运行期 Handler。
type applicationBlueprint struct {
	extensions        assembly.Catalog
	permissions       permissioncatalog.Catalog
	developmentGrants []string
	webuiCatalog      webuicontract.Catalog
	messages          pkgi18n.Catalog
	operationCatalog
}

type operationCatalog struct {
	httpDefinitions []humabinding.Definition
	policies        []authmodel.Policy
	operations      []pkgobservability.Operation
}

// generationSelection 绑定到同一份配置快照。CLI 和服务共用解析，服务各代独立持有其结果。
type generationSelection struct {
	assembly.Selection
	operationCatalog
	inactiveTasks  []string
	inactiveRoutes []string
}

func (selected generationSelection) moduleEnabled(id string) bool {
	return selected.Enabled(assembly.ID(id))
}

func newApplicationBlueprint() (*applicationBlueprint, error) {
	extensions, err := wiring.CompiledCatalog()
	if err != nil {
		return nil, fmt.Errorf("compose compiled extensions: %w", err)
	}
	definitions, err := httptransport.BuildHumaOperationCatalog(httpcatalog.Registrations()...)
	if err != nil {
		return nil, fmt.Errorf("compose application HTTP catalog: %w", err)
	}
	permissions, grants, err := applicationPermissions(wiring.Permissions())
	if err != nil {
		return nil, fmt.Errorf("compose application permission catalog: %w", err)
	}
	operations, err := newOperationCatalog(definitions)
	if err != nil {
		return nil, fmt.Errorf("compose application operation policies: %w", err)
	}
	webuiCatalog, err := buildApplicationWebUICatalog(definitions, permissions, operations.policies)
	if err != nil {
		return nil, fmt.Errorf("compose application WebUI catalog: %w", err)
	}
	messages, err := pkgi18n.BuildCatalog(wiring.I18nSources()...)
	if err != nil {
		return nil, fmt.Errorf("compose application message catalog: %w", err)
	}
	return &applicationBlueprint{
		extensions: extensions, permissions: permissions, developmentGrants: grants,
		webuiCatalog: webuiCatalog, messages: messages, operationCatalog: operations,
	}, nil
}

func newOperationCatalog(definitions []humabinding.Definition) (operationCatalog, error) {
	policies, err := operationPoliciesFromDefinitions(definitions)
	if err != nil {
		return operationCatalog{}, err
	}
	operations := make([]pkgobservability.Operation, len(definitions))
	for i, definition := range definitions {
		operations[i] = pkgobservability.Operation{ID: definition.ID, Method: definition.Method, Path: definition.Path}
	}
	return operationCatalog{httpDefinitions: definitions, policies: policies, operations: operations}, nil
}

func (blueprint *applicationBlueprint) selectExtensions(snapshot config.Snapshot) (generationSelection, error) {
	selected, err := blueprint.extensions.Resolve(snapshot)
	if err != nil {
		return generationSelection{}, err
	}
	result := generationSelection{Selection: selected, operationCatalog: blueprint.operationCatalog}
	modules := blueprint.extensions.Modules()
	if len(selected.IDs()) == len(modules) {
		return result, nil
	}
	for _, module := range modules {
		if !selected.Enabled(module.ID) {
			result.inactiveTasks = append(result.inactiveTasks, module.ScheduleTasks...)
			result.inactiveRoutes = append(result.inactiveRoutes, module.MessageRoutes...)
		}
	}
	definitions, err := httptransport.BuildHumaOperationCatalog(httpcatalog.SelectedRegistrations(result.moduleEnabled)...)
	if err != nil {
		return generationSelection{}, fmt.Errorf("compose enabled HTTP contracts: %w", err)
	}
	result.operationCatalog, err = newOperationCatalog(definitions)
	if err != nil {
		return generationSelection{}, err
	}
	available := make(map[string]struct{}, len(result.policies))
	for _, policy := range result.policies {
		if policy.Mode == authmodel.PolicyProtected {
			definition, exists := blueprint.permissions.Lookup(permissioncatalog.Key(policy.Scope))
			if !exists || !selected.Enabled(assembly.ID(definition.OwnerModuleID)) {
				return generationSelection{}, fmt.Errorf("operation %q requires unavailable permission %q", policy.Operation, policy.Scope)
			}
		}
		available[policy.Operation] = struct{}{}
	}
	for _, binding := range blueprint.webuiCatalog.Bindings {
		if selected.Enabled(assembly.ID(binding.ModuleID)) {
			moduleView := webuicontract.Catalog{Bindings: []webuicontract.Binding{binding}}
			if err := moduleView.ValidateOperationReferences(available); err != nil {
				return generationSelection{}, fmt.Errorf("enabled extension %q: %w", binding.ModuleID, err)
			}
		}
	}
	return result, nil
}

func (catalog operationCatalog) policyCopy() []authmodel.Policy {
	return append([]authmodel.Policy(nil), catalog.policies...)
}

func (catalog operationCatalog) operationCopy() []pkgobservability.Operation {
	return append([]pkgobservability.Operation(nil), catalog.operations...)
}

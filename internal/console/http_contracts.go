package console

import (
	authmodel "github.com/rin721/go-scaffold-template/internal/console/modules/auth/model"
	"github.com/rin721/go-scaffold-template/internal/console/wiring"
	permissioncatalog "github.com/rin721/go-scaffold-template/internal/permission"
	"github.com/rin721/go-scaffold-template/internal/transport/http/humabinding"
	webuicontract "github.com/rin721/go-scaffold-template/internal/webui"
)

func applicationWebUISDKInventory() webuicontract.SDKInventory {
	return webuicontract.SDKInventory{
		"runtime": 1,
		"http":    1,
		"i18n":    1,
		"query":   1,
		"ui":      1,
		"mock":    1,
		"zone":    1,
	}
}

// applicationWebUIAvailability 是当前应用的通用 availability provider。
// 真实外部依赖接入时由 composition 提供 route capability 快照；没有快照不能在 handler 内猜测为可用。
func applicationWebUIAvailability(string) webuicontract.Availability {
	return webuicontract.Availability{State: webuicontract.AvailabilityAvailable}
}

// applicationWebUICatalog 是 WebUI runtime 与前端生成器共享的唯一声明汇总点。
func applicationWebUICatalog() (webuicontract.Catalog, error) {
	blueprint, err := newApplicationBlueprint()
	if err != nil {
		return webuicontract.Catalog{}, err
	}
	return blueprint.webuiCatalog, nil
}

func buildApplicationWebUICatalog(definitions []humabinding.Definition, permissions permissioncatalog.Catalog, policies []authmodel.Policy) (webuicontract.Catalog, error) {
	catalog, err := webuicontract.BuildApplicationCatalog(wiring.WebUIRegistrations(), applicationWebUISDKInventory())
	if err != nil {
		return webuicontract.Catalog{}, err
	}
	operations := make(map[string]struct{}, len(definitions))
	for _, operation := range definitions {
		operations[operation.ID] = struct{}{}
	}
	operations["ops.diagnostics"] = struct{}{}
	operations["ops.metrics"] = struct{}{}
	if err := catalog.ValidateOperationReferences(operations); err != nil {
		return webuicontract.Catalog{}, err
	}
	policyByOperation := make(map[string]authmodel.Policy, len(policies))
	references := make([]permissioncatalog.Reference, 0, len(policies)+len(catalog.Bindings))
	for _, policy := range policies {
		policyByOperation[policy.Operation] = policy
		if policy.Mode == authmodel.PolicyProtected {
			references = append(references, permissioncatalog.Reference{Key: permissioncatalog.Key(policy.Scope), ConsumerType: "operation", ConsumerID: policy.Operation})
		}
	}
	for _, binding := range catalog.Bindings {
		for _, route := range binding.Routes {
			if route.ViewOperationID == "" {
				continue
			}
			policy := policyByOperation[route.ViewOperationID]
			if policy.Mode == authmodel.PolicyProtected {
				references = append(references, permissioncatalog.Reference{Key: permissioncatalog.Key(policy.Scope), ConsumerType: "webui route", ConsumerID: route.ID})
			}
		}
	}
	if err := permissions.ValidateReferences(references...); err != nil {
		return webuicontract.Catalog{}, err
	}
	return catalog, nil
}

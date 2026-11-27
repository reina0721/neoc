package httptransport

import (
	"fmt"

	"github.com/danielgtaylor/huma/v2"
	"github.com/rin721/go-scaffold-template/internal/transport/http/humabinding"
)

type routeContract struct {
	expected map[string]humabinding.Definition
	seen     map[string]bool
	err      error
}

func newRouteContract(definitions []humabinding.Definition) *routeContract {
	contract := &routeContract{
		expected: make(map[string]humabinding.Definition, len(definitions)),
		seen:     make(map[string]bool, len(definitions)),
	}
	for _, definition := range definitions {
		contract.expected[definition.ID] = definition
	}
	return contract
}

// allow 校验真正交给路由适配器的操作，覆盖 OpenAPI 跳过或覆盖的注册。
func (contract *routeContract) allow(operation *huma.Operation) bool {
	if contract.err != nil {
		return false
	}
	id := operation.OperationID
	expected, exists := contract.expected[id]
	if !exists {
		contract.err = fmt.Errorf("Huma runtime operation %q is not declared in the static catalog", id)
		return false
	}
	if contract.seen[id] {
		contract.err = fmt.Errorf("Huma runtime operation %q is duplicated", id)
		return false
	}
	actual, hasDefinition := humabinding.DefinitionOf(operation)
	security, hasSecurity := humabinding.Security(operation)
	if !hasDefinition || !hasSecurity || actual != expected ||
		actual.ID != id || actual.Method != operation.Method || actual.Path != operation.Path || actual.Security != security || operation.Hidden {
		contract.err = fmt.Errorf("Huma runtime operation %q does not match its static contract", id)
		return false
	}
	contract.seen[id] = true
	return true
}

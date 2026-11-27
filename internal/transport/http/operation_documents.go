package httptransport

import (
	"fmt"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// documentingHumaAPI 保留 Huma 的 schema registry，明确区分离线文档和运行期路由的生成入口。
type documentingHumaAPI struct {
	huma.API
	document func(*huma.Operation)
}

func (api documentingHumaAPI) DocumentOperation(operation *huma.Operation) {
	if api.document != nil {
		api.document(operation)
	}
}

type operationRoute struct {
	method string
	path   string
}

type operationDocuments struct {
	openAPI *huma.OpenAPI
	ids     map[string]operationRoute
	routes  map[operationRoute]string
	err     error
}

func newOperationDocuments(openAPI *huma.OpenAPI) *operationDocuments {
	return &operationDocuments{
		openAPI: openAPI,
		ids:     make(map[string]operationRoute),
		routes:  make(map[operationRoute]string),
	}
}

func (documents *operationDocuments) add(operation *huma.Operation) {
	if documents.err != nil || operation.Hidden {
		return
	}
	// Huma 的 OpenAPI 将 ID 中的空格归一化为连字符，校验用同一身份。
	id := strings.ReplaceAll(operation.OperationID, " ", "-")
	route := operationRoute{method: operation.Method, path: operation.Path}
	if previous, exists := documents.ids[id]; id != "" && exists {
		documents.err = fmt.Errorf("Huma static operation ID %q is duplicated by %s %s and %s %s", id, previous.method, previous.path, route.method, route.path)
		return
	}
	if previous, exists := documents.routes[route]; exists {
		documents.err = fmt.Errorf("Huma static route %s %s is duplicated by operations %q and %q", route.method, route.path, previous, id)
		return
	}
	documents.ids[id] = route
	documents.routes[route] = id
	documents.openAPI.AddOperation(operation)
}

// Package httpbinding 提供临时验收模块的无资源 HTTP 声明。
package httpbinding

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/reina0721/neoc/internal/transport/http/humabinding"
)

type inspectionResult struct {
	Body struct {
		Completed uint64 `json:"completed"`
	}
}

// Registration 供离线契约生成使用。
func Registration() humabinding.Registration { return Bind(nil) }

// Bind 将当代已完成的数据库检查次数发布到 HTTP。
func Bind(completed func() uint64) humabinding.Registration {
	return func(api huma.API) {
		operation := humabinding.Define(huma.Operation{
			OperationID: "inspection.read", Method: http.MethodGet, Path: "/api/v1/inspection",
		}, humabinding.Definition{Policy: humabinding.PolicyPublic})
		huma.Register(api, operation, func(context.Context, *struct{}) (*inspectionResult, error) {
			result := &inspectionResult{}
			result.Body.Completed = completed()
			return result, nil
		})
	}
}

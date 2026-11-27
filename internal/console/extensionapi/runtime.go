// Package extensionapi 定义 Console 组合根与产品扩展之间的有限装配契约。
package extensionapi

import (
	"context"
	"net/http"

	"github.com/reina0721/neoc/internal/console/modules"
	authmodel "github.com/reina0721/neoc/internal/console/modules/auth/model"
	"github.com/reina0721/neoc/internal/transport/http/humabinding"
)

// AuthorizeAction 把产品选定的授权实现交给需要业务授权的扩展。
type AuthorizeAction func(context.Context, authmodel.Principal, authmodel.Action, authmodel.ResourceFacts) error

// HTTPMutationGuard 是请求来源和 Session mutation 校验的窄端口。
type HTTPMutationGuard interface {
	ValidateMutation(*http.Request) error
}

// Runtime 包含组合根集中安装的运行贡献及可选业务 HTTP 接线。
type Runtime struct {
	Contribution module.Contribution
	HTTP         humabinding.Registration
}

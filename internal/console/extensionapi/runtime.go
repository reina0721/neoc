// Package extensionapi 定义 Console 组合根与产品扩展之间的有限装配契约。
package extensionapi

import (
	"context"

	"github.com/rin721/go-scaffold-template/internal/console/modules"
	authmodel "github.com/rin721/go-scaffold-template/internal/console/modules/auth/model"
	"github.com/rin721/go-scaffold-template/internal/transport/http/humabinding"
)

// AuthorizeAction 把产品选定的授权实现交给需要业务授权的扩展。
type AuthorizeAction func(context.Context, authmodel.Principal, authmodel.Action, authmodel.ResourceFacts) error

// Runtime 包含组合根集中安装的运行贡献及可选业务 HTTP 接线。
type Runtime struct {
	Contribution module.Contribution
	HTTP         humabinding.Registration
}

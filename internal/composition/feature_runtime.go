package composition

import (
	"context"

	executionapp "github.com/rin721/go-scaffold-template/internal/kernel/app/execution"
	"github.com/rin721/go-scaffold-template/internal/kernel/config"
	"github.com/rin721/go-scaffold-template/internal/module"
	authmodel "github.com/rin721/go-scaffold-template/internal/module/auth/model"
	"github.com/rin721/go-scaffold-template/internal/transport/http/humabinding"
	"github.com/rin721/go-scaffold-template/pkg/clock"
	"github.com/rin721/go-scaffold-template/pkg/i18n"
	"github.com/rin721/go-scaffold-template/pkg/idgen"
)

// applicationFeatureRuntimeInput 借出已由当前 generation 持有的能力，运行工厂不接管关闭权。
type applicationFeatureRuntimeInput struct {
	Snapshot        config.Snapshot
	Database        databaseAccessAdapter
	Clock           clock.Clock
	IDGenerator     idgen.Generator
	Execution       executionapp.Access
	Translator      i18n.Translator
	AuthorizeAction func(context.Context, authmodel.Principal, authmodel.Action, authmodel.ResourceFacts) error
}

// applicationFeatureRuntime 只包含组合根接管的运行贡献与可选 HTTP 接线。
type applicationFeatureRuntime struct {
	Contribution module.Contribution
	HTTP         humabinding.Registration
}

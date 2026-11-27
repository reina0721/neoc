// Package navigation 负责静态菜单定义之上的运行时策略装配。
package navigation

import (
	"fmt"

	"github.com/rin721/go-scaffold-template/internal/console/modules"
	navigationhandler "github.com/rin721/go-scaffold-template/internal/console/modules/navigation/handler"
	"github.com/rin721/go-scaffold-template/internal/console/modules/navigation/httpcontract"
	"github.com/rin721/go-scaffold-template/internal/console/modules/navigation/repo"
	"github.com/rin721/go-scaffold-template/internal/console/modules/navigation/service"
	"github.com/rin721/go-scaffold-template/pkg/clock"
)

const moduleID module.ID = "navigation"

type Dependencies struct {
	Database repo.Access
	Clock    clock.Clock
	Catalog  service.NavigationCatalog
}
type Module struct {
	Service      *service.Service
	Contribution module.Contribution
}
type HTTPModule struct {
	Module
	Operations httpcontract.Operations
}

func New(dependencies Dependencies) (Module, error) {
	store, err := repo.New(dependencies.Database)
	if err != nil {
		return Module{}, fmt.Errorf("compose navigation repository: %w", err)
	}
	navigationService, err := service.New(store, dependencies.Clock, dependencies.Catalog)
	if err != nil {
		return Module{}, fmt.Errorf("compose navigation service: %w", err)
	}
	contribution := module.Contribution{ID: moduleID}
	if err := module.ValidateContributions(contribution); err != nil {
		return Module{}, err
	}
	return Module{Service: navigationService, Contribution: contribution}, nil
}
func NewHTTP(dependencies Dependencies) (HTTPModule, error) {
	core, err := New(dependencies)
	if err != nil {
		return HTTPModule{}, err
	}
	handler, err := navigationhandler.New(core.Service)
	if err != nil {
		return HTTPModule{}, err
	}
	return HTTPModule{Module: core, Operations: handler}, nil
}

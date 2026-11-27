package composition

import (
	"fmt"

	"github.com/rin721/go-scaffold-template/internal/kernel/app"
	idgenapp "github.com/rin721/go-scaffold-template/internal/kernel/app/idgen"
	pkgidgen "github.com/rin721/go-scaffold-template/pkg/idgen"
)

func composeIDGenerator(plan *app.Plan, generator pkgidgen.Generator) (app.Added[pkgidgen.Generator], error) {
	definition, err := idgenapp.Definition(generator)
	if err != nil {
		return app.Added[pkgidgen.Generator]{}, fmt.Errorf("define id generator app: %w", err)
	}
	added, err := app.Add(plan, definition)
	if err != nil {
		return app.Added[pkgidgen.Generator]{}, fmt.Errorf("compose ID generator app: %w", err)
	}
	return added, nil
}

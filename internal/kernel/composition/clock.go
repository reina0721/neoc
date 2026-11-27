package composition

import (
	"fmt"

	"github.com/rin721/go-scaffold-template/internal/kernel/app"
	clockapp "github.com/rin721/go-scaffold-template/internal/kernel/app/clock"
	pkgclock "github.com/rin721/go-scaffold-template/pkg/clock"
)

func composeClock(plan *app.Plan, currentClock pkgclock.Clock) (app.Added[pkgclock.Clock], error) {
	definition, err := clockapp.Definition(currentClock)
	if err != nil {
		return app.Added[pkgclock.Clock]{}, fmt.Errorf("define clock app: %w", err)
	}
	added, err := app.Add(plan, definition)
	if err != nil {
		return app.Added[pkgclock.Clock]{}, fmt.Errorf("compose clock app: %w", err)
	}
	return added, nil
}

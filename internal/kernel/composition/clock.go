package composition

import (
	"fmt"

	"github.com/reina0721/neoc/internal/kernel/app"
	clockapp "github.com/reina0721/neoc/internal/kernel/app/clock"
	pkgclock "github.com/reina0721/neoc/pkg/clock"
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

package clock

import (
	"testing"
	"time"

	"github.com/rin721/go-scaffold-template/internal/kernel/app"
	pkgclock "github.com/rin721/go-scaffold-template/pkg/clock"
)

func TestDefinitionProvidesSelectedClockWithoutRuntimeContracts(t *testing.T) {
	instant := time.Date(2040, time.January, 2, 3, 4, 5, 0, time.UTC)
	definition, err := Definition(pkgclock.Fixed(instant))
	if err != nil {
		t.Fatalf("Definition() error = %v", err)
	}
	plan := app.NewPlan()
	added, err := app.Add(plan, definition)
	if err != nil {
		t.Fatalf("Add() error = %v", err)
	}
	if got := added.Output.Now(); !got.Equal(instant) {
		t.Fatalf("Clock.Now() = %v, want %v", got, instant)
	}
	frozen, err := plan.Freeze()
	if err != nil {
		t.Fatalf("Freeze() error = %v", err)
	}
	if len(frozen.Components()) != 0 || len(frozen.Configurations()) != 0 {
		t.Fatalf("direct clock contributed runtime contracts")
	}
}

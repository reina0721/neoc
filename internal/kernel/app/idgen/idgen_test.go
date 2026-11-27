package idgen

import (
	"testing"

	"github.com/rin721/go-scaffold-template/internal/kernel/app"
	pkgidgen "github.com/rin721/go-scaffold-template/pkg/idgen"
)

func TestDefinitionUsesSuppliedGenerator(t *testing.T) {
	generator := &struct{ pkgidgen.Generator }{Generator: pkgidgen.UUID()}
	definition, err := Definition(generator)
	if err != nil {
		t.Fatalf("Definition() error = %v", err)
	}
	plan := app.NewPlan()
	added, err := app.Add(plan, definition)
	if err != nil {
		t.Fatalf("Add() error = %v", err)
	}
	var output pkgidgen.Generator = added.Output
	if output != generator {
		t.Fatalf("Generator = %T, want supplied %T", output, generator)
	}
	value, err := output.New()
	if err != nil || value == "" {
		t.Fatalf("Generator.New() = %q, %v", value, err)
	}
}

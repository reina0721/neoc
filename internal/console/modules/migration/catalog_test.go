package migration_test

import (
	"strings"
	"testing"

	authmigration "github.com/rin721/go-scaffold-template/internal/console/modules/auth/binding/migration"
	modulemigration "github.com/rin721/go-scaffold-template/internal/console/modules/migration"
)

func TestCatalogStableOrderAndImmutableCopies(t *testing.T) {
	authSet, otherSet := authmigration.Set(), authmigration.Set()
	otherSet.Name, otherSet.MigrationsTable = "other", "other_schema_migrations"
	catalog, err := modulemigration.BuildCatalog(nil,
		modulemigration.Registration{ModuleID: "auth", Source: "source/auth", Set: authSet},
		modulemigration.Registration{ModuleID: "alpha", Source: "source/alpha", Set: otherSet},
	)
	if err != nil {
		t.Fatal(err)
	}
	registrations := catalog.Registrations()
	if registrations[0].ModuleID != "alpha" || registrations[1].ModuleID != "auth" {
		t.Fatalf("unstable order: %#v", registrations)
	}
	registrations[0].Set.DriverPaths = nil
	if catalog.Registrations()[0].Set.DriverPaths == nil {
		t.Fatal("returned registration mutated catalog")
	}
}

func TestCatalogRejectsOwnerConflicts(t *testing.T) {
	base := authmigration.Set()
	for _, test := range []struct {
		name   string
		mutate func(*modulemigration.Registration)
		want   string
	}{
		{name: "module", mutate: func(value *modulemigration.Registration) { value.ModuleID = "auth" }, want: "duplicated"},
		{name: "source", mutate: func(value *modulemigration.Registration) { value.Source = "source/auth" }, want: "source"},
		{name: "set", mutate: func(value *modulemigration.Registration) { value.Set.Name = base.Name }, want: "set"},
		{name: "table", mutate: func(value *modulemigration.Registration) { value.Set.MigrationsTable = base.MigrationsTable }, want: "version table"},
	} {
		t.Run(test.name, func(t *testing.T) {
			other := base
			other.DriverPaths = clone(base.DriverPaths)
			other.SHA256ByFile = clone(base.SHA256ByFile)
			other.Name, other.MigrationsTable = "other", "other_schema_migrations"
			registration := modulemigration.Registration{ModuleID: "other", Source: "source/other", Set: other}
			test.mutate(&registration)
			_, err := modulemigration.BuildCatalog(nil, modulemigration.Registration{ModuleID: "auth", Source: "source/auth", Set: base}, registration)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected %q error, got %v", test.want, err)
			}
		})
	}
}

func TestCatalogRejectsProductRetiredTableConflicts(t *testing.T) {
	registration := modulemigration.Registration{
		ModuleID: "auth", Source: "source/auth", Set: authmigration.Set(), RetiredTables: []string{"old_auth"},
	}
	for _, test := range []struct {
		name   string
		tables []string
	}{
		{name: "invalid name", tables: []string{"invalid name"}},
		{name: "duplicate product marker", tables: []string{"retired", "retired"}},
		{name: "module retirement collision", tables: []string{"old_auth"}},
		{name: "active version table", tables: []string{registration.Set.MigrationsTable}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := modulemigration.BuildCatalog(test.tables, registration); err == nil {
				t.Fatalf("BuildCatalog(%q) accepted conflicting retired table", test.tables)
			}
		})
	}
}

func clone[K comparable, V any](source map[K]V) map[K]V {
	result := make(map[K]V, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

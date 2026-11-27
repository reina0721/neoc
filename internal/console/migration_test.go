package console

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rin721/go-scaffold-template/internal/kernel/config"
	"github.com/rin721/go-scaffold-template/internal/module/migration"
	"github.com/rin721/go-scaffold-template/pkg/database"
)

func TestProductMigrationRejectsRetiredBaselinesWithOrWithoutOptionalFeatures(t *testing.T) {
	for _, selection := range []struct {
		name     string
		features []applicationFeature
	}{
		{name: "default features", features: testApplicationFeatures(t)},
		{name: "without optional features"},
	} {
		t.Run(selection.name, func(t *testing.T) {
			for _, retiredTable := range []string{"schema_migrations", "webui_sessions", "webui_users"} {
				t.Run(retiredTable, func(t *testing.T) {
					context := t.Context()
					databaseConfig := database.DefaultConfig()
					databaseConfig.Driver = database.DriverSQLite
					databaseConfig.DSN = filepath.Join(t.TempDir(), "retired.db")
					connection, err := sql.Open("sqlite", databaseConfig.DSN)
					if err != nil {
						t.Fatal(err)
					}
					defer func() {
						if err := connection.Close(); err != nil {
							t.Error(err)
						}
					}()
					if _, err := connection.ExecContext(context, "CREATE TABLE "+retiredTable+" (id INTEGER PRIMARY KEY)"); err != nil {
						t.Fatal(err)
					}
					if _, err := connection.ExecContext(context, "INSERT INTO "+retiredTable+" (id) VALUES (7)"); err != nil {
						t.Fatal(err)
					}
					service, err := applicationMigrationService(config.Snapshot{}, databaseConfig, selection.features)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := service.Status(context); !errors.Is(err, migration.ErrPreReleaseBaselineResetRequired) || !strings.Contains(err.Error(), retiredTable) {
						t.Fatalf("Status() error = %v, want retired baseline %s", err, retiredTable)
					}
					if _, err := service.Up(context); !errors.Is(err, migration.ErrPreReleaseBaselineResetRequired) || !strings.Contains(err.Error(), retiredTable) {
						t.Fatalf("Up() error = %v, want retired baseline %s", err, retiredTable)
					}
					var tables int
					if err := connection.QueryRowContext(context, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table'").Scan(&tables); err != nil || tables != 1 {
						t.Fatalf("retired baseline has %d tables, want only the marker table: %v", tables, err)
					}
					var id int
					if err := connection.QueryRowContext(context, "SELECT id FROM "+retiredTable).Scan(&id); err != nil || id != 7 {
						t.Fatalf("retired baseline row id = %d, want preserved value 7: %v", id, err)
					}
				})
			}
		})
	}
}

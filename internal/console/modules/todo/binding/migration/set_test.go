package migration_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	todomigration "github.com/rin721/go-scaffold-template/internal/console/modules/todo/binding/migration"
	"github.com/rin721/go-scaffold-template/pkg/database"
	dbmigrate "github.com/rin721/go-scaffold-template/pkg/database/migrate"
)

func TestSQLiteTodoMigrationRequiresOwnerSubject(t *testing.T) {
	ctx := t.Context()
	config := database.DefaultConfig()
	config.Driver, config.DSN = database.DriverSQLite, filepath.Join(t.TempDir(), "todo.db")
	runner, err := dbmigrate.New(ctx, dbmigrate.Config{Database: config, LockTimeout: time.Second}, todomigration.Set())
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(runner.Up(ctx), runner.Close()); err != nil {
		t.Fatal(err)
	}
	connection, err := sql.Open("sqlite", config.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := connection.Close(); err != nil {
			t.Error(err)
		}
	}()
	var notNull int
	if err := connection.QueryRowContext(ctx, `SELECT "notnull" FROM pragma_table_info('todos') WHERE name = 'owner_subject'`).Scan(&notNull); err != nil || notNull != 1 {
		t.Fatalf("Todo owner_subject NOT NULL = %d, want 1: %v", notNull, err)
	}
}

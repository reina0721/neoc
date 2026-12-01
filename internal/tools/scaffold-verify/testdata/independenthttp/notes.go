// Package notes 展示独立 HTTP 产品如何选择公开能力，业务数据和迁移由本产品拥有。
package notes

import (
	"context"
	"embed"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/reina0721/neoc/pkg/database"
	"github.com/reina0721/neoc/pkg/database/migrate"
	"gorm.io/gorm"
)

//go:embed migrations/*.sql
var migrations embed.FS

const (
	schemaTable   = "notes_schema_migrations"
	schemaVersion = 1
	maxNoteBytes  = 4096
)

// Migrate 作为一次性命令独占迁移连接，HTTP 启动只读取 schema。
func Migrate(ctx context.Context, config database.Config) error {
	set := migrate.Set{Name: "notes", FS: migrations, DriverPaths: map[database.Driver]string{database.DriverSQLite: "migrations"}, CurrentVersion: schemaVersion, MigrationsTable: schemaTable,
		SHA256ByFile: map[string]string{
			"migrations/000001_notes.up.sql":   "ec51f87039f53553a653232e6ad324bbe29f09a64959df3bc01e048ce888c33b",
			"migrations/000001_notes.down.sql": "8a8427485a610b8e78f3ea2c68c2f9ce79d66eeaa06e8077f9931c04d5c14cfb",
		},
	}
	runner, err := migrate.New(ctx, migrate.Config{Database: config, LockTimeout: 3 * time.Second}, set)
	if err != nil {
		return err
	}
	return errors.Join(runner.Up(ctx), runner.Close())
}

type note struct {
	ID   string
	Body string
}
type notesStore struct {
	config database.Config
	db     database.Resource
}

func (*notesStore) Name() string { return "notes-store" }
func (s *notesStore) Start(ctx context.Context) error {
	db, err := database.NewGORM(ctx, &s.config)
	if err != nil {
		return err
	}
	state, err := db.Client().MigrationStatus(ctx, schemaTable)
	if err == nil && (state.Empty || state.Dirty || state.Version != schemaVersion) {
		err = errors.New("run the notes migration before starting")
	}
	if err != nil {
		return errors.Join(err, db.Close())
	}
	s.db = db
	return nil
}
func (s *notesStore) Stop(context.Context) error { return s.db.Close() }

func (s *notesStore) create(w http.ResponseWriter, r *http.Request) {
	input, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxNoteBytes))
	if err != nil || len(input) == 0 {
		http.Error(w, "invalid note", http.StatusBadRequest)
		return
	}
	record := note{ID: r.PathValue("id"), Body: string(input)}
	err = database.UseGORM(r.Context(), s.db.Client(), func(db *gorm.DB) error { return db.Table("notes").Create(&record).Error })
	switch {
	case errors.Is(err, database.ErrDuplicateKey):
		http.Error(w, "note already exists", http.StatusConflict)
	case err != nil:
		http.Error(w, "could not save note", http.StatusInternalServerError)
	default:
		w.Header().Set("Location", r.URL.EscapedPath())
		w.WriteHeader(http.StatusCreated)
	}
}

func (s *notesStore) read(w http.ResponseWriter, r *http.Request) {
	var record note
	err := database.UseGORM(r.Context(), s.db.Client(), func(db *gorm.DB) error {
		return db.Table("notes").Where("id = ?", r.PathValue("id")).Take(&record).Error
	})
	switch {
	case errors.Is(err, database.ErrNotFound):
		http.NotFound(w, r)
	case err != nil:
		http.Error(w, "could not read note", http.StatusInternalServerError)
	default:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		http.ServeContent(w, r, "note.txt", time.Time{}, strings.NewReader(record.Body))
	}
}

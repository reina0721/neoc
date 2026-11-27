package composition

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	kernellogging "github.com/rin721/go-scaffold-template/internal/kernel/logging"
	"github.com/rin721/go-scaffold-template/pkg/clock"
	"github.com/rin721/go-scaffold-template/pkg/logger"
)

func TestApplicationRejectsMissingClock(t *testing.T) {
	manager, err := kernellogging.New(logger.Noop())
	if err != nil {
		t.Fatalf("logging.New() error = %v", err)
	}
	var typedNil *struct{ clock.Clock }
	for _, missingClock := range []clock.Clock{nil, typedNil} {
		application, err := New(Config{
			Name: "test", Description: "application clock verification",
			ConfigPath: "config.yaml", EnvironmentPrefix: "GO_SCAFFOLD_CLOCK_TEST_",
			Logging: manager, Clock: missingClock,
		})
		if application != nil || err == nil || !strings.Contains(err.Error(), "clock") {
			t.Fatalf("New(missing clock %T) = %#v, %v", missingClock, application, err)
		}
	}
}

func TestApplicationClockReachesCLIAndServiceAcrossGenerations(t *testing.T) {
	directory := t.TempDir()
	configPath := filepath.Join(directory, "config.yaml")
	databasePath := filepath.Join(directory, "clock.db")
	writeGenerationConfig(t, configPath, generationConfig(directory, 120, 1<<20, databasePath))
	prepareTodoSchema(t, databasePath)

	manager, err := kernellogging.New(logger.Noop())
	if err != nil {
		t.Fatalf("logging.New() error = %v", err)
	}
	instant := time.Date(2040, time.January, 2, 3, 4, 5, 0, time.UTC)
	var stdout bytes.Buffer
	application, err := New(Config{
		Name: "test", Description: "application clock verification",
		ConfigPath: configPath, EnvironmentPrefix: "GO_SCAFFOLD_CLOCK_TEST_",
		Stdout: &stdout, Logging: manager, Clock: clock.Fixed(instant),
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := application.Run(t.Context(), []string{"todo", "create", "--subject", "generation-a", "--scopes", "todos:write", "--title", "cli clock"}); err != nil {
		t.Fatalf("Todo CLI create error = %v", err)
	}
	assertCreatedAt(t, stdout.Bytes(), instant)

	runtime, err := application.newServiceRuntime()
	if err != nil {
		t.Fatalf("newServiceRuntime() error = %v", err)
	}
	if err := runtime.coordinator.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := runtime.coordinator.Stop(ctx); err != nil {
			t.Errorf("Stop() error = %v", err)
		}
	})
	assertServiceClock := func(departmentCode string) {
		t.Helper()
		address := runtime.coordinator.Diagnostics().BoundAddress
		response := doJSON(t, address, http.MethodPost, "/api/v1/todos", `{"title":"service clock"}`, "", "")
		if response.code != http.StatusCreated {
			t.Fatalf("Todo HTTP create status = %d, body = %s", response.code, response.body)
		}
		assertCreatedAt(t, []byte(response.body), instant)
		organization := runtime.factory.currentGeneration().organizationModule.Service
		department, err := organization.CreateDepartment(t.Context(), departmentCode, "研发部", nil)
		if err != nil {
			t.Fatalf("CreateDepartment() error = %v", err)
		}
		if !department.CreatedAt.Equal(instant) {
			t.Fatalf("department.CreatedAt = %v, want %v", department.CreatedAt, instant)
		}
	}
	assertServiceClock("before_reload")

	writeGenerationConfig(t, configPath, generationConfig(directory, 80, 1<<20, databasePath))
	result, err := runtime.coordinator.Reload(t.Context())
	if err != nil || !result.Applied || result.CurrentGeneration <= result.PreviousGeneration {
		t.Fatalf("Reload() = %#v, %v", result, err)
	}
	assertServiceClock("after_reload")
}

func assertCreatedAt(t *testing.T, payload []byte, want time.Time) {
	t.Helper()
	var response struct {
		CreatedAt time.Time `json:"createdAt"`
	}
	if err := json.Unmarshal(payload, &response); err != nil {
		t.Fatalf("decode created entity: %v", err)
	}
	if !response.CreatedAt.Equal(want) {
		t.Fatalf("createdAt = %v, want %v", response.CreatedAt, want)
	}
}

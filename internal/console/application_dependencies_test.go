package console

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	kernellogging "github.com/rin721/go-scaffold-template/internal/kernel/logging"
	"github.com/rin721/go-scaffold-template/pkg/clock"
	"github.com/rin721/go-scaffold-template/pkg/idgen"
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
			Logging: manager, Clock: missingClock, IDGenerator: idgen.UUID(),
		})
		if application != nil || err == nil || !strings.Contains(err.Error(), "clock") {
			t.Fatalf("New(missing clock %T) = %#v, %v", missingClock, application, err)
		}
	}
}

func TestApplicationRejectsMissingIDGenerator(t *testing.T) {
	manager, err := kernellogging.New(logger.Noop())
	if err != nil {
		t.Fatalf("logging.New() error = %v", err)
	}
	var typedNil *struct{ idgen.Generator }
	for _, missingGenerator := range []idgen.Generator{nil, typedNil} {
		application, err := New(Config{
			Name: "test", Description: "application ID generator verification",
			ConfigPath: "config.yaml", EnvironmentPrefix: "GO_SCAFFOLD_IDGEN_TEST_",
			Logging: manager, Clock: clock.System(), IDGenerator: missingGenerator,
		})
		if application != nil || err == nil || !strings.Contains(err.Error(), "id generator") {
			t.Fatalf("New(missing ID generator %T) = %#v, %v", missingGenerator, application, err)
		}
	}
}

func TestApplicationClockAndIDGeneratorReachCLIAndServiceAcrossGenerations(t *testing.T) {
	directory := t.TempDir()
	configPath := filepath.Join(directory, "config.yaml")
	databasePath := filepath.Join(directory, "clock.db")
	fixtureIDs := idgen.UUID()
	setupToken := idgen.MustNew(fixtureIDs)
	writeConfig := func(titleMax int) {
		t.Helper()
		base := generationConfig(directory, titleMax, 1<<20, databasePath)
		payload := strings.Replace(base, "auth:", "iam:\n  local:\n    setupToken: "+setupToken+"\nauth:", 1)
		writeGenerationConfig(t, configPath, payload)
	}
	writeConfig(120)
	prepareTodoSchema(t, databasePath)

	manager, err := kernellogging.New(logger.Noop())
	if err != nil {
		t.Fatalf("logging.New() error = %v", err)
	}
	instant := time.Date(2040, time.January, 2, 3, 4, 5, 0, time.UTC)
	ids := &recordingIDGenerator{generator: idgen.UUID(), generated: make(map[string]struct{})}
	var stdout bytes.Buffer
	application, err := New(Config{
		Name: "test", Description: "application clock verification",
		ConfigPath: configPath, EnvironmentPrefix: "GO_SCAFFOLD_CLOCK_TEST_",
		Stdout: &stdout, Logging: manager, Clock: clock.Fixed(instant), IDGenerator: ids,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := application.Run(t.Context(), []string{"todo", "create", "--subject", "generation-a", "--scopes", "todos:write", "--title", "cli clock"}); err != nil {
		t.Fatalf("Todo CLI create error = %v", err)
	}
	assertCreatedAt(t, stdout.Bytes(), instant)
	ids.assertGenerated(t, "Todo CLI", jsonField(stdout.String(), "id"))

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
	assertServiceDependencies := func(code string) {
		t.Helper()
		address := runtime.coordinator.Diagnostics().BoundAddress
		response := doJSON(t, address, http.MethodPost, "/api/v1/todos", `{"title":"service clock"}`, "", "")
		if response.code != http.StatusCreated {
			t.Fatalf("Todo HTTP create status = %d, body = %s", response.code, response.body)
		}
		assertCreatedAt(t, []byte(response.body), instant)
		ids.assertGenerated(t, "Todo HTTP", jsonField(response.body, "id"))
		ids.assertGenerated(t, "HTTP request", response.requestID)
		generation := runtime.factory.currentGeneration()
		department, err := generation.organizationModule.Service.CreateDepartment(t.Context(), code, "研发部", nil)
		if err != nil {
			t.Fatalf("CreateDepartment() error = %v", err)
		}
		if !department.CreatedAt.Equal(instant) {
			t.Fatalf("department.CreatedAt = %v, want %v", department.CreatedAt, instant)
		}
		ids.assertGenerated(t, "Organization", department.ID)
		role, err := generation.iamModule.Service.CreateRole(t.Context(), code, "部门管理", "")
		if err != nil {
			t.Fatalf("CreateRole() error = %v", err)
		}
		ids.assertGenerated(t, "IAM", role.ID)
	}
	assertServiceDependencies("before_reload")

	writeConfig(80)
	result, err := runtime.coordinator.Reload(t.Context())
	if err != nil || !result.Applied || result.CurrentGeneration <= result.PreviousGeneration {
		t.Fatalf("Reload() = %#v, %v", result, err)
	}
	assertServiceDependencies("after_reload")

	oldPassword := "Aa!" + idgen.MustNew(fixtureIDs)
	newPassword := "Aa!" + idgen.MustNew(fixtureIDs)
	address := runtime.coordinator.Diagnostics().BoundAddress
	setup := doJSON(t, address, http.MethodPost, "/api/v1/iam/setup", `{"setupToken":"`+setupToken+`","username":"invocation","displayName":"Invocation","password":"`+oldPassword+`"}`, "", "")
	if setup.code != http.StatusCreated {
		t.Fatalf("IAM owner setup status = %d", setup.code)
	}
	if err := application.Run(t.Context(), []string{"iam", "reset-password", "--username", "invocation", "--password", newPassword}); err != nil {
		t.Fatalf("IAM CLI reset-password error = %v", err)
	}
	login := doJSON(t, address, http.MethodPost, "/api/v1/iam/login", `{"username":"invocation","password":"`+newPassword+`"}`, "", "")
	if login.code != http.StatusOK {
		t.Fatalf("IAM login after CLI password reset status = %d", login.code)
	}
}

type recordingIDGenerator struct {
	generator idgen.Generator
	mu        sync.Mutex
	generated map[string]struct{}
}

func (r *recordingIDGenerator) New() (string, error) {
	id, err := r.generator.New()
	if err != nil {
		return "", err
	}
	r.mu.Lock()
	r.generated[id] = struct{}{}
	r.mu.Unlock()
	return id, nil
}

func (r *recordingIDGenerator) assertGenerated(t *testing.T, consumer, id string) {
	t.Helper()
	if err := idgen.Validate(id); err != nil {
		t.Fatalf("%s ID %q is invalid: %v", consumer, id, err)
	}
	r.mu.Lock()
	_, recorded := r.generated[id]
	r.mu.Unlock()
	if !recorded {
		t.Fatalf("%s ID %q was not issued by the application generator", consumer, id)
	}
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

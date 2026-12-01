package console

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/reina0721/neoc/internal/assembly"
	"github.com/reina0721/neoc/internal/console/extensionapi"
	"github.com/reina0721/neoc/internal/console/modules"
	"github.com/reina0721/neoc/internal/console/wiring"
	"github.com/reina0721/neoc/internal/transport/http/humabinding"
	"github.com/reina0721/neoc/pkg/extension"
)

func TestApplicationGenerationRejectsExtensionHTTPDriftAndKeepsCurrent(t *testing.T) {
	directory := t.TempDir()
	configPath := filepath.Join(directory, "config.yaml")
	writeGenerationConfig(t, configPath, generationConfig(directory, 120, 1<<20, filepath.Join(directory, "current.db")))
	coordinator, factory := newGenerationTestCoordinator(t, configPath)
	declared := humabinding.Definition{
		ID: "contractProbe.read", Method: http.MethodGet, Path: "/api/v1/contract-probe",
		Security: humabinding.SecurityBearer, Policy: humabinding.PolicyProtected,
		Scope: "contract-probe:read", Action: "contractProbe.read",
	}
	factory.blueprint.httpDefinitions = append(factory.blueprint.httpDefinitions, declared)
	addTestExtension(t, factory, assembly.Module{Module: extension.Module{ID: "contract-probe", DefaultEnabled: true}})
	drift := false
	factory.runtimeExtensions = func(selection assembly.Selection, deps wiring.RuntimeDependencies) ([]extensionapi.Runtime, error) {
		selected, err := wiring.OptionalRuntimes(selection, deps)
		if err != nil {
			return nil, err
		}
		actual := declared
		if drift {
			actual.Scope = "contract-probe:write"
		}
		return append(selected, extensionapi.Runtime{
			Contribution: module.Contribution{ID: "contract-probe"},
			HTTP: func(api huma.API) {
				operation := humabinding.Define(huma.Operation{
					OperationID: actual.ID, Method: actual.Method, Path: actual.Path,
				}, actual)
				huma.Register(api, operation, func(context.Context, *struct{}) (*struct{}, error) {
					return &struct{}{}, nil
				})
			},
		}), nil
	}
	if err := coordinator.Start(t.Context()); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := coordinator.Stop(ctx); err != nil {
			t.Errorf("Stop() = %v", err)
		}
	})
	old := factory.currentGeneration()
	drift = true
	nextDB := filepath.Join(directory, "candidate.db")
	prepareTodoSchema(t, nextDB)
	writeGenerationConfig(t, configPath, generationConfig(directory, 120, 1<<20, nextDB))
	result, err := coordinator.Reload(t.Context())
	if err == nil || !strings.Contains(err.Error(), `"contractProbe.read" does not match its static contract`) || result.Applied {
		t.Fatalf("Reload() = %#v, %v", result, err)
	}
	if factory.currentGeneration() != old || !coordinator.Diagnostics().Ready || factory.databasePool.remaining() != 1 {
		t.Fatalf("拒绝候选后保留旧代与资源，实际 %#v", coordinator.Diagnostics())
	}
	if status := listTodos(t, old.BoundAddress()); status != http.StatusOK {
		t.Fatalf("旧代业务 HTTP 状态 = %d", status)
	}
	management := doJSON(t, old.managementRoute.Snapshot().BoundAddress, http.MethodGet, "/build", "", "", "")
	if management.code != http.StatusOK {
		t.Fatalf("旧代管理 HTTP 状态 = %d", management.code)
	}
	drift = false
	if recovered, err := coordinator.Reload(t.Context()); err != nil || !recovered.Applied {
		t.Fatalf("重新提交符合契约的候选 = %#v, %v", recovered, err)
	}
}

func addTestExtension(t *testing.T, factory *applicationGenerationFactory, declaration assembly.Module) {
	t.Helper()
	catalog, err := assembly.NewCatalog(append(factory.blueprint.extensions.Modules(), declaration))
	if err != nil {
		t.Fatal(err)
	}
	factory.blueprint.extensions = catalog
}

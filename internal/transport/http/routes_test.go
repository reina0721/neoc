package httptransport

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/rin721/go-scaffold-template/internal/transport/http/humabinding"
)

type operationGateStub struct {
	authenticateErr error
	enforceErr      error
	operation       string
	security        string
}

func (gate *operationGateStub) Authenticate(request *http.Request, security string) (*http.Request, error) {
	gate.security = security
	return request, gate.authenticateErr
}
func (gate *operationGateStub) Enforce(_ context.Context, operation string) error {
	gate.operation = operation
	return gate.enforceErr
}

func testRegistration(api huma.API) {
	op := humabinding.JSONDefinition(huma.Operation{OperationID: "test.create", Method: http.MethodPost, Path: "/test"}, humabinding.Definition{ID: "test.create", Method: http.MethodPost, Path: "/test", Security: humabinding.SecurityBearer, Policy: humabinding.PolicyProtected, Scope: "test:write", Action: "create"})
	type input struct {
		Body struct {
			Name string `json:"name" minLength:"1"`
		}
	}
	type output struct {
		Body struct {
			Name string `json:"name"`
		}
	}
	huma.Register(api, op, func(_ context.Context, in *input) (*output, error) {
		return &output{Body: struct {
			Name string `json:"name"`
		}{Name: in.Body.Name}}, nil
	})
}

func TestHumaRouteUsesProjectGateAndValidation(t *testing.T) {
	gate := &operationGateStub{}
	definitions, err := BuildHumaOperationCatalog(testRegistration)
	if err != nil {
		t.Fatal(err)
	}
	routes, err := NewRouteBinding(gate, definitions, testRegistration)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/test", nil)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	routes.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || response.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("validation response = %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodPost, "/test", nil)
	request.Header.Set("Content-Type", "application/json")
	gate.authenticateErr = ErrUnauthenticated
	response = httptest.NewRecorder()
	routes.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("gate response = %d", response.Code)
	}
}

func TestCatalogUsesRegistrationMetadata(t *testing.T) {
	definitions, err := BuildHumaOperationCatalog(testRegistration)
	if err != nil {
		t.Fatal(err)
	}
	if len(definitions) != 1 || definitions[0].ID != "test.create" || definitions[0].Scope != "test:write" {
		t.Fatalf("definitions = %#v", definitions)
	}
	_, err = NewRouteBinding(&operationGateStub{enforceErr: errors.New("denied")}, definitions, nil)
	if err == nil {
		t.Fatal("expected nil registration error")
	}
}

func TestHumaRouteRejectsRuntimeContractDrift(t *testing.T) {
	static := humabinding.Definition{
		ID: "test.read", Method: http.MethodGet, Path: "/test",
		Security: humabinding.SecurityBearer, Policy: humabinding.PolicyProtected,
		Scope: "test:read", Action: "test.read",
	}
	for _, scenario := range []struct {
		name   string
		change func(*humabinding.Definition)
		want   string
	}{
		{"operation ID", func(value *humabinding.Definition) { value.ID = "test.other" }, "not declared"},
		{"method", func(value *humabinding.Definition) { value.Method = http.MethodPost }, "does not match"},
		{"path", func(value *humabinding.Definition) { value.Path = "/other" }, "does not match"},
		{"security", func(value *humabinding.Definition) { value.Security = humabinding.SecurityWebUISession }, "does not match"},
		{"policy", func(value *humabinding.Definition) { value.Policy = humabinding.PolicyPublic }, "does not match"},
		{"scope", func(value *humabinding.Definition) { value.Scope = "test:write" }, "does not match"},
		{"action", func(value *humabinding.Definition) { value.Action = "test.write" }, "does not match"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			runtime := static
			scenario.change(&runtime)
			routes, err := NewRouteBinding(&operationGateStub{}, []humabinding.Definition{static}, testContractRegistration(runtime, false))
			if routes != nil || err == nil || !strings.Contains(err.Error(), scenario.want) {
				t.Fatalf("NewRouteBinding() = %v, %v，期望 %q", routes, err, scenario.want)
			}
		})
	}
	for _, scenario := range []struct {
		name          string
		registrations []humabinding.Registration
		want          string
	}{
		{"hidden", []humabinding.Registration{testContractRegistration(static, true)}, "does not match"},
		{"duplicate", []humabinding.Registration{testContractRegistration(static, false), testContractRegistration(static, false)}, "duplicated"},
		{"missing", []humabinding.Registration{func(huma.API) {}}, "missing at runtime"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			routes, err := NewRouteBinding(&operationGateStub{}, []humabinding.Definition{static}, scenario.registrations...)
			if routes != nil || err == nil || !strings.Contains(err.Error(), scenario.want) {
				t.Fatalf("NewRouteBinding() = %v, %v，期望 %q", routes, err, scenario.want)
			}
		})
	}
}

func TestStaticHumaCatalogRejectsOperationConflicts(t *testing.T) {
	first := humabinding.Definition{
		ID: "test.read", Method: http.MethodGet, Path: "/first",
		Security: humabinding.SecurityBearer, Policy: humabinding.PolicyProtected, Scope: "test:read",
	}
	for _, scenario := range []struct {
		name   string
		change func(*humabinding.Definition)
		want   string
	}{
		{"operation ID", func(value *humabinding.Definition) {
			value.Method, value.Path = http.MethodPost, "/second"
		}, `operation ID "test.read" is duplicated by GET /first and POST /second`},
		{"method and path", func(value *humabinding.Definition) {
			value.ID = "other.read"
		}, `route GET /first is duplicated by operations "test.read" and "other.read"`},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			second := first
			scenario.change(&second)
			registrations := []humabinding.Registration{testContractRegistration(first, false), testContractRegistration(second, false)}
			definitions, err := BuildHumaOperationCatalog(registrations...)
			if definitions != nil || err == nil || !strings.Contains(err.Error(), scenario.want) {
				t.Fatalf("BuildHumaOperationCatalog() = %v, %v，期望 %q", definitions, err, scenario.want)
			}
			document, err := BuildHumaOpenAPI30(registrations...)
			if document != nil || err == nil || !strings.Contains(err.Error(), scenario.want) {
				t.Fatalf("BuildHumaOpenAPI30() = %v, %v，期望 %q", document, err, scenario.want)
			}
		})
	}
}

func testContractRegistration(definition humabinding.Definition, hidden bool) humabinding.Registration {
	return func(api huma.API) {
		operation := humabinding.Define(huma.Operation{
			OperationID: definition.ID, Method: definition.Method, Path: definition.Path, Hidden: hidden,
		}, definition)
		huma.Register(api, operation, func(context.Context, *struct{}) (*struct{}, error) {
			return &struct{}{}, nil
		})
	}
}

var _ OperationGate = (*operationGateStub)(nil)

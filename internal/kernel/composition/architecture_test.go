package composition

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const (
	modulePath          = "github.com/rin721/go-scaffold-template"
	consolePackage      = modulePath + "/internal/console"
	consoleModules      = consolePackage + "/modules/"
	consoleWiring       = consolePackage + "/wiring"
	consoleHTTPCatalog  = consolePackage + "/httpcatalog"
	consoleExtensionAPI = consolePackage + "/extensionapi"
	consoleAuthModel    = consoleModules + "auth/model"
	contractGenerator   = modulePath + "/internal/tools/contract-gen"
	kernelPackage       = modulePath + "/internal/kernel"
)

type packageNode struct {
	ImportPath string
	Imports    []string
}

func TestProductionPackageGraphRespectsCompositionBoundaries(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	command := exec.Command("go", "list", "-json", "./...")
	command.Dir = root
	output, err := command.Output()
	if err != nil {
		t.Fatalf("go list package graph: %v", err)
	}
	decoder := json.NewDecoder(strings.NewReader(string(output)))
	var graph []packageNode
	for {
		var node packageNode
		if err := decoder.Decode(&node); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("decode package graph: %v", err)
		}
		graph = append(graph, node)
	}
	if err := validatePackageGraph(graph); err != nil {
		t.Fatal(err)
	}
	if err := validateHTTPSourceOwnership(root); err != nil {
		t.Fatal(err)
	}
	if err := validateModuleExportBoundaries(root); err != nil {
		t.Fatal(err)
	}
	if err := validateKernelAppConfigOwnership(root); err != nil {
		t.Fatal(err)
	}
	if err := validateCompositionOwnership(root); err != nil {
		t.Fatal(err)
	}
	if err := validateLoggingSourceOwnership(root); err != nil {
		t.Fatal(err)
	}
	if err := validateAdminFoundationOwnership(root); err != nil {
		t.Fatal(err)
	}
}

func TestDatabaseUsesMigrationSQLAndConcreteRepositories(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, removed := range []string{"repository.go", "schema.go", "query.go"} {
		path := filepath.Join(root, "pkg", "database", removed)
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("removed generic database API still exists: %s", path)
		}
	}
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return walkErr
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(source), ".AutoMigrate(") {
			return fmt.Errorf("production source uses GORM AutoMigrate instead of module migration SQL: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAdminFoundationRulesRejectImplicitAggregation(t *testing.T) {
	fixtures := []struct {
		name    string
		path    string
		content string
	}{
		{name: "init registration", path: "internal/permission/catalog.go", content: "package permission\nfunc init() {}\n"},
		{name: "runtime scan", path: "internal/console/modules/migration/catalog.go", content: "package migration\nimport \"os\"\nfunc discover() { _, _ = os.ReadDir(\".\") }\n"},
		{name: "extension wiring runtime scan", path: "internal/console/modules/example/binding/console/runtime.go", content: "package consolebinding\nimport \"os\"\nfunc discover() { _, _ = os.ReadDir(\".\") }\n"},
		{name: "product wiring registry", path: "internal/console/wiring/runtime.go", content: "package wiring\ntype Registry struct{}\n"},
		{name: "global registry", path: "internal/permission/catalog.go", content: "package permission\ntype Registry struct{}\n"},
		{name: "kernel dependency", path: "internal/permission/catalog.go", content: "package permission\nimport _ \"github.com/rin721/go-scaffold-template/internal/kernel\"\n"},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			root := t.TempDir()
			writeModuleBoundaryFixture(t, root, fixture.path, fixture.content)
			if err := validateAdminFoundationOwnership(root); err == nil {
				t.Fatal("implicit Admin foundation aggregation fixture passed")
			}
		})
	}

	placeholderRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(placeholderRoot, "internal", "console", "modules", "iam"), 0o755); err != nil {
		t.Fatalf("create Admin placeholder fixture: %v", err)
	}
	if err := validateAdminFoundationOwnership(placeholderRoot); err == nil {
		t.Fatal("Admin business module placeholder fixture passed")
	}
}

func TestPackageGraphRulesAcceptLegalFixtureAndRejectViolations(t *testing.T) {
	legal := []packageNode{
		{ImportPath: contractGenerator, Imports: []string{consoleHTTPCatalog}},
		{ImportPath: consoleModules + "todo/binding/console", Imports: []string{consoleModules + "todo", consoleAuthModel, consoleExtensionAPI}},
		{ImportPath: consoleHTTPCatalog, Imports: []string{consoleModules + "iam/binding/http/contract", modulePath + "/internal/transport/http/humabinding"}},
		{ImportPath: consoleWiring, Imports: []string{consoleModules + "todo/binding/console", consoleModules + "iam/binding/cli", consoleModules + "migration", consoleExtensionAPI}},
		{ImportPath: modulePath + "/internal/permission", Imports: []string{consolePackage + "/modules"}},
		{ImportPath: modulePath + "/cmd/app", Imports: []string{consolePackage}},
		{ImportPath: consolePackage, Imports: []string{
			modulePath + "/internal/kernel/composition", consoleModules + "todo", consoleWiring, consoleHTTPCatalog,
		}},
		{ImportPath: modulePath + "/internal/kernel/composition", Imports: []string{modulePath + "/internal/kernel/app/database"}},
		{ImportPath: modulePath + "/internal/kernel/app/database", Imports: []string{modulePath + "/pkg/database"}},
		{ImportPath: modulePath + "/internal/kernel/app/messaging/rabbitmq", Imports: []string{"github.com/rabbitmq/amqp091-go"}},
		{ImportPath: modulePath + "/internal/console/modules/todo/service", Imports: []string{modulePath + "/internal/console/modules/todo/model"}},
		{ImportPath: modulePath + "/internal/console/modules/todo/repo", Imports: []string{modulePath + "/pkg/database", "gorm.io/gorm"}},
		{ImportPath: modulePath + "/internal/console/modules/auth/adapter/jwt", Imports: []string{"github.com/lestrrat-go/jwx/v3/jwt"}},
		{ImportPath: modulePath + "/internal/console/modules/todo/binding/http", Imports: []string{
			modulePath + "/internal/console/modules/todo/service", modulePath + "/pkg/httpx", "github.com/danielgtaylor/huma/v2",
		}},
		{ImportPath: modulePath + "/internal/transport/http", Imports: []string{
			modulePath + "/pkg/httpx", modulePath + "/internal/transport/http/api",
		}},
	}
	if err := validatePackageGraph(legal); err != nil {
		t.Fatalf("legal fixture error = %v", err)
	}
	for _, fixture := range [][]packageNode{
		{{ImportPath: modulePath + "/internal/console/modules/todo/binding/console", Imports: []string{modulePath + "/internal/console/modules/iam/service"}}},
		{{ImportPath: modulePath + "/internal/console/modules/todo/binding/console", Imports: []string{modulePath + "/internal/console/modules/todo/adapter/sdk"}}},
		{{ImportPath: modulePath + "/internal/console/modules/todo/binding/console", Imports: []string{modulePath + "/internal/console"}}},
		{{ImportPath: modulePath + "/internal/console/httpcatalog", Imports: []string{modulePath + "/internal/console/modules/iam/repo"}}},
		{{ImportPath: consoleHTTPCatalog, Imports: []string{consoleWiring}}},
		{{ImportPath: consoleHTTPCatalog, Imports: []string{modulePath + "/internal/kernel/config"}}},
		{{ImportPath: consoleWiring, Imports: []string{consoleModules + "todo/service"}}},
		{{ImportPath: consoleWiring, Imports: []string{consoleModules + "todo/binding/http"}}},
		{{ImportPath: consoleModules + "todo/service", Imports: []string{consoleModules + "todo/binding/console"}}},
		{{ImportPath: consoleModules + "todo/binding/console", Imports: []string{consoleModules + "iam/binding/console"}}},
		{{ImportPath: consoleModules + "todo/binding/console", Imports: []string{consoleWiring}}},
		{{ImportPath: consoleModules + "todo/binding/console", Imports: []string{consoleHTTPCatalog}}},
		{{ImportPath: contractGenerator, Imports: []string{consoleWiring}}},
		{{ImportPath: modulePath + "/internal/kernel/app/database", Imports: []string{consoleModules + "todo"}}},
		{{ImportPath: kernelPackage, Imports: []string{consolePackage + "/modules"}}},
		{{ImportPath: modulePath + "/internal/console/modules/todo", Imports: []string{modulePath + "/internal/console/extensionapi"}}},
		{{ImportPath: modulePath + "/internal/console/extensionapi", Imports: []string{modulePath + "/internal/console/modules/iam"}}},
		{{ImportPath: modulePath + "/internal/console/modules/organization/service", Imports: []string{modulePath + "/internal/console/modules/organization/repo"}}},
		{{ImportPath: modulePath + "/internal/tools/contract-gen", Imports: []string{modulePath + "/internal/console"}}},
		{{ImportPath: modulePath + "/components/reload", Imports: []string{modulePath + "/internal/kernel/config"}}},
		{{ImportPath: modulePath + "/internal/tools/contract-gen", Imports: []string{modulePath + "/internal/console/modules/todo/binding/http"}}},
		{{ImportPath: modulePath + "/pkg/database", Imports: []string{modulePath + "/internal/kernel"}}},
		{{ImportPath: modulePath + "/internal/kernel/app/database", Imports: []string{modulePath + "/internal/kernel/composition"}}},
		{{ImportPath: modulePath + "/internal/console/modules/example", Imports: []string{modulePath + "/internal/kernel/composition"}}},
		{{ImportPath: modulePath + "/internal/console/modules/example", Imports: []string{modulePath + "/internal/console"}}},
		{{ImportPath: modulePath + "/internal/console/modules/todo/service", Imports: []string{modulePath + "/internal/kernel"}}},
		{{ImportPath: modulePath + "/internal/console/modules/todo/model", Imports: []string{modulePath + "/pkg/httpx"}}},
		{{ImportPath: modulePath + "/internal/console/modules/todo/service", Imports: []string{modulePath + "/pkg/database"}}},
		{{ImportPath: modulePath + "/cmd/app", Imports: []string{modulePath + "/internal/console/modules/ops/model"}}},
		{{ImportPath: modulePath + "/internal/transport/http", Imports: []string{modulePath + "/internal/console/modules/todo/service"}}},
		{{ImportPath: modulePath + "/internal/console/modules/todo/binding/http", Imports: []string{modulePath + "/internal/console/modules/auth/model"}}},
		{{ImportPath: modulePath + "/internal/console/modules/todo/binding/http", Imports: []string{"github.com/go-chi/chi/v5"}}},
		{{ImportPath: modulePath + "/internal/console/modules/todo/binding/http", Imports: []string{"github.com/oapi-codegen/nethttp-middleware"}}},
		{{ImportPath: modulePath + "/internal/console/modules/todo/binding/http", Imports: []string{"github.com/danielgtaylor/huma/v2/adapters/humachi"}}},
		{{ImportPath: modulePath + "/internal/console/modules/todo/handler", Imports: []string{modulePath + "/internal/console/modules/todo/binding/http"}}},
		{{ImportPath: modulePath + "/internal/console/modules/todo/handler", Imports: []string{modulePath + "/internal/transport/http"}}},
		{{ImportPath: modulePath + "/internal/console/modules/todo/handler", Imports: []string{"github.com/go-chi/chi/v5"}}},
		{{ImportPath: modulePath + "/internal/console/modules/todo", Imports: []string{modulePath + "/internal/kernel/composition"}}},
		{{ImportPath: modulePath + "/internal/console/modules/example/service", Imports: []string{"github.com/example/sdk"}}},
		{{ImportPath: modulePath + "/internal/console/modules/example", Imports: []string{"github.com/example/sdk"}}},
		{{ImportPath: modulePath + "/internal/console", Imports: []string{modulePath + "/internal/console/modules/example/adapter/sdk"}}},
		{{ImportPath: modulePath + "/internal/console", Imports: []string{"go.uber.org/zap"}}},
		{{ImportPath: modulePath + "/internal/console/modules/example", Imports: []string{"github.com/rabbitmq/amqp091-go"}}},
	} {
		if err := validatePackageGraph(fixture); err == nil {
			t.Fatalf("invalid fixture %#v passed", fixture)
		}
	}
}

func TestLoggingSourceRulesRejectProductionBypasses(t *testing.T) {
	legalRoot := t.TempDir()
	writeModuleBoundaryFixture(t, legalRoot, "pkg/logger/adapter.go", `package logger
import "go.uber.org/zap"
func build() *zap.Logger { return zap.NewNop() }
`)
	if err := validateLoggingSourceOwnership(legalRoot); err != nil {
		t.Fatalf("legal logger implementation fixture error = %v", err)
	}

	noopRoot := t.TempDir()
	writeModuleBoundaryFixture(t, noopRoot, "internal/example/example.go", `package example
import projectlogger "github.com/rin721/go-scaffold-template/pkg/logger"
func build() projectlogger.Logger { return projectlogger.Noop() }
`)
	if err := validateLoggingSourceOwnership(noopRoot); err == nil {
		t.Fatal("production logger.Noop fixture passed")
	}

	zapRoot := t.TempDir()
	writeModuleBoundaryFixture(t, zapRoot, "internal/example/example.go", `package example
import "go.uber.org/zap"
func build() *zap.Logger { return zap.NewNop() }
`)
	if err := validateLoggingSourceOwnership(zapRoot); err == nil {
		t.Fatal("direct zap fixture passed")
	}

	globalRoot := t.TempDir()
	writeModuleBoundaryFixture(t, globalRoot, "internal/example/example.go", `package example
import "log"
func report() { log.Print("bypass") }
`)
	if err := validateLoggingSourceOwnership(globalRoot); err == nil {
		t.Fatal("global standard logger fixture passed")
	}

	rawErrorRoot := t.TempDir()
	writeModuleBoundaryFixture(t, rawErrorRoot, "internal/example/example.go", `package example
import (
	"errors"
	projectlogger "github.com/rin721/go-scaffold-template/pkg/logger"
)
func report(log projectlogger.Logger) {
	err := errors.New("unsafe detail")
	log.Warn("failed", projectlogger.String("error", err.Error()))
}
`)
	if err := validateLoggingSourceOwnership(rawErrorRoot); err == nil {
		t.Fatal("raw error string logging fixture passed")
	}
}

func TestModuleExportRulesAcceptPrivateImplementationAndRejectLeaks(t *testing.T) {
	legalRoot := t.TempDir()
	writeModuleBoundaryFixture(t, legalRoot, "internal/console/modules/example/adapter/sdk/adapter.go", `package sdk
import third "github.com/example/sdk"
type Adapter struct { client *third.Client }
type Config struct{}
func New(Config) (*Adapter, error) { return nil, nil }
`)
	if err := validateModuleExportBoundaries(legalRoot); err != nil {
		t.Fatalf("legal module Adapter fixture error = %v", err)
	}

	thirdPartyLeak := t.TempDir()
	writeModuleBoundaryFixture(t, thirdPartyLeak, "internal/console/modules/example/adapter/sdk/adapter.go", `package sdk
import third "github.com/example/sdk"
func Client() *third.Client { return nil }
`)
	if err := validateModuleExportBoundaries(thirdPartyLeak); err == nil {
		t.Fatal("third-party exported selector fixture passed")
	}

	adapterLeak := t.TempDir()
	writeModuleBoundaryFixture(t, adapterLeak, "internal/console/modules/example/module.go", `package example
import sdk "github.com/rin721/go-scaffold-template/internal/console/modules/example/adapter/sdk"
func Adapter() *sdk.Adapter { return nil }
`)
	if err := validateModuleExportBoundaries(adapterLeak); err == nil {
		t.Fatal("module root concrete Adapter fixture passed")
	}
}

func writeModuleBoundaryFixture(t *testing.T, root, relative, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create fixture directory: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
}

func validatePackageGraph(graph []packageNode) error {
	for _, node := range graph {
		sourceOwner, sourceIsModule := applicationModuleOwner(node.ImportPath)
		bindingOwner, sourceIsConsoleBinding := moduleConsoleBindingOwner(node.ImportPath)
		for _, imported := range node.Imports {
			if strings.HasPrefix(imported, "github.com/casbin/casbin/v3") &&
				node.ImportPath != modulePath+"/internal/console/modules/iam/adapter/casbin" {
				return fmt.Errorf("package %s imports Casbin outside the IAM adapter boundary", node.ImportPath)
			}
			if imported == "github.com/rabbitmq/amqp091-go" &&
				node.ImportPath != modulePath+"/internal/kernel/app/messaging/rabbitmq" {
				return fmt.Errorf("package %s bypasses the RabbitMQ messaging adapter", node.ImportPath)
			}
			if strings.HasPrefix(imported, "go.uber.org/zap") && node.ImportPath != modulePath+"/pkg/logger" {
				return fmt.Errorf("package %s bypasses pkg/logger through %s", node.ImportPath, imported)
			}
			if sourceIsModule && thirdPartyImport(imported) && !moduleAdapterPackage(node.ImportPath) &&
				!allowedModuleRepositoryImport(node.ImportPath, imported) &&
				!allowedModuleHTTPBindingImport(node.ImportPath, imported) {
				return fmt.Errorf("application module %s package %s imports third-party package outside its adapter: %s", sourceOwner, node.ImportPath, imported)
			}
			if (node.ImportPath == consolePackage || sourceIsConsoleBinding) && moduleAdapterPackage(imported) {
				return fmt.Errorf("application composition imports module adapter %s", imported)
			}
			if moduleHTTPBindingPackage(node.ImportPath) && forbiddenModuleHTTPBindingImport(imported) {
				return fmt.Errorf("module HTTP binding %s imports application route infrastructure %s", node.ImportPath, imported)
			}
			if node.ImportPath == modulePath+"/cmd/app" && strings.HasPrefix(imported, modulePath+"/") &&
				imported != modulePath+"/internal/console" {
				return fmt.Errorf("application entrypoint %s imports forbidden project package %s", node.ImportPath, imported)
			}
			if (strings.HasPrefix(node.ImportPath, modulePath+"/pkg/") || strings.HasPrefix(node.ImportPath, modulePath+"/components/")) && strings.HasPrefix(imported, modulePath+"/internal/") {
				return fmt.Errorf("package %s imports forbidden internal package %s", node.ImportPath, imported)
			}
			if (node.ImportPath == kernelPackage || strings.HasPrefix(node.ImportPath, kernelPackage+"/")) &&
				(imported == consolePackage || strings.HasPrefix(imported, consolePackage+"/")) {
				return fmt.Errorf("kernel package %s imports Console product package %s", node.ImportPath, imported)
			}
			if strings.HasPrefix(node.ImportPath, kernelPackage+"/app/") &&
				(imported == kernelPackage || imported == kernelPackage+"/composition") {
				return fmt.Errorf("component package %s imports upper owner %s", node.ImportPath, imported)
			}
			if imported == modulePath+"/internal/kernel/composition" && node.ImportPath != modulePath+"/internal/console" {
				return fmt.Errorf("package %s bypasses the production composition root", node.ImportPath)
			}
			if imported == consoleWiring && node.ImportPath != consolePackage {
				return fmt.Errorf("package %s imports Console wiring outside the composition root", node.ImportPath)
			}
			if imported == consoleHTTPCatalog && node.ImportPath != consolePackage && node.ImportPath != contractGenerator {
				return fmt.Errorf("package %s imports the Console HTTP catalog outside its consumers", node.ImportPath)
			}
			if imported == consoleExtensionAPI && node.ImportPath != consolePackage && node.ImportPath != consoleWiring && !sourceIsConsoleBinding {
				return fmt.Errorf("package %s imports Console product wiring %s", node.ImportPath, imported)
			}
			if importedBindingOwner, importsConsoleBinding := moduleConsoleBindingOwner(imported); importsConsoleBinding &&
				node.ImportPath != consolePackage && node.ImportPath != consoleWiring && (!sourceIsConsoleBinding || bindingOwner != importedBindingOwner) {
				return fmt.Errorf("package %s imports Console binding %s outside its assembly", node.ImportPath, imported)
			}
			if imported == consolePackage && node.ImportPath != modulePath+"/cmd/app" {
				return fmt.Errorf("package %s bypasses the application composition root", node.ImportPath)
			}
			importedOwner, importedIsModule := applicationModuleOwner(imported)
			if sourceIsModule && importedIsModule && sourceOwner != importedOwner && !(sourceIsConsoleBinding && imported == consoleAuthModel) {
				return fmt.Errorf("application module %s imports another module owner %s through %s", sourceOwner, importedOwner, imported)
			}
			allowedProductImport := importedIsModule && productModuleImport(node.ImportPath, imported, importedOwner)
			if importedIsModule && !allowedProductImport && (!sourceIsModule || sourceOwner != importedOwner) {
				return fmt.Errorf("package %s imports application module %s outside the composition root", node.ImportPath, imported)
			}
			if node.ImportPath == consoleHTTPCatalog && strings.HasPrefix(imported, modulePath+"/") &&
				imported != modulePath+"/internal/transport/http/humabinding" && !allowedProductImport {
				return fmt.Errorf("Console HTTP catalog imports non-contract package %s", imported)
			}
			if sourceIsModule && (imported == modulePath+"/internal/console" ||
				imported == modulePath+"/internal/kernel/composition") {
				return fmt.Errorf("application module %s imports upper owner %s", sourceOwner, imported)
			}
			if (node.ImportPath == modulePath+"/internal/console/modules/organization/service" || node.ImportPath == modulePath+"/internal/console/modules/organization/handler") &&
				(imported == modulePath+"/internal/console/modules/organization/repo" || imported == modulePath+"/pkg/database") {
				return fmt.Errorf("organization use cases and handlers must use domain persistence contracts: %s imports %s", node.ImportPath, imported)
			}
			if moduleCorePackage(node.ImportPath) && forbiddenModuleCoreImport(imported) {
				return fmt.Errorf("module core package %s imports forbidden boundary %s", node.ImportPath, imported)
			}
			if moduleHandlerPackage(node.ImportPath) && (moduleBindingImport(imported) ||
				strings.HasPrefix(imported, modulePath+"/internal/transport/")) {
				return fmt.Errorf("module handler %s imports framework/binding boundary %s", node.ImportPath, imported)
			}
			if moduleHandlerPackage(node.ImportPath) && forbiddenModuleHTTPBindingImport(imported) {
				return fmt.Errorf("module handler %s imports application route infrastructure %s", node.ImportPath, imported)
			}
		}
	}
	return nil
}

func validateLoggingSourceOwnership(root string) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") || strings.HasSuffix(path, ".gen.go") {
			return walkErr
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("resolve logging source %s: %w", path, err)
		}
		parts := strings.Split(filepath.ToSlash(relative), "/")
		if len(parts) == 0 || parts[0] != "cmd" && parts[0] != "internal" && parts[0] != "pkg" {
			return nil
		}
		loggerImplementation := len(parts) >= 2 && parts[0] == "pkg" && parts[1] == "logger"
		fileset := token.NewFileSet()
		parsed, err := parser.ParseFile(fileset, path, nil, 0)
		if err != nil {
			return fmt.Errorf("parse logging source %s: %w", path, err)
		}
		imports := make(map[string]string, len(parsed.Imports))
		for _, spec := range parsed.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return fmt.Errorf("decode logging import in %s: %w", path, err)
			}
			name := filepath.Base(importPath)
			if spec.Name != nil {
				name = spec.Name.Name
			}
			imports[name] = importPath
			if strings.HasPrefix(importPath, "go.uber.org/zap") && !loggerImplementation {
				return fmt.Errorf("production source %s bypasses pkg/logger through %s", path, importPath)
			}
			if importPath == "log" && (parts[0] == "cmd" || parts[0] == "internal") {
				return fmt.Errorf("production source %s imports global standard logger", path)
			}
		}
		var violation error
		ast.Inspect(parsed, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if selector.Sel.Name == "Noop" && selectorImportPath(selector, imports) == modulePath+"/pkg/logger" {
				position := fileset.Position(selector.Pos())
				violation = fmt.Errorf("production source %s:%d uses logger.Noop", path, position.Line)
				return false
			}
			if logsRawErrorString(call, selector, imports) {
				position := fileset.Position(selector.Pos())
				violation = fmt.Errorf("production source %s:%d logs raw err.Error() through logger.String(\"error\", ...)", path, position.Line)
				return false
			}
			return true
		})
		return violation
	})
}

func logsRawErrorString(call *ast.CallExpr, selector *ast.SelectorExpr, imports map[string]string) bool {
	if selector.Sel.Name != "String" || selectorImportPath(selector, imports) != modulePath+"/pkg/logger" || len(call.Args) < 2 {
		return false
	}
	key, ok := call.Args[0].(*ast.BasicLit)
	if !ok || key.Kind != token.STRING {
		return false
	}
	unquoted, err := strconv.Unquote(key.Value)
	if err != nil || unquoted != "error" {
		return false
	}
	valueCall, ok := call.Args[1].(*ast.CallExpr)
	if !ok || len(valueCall.Args) != 0 {
		return false
	}
	valueSelector, ok := valueCall.Fun.(*ast.SelectorExpr)
	return ok && valueSelector.Sel.Name == "Error"
}

// validateKernelAppConfigOwnership 防止 application 层组件默认配置整体复用 pkg/* 默认配置。
// 032 门禁：kernel/app/* 组件的 default 配置来源不得直接调用 pkg/*.DefaultConfig()；
// 允许引用 pkg/* 的基础默认常量（如 redisstore.DefaultTagPrefix）作为未声明时的回退默认。
func validateKernelAppConfigOwnership(root string) error {
	kernelAppRoot := filepath.Join(root, "internal", "kernel", "app")
	return filepath.WalkDir(kernelAppRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read kernel app source %s: %w", path, err)
		}
		fileset := token.NewFileSet()
		parsed, err := parser.ParseFile(fileset, path, source, 0)
		if err != nil {
			return fmt.Errorf("parse kernel app source %s: %w", path, err)
		}
		imports := make(map[string]string, len(parsed.Imports))
		for _, spec := range parsed.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return fmt.Errorf("decode import in %s: %w", path, err)
			}
			name := filepath.Base(importPath)
			if spec.Name != nil {
				name = spec.Name.Name
			}
			imports[name] = importPath
		}
		var violation error
		ast.Inspect(parsed, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || selector.Sel.Name != "DefaultConfig" {
				return true
			}
			importPath := selectorImportPath(selector, imports)
			if !strings.HasPrefix(importPath, modulePath+"/pkg/") {
				return true
			}
			position := fileset.Position(selector.Pos())
			violation = fmt.Errorf("kernel app default config %s:%d reuses pkg default %s.DefaultConfig", path, position.Line, filepath.Base(importPath))
			return false
		})
		return violation
	})
}

// validateCompositionOwnership 约束运维与服务入口只能消费组合根汇总的 HTTP 契约。
func validateCompositionOwnership(root string) error {
	compositionRoot := filepath.Join(root, "internal", "console")
	return filepath.WalkDir(compositionRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || filepath.Ext(path) != ".go" {
			return walkErr
		}
		// 具体业务的接线文件可以导入自己的 registration。
		if base := filepath.Base(path); filepath.Dir(path) != compositionRoot || (base != "ops.go" && base != "service.go") {
			return nil
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read composition source %s: %w", path, err)
		}
		fileset := token.NewFileSet()
		parsed, err := parser.ParseFile(fileset, path, source, 0)
		if err != nil {
			return fmt.Errorf("parse composition source %s: %w", path, err)
		}
		for _, spec := range parsed.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return fmt.Errorf("decode import in %s: %w", path, err)
			}
			if moduleHTTPBindingPackage(importPath) && importPath != modulePath+"/internal/console/modules/ops/binding/http" {
				return fmt.Errorf("composition source %s imports module HTTP binding contract %s; use the application blueprint", path, importPath)
			}
		}
		return nil
	})
}

// validateAdminFoundationOwnership 固化 053 的显式分类型聚合边界：Catalog 不依赖 Kernel，
// 不通过 init、全局 Registry 或运行时目录扫描发现完成品；后续业务模块必须是可装配完成品，
// 不能只创建空目录占位。
func validateAdminFoundationOwnership(root string) error {
	for _, moduleID := range []string{"iam", "organization", "navigation"} {
		path := filepath.Join(root, "internal", "console", "modules", moduleID)
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			if _, moduleErr := os.Stat(filepath.Join(path, "module.go")); errors.Is(moduleErr, os.ErrNotExist) {
				return fmt.Errorf("Admin business module is only a placeholder: %s", path)
			} else if moduleErr != nil {
				return fmt.Errorf("inspect Admin business module completion %s: %w", path, moduleErr)
			}
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect Admin business module placeholder %s: %w", path, err)
		}
	}

	consoleRoot := filepath.Join(root, "internal", "console")
	targets := []struct {
		path         string
		rejectKernel bool
	}{
		{path: filepath.Join(root, "internal", "permission"), rejectKernel: true},
		{path: consoleRoot},
	}
	for _, target := range targets {
		info, err := os.Stat(target.path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect Admin foundation aggregation target %s: %w", target.path, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("Admin foundation aggregation target %s must be a directory", target.path)
		}
		err = filepath.WalkDir(target.path, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil || entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") || strings.HasSuffix(path, ".gen.go") {
				return walkErr
			}
			if target.path == consoleRoot && pathWithin(consoleRoot, path, "modules") {
				relative, err := filepath.Rel(consoleRoot, path)
				if err != nil {
					return err
				}
				switch filepath.ToSlash(relative) {
				case "modules/migration/catalog.go", "modules/migration/service.go":
					return validateExplicitAdminFoundationSource(path, true)
				}
				if _, isBinding := moduleConsoleBindingOwner(consolePackage + "/" + filepath.ToSlash(filepath.Dir(relative))); !isBinding {
					return nil
				}
			}
			return validateExplicitAdminFoundationSource(path, target.rejectKernel || pathWithin(consoleRoot, path, "httpcatalog"))
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func validateExplicitAdminFoundationSource(path string, rejectKernel bool) error {
	fileset := token.NewFileSet()
	parsed, err := parser.ParseFile(fileset, path, nil, 0)
	if err != nil {
		return fmt.Errorf("parse Admin foundation source %s: %w", path, err)
	}
	imports := make(map[string]string, len(parsed.Imports))
	for _, spec := range parsed.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return fmt.Errorf("decode Admin foundation import in %s: %w", path, err)
		}
		name := filepath.Base(importPath)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		imports[name] = importPath
		if rejectKernel && strings.HasPrefix(importPath, modulePath+"/internal/kernel") {
			return fmt.Errorf("Admin foundation source %s imports Kernel package %s", path, importPath)
		}
	}
	var violation error
	ast.Inspect(parsed, func(node ast.Node) bool {
		switch current := node.(type) {
		case *ast.FuncDecl:
			if current.Name.Name == "init" {
				violation = fmt.Errorf("Admin foundation source %s:%d uses init registration", path, fileset.Position(current.Pos()).Line)
				return false
			}
		case *ast.TypeSpec:
			if current.Name.Name == "Registry" {
				violation = fmt.Errorf("Admin foundation source %s:%d declares forbidden global Registry", path, fileset.Position(current.Pos()).Line)
				return false
			}
		case *ast.CallExpr:
			selector, ok := current.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			importPath := selectorImportPath(selector, imports)
			if (importPath == "os" || importPath == "io/fs" || importPath == "path/filepath") &&
				(selector.Sel.Name == "ReadDir" || selector.Sel.Name == "Walk" || selector.Sel.Name == "WalkDir") {
				violation = fmt.Errorf("Admin foundation source %s:%d uses runtime discovery through %s.%s", path, fileset.Position(selector.Pos()).Line, importPath, selector.Sel.Name)
				return false
			}
		}
		return true
	})
	return violation
}

func validateModuleExportBoundaries(root string) error {
	moduleRoot := filepath.Join(root, "internal", "console", "modules")
	return filepath.WalkDir(moduleRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return walkErr
		}
		fileset := token.NewFileSet()
		parsed, err := parser.ParseFile(fileset, path, nil, 0)
		if err != nil {
			return fmt.Errorf("parse module boundary source %s: %w", path, err)
		}
		imports := make(map[string]string, len(parsed.Imports))
		for _, spec := range parsed.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return fmt.Errorf("decode module import in %s: %w", path, err)
			}
			name := filepath.Base(importPath)
			if spec.Name != nil {
				name = spec.Name.Name
			}
			imports[name] = importPath
		}
		for _, declaration := range parsed.Decls {
			for _, exported := range exportedContractNodes(declaration) {
				var violation error
				ast.Inspect(exported, func(node ast.Node) bool {
					selector, ok := node.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					importPath := selectorImportPath(selector, imports)
					if importPath == "" {
						return true
					}
					if thirdPartyImport(importPath) || moduleAdapterPackage(importPath) {
						position := fileset.Position(selector.Pos())
						violation = fmt.Errorf("module exported contract %s:%d leaks implementation package %s", path, position.Line, importPath)
						return false
					}
					return true
				})
				if violation != nil {
					return violation
				}
			}
		}
		return nil
	})
}

func exportedContractNodes(declaration ast.Decl) []ast.Node {
	switch current := declaration.(type) {
	case *ast.FuncDecl:
		if current.Name.IsExported() && exportedReceiver(current.Recv) {
			return []ast.Node{current.Type}
		}
	case *ast.GenDecl:
		var result []ast.Node
		for _, specification := range current.Specs {
			switch spec := specification.(type) {
			case *ast.TypeSpec:
				if !spec.Name.IsExported() {
					continue
				}
				switch value := spec.Type.(type) {
				case *ast.StructType:
					for _, field := range value.Fields.List {
						if len(field.Names) == 0 || field.Names[0].IsExported() {
							result = append(result, field.Type)
						}
					}
				case *ast.InterfaceType:
					for _, method := range value.Methods.List {
						if len(method.Names) == 0 || method.Names[0].IsExported() {
							result = append(result, method.Type)
						}
					}
				default:
					result = append(result, spec.Type)
				}
			case *ast.ValueSpec:
				for _, name := range spec.Names {
					if name.IsExported() && spec.Type != nil {
						result = append(result, spec.Type)
						break
					}
				}
			}
		}
		return result
	}
	return nil
}

func exportedReceiver(receiver *ast.FieldList) bool {
	if receiver == nil {
		return true
	}
	if len(receiver.List) != 1 {
		return false
	}
	typeNode := receiver.List[0].Type
	if pointer, ok := typeNode.(*ast.StarExpr); ok {
		typeNode = pointer.X
	}
	identifier, ok := typeNode.(*ast.Ident)
	return ok && identifier.IsExported()
}

func validateHTTPSourceOwnership(root string) error {
	type assertion struct {
		path string
		line int
	}
	var moduleRouteCalls []assertion
	var routeBindings []assertion
	internalRoot := filepath.Join(root, "internal")
	err := filepath.WalkDir(internalRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") || strings.HasSuffix(path, ".gen.go") {
			return nil
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read architecture source %s: %w", path, err)
		}
		fileset := token.NewFileSet()
		parsed, err := parser.ParseFile(fileset, path, source, 0)
		if err != nil {
			return fmt.Errorf("parse architecture source %s: %w", path, err)
		}
		imports := make(map[string]string, len(parsed.Imports))
		for _, spec := range parsed.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return fmt.Errorf("decode import in %s: %w", path, err)
			}
			name := filepath.Base(importPath)
			if spec.Name != nil {
				name = spec.Name.Name
			}
			imports[name] = importPath
			if moduleHTTPBindingSource(root, path) {
				if forbiddenModuleHTTPBindingImport(importPath) {
					return fmt.Errorf("module HTTP binding %s imports application route infrastructure %s", path, importPath)
				}
				if importPath == modulePath+"/internal/transport/http/api" {
					return fmt.Errorf("module HTTP binding %s imports generated contract package %s", path, importPath)
				}
			}
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			switch current := node.(type) {
			case *ast.FuncDecl:
				if current.Name.Name == "NewRouteBinding" {
					position := fileset.Position(current.Pos())
					routeBindings = append(routeBindings, assertion{path: path, line: position.Line})
				}
			case *ast.CallExpr:
				selector, ok := current.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if moduleHTTPBindingSource(root, path) && selectorImportPath(selector, imports) == modulePath+"/internal/transport/http/api" {
					position := fileset.Position(selector.Pos())
					moduleRouteCalls = append(moduleRouteCalls, assertion{path: path, line: position.Line})
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		return err
	}
	if len(moduleRouteCalls) > 0 {
		return fmt.Errorf("module HTTP binding owns generated application route/server at %#v", moduleRouteCalls)
	}
	if len(routeBindings) != 1 || !pathWithin(root, routeBindings[0].path, "internal", "transport", "http") {
		return fmt.Errorf("contract NewRouteBinding must exist once under internal/transport/http, got %#v", routeBindings)
	}
	return nil
}

func selectorImportPath(selector *ast.SelectorExpr, imports map[string]string) string {
	identifier, ok := selector.X.(*ast.Ident)
	if !ok {
		return ""
	}
	return imports[identifier.Name]
}

func moduleHTTPBindingSource(root, path string) bool {
	relative, err := filepath.Rel(filepath.Join(root, "internal", "console", "modules"), path)
	if err != nil || strings.HasPrefix(relative, "..") {
		return false
	}
	parts := strings.Split(filepath.ToSlash(relative), "/")
	return len(parts) >= 4 && parts[1] == "binding" && parts[2] == "http"
}

func pathWithin(root, path string, parts ...string) bool {
	target := filepath.Join(append([]string{root}, parts...)...)
	relative, err := filepath.Rel(target, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func applicationModuleOwner(importPath string) (string, bool) {
	relative, ok := strings.CutPrefix(importPath, consoleModules)
	if !ok {
		return "", false
	}
	owner, _, _ := strings.Cut(relative, "/")
	return owner, owner != ""
}

func moduleConsoleBindingOwner(importPath string) (string, bool) {
	relative, ok := strings.CutPrefix(importPath, consoleModules)
	if !ok {
		return "", false
	}
	owner, facet, _ := strings.Cut(relative, "/")
	return owner, facet == "binding/console" || strings.HasPrefix(facet, "binding/console/")
}

// productModuleImport 将业务接线限制在组合根、纯协议目录和业务自己的产品扩展中。
func productModuleImport(source, imported, owner string) bool {
	switch source {
	case consolePackage:
		return !moduleAdapterPackage(imported)
	case consoleHTTPCatalog:
		base := consoleModules + owner + "/binding/http"
		return imported == base || imported == base+"/contract"
	case consoleWiring:
		if imported == consoleModules+"migration" {
			return true
		}
		facet := strings.TrimPrefix(imported, consoleModules+owner+"/binding/")
		switch facet {
		case "cli", "config", "console", "i18n", "migration", "permission", "webui":
			return true
		}
	case consoleExtensionAPI:
		return imported == consoleAuthModel
	}
	_, isBinding := moduleConsoleBindingOwner(source)
	return isBinding && imported == consoleAuthModel
}

func moduleAdapterPackage(importPath string) bool {
	prefix := consoleModules
	if !strings.HasPrefix(importPath, prefix) {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(importPath, prefix), "/")
	return len(parts) >= 3 && parts[1] == "adapter"
}

// allowedModuleRepositoryImport 只允许模块 repo 这一数据库 Adapter 直接使用 GORM。
func allowedModuleRepositoryImport(source, imported string) bool {
	prefix := consoleModules
	if !strings.HasPrefix(source, prefix) || !strings.HasPrefix(imported, "gorm.io/gorm") {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(source, prefix), "/")
	return len(parts) >= 2 && parts[1] == "repo"
}

func thirdPartyImport(importPath string) bool {
	if strings.HasPrefix(importPath, modulePath+"/") {
		return false
	}
	first, _, _ := strings.Cut(importPath, "/")
	return strings.Contains(first, ".")
}

func moduleCorePackage(importPath string) bool {
	prefix := consoleModules
	if !strings.HasPrefix(importPath, prefix) {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(importPath, prefix), "/")
	return len(parts) >= 2 && (parts[1] == "model" || parts[1] == "service")
}

func moduleHTTPBindingPackage(importPath string) bool {
	prefix := consoleModules
	if !strings.HasPrefix(importPath, prefix) {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(importPath, prefix), "/")
	return len(parts) >= 3 && parts[1] == "binding" && parts[2] == "http"
}

// moduleHandlerPackage 识别模块顶层 handler 层（internal/console/modules/<name>/handler）。
func moduleHandlerPackage(importPath string) bool {
	prefix := consoleModules
	if !strings.HasPrefix(importPath, prefix) {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(importPath, prefix), "/")
	return len(parts) >= 2 && parts[1] == "handler"
}

// moduleBindingImport 判断 imported 是否属于同一模块的 binding/**。
func moduleBindingImport(imported string) bool {
	prefix := consoleModules
	if !strings.HasPrefix(imported, prefix) {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(imported, prefix), "/")
	return len(parts) >= 3 && parts[1] == "binding"
}

func forbiddenModuleHTTPBindingImport(importPath string) bool {
	return importPath == "github.com/go-chi/chi/v5" ||
		strings.HasPrefix(importPath, "github.com/getkin/kin-openapi") ||
		importPath == "github.com/oapi-codegen/nethttp-middleware" ||
		strings.HasPrefix(importPath, "github.com/danielgtaylor/huma/v2/adapters/")
}

func allowedModuleHTTPBindingImport(source, imported string) bool {
	return moduleHTTPBindingPackage(source) && imported == "github.com/danielgtaylor/huma/v2"
}

func forbiddenModuleCoreImport(importPath string) bool {
	return strings.HasPrefix(importPath, modulePath+"/internal/kernel") ||
		importPath == modulePath+"/pkg/httpx" ||
		importPath == modulePath+"/pkg/cli" ||
		importPath == modulePath+"/pkg/database"
}

package main

import (
	"bytes"
	"fmt"
	"go/format"
	"path"
	"slices"
	"strings"

	"github.com/reina0721/neoc/internal/assembly"
	"github.com/reina0721/neoc/internal/projectlayout"
)

type generatedOutput struct {
	name    string
	content []byte
}

type extensionRenderer struct {
	modulePath  string
	modulesRoot string
	manifests   []extensionManifest
	stages      map[phase]phasePlan
	modules     []assembly.Module
}

func renderAll(modulePath string, layout projectlayout.Layout, manifests []extensionManifest, stages map[phase]phasePlan, modules []assembly.Module) ([]generatedOutput, error) {
	renderer := extensionRenderer{modulePath: modulePath, modulesRoot: layout.Roots.Modules, manifests: manifests, stages: stages, modules: modules}
	wiring := layout.GeneratedArtifacts.ConsoleWiring
	files := []struct {
		name        string
		packageName string
		render      func(*goSource)
	}{
		{path.Join(layout.GeneratedArtifacts.ConsoleHTTPCatalog, "registrations.gen.go"), "httpcatalog", renderer.http},
		{path.Join(wiring, "catalog.gen.go"), "wiring", renderer.catalog},
		{path.Join(wiring, "configuration.gen.go"), "wiring", renderer.configuration},
		{path.Join(wiring, "permissions.gen.go"), "wiring", renderer.permissions},
		{path.Join(wiring, "migrations.gen.go"), "wiring", renderer.migrations},
		{path.Join(wiring, "webui.gen.go"), "wiring", renderer.webui},
		{path.Join(wiring, "i18n.gen.go"), "wiring", renderer.i18n},
		{path.Join(wiring, "cli.gen.go"), "wiring", renderer.cli},
		{path.Join(wiring, "runtime.gen.go"), "wiring", renderer.runtime},
	}
	outputs := make([]generatedOutput, 0, len(files))
	for _, file := range files {
		source := goSource{imports: make(map[string]string)}
		file.render(&source)
		content, err := source.format(file.packageName)
		if err != nil {
			return nil, fmt.Errorf("format generated %s: %w", file.name, err)
		}
		outputs = append(outputs, generatedOutput{file.name, content})
	}
	return outputs, nil
}

func (r extensionRenderer) http(s *goSource) {
	s.addImport("humabinding", path.Join(r.modulePath, "internal/transport/http/humabinding"))
	s.line("// ModuleRegistration 保留静态 HTTP 声明的模块归属。")
	s.line("type ModuleRegistration struct { Owner string; Registration humabinding.Registration }")
	s.line("// OwnedRegistrations 返回不依赖运行资源的所有 HTTP 声明。")
	s.line("func OwnedRegistrations() []ModuleRegistration {")
	s.line("return []ModuleRegistration{")
	for _, manifest := range r.manifests {
		if manifest.Facets.HTTP != "" {
			name := r.moduleImport(s, manifest.ID, "http", manifest.Facets.HTTP)
			s.line("{Owner: %q, Registration: %s.Registration()},", manifest.ID, name)
		}
	}
	s.line("}")
	s.line("}")
	s.line("// Registrations 返回构建时 API 契约的编译全集。")
	s.line("func Registrations() []humabinding.Registration { return SelectedRegistrations(nil) }")
	s.line("// SelectedRegistrations 把已知模块归属投影为候选代的 HTTP 声明。")
	s.line("func SelectedRegistrations(enabled func(string) bool) []humabinding.Registration {")
	s.line("owned := OwnedRegistrations()")
	s.line("registrations := make([]humabinding.Registration, 0, len(owned))")
	s.line("for _, item := range owned { if enabled == nil || enabled(item.Owner) { registrations = append(registrations, item.Registration) } }")
	s.line("return registrations")
	s.line("}")
}

func (r extensionRenderer) catalog(s *goSource) {
	s.addImport("extension", path.Join(r.modulePath, "pkg/extension"))
	s.addImport("assembly", path.Join(r.modulePath, "internal/assembly"))
	s.line("// CompiledCatalog 冻结产品编译入的模块、依赖及后台绑定归属。")
	s.line("func CompiledCatalog() (assembly.Catalog, error) {")
	s.line("return assembly.NewCatalog([]assembly.Module{")
	for _, module := range r.modules {
		s.line("{")
		s.line("Module: extension.Module{")
		s.line("ID: %q, Required: %t, DefaultEnabled: %t,", module.ID, module.Required, module.DefaultEnabled)
		if len(module.DependsOn) > 0 {
			s.line("DependsOn: []assembly.ID{")
			for _, dependency := range module.DependsOn {
				s.line("%q,", dependency)
			}
			s.line("},")
		}
		s.line("},")
		if len(module.ScheduleTasks) > 0 {
			s.line("ScheduleTasks: []string{")
			for _, task := range module.ScheduleTasks {
				s.line("%q,", task)
			}
			s.line("},")
		}
		if len(module.MessageRoutes) > 0 {
			s.line("MessageRoutes: []string{")
			for _, route := range module.MessageRoutes {
				s.line("%q,", route)
			}
			s.line("},")
		}
		s.line("},")
	}
	s.line("})")
	s.line("}")
}

func (r extensionRenderer) configuration(s *goSource) {
	s.addImport("config", path.Join(r.modulePath, "internal/kernel/config"))
	s.line("// ConfigurationBindings 返回所有已编译模块的配置契约，即使部署时停用。")
	s.line("func ConfigurationBindings(developmentGrants []string) []config.Binding {")
	s.line("return configurationBindings(ConfigurationInputs{DevelopmentGrants: developmentGrants})")
	s.line("}")
	s.line("func configurationBindings(host ConfigurationInputs) []config.Binding {")
	r.renderStage(s, configurationPhase, "bindings", "config.Binding")
	s.line("return bindings")
	s.line("}")
}

func (r extensionRenderer) permissions(s *goSource) {
	s.line("// Permissions 返回待由组合根校验归属的模块权限声明。")
	s.line("func Permissions() []PermissionRegistration {")
	s.line("return []PermissionRegistration{")
	for _, manifest := range r.manifests {
		if !manifest.Facets.Permissions {
			continue
		}
		name := r.moduleImport(s, manifest.ID, "permission", "binding/permission")
		s.line("{Owner: %q, Definitions: %s.Definitions(),", manifest.ID, name)
		if manifest.Facets.DevelopmentGrants {
			s.line("DevelopmentGrants: %s.DevelopmentGrants(),", r.moduleImport(s, manifest.ID, "extension", "binding/console"))
		}
		s.line("},")
	}
	s.line("}")
	s.line("}")
}

func (r extensionRenderer) migrations(s *goSource) {
	s.addImport("migration", path.Join(r.modulePath, r.modulesRoot, "migration"))
	s.line("// MigrationRegistrations 返回各模块显式声明的迁移集合。")
	s.line("func MigrationRegistrations() []migration.Registration {")
	s.line("return []migration.Registration{")
	for _, manifest := range r.manifests {
		if manifest.Facets.Migrations {
			const facet = "binding/migration"
			name := r.moduleImport(s, manifest.ID, "migration", facet)
			s.line("{ModuleID: %q, Source: %q, Set: %s.Set()},", manifest.ID, path.Join(r.modulesRoot, manifest.ID, facet), name)
		}
	}
	s.line("}")
	s.line("}")
}

func (r extensionRenderer) webui(s *goSource) {
	s.addImport("webui", path.Join(r.modulePath, "internal/webui"))
	s.line("// WebUIRegistrations 返回编译入 Console 的模块页面声明。")
	s.line("func WebUIRegistrations() []webui.ModuleRegistration {")
	s.line("return []webui.ModuleRegistration{")
	for _, manifest := range r.manifests {
		if manifest.Facets.WebUI {
			name := r.moduleImport(s, manifest.ID, "webui", "binding/webui")
			s.line("{Binding: %s.Binding(), Activation: webui.ActivationEnabled},", name)
		}
	}
	s.line("}")
	s.line("}")
}

func (r extensionRenderer) i18n(s *goSource) {
	s.addImport("i18n", path.Join(r.modulePath, "pkg/i18n"))
	s.line("// I18nSources 返回所选模块的内置翻译资源。")
	s.line("func I18nSources() []i18n.Source {")
	s.line("return []i18n.Source{")
	for _, manifest := range r.manifests {
		if manifest.Facets.I18n {
			name := r.moduleImport(s, manifest.ID, "i18n", "binding/i18n")
			s.line("%s.Messages(),", name)
		}
	}
	s.line("}")
	s.line("}")
}

func (r extensionRenderer) cli(s *goSource) {
	s.addImport("kernelcli", path.Join(r.modulePath, "internal/kernel/cli"))
	s.line("// CLICommands 绑定编译全集的命令，业务调用由宿主按所属模块检查启用状态。")
	s.line("func CLICommands(host CLIInputs) ([]kernelcli.Contract, error) {")
	r.renderStage(s, cliPhase, "commands", "kernelcli.Contract")
	s.line("return commands, nil")
	s.line("}")
}

func (r extensionRenderer) runtime(s *goSource) {
	s.addImport("assembly", path.Join(r.modulePath, "internal/assembly"))
	s.addImport("extensionapi", path.Join(r.modulePath, "internal/console/extensionapi"))
	s.line("// OptionalRuntimes 只构造本代启用的可选模块。")
	s.line("func OptionalRuntimes(selection assembly.Selection, host RuntimeDependencies) ([]extensionapi.Runtime, error) {")
	r.renderStage(s, runtimePhase, "extensions", "extensionapi.Runtime")
	s.line("return extensions, nil")
	s.line("}")
}

func (r extensionRenderer) renderStage(s *goSource, stage phase, result, resultType string) {
	plan := r.stages[stage]
	s.line("var %s []%s", result, resultType)
	for _, node := range plan.nodes {
		if node.used {
			s.line("var %s %s.%s", node.resultName(), r.stageImport(s, stage, node), node.factory.resultType)
		}
	}
	for _, node := range plan.nodes {
		name := r.stageImport(s, stage, node)
		factory := node.factory
		id := node.manifest.ID
		if stage == runtimePhase {
			s.line("if selection.Enabled(%q) {", id)
		} else {
			s.line("{")
		}
		arguments := renderArguments(plan, node)
		if stage == configurationPhase {
			s.line("bound := %s.%s(%s)", name, factory.Factory, arguments)
		} else {
			s.addImport("fmt", "fmt")
			for _, use := range factory.Inputs {
				if use.ForModule {
					s.line("if %s == nil { return nil, fmt.Errorf(%q) }", use.Port, "extension "+id+" "+string(stage)+" requires callable host port "+use.Port)
				}
			}
			s.line("bound, err := %s.%s(%s)", name, factory.Factory, arguments)
			s.line("if err != nil { return nil, fmt.Errorf(%q, err) }", "compose "+id+" "+string(stage)+" binding: %w")
		}
		if node.used {
			s.line("%s = bound", node.resultName())
		}
		value := "bound"
		switch stage {
		case configurationPhase:
			if factory.resultType != "" {
				value = "bound.Binding"
			}
		case cliPhase:
			if factory.resultType != "" {
				value = "bound.Command"
			}
			if !slices.ContainsFunc(r.modules, func(module assembly.Module) bool {
				return string(module.ID) == id && module.Required
			}) {
				s.line("if host.Guard == nil { return nil, fmt.Errorf(%q) }", "optional extension "+id+" CLI activation guard is required")
				value = fmt.Sprintf("host.Guard(%q, %s)", id, value)
			}
		case runtimePhase:
			s.line("if bound.Contribution.ID != %q { return nil, fmt.Errorf(%q, bound.Contribution.ID) }", id, "runtime extension "+id+" returned contribution %q")
			if node.manifest.Facets.HTTP != "" {
				s.line("if bound.HTTP == nil { return nil, fmt.Errorf(%q) }", "runtime extension "+id+" declares HTTP without a runtime registration")
			} else {
				s.line("if bound.HTTP != nil { return nil, fmt.Errorf(%q) }", "runtime extension "+id+" returned an undeclared runtime HTTP registration")
			}
			value = "extensionapi.Runtime{Contribution: bound.Contribution, HTTP: bound.HTTP}"
		}
		s.line("%s = append(%s, %s)", result, result, value)
		s.line("}")
	}
}

func renderArguments(plan phasePlan, node *phaseNode) string {
	arguments := make([]string, 0, len(node.factory.Inputs))
	for _, dependency := range node.factory.Inputs {
		expression := dependency.Port
		if port, crossModule := strings.CutPrefix(dependency.Port, "port."); crossModule {
			provider := plan.providers[port]
			expression = provider.node.resultName() + "." + provider.field
		}
		if dependency.ForModule {
			expression += fmt.Sprintf("(%q)", node.manifest.ID)
		}
		if dependency.expand {
			expression += "..."
		}
		arguments = append(arguments, expression)
	}
	return strings.Join(arguments, ", ")
}

func (r extensionRenderer) stageImport(s *goSource, stage phase, node *phaseNode) string {
	return r.moduleImport(s, node.manifest.ID, string(stage), node.factory.Binding)
}

func (r extensionRenderer) moduleImport(s *goSource, id, facet, relative string) string {
	return s.addImport(strings.ReplaceAll(id, "-", "_")+"_"+facet, path.Join(r.modulePath, r.modulesRoot, id, relative))
}

type goSource struct {
	body    bytes.Buffer
	imports map[string]string
}

func (s *goSource) addImport(alias, importPath string) string {
	s.imports[importPath] = alias
	return alias
}

func (s *goSource) line(format string, args ...any) {
	fmt.Fprintf(&s.body, format+"\n", args...)
}

func (s *goSource) format(packageName string) ([]byte, error) {
	var content bytes.Buffer
	fmt.Fprintf(&content, "// Code generated by extension-gen; DO NOT EDIT.\n\npackage %s\n\n", packageName)
	if len(s.imports) != 0 {
		var paths []string
		for imported := range s.imports {
			paths = append(paths, imported)
		}
		slices.Sort(paths)
		content.WriteString("import (\n")
		for _, imported := range paths {
			alias := s.imports[imported]
			if alias == path.Base(imported) {
				fmt.Fprintf(&content, "%q\n", imported)
			} else {
				fmt.Fprintf(&content, "%s %q\n", alias, imported)
			}
		}
		content.WriteString(")\n\n")
	}
	content.Write(s.body.Bytes())
	return format.Source(content.Bytes())
}

package main

import (
	"bytes"
	"fmt"
	"go/format"
	"path"
	"slices"
	"strings"

	"github.com/rin721/go-scaffold-template/internal/projectlayout"
)

type generatedOutput struct {
	name    string
	content []byte
}

type extensionRenderer struct {
	modulePath  string
	modulesRoot string
	manifests   []extensionManifest
}

// runtimeSlots 为显式依赖名指定当前候选代际的有类型来源。
var runtimeSlots = map[string]string{
	"snapshot":        "deps.Snapshot",
	"database":        "deps.Database",
	"clock":           "deps.Clock",
	"idGenerator":     "deps.IDGenerator",
	"execution":       "deps.Execution",
	"translator":      "deps.Translator",
	"authorizeAction": "deps.AuthorizeAction",
}

func renderAll(modulePath string, layout projectlayout.Layout, manifests []extensionManifest) ([]generatedOutput, error) {
	renderer := extensionRenderer{modulePath, layout.Roots.Modules, manifests}
	wiring := layout.GeneratedArtifacts.ConsoleWiring
	files := []struct {
		name        string
		packageName string
		render      func(*goSource)
	}{
		{path.Join(layout.GeneratedArtifacts.ConsoleHTTPCatalog, "registrations.gen.go"), "httpcatalog", renderer.http},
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
	s.line("// Registrations 返回可脱离运行资源读取的 Console HTTP 声明。")
	s.line("func Registrations() []humabinding.Registration {")
	s.line("return []humabinding.Registration{")
	for _, manifest := range r.manifests {
		if manifest.Facets.HTTP != "" {
			name := r.moduleImport(s, manifest.ID, "http", manifest.Facets.HTTP)
			s.line("%s.Registration(),", name)
		}
	}
	s.line("}")
	s.line("}")
}

func (r extensionRenderer) configuration(s *goSource) {
	s.addImport("config", path.Join(r.modulePath, "internal/kernel/config"))
	s.line("// ConfigurationBindings 返回各模块声明的配置节和默认值。")
	s.line("func ConfigurationBindings(developmentGrants []string) []config.Binding {")
	s.line("return []config.Binding{")
	for _, manifest := range r.ordered([]string{"auth", "iam", "migration"}, []string{"ops"}) {
		if !manifest.Facets.Configuration {
			continue
		}
		name := r.moduleImport(s, manifest.ID, "config", "binding/config")
		if manifest.ID == "auth" {
			s.line("%s.Binding(developmentGrants...),", name)
		} else {
			s.line("%s.Binding(),", name)
		}
	}
	s.line("}")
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
			s.line("DevelopmentGrants: %s.DevelopmentGrants(),", r.factoryImport(s, manifest.ID))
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
	s.line("// WebUIRegistrations 返回纳入 Console 的模块页面声明。")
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
	s.addImport("extensionapi", path.Join(r.modulePath, "internal/console/extensionapi"))
	migrationCLI := r.moduleImport(s, "migration", "cli", "binding/cli")
	iamCLI := r.moduleImport(s, "iam", "cli", "binding/cli")
	s.line("// CLICommands 将所选模块的命令绑定到组合根提供的窄执行端口。")
	s.line("func CLICommands(open extensionapi.OpenInvocation, migration %s.Executor, iam %s.Executor) ([]kernelcli.Contract, error) {", migrationCLI, iamCLI)
	s.line("var commands []kernelcli.Contract")
	for _, manifest := range r.ordered(nil, []string{"migration", "iam"}) {
		if !manifest.Facets.CLI {
			continue
		}
		s.addImport("fmt", "fmt")
		s.line("{")
		switch manifest.ID {
		case "iam", "migration":
			// 现有必备命令由组合根执行，扩展命令通过调用期的 OpenInvocation。
			name := r.moduleImport(s, manifest.ID, "cli", "binding/cli")
			s.line("command, err := %s.New(%s)", name, manifest.ID)
		default:
			name := r.factoryImport(s, manifest.ID)
			s.line("command, err := %s.NewCLI(open)", name)
		}
		s.line("if err != nil { return nil, fmt.Errorf(%q, err) }", "compose "+manifest.ID+" CLI contract: %w")
		s.line("commands = append(commands, command)")
		s.line("}")
	}
	s.line("return commands, nil")
	s.line("}")
}

func (r extensionRenderer) runtime(s *goSource) {
	s.addImport("extensionapi", path.Join(r.modulePath, "internal/console/extensionapi"))
	s.line("// RuntimeExtensions 按声明构造候选代中的可选运行贡献。")
	s.line("func RuntimeExtensions(deps RuntimeDependencies) ([]extensionapi.Runtime, error) {")
	s.line("var extensions []extensionapi.Runtime")
	for _, manifest := range r.manifests {
		if manifest.Facets.Runtime == nil {
			continue
		}
		s.addImport("fmt", "fmt")
		name := r.factoryImport(s, manifest.ID)
		var arguments []string
		for _, slot := range manifest.Facets.Runtime {
			arguments = append(arguments, runtimeSlots[slot])
		}
		s.line("{")
		s.line("extension, err := %s.NewRuntime(%s)", name, strings.Join(arguments, ", "))
		s.line("if err != nil { return nil, fmt.Errorf(%q, err) }", "compose "+manifest.ID+" runtime extension: %w")
		s.line("if extension.Contribution.ID != %q { return nil, fmt.Errorf(%q, extension.Contribution.ID) }", manifest.ID, "runtime extension "+manifest.ID+" returned contribution %q")
		if manifest.Facets.HTTP != "" && !rootBindsHTTP(manifest.ID) {
			s.line("if extension.HTTP == nil { return nil, fmt.Errorf(%q) }", "runtime extension "+manifest.ID+" declares HTTP without a runtime registration")
		} else {
			s.line("if extension.HTTP != nil { return nil, fmt.Errorf(%q) }", "runtime extension "+manifest.ID+" returned an undeclared runtime HTTP registration")
		}
		s.line("extensions = append(extensions, extension)")
		s.line("}")
	}
	s.line("return extensions, nil")
	s.line("}")
}

func (r extensionRenderer) moduleImport(s *goSource, id, facet, relative string) string {
	return s.addImport(strings.ReplaceAll(id, "-", "_")+"_"+facet, path.Join(r.modulePath, r.modulesRoot, id, relative))
}

func (r extensionRenderer) factoryImport(s *goSource, id string) string {
	return r.moduleImport(s, id, "extension", "binding/console")
}

// ordered 保留既有入口的显式顺序，其余扩展沿目录名顺序追加，不影响产品选择。
func (r extensionRenderer) ordered(first, last []string) []extensionManifest {
	byID := make(map[string]extensionManifest, len(r.manifests))
	for _, manifest := range r.manifests {
		byID[manifest.ID] = manifest
	}
	ordered := make([]extensionManifest, 0, len(r.manifests))
	for _, id := range first {
		if manifest, exists := byID[id]; exists {
			ordered = append(ordered, manifest)
		}
	}
	for _, manifest := range r.manifests {
		if !slices.Contains(first, manifest.ID) && !slices.Contains(last, manifest.ID) {
			ordered = append(ordered, manifest)
		}
	}
	for _, id := range last {
		if manifest, exists := byID[id]; exists {
			ordered = append(ordered, manifest)
		}
	}
	return ordered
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

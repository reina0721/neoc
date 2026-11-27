package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

// resolveFactories 使 Go 工厂声明成为参数名、参数顺序及返回类型的唯一来源。
func resolveFactories(modulesRoot string, manifests []extensionManifest, host map[phase]map[string]bool) error {
	for _, manifest := range manifests {
		for _, stage := range phases {
			factory := manifest.factory(stage)
			if factory == nil {
				continue
			}
			directory := filepath.Join(modulesRoot, manifest.ID, filepath.FromSlash(factory.Binding))
			if err := resolveFactory(directory, factory, stage, host[stage]); err != nil {
				return fmt.Errorf("extension %q phase %s factory %q: %w", manifest.ID, stage, factory.Factory, err)
			}
		}
	}
	return nil
}

func resolveFactory(directory string, factory *phaseFactory, stage phase, host map[string]bool) error {
	kind, err := findFactorySignature(directory, factory.Factory)
	if err != nil {
		return err
	}
	returnCount := 2
	if stage == configurationPhase {
		returnCount = 1
	}
	if kind.Results.NumFields() != returnCount {
		return fmt.Errorf("requires %d result values, found %d", returnCount, kind.Results.NumFields())
	}
	factory.arguments = nil
	factory.resultType = ""
	if len(factory.Provides) != 0 {
		result, ok := kind.Results.List[0].Type.(*ast.Ident)
		if !ok || !exportedIdentifier(result.Name) {
			return fmt.Errorf("factory that provides ports must return an exported local result type")
		}
		factory.resultType = result.Name
	}
	aliases := make(map[string]portReference, len(factory.Requires))
	for _, required := range factory.Requires {
		aliases[required.Parameter] = required
	}
	seenPorts := make(map[string]bool)
	for _, field := range kind.Params.List {
		if len(field.Names) == 0 {
			return fmt.Errorf("each parameter needs a name for typed host binding")
		}
		_, expand := field.Type.(*ast.Ellipsis)
		for _, parameter := range field.Names {
			use, explicit := aliases[parameter.Name]
			if !explicit {
				fieldName, err := inferredHostField(parameter.Name, host)
				if err != nil {
					return err
				}
				use = portReference{Port: "host." + fieldName}
			}
			delete(aliases, parameter.Name)
			use.expand = expand
			if use.ForModule && expand {
				return fmt.Errorf("forModule port %q cannot supply variadic parameter %q", use.Port, parameter.Name)
			}
			if seenPorts[use.Port] {
				return fmt.Errorf("factory requires port %q more than once", use.Port)
			}
			seenPorts[use.Port] = true
			factory.arguments = append(factory.arguments, use)
		}
	}
	for _, required := range factory.Requires {
		if _, exists := aliases[required.Parameter]; exists {
			return fmt.Errorf("port %q binds unknown factory parameter %q", required.Port, required.Parameter)
		}
	}
	return nil
}

func inferredHostField(parameter string, host map[string]bool) (string, error) {
	field := ""
	for name := range host {
		if !strings.EqualFold(parameter, name) {
			continue
		}
		if field != "" {
			return "", fmt.Errorf("ambiguous host port for parameter %q", parameter)
		}
		field = name
	}
	if field == "" {
		return "", fmt.Errorf("missing host port for parameter %q; use an explicit port binding when the names differ", parameter)
	}
	return field, nil
}

func findFactorySignature(directory, name string) (*ast.FuncType, error) {
	files, err := os.ReadDir(directory)
	if err != nil {
		return nil, fmt.Errorf("read binding package: %w", err)
	}
	var found *ast.FuncType
	for _, entry := range files {
		filename := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasSuffix(filename, ".go") || strings.HasSuffix(filename, "_test.go") {
			continue
		}
		source, err := parser.ParseFile(token.NewFileSet(), filepath.Join(directory, filename), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, declaration := range source.Decls {
			callable, ok := declaration.(*ast.FuncDecl)
			if !ok || callable.Recv != nil || callable.Name.Name != name {
				continue
			}
			if found != nil {
				return nil, fmt.Errorf("binding declares factory %q more than once", name)
			}
			found = callable.Type
		}
	}
	if found == nil {
		return nil, fmt.Errorf("binding does not declare factory %q", name)
	}
	return found, nil
}

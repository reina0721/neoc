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

// resolveFactories 只核对参数个数、可变参数和输出形状。输入顺序由清单决定，最终类型由 Go 编译器校验。
func resolveFactories(modulesRoot string, manifests []extensionManifest) error {
	for _, manifest := range manifests {
		for _, stage := range phases {
			factory := manifest.factory(stage)
			if factory == nil {
				continue
			}
			directory := filepath.Join(modulesRoot, manifest.ID, filepath.FromSlash(factory.Binding))
			if err := resolveFactory(directory, factory, stage); err != nil {
				return fmt.Errorf("extension %q phase %s factory %q: %w", manifest.ID, stage, factory.Factory, err)
			}
		}
	}
	return nil
}

func resolveFactory(directory string, factory *phaseFactory, stage phase) error {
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
	factory.resultType = ""
	if len(factory.Provides) != 0 {
		result, ok := kind.Results.List[0].Type.(*ast.Ident)
		if !ok || !exportedIdentifier(result.Name) {
			return fmt.Errorf("factory that provides ports must return an exported local result type")
		}
		factory.resultType = result.Name
	}
	if count := kind.Params.NumFields(); len(factory.Inputs) != count {
		return fmt.Errorf("declares %d inputs for %d factory parameters", len(factory.Inputs), count)
	}
	if len(kind.Params.List) != 0 {
		last := len(kind.Params.List) - 1
		if _, variadic := kind.Params.List[last].Type.(*ast.Ellipsis); variadic {
			input := &factory.Inputs[len(factory.Inputs)-1]
			if input.ForModule {
				return fmt.Errorf("forModule port %q cannot supply a variadic parameter", input.Port)
			}
			input.expand = true
		}
	}
	return nil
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

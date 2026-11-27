// Command extension-gen 将产品选定扩展的声明生成可编译的 Console 装配代码。
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/reina0721/neoc/internal/projectlayout"
)

func main() {
	check := flag.Bool("check", false, "检查生成文件是否与扩展清单一致")
	flag.Parse()
	root, layout, err := projectlayout.FindRepositoryRootFromCurrentDirectory()
	if err == nil {
		err = generate(root, layout, *check)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate(root string, layout projectlayout.Layout, check bool) error {
	modules, err := layout.RepositoryPath(root, layout.Roots.Modules)
	if err != nil {
		return fmt.Errorf("resolve Console modules path: %w", err)
	}
	manifests, err := readManifests(modules)
	if err != nil {
		return err
	}
	wiring, err := layout.RepositoryPath(root, layout.GeneratedArtifacts.ConsoleWiring)
	if err != nil {
		return fmt.Errorf("resolve typed Console wiring path: %w", err)
	}
	hostPorts, err := readHostPorts(filepath.Join(wiring, "runtime.go"))
	if err != nil {
		return err
	}
	if err := resolveFactories(modules, manifests, hostPorts); err != nil {
		return err
	}
	stages, catalog, err := planStages(manifests, hostPorts)
	if err != nil {
		return err
	}
	module, err := readModulePath(root)
	if err != nil {
		return err
	}
	outputs, err := renderAll(module, layout, manifests, stages, catalog)
	if err != nil {
		return err
	}
	return updateOutputs(root, outputs, check)
}

func readModulePath(root string) (string, error) {
	modFile, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", fmt.Errorf("read Go module declaration: %w", err)
	}
	for line := range strings.SplitSeq(string(modFile), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "module" {
			return fields[1], nil
		}
	}
	return "", fmt.Errorf("go.mod is missing its module declaration")
}

func updateOutputs(dir string, outputs []generatedOutput, check bool) error {
	var mismatches error
	for _, output := range outputs {
		name := filepath.Join(dir, filepath.FromSlash(output.name))
		current, err := os.ReadFile(name)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("read generated extension file %q: %w", name, err)
		}
		if bytes.Equal(current, output.content) {
			continue
		}
		if check {
			mismatches = errors.Join(mismatches, fmt.Errorf("generated extension file %q is missing or stale", name))
			continue
		}
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			return fmt.Errorf("create generated extension directory: %w", err)
		}
		if err := os.WriteFile(name, output.content, 0o644); err != nil {
			return fmt.Errorf("write generated extension file %q: %w", name, err)
		}
	}
	return mismatches
}

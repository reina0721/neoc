package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"slices"
	"strings"

	"github.com/reina0721/neoc/internal/assembly"
	"github.com/reina0721/neoc/internal/console/productpolicy"
	"github.com/reina0721/neoc/pkg/extension"
)

type phase string

const (
	configurationPhase phase = "configuration"
	cliPhase           phase = "cli"
	runtimePhase       phase = "runtime"
)

var phases = [...]phase{configurationPhase, cliPhase, runtimePhase}

func (stage phase) hostType() string {
	switch stage {
	case configurationPhase:
		return "ConfigurationInputs"
	case cliPhase:
		return "CLIInputs"
	case runtimePhase:
		return "RuntimeDependencies"
	default:
		panic("unknown assembly phase")
	}
}

// readHostPorts 从宿主有类型结构读取现场提供的端口；生成器没有另行维护端口名录。
func readHostPorts(filename string) (map[phase]map[string]bool, error) {
	file, err := parser.ParseFile(token.NewFileSet(), filename, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("read typed Console host ports: %w", err)
	}
	byType := make(map[string]map[string]bool, len(phases))
	for _, declaration := range file.Decls {
		general, ok := declaration.(*ast.GenDecl)
		if !ok || general.Tok != token.TYPE {
			continue
		}
		for _, spec := range general.Specs {
			definition := spec.(*ast.TypeSpec)
			structure, ok := definition.Type.(*ast.StructType)
			if !ok {
				continue
			}
			fields := make(map[string]bool)
			for _, field := range structure.Fields.List {
				for _, name := range field.Names {
					if name.IsExported() {
						fields[name.Name] = true
					}
				}
			}
			byType[definition.Name.Name] = fields
		}
	}
	result := make(map[phase]map[string]bool, len(phases))
	for _, stage := range phases {
		fields, exists := byType[stage.hostType()]
		if !exists {
			return nil, fmt.Errorf("typed host is missing %s for phase %s", stage.hostType(), stage)
		}
		result[stage] = fields
	}
	return result, nil
}

type phaseNode struct {
	manifest extensionManifest
	factory  *phaseFactory
	index    int
	used     bool
}

func (node *phaseNode) resultName() string { return fmt.Sprintf("provided%d", node.index) }

type provider struct {
	node  *phaseNode
	field string
}

type phasePlan struct {
	nodes     []*phaseNode
	providers map[string]provider
}

func planStages(manifests []extensionManifest, host map[phase]map[string]bool) (map[phase]phasePlan, []assembly.Module, error) {
	result := make(map[phase]phasePlan, len(phases))
	for _, stage := range phases {
		plan, err := planStage(stage, manifests, host[stage])
		if err != nil {
			return nil, nil, err
		}
		result[stage] = plan
	}
	modules := make([]assembly.Module, 0, len(manifests))
	required := productpolicy.Required()
	for _, manifest := range manifests {
		item := assembly.Module{
			Module:        extension.Module{ID: assembly.ID(manifest.ID), Required: slices.Contains(required, manifest.ID), DefaultEnabled: *manifest.DefaultEnabled},
			ScheduleTasks: manifest.ScheduleTasks, MessageRoutes: manifest.MessageRoutes,
		}
		for _, dependency := range manifest.DependsOn {
			item.DependsOn = append(item.DependsOn, assembly.ID(dependency))
		}
		// 配置端口仅产生编译目录元数据。命令和运行端口则要求提供方也处于启用集合。
		for _, stage := range []phase{cliPhase, runtimePhase} {
			factory := manifest.factory(stage)
			if factory == nil {
				continue
			}
			for _, use := range factory.Inputs {
				port, crossModule := strings.CutPrefix(use.Port, "port.")
				if !crossModule {
					continue
				}
				owner := assembly.ID(result[stage].providers[port].node.manifest.ID)
				if !slices.Contains(item.DependsOn, owner) {
					item.DependsOn = append(item.DependsOn, owner)
				}
			}
		}
		slices.Sort(item.DependsOn)
		modules = append(modules, item)
	}
	if _, err := assembly.NewCatalog(modules); err != nil {
		return nil, nil, err
	}
	return result, modules, nil
}

func planStage(stage phase, manifests []extensionManifest, host map[string]bool) (phasePlan, error) {
	plan := phasePlan{providers: make(map[string]provider)}
	byID := make(map[string]*phaseNode)
	var nodes []*phaseNode
	for _, manifest := range manifests {
		factory := manifest.factory(stage)
		if factory == nil {
			continue
		}
		node := &phaseNode{manifest: manifest, factory: factory, index: len(nodes)}
		nodes = append(nodes, node)
		byID[manifest.ID] = node
		for _, port := range providedPorts(factory) {
			if other, exists := plan.providers[port]; exists {
				return phasePlan{}, fmt.Errorf("phase %s: extension %q and %q both provide port %q", stage, other.node.manifest.ID, manifest.ID, port)
			}
			plan.providers[port] = provider{node: node, field: factory.Provides[port]}
		}
	}
	pending, complete := make(map[*phaseNode]bool), make(map[*phaseNode]bool)
	var visit func(*phaseNode) error
	visit = func(node *phaseNode) error {
		if pending[node] {
			return fmt.Errorf("phase %s: dependency cycle at extension %q", stage, node.manifest.ID)
		}
		if complete[node] {
			return nil
		}
		pending[node] = true
		for _, dependency := range node.manifest.DependsOn {
			if candidate := byID[dependency]; candidate != nil {
				if err := visit(candidate); err != nil {
					return fmt.Errorf("extension %q depends on %q: %w", node.manifest.ID, dependency, err)
				}
			}
		}
		for _, use := range node.factory.Inputs {
			kind, name, _ := strings.Cut(use.Port, ".")
			if kind == "host" {
				if !host[name] {
					return fmt.Errorf("phase %s: extension %q requires missing host port %q", stage, node.manifest.ID, use.Port)
				}
				continue
			}
			source, exists := plan.providers[name]
			if !exists {
				return fmt.Errorf("phase %s: extension %q requires missing port %q", stage, node.manifest.ID, use.Port)
			}
			source.node.used = true
			if err := visit(source.node); err != nil {
				return fmt.Errorf("extension %q requires port %q from %q: %w", node.manifest.ID, use.Port, source.node.manifest.ID, err)
			}
		}
		delete(pending, node)
		complete[node] = true
		plan.nodes = append(plan.nodes, node)
		return nil
	}
	for _, node := range nodes {
		if err := visit(node); err != nil {
			return phasePlan{}, err
		}
	}
	return plan, nil
}

func providedPorts(factory *phaseFactory) []string {
	return slices.Sorted(maps.Keys(factory.Provides))
}

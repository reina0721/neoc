// Package assembly 将 Console 的配置节和后台任务归属接入扩展目录。
package assembly

import (
	"fmt"
	"slices"

	"github.com/reina0721/neoc/pkg/extension"
)

// ID 是目录、配置和实际贡献共用的模块标识。
type ID = extension.ID

// Selection 是交给同一代各运行入口的不可变选择。
type Selection = extension.Selection

// Module 为通用目录的模块补充 Console 的后台入口归属。
type Module struct {
	extension.Module
	ScheduleTasks []string
	MessageRoutes []string
}

// Catalog 将产品编译目录与调度、消息归属绑定。
type Catalog struct {
	catalog    extension.Catalog
	background map[ID]background
}

type background struct {
	tasks  []string
	routes []string
}

// NewCatalog 在公共目录校验以外，检查任务和消息路由各只有一个声明所有者。
func NewCatalog(modules []Module) (Catalog, error) {
	declarations := make([]extension.Module, 0, len(modules))
	bindings := make(map[ID]background, len(modules))
	taskOwners := make(map[string]ID)
	routeOwners := make(map[string]ID)
	for _, item := range modules {
		declarations = append(declarations, item.Module)
		if err := addOwners(taskOwners, item.ID, "schedule task", item.ScheduleTasks); err != nil {
			return Catalog{}, err
		}
		if err := addOwners(routeOwners, item.ID, "messaging route", item.MessageRoutes); err != nil {
			return Catalog{}, err
		}
		bindings[item.ID] = background{tasks: slices.Clone(item.ScheduleTasks), routes: slices.Clone(item.MessageRoutes)}
	}
	catalog, err := extension.NewCatalog(declarations)
	if err != nil {
		return Catalog{}, err
	}
	return Catalog{catalog: catalog, background: bindings}, nil
}

func addOwners(owners map[string]ID, owner ID, kind string, ids []string) error {
	for _, id := range ids {
		if id == "" {
			return fmt.Errorf("extension %q declares an empty %s", owner, kind)
		}
		if prior, exists := owners[id]; exists {
			return fmt.Errorf("extension %q and %q declare the same %s %q", prior, owner, kind, id)
		}
		owners[id] = owner
	}
	return nil
}

// All 选择所有编译入 Console 的模块。
func (catalog Catalog) All() Selection { return catalog.catalog.All() }

// Modules 返回按模块 ID 排序的声明及其后台归属副本。
func (catalog Catalog) Modules() []Module {
	declarations := catalog.catalog.Modules()
	modules := make([]Module, 0, len(declarations))
	for _, declaration := range declarations {
		modules = append(modules, catalog.module(declaration))
	}
	return modules
}

// Lookup 返回模块声明及其后台归属副本。
func (catalog Catalog) Lookup(id ID) (Module, bool) {
	declaration, ok := catalog.catalog.Lookup(id)
	if !ok {
		return Module{}, false
	}
	return catalog.module(declaration), true
}

func (catalog Catalog) module(declaration extension.Module) Module {
	bindings := catalog.background[declaration.ID]
	return Module{Module: declaration, ScheduleTasks: slices.Clone(bindings.tasks), MessageRoutes: slices.Clone(bindings.routes)}
}

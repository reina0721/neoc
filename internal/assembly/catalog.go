// Package assembly 定义编译期模块目录与候选代的启用选择。
package assembly

import (
	"fmt"
	"regexp"
	"slices"
)

// ID 是稳定的模块标识，来自受控构建清单。
type ID string

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

// ValidID 判断模块名是否可作为配置键与装配标识使用。
func ValidID(id ID) bool { return idPattern.MatchString(string(id)) }

// Module 是编译入产品的模块和它拥有的声明式入口，常驻编译目录。
type Module struct {
	ID             ID
	Required       bool
	DefaultEnabled bool
	DependsOn      []ID
	ScheduleTasks  []string
	MessageRoutes  []string
}

// Catalog 保存构建期选择的不可变目录。
type Catalog struct {
	modules []Module
	byID    map[ID]Module
}

// NewCatalog 验证模块、依赖和后台入口的全局归属。
func NewCatalog(modules []Module) (Catalog, error) {
	catalog := Catalog{modules: make([]Module, 0, len(modules)), byID: make(map[ID]Module, len(modules))}
	taskOwners := make(map[string]ID)
	routeOwners := make(map[string]ID)
	for _, item := range modules {
		if !ValidID(item.ID) {
			return Catalog{}, fmt.Errorf("invalid extension id %q", item.ID)
		}
		if _, exists := catalog.byID[item.ID]; exists {
			return Catalog{}, fmt.Errorf("extension %q is compiled more than once", item.ID)
		}
		if item.Required && !item.DefaultEnabled {
			return Catalog{}, fmt.Errorf("required extension %q must default to enabled", item.ID)
		}
		if err := addOwners(taskOwners, item.ID, "schedule task", item.ScheduleTasks); err != nil {
			return Catalog{}, err
		}
		if err := addOwners(routeOwners, item.ID, "messaging route", item.MessageRoutes); err != nil {
			return Catalog{}, err
		}
		item = cloneModule(item)
		catalog.byID[item.ID] = item
		catalog.modules = append(catalog.modules, item)
	}
	slices.SortFunc(catalog.modules, func(a, b Module) int {
		switch {
		case a.ID < b.ID:
			return -1
		case a.ID > b.ID:
			return 1
		default:
			return 0
		}
	})
	if err := catalog.validateDependencies(); err != nil {
		return Catalog{}, err
	}
	return catalog, nil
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

func (catalog Catalog) validateDependencies() error {
	pending, done := make(map[ID]bool), make(map[ID]bool)
	var visit func(ID) error
	visit = func(id ID) error {
		if pending[id] {
			return fmt.Errorf("extension dependency cycle at module %q", id)
		}
		if done[id] {
			return nil
		}
		pending[id] = true
		module := catalog.byID[id]
		seen := make(map[ID]bool, len(module.DependsOn))
		for _, dependency := range module.DependsOn {
			provider, known := catalog.byID[dependency]
			if !known {
				return fmt.Errorf("extension %q is missing dependency %q", id, dependency)
			}
			if seen[dependency] {
				return fmt.Errorf("extension %q repeats dependency %q", id, dependency)
			}
			seen[dependency] = true
			if module.DefaultEnabled && !provider.DefaultEnabled {
				return fmt.Errorf("default-enabled extension %q requires default-disabled extension %q", id, dependency)
			}
			if err := visit(dependency); err != nil {
				return fmt.Errorf("extension %q requires %q: %w", id, dependency, err)
			}
		}
		delete(pending, id)
		done[id] = true
		return nil
	}
	for _, item := range catalog.modules {
		if err := visit(item.ID); err != nil {
			return err
		}
	}
	return nil
}

// Modules 返回按 ID 排序的私有目录副本。
func (catalog Catalog) Modules() []Module {
	result := make([]Module, 0, len(catalog.modules))
	for _, item := range catalog.modules {
		result = append(result, cloneModule(item))
	}
	return result
}

// Lookup 返回编译目录中指定模块的私有副本。
func (catalog Catalog) Lookup(id ID) (Module, bool) {
	item, exists := catalog.byID[id]
	return cloneModule(item), exists
}

// All 选择全部已编译模块，供无部署配置的构建期工具使用。
func (catalog Catalog) All() Selection {
	return catalog.selectModules(func(Module) bool { return true })
}

func (catalog Catalog) selectModules(enabled func(Module) bool) Selection {
	result := Selection{active: make(map[ID]bool, len(catalog.modules))}
	for _, item := range catalog.modules {
		if enabled(item) {
			result.active[item.ID] = true
			result.ids = append(result.ids, item.ID)
		}
	}
	return result
}

func cloneModule(module Module) Module {
	module.DependsOn = slices.Clone(module.DependsOn)
	module.ScheduleTasks = slices.Clone(module.ScheduleTasks)
	module.MessageRoutes = slices.Clone(module.MessageRoutes)
	return module
}

// Selection 是单次调用或候选代持有的不可变启用集合。
type Selection struct {
	active map[ID]bool
	ids    []ID
}

// Enabled 确认模块属于当前选择；未知模块不会被启用。
func (selection Selection) Enabled(id ID) bool { return selection.active[id] }

// IDs 返回按 ID 排序的启用模块。
func (selection Selection) IDs() []ID { return slices.Clone(selection.ids) }

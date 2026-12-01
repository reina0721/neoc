// Package extension 定义进程内扩展的不可变编译目录和启用选择。
package extension

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
)

// ID 是稳定的模块标识，由产品在编译期声明。
type ID string

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

// ValidID 判断模块名是否可作为配置键与装配标识使用。
func ValidID(id ID) bool { return idPattern.MatchString(string(id)) }

// Module 是编译入产品的模块的身份、默认启用策略和必需依赖。
type Module struct {
	ID             ID
	Required       bool
	DefaultEnabled bool
	DependsOn      []ID
}

// Catalog 保存构建期选择的不可变目录。
type Catalog struct {
	modules []Module
	byID    map[ID]Module
}

// NewCatalog 验证身份唯一性、预设与依赖关系，并复制全部声明。
func NewCatalog(modules []Module) (Catalog, error) {
	catalog := Catalog{modules: make([]Module, 0, len(modules)), byID: make(map[ID]Module, len(modules))}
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
		item = cloneModule(item)
		catalog.byID[item.ID] = item
		catalog.modules = append(catalog.modules, item)
	}
	slices.SortFunc(catalog.modules, func(a, b Module) int {
		return cmp.Compare(a.ID, b.ID)
	})
	if err := catalog.validateDependencies(); err != nil {
		return Catalog{}, err
	}
	return catalog, nil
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

// RejectionReason 区分未编译、必备和依赖未启用三类选择错误。
type RejectionReason string

const (
	// UnknownExtension 表示覆盖项指向未编译的模块。
	UnknownExtension RejectionReason = "unknown_extension"
	// RequiredExtension 表示调用方尝试关闭必备模块。
	RequiredExtension RejectionReason = "required_extension"
	// MissingDependency 表示选中的模块缺少已启用的依赖。
	MissingDependency RejectionReason = "disabled_dependency"
)

// SelectionError 的 Module 和 Dependency 只包含已编译的标识，便于安全地报告配置错误。
type SelectionError struct {
	Reason     RejectionReason
	Module     ID
	Dependency ID
}

func (e *SelectionError) Error() string {
	switch e.Reason {
	case RequiredExtension:
		return fmt.Sprintf("cannot disable required extension %q", e.Module)
	case MissingDependency:
		return fmt.Sprintf("extension %q requires enabled extension %q", e.Module, e.Dependency)
	default:
		return string(e.Reason)
	}
}

// Resolve 将给定覆盖应用到编译期默认值。nil 表示采用默认值；未知 ID、关闭必备模块或缺少依赖均拒绝整个选集。
func (catalog Catalog) Resolve(overrides map[ID]bool) (Selection, error) {
	for id := range overrides {
		if _, known := catalog.byID[id]; !known {
			return Selection{}, &SelectionError{Reason: UnknownExtension}
		}
	}
	for _, item := range catalog.modules {
		if enabled, exists := overrides[item.ID]; exists && !enabled && item.Required {
			return Selection{}, &SelectionError{Reason: RequiredExtension, Module: item.ID}
		}
	}
	selection := catalog.selectModules(func(item Module) bool {
		if enabled, exists := overrides[item.ID]; exists {
			return enabled
		}
		return item.DefaultEnabled
	})
	for _, id := range selection.ids {
		for _, dependency := range catalog.byID[id].DependsOn {
			if !selection.Enabled(dependency) {
				return Selection{}, &SelectionError{Reason: MissingDependency, Module: id, Dependency: dependency}
			}
		}
	}
	return selection, nil
}

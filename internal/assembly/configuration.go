package assembly

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/reina0721/neoc/internal/kernel/config"
	"github.com/reina0721/neoc/pkg/extension"
)

// ConfigPath 是模块启用配置由装配目录拥有的路径。
const ConfigPath = "extensions"

const enabledField = "enabled"

// RejectionReason 用于报告不含部署配置值的候选拒绝原因。
type RejectionReason = extension.RejectionReason

const (
	// InvalidConfiguration 标记未知字段、非法类型或缺失开关。
	InvalidConfiguration RejectionReason = "invalid_extension_configuration"
	// UnknownExtension 标记配置引用了当前构建缺少的模块。
	UnknownExtension = extension.UnknownExtension
	// RequiredExtension 标记试图关闭产品的必备模块。
	RequiredExtension = extension.RequiredExtension
	// MissingDependency 标记已选模块的依赖未在当前候选启用。
	MissingDependency = extension.MissingDependency
)

// SelectionError 仅公开原因与已编译的模块 ID，供运维诊断安全投影。
type SelectionError struct {
	Reason     RejectionReason
	Module     ID
	Dependency ID
	compiled   string
	cause      error
}

// Error 描述能修复拒绝的配置调整，不回显未知键或部署值。
func (err *SelectionError) Error() string {
	switch err.Reason {
	case InvalidConfiguration:
		if err.Module == "" {
			return fmt.Sprintf("%s: %s must be an object with boolean flags at %s", err.Reason, ConfigPath, enabledPath("<id>"))
		}
		return fmt.Sprintf("%s: %s must be a boolean and %s.%s accepts only the %s field", err.Reason, enabledPath(err.Module), ConfigPath, err.Module, enabledField)
	case UnknownExtension:
		return fmt.Sprintf("%s: use a compiled extension ID under %s (compiled IDs: %s)", err.Reason, ConfigPath, err.compiled)
	case RequiredExtension:
		return fmt.Sprintf("%s: cannot disable required extension %q. Set %s to true", err.Reason, err.Module, enabledPath(err.Module))
	case MissingDependency:
		return fmt.Sprintf("%s: extension %q requires enabled extension %q. Set %s to true", err.Reason, err.Module, err.Dependency, enabledPath(err.Dependency))
	default:
		return string(err.Reason)
	}
}

func enabledPath(id ID) string { return ConfigPath + "." + string(id) + "." + enabledField }

// Unwrap 保留原始解析错误供调用方判断；公开诊断使用已清理的原因与 ID。
func (err *SelectionError) Unwrap() error { return err.cause }

// Configuration 声明配置 owner、编译预设和统一校验。
func (catalog Catalog) Configuration() config.Binding {
	return config.Binding{
		CapabilityID: ConfigPath,
		ConfigPath:   ConfigPath,
		Contract: config.DefaultContractFunc(func(ctx context.Context) (config.Object, config.Control, error) {
			if ctx == nil {
				return nil, config.Continue, fmt.Errorf("extension defaults context is nil")
			}
			if err := ctx.Err(); err != nil {
				return nil, config.Continue, err
			}
			modules := catalog.catalog.Modules()
			object := make(config.Object, 0, len(modules))
			for _, item := range modules {
				object = append(object, config.FieldOf(string(item.ID), config.ObjectValue(config.Object{
					config.FieldOf(enabledField, config.Bool(item.DefaultEnabled)),
				})))
			}
			return object, config.Continue, nil
		}),
		Validate: func(snapshot config.Snapshot) error {
			_, err := catalog.Resolve(snapshot)
			return err
		},
	}
}

// Resolve 基于统一候选中的显式开关与编译预设冻结启用集合。
func (catalog Catalog) Resolve(snapshot config.Snapshot) (Selection, error) {
	root, err := snapshot.Section(ConfigPath)
	if err != nil {
		return Selection{}, &SelectionError{Reason: InvalidConfiguration, cause: err}
	}
	values := root.Data()
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	overrides := make(map[ID]bool, len(values))
	for _, key := range keys {
		id := ID(key)
		_, known := catalog.catalog.Lookup(id)
		if !known {
			modules := catalog.catalog.Modules()
			compiled := make([]string, 0, len(modules))
			for _, item := range modules {
				compiled = append(compiled, string(item.ID))
			}
			return Selection{}, &SelectionError{Reason: UnknownExtension, compiled: strings.Join(compiled, ", ")}
		}
		var value struct {
			Enabled *bool `mapstructure:"enabled"`
		}
		err := root.DecodeSection(key, &value)
		if err != nil || value.Enabled == nil {
			return Selection{}, &SelectionError{Reason: InvalidConfiguration, Module: id, cause: err}
		}
		overrides[id] = *value.Enabled
	}
	selection, err := catalog.catalog.Resolve(overrides)
	var rejected *extension.SelectionError
	if errors.As(err, &rejected) {
		return Selection{}, &SelectionError{Reason: rejected.Reason, Module: rejected.Module, Dependency: rejected.Dependency, cause: err}
	}
	return selection, err
}

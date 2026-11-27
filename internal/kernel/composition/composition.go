// Package composition 显式选择并安装当前进程使用的底层 App 组件。
package composition

import (
	"fmt"

	"github.com/reina0721/neoc/internal/kernel"
	"github.com/reina0721/neoc/internal/kernel/app"
	cacheapp "github.com/reina0721/neoc/internal/kernel/app/cache"
	databaseapp "github.com/reina0721/neoc/internal/kernel/app/database"
	executionapp "github.com/reina0721/neoc/internal/kernel/app/execution"
	storageapp "github.com/reina0721/neoc/internal/kernel/app/storage"
	"github.com/reina0721/neoc/internal/kernel/config"
	pkgclock "github.com/reina0721/neoc/pkg/clock"
	pkgi18n "github.com/reina0721/neoc/pkg/i18n"
	pkgidgen "github.com/reina0721/neoc/pkg/idgen"
	pkglogger "github.com/reina0721/neoc/pkg/logger"
	pkgvalidation "github.com/reina0721/neoc/pkg/validation"
)

// LoggerSelection 表示当前 composition 是否用配置化 App 替换 Kernel 内置 Logger。
type LoggerSelection uint8

const (
	// KernelBuiltinLogger 只使用 Kernel 构造时注入的基线 Logger。
	KernelBuiltinLogger LoggerSelection = iota
	// ConfiguredLoggerReplacement 显式加入配置化 Logger replacement App。
	ConfiguredLoggerReplacement
)

// Options 保存进程装配显式选择的底层能力。
type Options struct {
	Logger      LoggerSelection
	Clock       pkgclock.Clock
	IDGenerator pkgidgen.Generator
	Messages    pkgi18n.Catalog
}

// Capabilities 保存当前进程已经显式选择的稳定能力入口。
type Capabilities struct {
	Logger      pkglogger.Logger
	Clock       pkgclock.Clock
	IDGenerator pkgidgen.Generator
	Validator   pkgvalidation.Validator
	Database    databaseapp.Access
	Cache       cacheapp.Access
	I18n        pkgi18n.Translator
	Storage     storageapp.Access
	Execution   executionapp.Access
}

// InvocationCapabilities 是一次性业务命令借用的能力。
type InvocationCapabilities struct {
	Logger      pkglogger.Logger
	Clock       pkgclock.Clock
	IDGenerator pkgidgen.Generator
	Database    databaseapp.Access
	Execution   executionapp.Access
}

type runtimeScope uint8

const (
	fullRuntime runtimeScope = iota
	invocationRuntime
)

// Compose 在本地完整构造并校验 Plan，最后一次性安装到 Kernel。
func Compose(runtime *kernel.Kernel, options Options) (Capabilities, error) {
	plan, capabilities, err := composePlan(runtime, options, fullRuntime)
	if err != nil {
		return Capabilities{}, err
	}
	if err := installPlan(runtime, plan); err != nil {
		return Capabilities{}, err
	}
	return capabilities, nil
}

// ComposeInvocation 安装一次性业务命令所需的资源，并为协调器保留完整的配置校验契约。
func ComposeInvocation(runtime *kernel.Kernel, options Options, application ...config.Binding) (InvocationCapabilities, *kernel.Coordinator, error) {
	plan, capabilities, err := composePlan(runtime, options, invocationRuntime)
	if err != nil {
		return InvocationCapabilities{}, nil, err
	}
	bindings, err := ConfigurationBindings(application...)
	if err != nil {
		return InvocationCapabilities{}, nil, err
	}
	if err := config.ValidateRegistrations(bindings...); err != nil {
		return InvocationCapabilities{}, nil, fmt.Errorf("validate command configuration bindings: %w", err)
	}
	installed := make(map[string]string)
	for _, binding := range plan.Configurations() {
		installed[binding.CapabilityID] = binding.ConfigPath
	}
	var remaining []config.Binding
	for _, binding := range bindings {
		if installed[binding.CapabilityID] == binding.ConfigPath {
			continue
		}
		remaining = append(remaining, binding)
	}
	if err := installPlan(runtime, plan); err != nil {
		return InvocationCapabilities{}, nil, err
	}
	coordinator, err := kernel.NewCoordinator(runtime, remaining...)
	if err != nil {
		return InvocationCapabilities{}, nil, fmt.Errorf("create command configuration coordinator: %w", err)
	}
	return InvocationCapabilities{
		Logger: capabilities.Logger, Clock: capabilities.Clock, IDGenerator: capabilities.IDGenerator,
		Database: capabilities.Database, Execution: capabilities.Execution,
	}, coordinator, nil
}

func composePlan(runtime *kernel.Kernel, options Options, scope runtimeScope) (app.FrozenPlan, Capabilities, error) {
	if runtime == nil {
		return app.FrozenPlan{}, Capabilities{}, fmt.Errorf("compose runtime is nil")
	}
	plan := app.NewPlan()
	loggerOutput, err := composeBuiltinLogger(plan, runtime.LoggerTarget())
	if err != nil {
		return app.FrozenPlan{}, Capabilities{}, err
	}
	switch options.Logger {
	case KernelBuiltinLogger:
	case ConfiguredLoggerReplacement:
		if err := composeLoggerReplacement(plan, loggerOutput.Binding); err != nil {
			return app.FrozenPlan{}, Capabilities{}, err
		}
	default:
		return app.FrozenPlan{}, Capabilities{}, fmt.Errorf("unsupported logger selection %d", options.Logger)
	}
	clockOutput, err := composeClock(plan, options.Clock)
	if err != nil {
		return app.FrozenPlan{}, Capabilities{}, err
	}
	idOutput, err := composeIDGenerator(plan, options.IDGenerator)
	if err != nil {
		return app.FrozenPlan{}, Capabilities{}, err
	}
	logger := loggerOutput.Output.Logger()
	resources, err := DefineResources(logger, options.Messages)
	if err != nil {
		return app.FrozenPlan{}, Capabilities{}, err
	}
	capabilities := Capabilities{Logger: logger, Clock: clockOutput.Output, IDGenerator: idOutput.Output}
	if scope == fullRuntime {
		validator, err := composeValidator(plan)
		if err != nil {
			return app.FrozenPlan{}, Capabilities{}, err
		}
		capabilities.Validator = validator.Output
	}
	capabilities.Database, err = addResource(plan, resources.Database)
	if err != nil {
		return app.FrozenPlan{}, Capabilities{}, err
	}
	if scope == fullRuntime {
		capabilities.Cache, err = addResource(plan, resources.Cache)
		if err != nil {
			return app.FrozenPlan{}, Capabilities{}, err
		}
		capabilities.I18n, err = addResource(plan, resources.I18n)
		if err != nil {
			return app.FrozenPlan{}, Capabilities{}, err
		}
		capabilities.Storage, err = addResource(plan, resources.Storage)
		if err != nil {
			return app.FrozenPlan{}, Capabilities{}, err
		}
	}
	capabilities.Execution, err = addResource(plan, resources.Execution)
	if err != nil {
		return app.FrozenPlan{}, Capabilities{}, err
	}
	frozen, err := plan.Freeze()
	if err != nil {
		return app.FrozenPlan{}, Capabilities{}, fmt.Errorf("freeze component plan: %w", err)
	}
	return frozen, capabilities, nil
}

func installPlan(runtime *kernel.Kernel, plan app.FrozenPlan) error {
	if err := runtime.Install(plan); err != nil {
		return fmt.Errorf("install component plan: %w", err)
	}
	return nil
}

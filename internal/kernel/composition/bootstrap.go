package composition

import (
	"fmt"

	"github.com/reina0721/neoc/internal/kernel/app"
	loggerapp "github.com/reina0721/neoc/internal/kernel/app/logger"
	messagingapp "github.com/reina0721/neoc/internal/kernel/app/messaging"
	scheduleapp "github.com/reina0721/neoc/internal/kernel/app/schedule"
	kernelcli "github.com/reina0721/neoc/internal/kernel/cli"
	"github.com/reina0721/neoc/internal/kernel/config"
	pkgcli "github.com/reina0721/neoc/pkg/cli"
)

// Bootstrap 保存 one-shot 启动命令所需的最小装配结果。
type Bootstrap struct {
	Configuration config.DefaultManager
	CLI           pkgcli.App
}

// BootstrapOptions 显式接收 application-owned 配置节和启动前命令契约。
// 构造这些契约不得创建 Kernel、资源、listener 或 goroutine。
type BootstrapOptions struct {
	Configuration     []config.Binding
	Commands          []kernelcli.Contract
	DefaultConfigPath string
}

// ComposeBootstrap 只构造配置节契约、默认配置管理器和命令树。
// 它不会创建 Kernel、稳定能力 facade、资源连接、listener 或 goroutine。
func ComposeBootstrap(cfg pkgcli.Config, options BootstrapOptions) (Bootstrap, error) {
	bindings, err := ConfigurationBindings(options.Configuration...)
	if err != nil {
		return Bootstrap{}, err
	}
	manager, err := config.NewDefaultManager(bindings...)
	if err != nil {
		return Bootstrap{}, fmt.Errorf("compose bootstrap configuration: %w", err)
	}
	defaultConfigPath := options.DefaultConfigPath
	if defaultConfigPath == "" {
		defaultConfigPath = kernelcli.DefaultConfigPath
	}
	contracts := make([]kernelcli.Contract, 0, len(options.Commands)+1)
	contracts = append(contracts, kernelcli.ConfigCommands(manager, defaultConfigPath))
	contracts = append(contracts, options.Commands...)
	command, err := kernelcli.NewApp(cfg, contracts...)
	if err != nil {
		return Bootstrap{}, fmt.Errorf("compose bootstrap CLI: %w", err)
	}
	return Bootstrap{Configuration: manager, CLI: command}, nil
}

// ConfigurationBindings 返回当前完整配置文件的底层与 application-owned 契约。
// 本函数只构造校验元数据，不创建资源、listener 或 goroutine。
func ConfigurationBindings(application ...config.Binding) ([]config.Binding, error) {
	bindings := make([]config.Binding, 0, 8+len(application))
	loggerDefinition, err := loggerapp.Replacement()
	if err != nil {
		return nil, fmt.Errorf("define bootstrap logger configuration: %w", err)
	}
	loggerBinding, ok := app.ReplacementConfiguration(loggerDefinition)
	if !ok {
		return nil, fmt.Errorf("bootstrap logger configuration is missing")
	}
	bindings = append(bindings, loggerBinding)

	bindings, err = appendResourceConfigurations(bindings)
	if err != nil {
		return nil, err
	}
	bindings = append(bindings, scheduleapp.Configuration(), messagingapp.Configuration(), HTTPConfiguration())
	bindings = append(bindings, application...)
	return bindings, nil
}

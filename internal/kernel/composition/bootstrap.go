package composition

import (
	"fmt"

	cacheapp "github.com/reina0721/neoc/internal/kernel/app/cache"
	databaseapp "github.com/reina0721/neoc/internal/kernel/app/database"
	executionapp "github.com/reina0721/neoc/internal/kernel/app/execution"
	i18napp "github.com/reina0721/neoc/internal/kernel/app/i18n"
	loggerapp "github.com/reina0721/neoc/internal/kernel/app/logger"
	messagingapp "github.com/reina0721/neoc/internal/kernel/app/messaging"
	scheduleapp "github.com/reina0721/neoc/internal/kernel/app/schedule"
	storageapp "github.com/reina0721/neoc/internal/kernel/app/storage"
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
// 构造这些契约只需要配置元数据，命令执行时才打开所需资源。
type BootstrapOptions struct {
	Configuration     []config.Binding
	Commands          []kernelcli.Contract
	DefaultConfigPath string
}

// ComposeBootstrap 只构造配置节契约、默认配置管理器和命令树。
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
	var bindings []config.Binding
	for _, configure := range []func() (config.Binding, error){
		loggerapp.Configuration, databaseapp.Configuration, cacheapp.Configuration,
		i18napp.Configuration, storageapp.Configuration, executionapp.Configuration,
	} {
		binding, err := configure()
		if err != nil {
			return nil, fmt.Errorf("compose resource configuration: %w", err)
		}
		bindings = append(bindings, binding)
	}
	bindings = append(bindings, scheduleapp.Configuration(), messagingapp.Configuration(), HTTPConfiguration())
	bindings = append(bindings, application...)
	if err := config.ValidateRegistrations(bindings...); err != nil {
		return nil, err
	}
	return bindings, nil
}

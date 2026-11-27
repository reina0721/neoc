// Package composition 是进程唯一的 application composition root。
package composition

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"

	kernelcli "github.com/rin721/go-scaffold-template/internal/kernel/cli"
	kernelcomposition "github.com/rin721/go-scaffold-template/internal/kernel/composition"
	"github.com/rin721/go-scaffold-template/internal/kernel/logging"
	iamcli "github.com/rin721/go-scaffold-template/internal/module/iam/binding/cli"
	migrationcli "github.com/rin721/go-scaffold-template/internal/module/migration/binding/cli"
	opsmodel "github.com/rin721/go-scaffold-template/internal/module/ops/model"
	"github.com/rin721/go-scaffold-template/pkg/cli"
	"github.com/rin721/go-scaffold-template/pkg/clock"
	pkglogger "github.com/rin721/go-scaffold-template/pkg/logger"
)

const (
	ExitSuccess     = cli.ExitSuccess
	ExitError       = cli.ExitError
	ExitUsage       = cli.ExitUsage
	ExitConfig      = cli.ExitConfig
	ExitInterrupted = cli.ExitInterrupted
	// DefaultConfigPath 是应用入口和 config init 共用的默认配置文件路径。
	DefaultConfigPath = kernelcli.DefaultConfigPath
)

// Config 保存进程组合需要的固定输入，不包含运行期配置值。
type Config struct {
	Name              string
	Description       string
	ConfigPath        string
	EnvironmentPrefix string
	Stdin             io.Reader
	Stdout            io.Writer
	Stderr            io.Writer
	Logging           *logging.Manager
	Clock             clock.Clock
	Build             BuildInfo
}

// EntryConfig 保存进程入口允许提交给 application composition 的固定输入。
type EntryConfig struct {
	Name              string
	Description       string
	ConfigPath        string
	EnvironmentPrefix string
	Stdin             io.Reader
	Stdout            io.Writer
	Stderr            io.Writer
	Build             BuildInfo
}

// BuildInfo 是进程入口提交给 application composition 的构建元数据。
type BuildInfo struct {
	Version   string
	Commit    string
	BuildTime string
	GoVersion string
	Dirty     bool
}

// Application 按参数选择 Bootstrap/Application CLI 或长期 Service 模式。
type Application struct {
	config    Config
	blueprint *applicationBlueprint
}

// Run 从进程入口输入构造基线日志与 Application，并完整释放入口拥有的日志资源。
func Run(ctx context.Context, cfg EntryConfig, args []string) (runErr error) {
	baselineConfig := pkglogger.DefaultConfig()
	baselineConfig.OutputPaths = []string{"stderr"}
	baseline, err := pkglogger.New(&baselineConfig)
	if err != nil {
		return fmt.Errorf("create baseline logger: %w", err)
	}
	defer func() {
		if closeErr := baseline.Close(); closeErr != nil {
			runErr = errors.Join(runErr, fmt.Errorf("close baseline logger: %w", closeErr))
		}
	}()
	manager, err := logging.New(baseline)
	if err != nil {
		return fmt.Errorf("create kernel logging manager: %w", err)
	}
	application, err := New(Config{
		Name: cfg.Name, Description: cfg.Description,
		ConfigPath: cfg.ConfigPath, EnvironmentPrefix: cfg.EnvironmentPrefix,
		Stdin: cfg.Stdin, Stdout: cfg.Stdout, Stderr: cfg.Stderr,
		Logging: manager, Clock: clock.System(), Build: cfg.Build,
	})
	if err != nil {
		return err
	}
	return application.Run(ctx, args)
}

// ExitCode 把应用错误转换为稳定进程退出码。
func ExitCode(err error) int { return cli.GetExitCode(err) }

// New 创建尚未执行的 Application。
func New(cfg Config) (*Application, error) {
	if cfg.Name == "" || cfg.Description == "" {
		return nil, fmt.Errorf("application identity is incomplete")
	}
	if cfg.ConfigPath == "" || cfg.EnvironmentPrefix == "" {
		return nil, fmt.Errorf("application configuration source is incomplete")
	}
	if cfg.Logging == nil {
		return nil, fmt.Errorf("application logging manager is nil")
	}
	if nilDependency(cfg.Clock) {
		return nil, fmt.Errorf("application clock is nil")
	}
	if cfg.Build.Version == "" && cfg.Build.Commit == "" && cfg.Build.BuildTime == "" && cfg.Build.GoVersion == "" {
		cfg.Build = BuildInfo{Version: "dev", Commit: "unknown", BuildTime: "unknown", GoVersion: runtime.Version(), Dirty: true}
	}
	if cfg.Build.Version == "" || cfg.Build.Commit == "" || cfg.Build.BuildTime == "" || cfg.Build.GoVersion == "" {
		return nil, fmt.Errorf("application build information is incomplete")
	}
	blueprint, err := newApplicationBlueprint()
	if err != nil {
		return nil, fmt.Errorf("compose application blueprint: %w", err)
	}
	return &Application{config: cfg, blueprint: blueprint}, nil
}

func (b BuildInfo) opsModel() opsmodel.BuildInfo {
	return opsmodel.BuildInfo{
		Version: b.Version, Commit: b.Commit, BuildTime: b.BuildTime, GoVersion: b.GoVersion, Dirty: b.Dirty,
	}
}

// Run 根据参数选择 CLI 或长期 Service。
func (a *Application) Run(ctx context.Context, args []string) error {
	if ctx == nil {
		return fmt.Errorf("application context is nil")
	}
	if len(args) == 0 {
		if err := a.runService(ctx); err != nil {
			return fmt.Errorf("run application service: %w", err)
		}
		return nil
	}
	commands := make([]kernelcli.Contract, 0, len(a.blueprint.features)+2)
	for _, feature := range a.blueprint.features {
		if feature.command == nil {
			continue
		}
		command, err := feature.command(a)
		if err != nil {
			return fmt.Errorf("compose %s CLI contract: %w", feature.id, err)
		}
		commands = append(commands, command)
	}
	migrationContract, err := migrationcli.New(migrationExecutor{application: a})
	if err != nil {
		return fmt.Errorf("compose migration CLI contract: %w", err)
	}
	iamContract, err := iamcli.New(iamExecutor{application: a})
	if err != nil {
		return fmt.Errorf("compose iam CLI contract: %w", err)
	}
	commands = append(commands, migrationContract, iamContract)
	bootstrap, err := kernelcomposition.ComposeBootstrap(cli.Config{
		Name:                   a.config.Name,
		Description:            a.config.Description,
		Stdin:                  a.config.Stdin,
		Stdout:                 a.config.Stdout,
		Stderr:                 a.config.Stderr,
		DisableInteractiveHome: true,
	}, kernelcomposition.BootstrapOptions{
		Configuration:     applicationOwnedConfigurationBindings(a.blueprint.features),
		Commands:          commands,
		DefaultConfigPath: a.config.ConfigPath,
	})
	if err != nil {
		return fmt.Errorf("compose application bootstrap: %w", err)
	}
	if err := bootstrap.CLI.Run(ctx, args); err != nil {
		return fmt.Errorf("run application CLI: %w", err)
	}
	return nil
}

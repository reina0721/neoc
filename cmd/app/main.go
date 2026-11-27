package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	"github.com/rin721/go-scaffold-template/internal/console"
)

const (
	applicationName        = "go-scaffold-template"
	applicationDescription = "基于 Go 工程底座的 Console 后端与 CLI"
	environmentPrefix      = "APP_"
)

var (
	buildVersion = "dev"
	buildCommit  = "unknown"
	buildTime    = "unknown"
	buildDirty   = "true"
)

func main() {
	os.Exit(runMain(os.Stdin, os.Stdout, os.Stderr, os.Args[1:]))
}

func runMain(stdin io.Reader, stdout, stderr io.Writer, args []string) int {
	if len(args) >= 2 && args[0] == "webui" && args[1] == "generate" {
		return generateWebUIRegistry(stdout, stderr, len(args) > 2 && args[2] == "--check")
	}
	if len(args) == 2 && args[0] == "webui" && args[1] == "build" {
		return runWebUIBuild(stdout, stderr)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return execute(ctx, newProcess(stdin, stdout, stderr), args)
}

func generateWebUIRegistry(stdout, stderr io.Writer, check bool) int {
	if err := console.WriteWebUIRegistryFromCurrentDirectory(check); err != nil {
		_, _ = fmt.Fprintf(stderr, "webui registry: %v\n", err)
		return console.ExitError
	}
	if err := console.WriteWebUIOpenAPISpecFromCurrentDirectory(check); err != nil {
		_, _ = fmt.Fprintf(stderr, "webui contract snapshot: %v\n", err)
		return console.ExitError
	}
	if check {
		_, _ = fmt.Fprintln(stdout, "webui registry and contract snapshot are current")
	}
	return console.ExitSuccess
}

// runWebUIBuild 执行托管前构建脚本（配置缺失时使用默认 node 脚本），
// 脚本与进程上下文共享标准流，失败时保留退出码原因。
func runWebUIBuild(stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := console.RunWebUIBuild(ctx, console.DefaultConfigPath, environmentPrefix, io.MultiWriter(stdout, stderr)); err != nil {
		_, _ = fmt.Fprintf(stderr, "webui build: %v\n", err)
		return console.ExitError
	}
	_, _ = fmt.Fprintln(stdout, "webui build completed")
	return console.ExitSuccess
}

// process 保存应用入口拥有的固定装配参数和标准流。
//
// Kernel、CLI 和业务能力仍由各自包拥有；这里仅选择配置来源、组合清单和运行模式。
type process struct {
	configPath        string
	environmentPrefix string
	stdin             io.Reader
	stdout            io.Writer
	stderr            io.Writer
}

func newProcess(stdin io.Reader, stdout, stderr io.Writer) process {
	return process{
		configPath:        console.DefaultConfigPath,
		environmentPrefix: environmentPrefix,
		stdin:             stdin,
		stdout:            stdout,
		stderr:            stderr,
	}
}

// run 根据参数选择启动前 CLI 或长期服务模式。
//
// 有参数时只执行 CLI，允许在配置文件尚不存在时运行 config init；无参数时才加载
// 文件与环境变量、启动 Kernel，并等待进程信号触发优雅退出。
func (p process) run(ctx context.Context, args []string) error {
	if ctx == nil {
		return fmt.Errorf("application context is nil")
	}
	return console.Run(ctx, console.EntryConfig{
		Name: applicationName, Description: applicationDescription,
		ConfigPath: p.configPath, EnvironmentPrefix: p.environmentPrefix,
		Stdin: p.stdin, Stdout: p.stdout, Stderr: p.stderr,
		Build: console.BuildInfo{Version: buildVersion, Commit: buildCommit, BuildTime: buildTime, GoVersion: runtime.Version(), Dirty: strings.EqualFold(buildDirty, "true")},
	}, args)
}

func execute(ctx context.Context, process process, args []string) int {
	err := process.run(ctx, args)
	if err == nil {
		return console.ExitSuccess
	}
	if _, writeErr := fmt.Fprintf(process.stderr, "%s: %v\n", applicationName, err); writeErr != nil {
		return console.ExitError
	}
	return console.ExitCode(err)
}

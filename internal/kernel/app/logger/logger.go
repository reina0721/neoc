// Package logger 根据配置创建产品可以提交的日志输出。
package logger

import (
	"context"

	"github.com/reina0721/neoc/internal/kernel/app"
	"github.com/reina0721/neoc/internal/kernel/config"
	pkglogger "github.com/reina0721/neoc/pkg/logger"
)

const (
	ID         app.ID = "logger.configured"
	ConfigPath        = "logger"
)

// 应用层默认配置（032 集中声明）：本组件在配置中集中声明日志应用默认值，
// 不再直接复用 pkg/logger 的 DefaultConfig()；需要回退到通用库默认时由组件显式引用。
const (
	defaultEnvironment     = pkglogger.EnvironmentDevelopment
	defaultLevel           = pkglogger.LevelDebug
	defaultOutputPath      = "stdout"
	defaultErrorOutputPath = "stderr"
)

// Config 是 Logger App 的 typed 配置契约。
type Config struct {
	Environment      pkglogger.Environment `mapstructure:"environment"`
	Level            pkglogger.Level       `mapstructure:"level"`
	Encoding         pkglogger.Encoding    `mapstructure:"encoding"`
	OutputPaths      []string              `mapstructure:"outputPaths"`
	ErrorOutputPaths []string              `mapstructure:"errorOutputPaths"`
	AddCaller        *bool                 `mapstructure:"addCaller"`
	AddStacktrace    *bool                 `mapstructure:"addStacktrace"`
}

func decode(snapshot config.Snapshot) (Config, error) {
	cfg := defaultConfig()
	if err := snapshot.DecodeSection(ConfigPath, &cfg); err != nil {
		return Config{}, err
	}
	if _, exists := snapshot.Value(ConfigPath + ".level"); !exists {
		// 缺失 level 继续由 Environment 决定；不能把 development 的默认值
		// 预填后误当成 production 的显式 debug 配置。
		cfg.Level = ""
	}
	packageConfig := cfg.packageConfig()
	if err := pkglogger.ValidateConfig(&packageConfig); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

type defaults struct{}

func (defaults) Defaults(ctx context.Context) (config.Object, config.Control, error) {
	if ctx == nil {
		return nil, config.Continue, app.ErrNilContext
	}
	if err := ctx.Err(); err != nil {
		return nil, config.Continue, err
	}
	cfg := defaultConfig()
	return config.Object{
		config.FieldOf("environment", config.String(string(cfg.Environment))),
		config.FieldOf("level", config.String(string(cfg.Level))),
		config.FieldOf("outputPaths", stringList(cfg.OutputPaths)),
		config.FieldOf("errorOutputPaths", stringList(cfg.ErrorOutputPaths)),
	}, config.Continue, nil
}

func defaultConfig() Config {
	return Config{
		Environment:      defaultEnvironment,
		Level:            defaultLevel,
		OutputPaths:      []string{defaultOutputPath},
		ErrorOutputPaths: []string{defaultErrorOutputPath},
	}
}

func (c Config) packageConfig() pkglogger.Config {
	return pkglogger.Config{
		Environment: c.Environment, Level: c.Level, Encoding: c.Encoding,
		OutputPaths:      append([]string(nil), c.OutputPaths...),
		ErrorOutputPaths: append([]string(nil), c.ErrorOutputPaths...),
		AddCaller:        c.AddCaller, AddStacktrace: c.AddStacktrace,
	}
}

func stringList(values []string) config.Value {
	elements := make([]config.Value, 0, len(values))
	for _, value := range values {
		elements = append(elements, config.String(value))
	}
	return config.List(elements...)
}

var _ config.DefaultContract = defaults{}

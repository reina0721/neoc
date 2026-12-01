// Package i18n 根据产品提供的编译目录和配置快照创建译者。
package i18n

import (
	"context"
	"fmt"

	"github.com/reina0721/neoc/internal/kernel/app"
	"github.com/reina0721/neoc/internal/kernel/config"
	pkgi18n "github.com/reina0721/neoc/pkg/i18n"
)

const (
	ID                     app.ID = "i18n"
	ConfigPath                    = "i18n"
	defaultLanguage               = "zh-CN"
	defaultMissingBehavior        = pkgi18n.MissingBehaviorError
)

// Config 是 I18n App 的 typed 配置契约。
type Config struct {
	DefaultLanguage string                  `mapstructure:"defaultLanguage"`
	MessageFiles    []string                `mapstructure:"messageFiles"`
	MissingBehavior pkgi18n.MissingBehavior `mapstructure:"missingBehavior"`
}

// Configuration 返回 I18n 的配置契约供只读校验和生成默认配置使用。
func Configuration() (config.Binding, error) {
	source, err := app.Configured(ConfigPath, decode, defaults{})
	if err != nil {
		return config.Binding{}, err
	}
	return source.Binding(ID), nil
}

func build(ctx context.Context, cfg Config, catalog pkgi18n.Catalog) (pkgi18n.Translator, error) {
	if ctx == nil {
		return nil, app.ErrNilContext
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	packageConfig := cfg.packageConfig()
	packageConfig.Catalog = catalog
	current, err := pkgi18n.New(&packageConfig)
	if err != nil {
		return nil, fmt.Errorf("create i18n translator: %w", err)
	}
	return current, nil
}

func decode(snapshot config.Snapshot) (Config, error) {
	cfg := defaultConfig()
	if err := snapshot.DecodeSection(ConfigPath, &cfg); err != nil {
		return Config{}, err
	}
	packageConfig := cfg.packageConfig()
	if err := pkgi18n.ValidateConfig(&packageConfig); err != nil {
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
		config.FieldOf("defaultLanguage", config.String(cfg.DefaultLanguage)),
		config.FieldOf("messageFiles", stringList(cfg.MessageFiles)),
		config.FieldOf("missingBehavior", config.String(string(cfg.MissingBehavior))),
	}, config.Continue, nil
}

// defaultConfig 返回本组件集中声明的应用默认配置。
func defaultConfig() Config {
	return Config{
		DefaultLanguage: defaultLanguage,
		MessageFiles:    []string{},
		MissingBehavior: defaultMissingBehavior,
	}
}

func (c Config) packageConfig() pkgi18n.Config {
	return pkgi18n.Config{
		DefaultLanguage: c.DefaultLanguage,
		MessageFiles:    append([]string(nil), c.MessageFiles...),
		MissingBehavior: c.MissingBehavior,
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

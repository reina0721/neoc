// Package i18n 定义由 Kernel 治理的 I18n App 组件。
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

type translator struct {
	delegate app.Lease[pkgi18n.Translator]
}

// Definition 返回使用启动期消息目录的 I18n 组件声明。
func Definition(catalog pkgi18n.Catalog) (app.Definition[pkgi18n.Translator], error) {
	source, err := configurationSource()
	if err != nil {
		return app.Definition[pkgi18n.Translator]{}, err
	}
	return app.ManagedConfigured(
		ID,
		source,
		app.FixedDependencies(catalog),
		build,
		app.Leased(newTranslator),
		app.KernelInstanceSwap,
	)
}

// Configuration 返回 I18n 的配置契约供只读校验和生成默认配置使用。
func Configuration() (config.Binding, error) {
	source, err := configurationSource()
	if err != nil {
		return config.Binding{}, err
	}
	return source.Binding(ID), nil
}

func configurationSource() (app.ConfiguredSource[Config], error) {
	return app.Configured(ConfigPath, decode, defaults{})
}

func newTranslator(delegate app.Lease[pkgi18n.Translator]) (pkgi18n.Translator, error) {
	if delegate == nil {
		return nil, fmt.Errorf("i18n lease is nil")
	}
	return &translator{delegate: delegate}, nil
}

func (t *translator) Translate(language string, message pkgi18n.Message) (string, error) {
	var text string
	err := t.delegate.Use(context.Background(), func(current pkgi18n.Translator) error {
		if current == nil {
			return fmt.Errorf("i18n translator instance is nil")
		}
		var err error
		text, err = current.Translate(language, message)
		return err
	})
	return text, err
}

func (t *translator) MustTranslate(language string, message pkgi18n.Message) string {
	text, err := t.Translate(language, message)
	if err != nil {
		panic(err)
	}
	return text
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

var _ pkgi18n.Translator = (*translator)(nil)
var _ config.DefaultContract = defaults{}

// Package database 根据配置打开数据库并通过借用接口提供连接池访问。
package database

import (
	"context"
	"fmt"
	"time"

	"github.com/reina0721/neoc/internal/kernel/app"
	"github.com/reina0721/neoc/internal/kernel/config"
	pkgdatabase "github.com/reina0721/neoc/pkg/database"
)

const (
	ID         app.ID = "database"
	ConfigPath        = "database"
)

// 应用层默认配置（032 集中声明）：本组件集中声明数据库应用默认值，不直接复用
// pkg/database 的 DefaultConfig()；需要回退到通用库默认时由组件显式引用其常量。
const (
	defaultDriver          = pkgdatabase.DriverSQLite
	defaultDSN             = ".data/app.db"
	defaultMaxOpenConns    = 25
	defaultMaxIdleConns    = 5
	defaultConnMaxLifetime = 30 * time.Minute
	defaultConnMaxIdleTime = 5 * time.Minute
	defaultPingTimeout     = 5 * time.Second
)

// Client 是调用方在租约内使用的数据库能力，不包含共享连接池关闭权。
type Client interface {
	pkgdatabase.Client
}

// Access 是调用方接收的稳定数据库租约入口。
type Access interface {
	Ping(context.Context) error
	Use(context.Context, func(Client) error) error
	WithinTx(context.Context, func(context.Context, Client, pkgdatabase.Tx) error) error
}

// Config 是 Database App 的 typed 配置契约。
type Config struct {
	Driver      pkgdatabase.Driver `mapstructure:"driver"`
	DSN         string             `mapstructure:"dsn"`
	Pool        PoolConfig         `mapstructure:"pool"`
	PingTimeout time.Duration      `mapstructure:"pingTimeout"`
}

// PoolConfig 描述数据库连接池边界。
type PoolConfig struct {
	MaxOpenConns    int           `mapstructure:"maxOpenConns"`
	MaxIdleConns    int           `mapstructure:"maxIdleConns"`
	ConnMaxLifetime time.Duration `mapstructure:"connMaxLifetime"`
	ConnMaxIdleTime time.Duration `mapstructure:"connMaxIdleTime"`
}

// Configuration 返回 Database 的配置契约供只读校验和生成默认配置使用。
func Configuration() (config.Binding, error) {
	source, err := app.Configured(ConfigPath, Decode, defaults{})
	if err != nil {
		return config.Binding{}, err
	}
	return source.Binding(ID), nil
}

type access struct {
	delegate app.Lease[pkgdatabase.Resource]
}

// Ping 在当前资源租约内执行就绪检查，不向调用方暴露连接池所有权。
func (a *access) Ping(ctx context.Context) error {
	if ctx == nil {
		return pkgdatabase.ErrNilContext
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return a.delegate.Use(ctx, func(resource pkgdatabase.Resource) error {
		if resource == nil {
			return pkgdatabase.ErrClientUnavailable
		}
		return resource.Ping(ctx)
	})
}

func (a *access) Use(ctx context.Context, use func(Client) error) error {
	if use == nil {
		return pkgdatabase.ErrNilClientFunc
	}
	return a.delegate.Use(ctx, func(client pkgdatabase.Resource) error {
		if client == nil {
			return fmt.Errorf("database instance is nil")
		}
		return pkgdatabase.Borrow(ctx, client.Client(), func(borrowed pkgdatabase.Client) error {
			return use(borrowed)
		})
	})
}

func (a *access) WithinTx(ctx context.Context, use func(context.Context, Client, pkgdatabase.Tx) error) error {
	if use == nil {
		return pkgdatabase.ErrNilTransactionFunc
	}
	return a.Use(ctx, func(client Client) error {
		return client.WithinTx(ctx, func(txCtx context.Context, tx pkgdatabase.Tx) error {
			return use(txCtx, client, tx)
		})
	})
}

// Decode 从完整配置快照读取 Database App 的项目自有配置。
func Decode(snapshot config.Snapshot) (Config, error) {
	cfg := defaultConfig()
	if err := snapshot.DecodeSection(ConfigPath, &cfg); err != nil {
		return Config{}, err
	}
	packageConfig := cfg.PackageConfig()
	if err := pkgdatabase.ValidateConfig(&packageConfig); err != nil {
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
	maxOpen, err := config.Number(fmt.Sprint(cfg.Pool.MaxOpenConns))
	if err != nil {
		return nil, config.Continue, err
	}
	maxIdle, err := config.Number(fmt.Sprint(cfg.Pool.MaxIdleConns))
	if err != nil {
		return nil, config.Continue, err
	}
	return config.Object{
		config.FieldOf("driver", config.String(string(cfg.Driver))),
		config.FieldOf("dsn", config.String(cfg.DSN)),
		config.FieldOf("pool", config.ObjectValue(config.Object{
			config.FieldOf("maxOpenConns", maxOpen),
			config.FieldOf("maxIdleConns", maxIdle),
			config.FieldOf("connMaxLifetime", config.Duration(cfg.Pool.ConnMaxLifetime)),
			config.FieldOf("connMaxIdleTime", config.Duration(cfg.Pool.ConnMaxIdleTime)),
		})),
		config.FieldOf("pingTimeout", config.Duration(cfg.PingTimeout)),
	}, config.Continue, nil
}

func defaultConfig() Config {
	return Config{
		Driver: defaultDriver,
		DSN:    defaultDSN,
		Pool: PoolConfig{
			MaxOpenConns:    defaultMaxOpenConns,
			MaxIdleConns:    defaultMaxIdleConns,
			ConnMaxLifetime: defaultConnMaxLifetime,
			ConnMaxIdleTime: defaultConnMaxIdleTime,
		},
		PingTimeout: defaultPingTimeout,
	}
}

// PackageConfig 返回跨模块 Adapter 可使用的稳定数据库配置副本。
func (c Config) PackageConfig() pkgdatabase.Config {
	return pkgdatabase.Config{
		Driver: c.Driver, DSN: c.DSN,
		Pool: pkgdatabase.PoolConfig{
			MaxOpenConns: c.Pool.MaxOpenConns, MaxIdleConns: c.Pool.MaxIdleConns,
			ConnMaxLifetime: c.Pool.ConnMaxLifetime, ConnMaxIdleTime: c.Pool.ConnMaxIdleTime,
		}, PingTimeout: c.PingTimeout,
	}
}

var _ Access = (*access)(nil)
var _ config.DefaultContract = defaults{}

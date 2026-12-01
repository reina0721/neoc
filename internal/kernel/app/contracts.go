// Package app 定义资源配置与借用契约。
package app

import (
	"context"
	"fmt"
	"reflect"

	"github.com/reina0721/neoc/internal/kernel/config"
)

// ID 是一个底层组件角色在当前进程中的稳定标识。
type ID string

// Decoder 从完整配置快照解码并校验组件自己的 typed 配置。
// Decoder 不得打开资源或启动 goroutine。
type Decoder[C any] func(config.Snapshot) (C, error)

// ConfiguredSource 描述一个有运行期配置的构造源。
type ConfiguredSource[C any] struct {
	path     string
	decode   Decoder[C]
	defaults config.DefaultContract
}

// Binding 投影由 Configured 构造的配置源，不装配组件或运行其生命周期。
func (s ConfiguredSource[C]) Binding(id ID) config.Binding {
	return config.Binding{
		CapabilityID: string(id),
		ConfigPath:   s.path,
		Contract:     s.defaults,
		Validate: func(snapshot config.Snapshot) error {
			_, err := s.decode(snapshot)
			return err
		},
	}
}

// Configured 创建 typed 配置源。defaults 可以为 nil，表示不生成默认配置段。
func Configured[C any](path string, decode Decoder[C], defaults config.DefaultContract) (ConfiguredSource[C], error) {
	if path == "" {
		return ConfiguredSource[C]{}, fmt.Errorf("component config path is required")
	}
	if decode == nil {
		return ConfiguredSource[C]{}, fmt.Errorf("component config decoder is nil")
	}
	if isNil(defaults) {
		defaults = nil
	}
	return ConfiguredSource[C]{path: path, decode: decode, defaults: defaults}, nil
}

// Lease 是 app 组件用来收敛稳定租约输出的最小入口。
// 具体组件必须把 I 继续收窄为不含关闭权的项目接口。
type Lease[I any] interface {
	Use(context.Context, func(I) error) error
}

func isNil(value any) bool {
	if value == nil {
		return true
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}

// Package consolebinding 把模块完成品接入 Console 的候选代。
package consolebinding

import (
	"github.com/reina0721/neoc/internal/console/extensionapi"
	"github.com/reina0721/neoc/internal/console/modules/ops"
)

// AssemblyInput 是产品完成局部装配后可交给接线阶段的模块值。
type AssemblyInput = ops.Module

// NewRuntime 返回宿主统一安装的本模块贡献。
func NewRuntime(ops AssemblyInput) (extensionapi.Runtime, error) {
	return extensionapi.Runtime{
		Contribution: ops.Contribution,
	}, nil
}

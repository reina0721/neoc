// Package consolebinding 把模块完成品接入 Console 的候选代。
package consolebinding

import (
	"github.com/reina0721/neoc/internal/console/extensionapi"
	"github.com/reina0721/neoc/internal/console/modules/navigation"
	modulehttp "github.com/reina0721/neoc/internal/console/modules/navigation/binding/http"
)

// AssemblyInput 是产品完成局部装配后可交给接线阶段的模块值。
type AssemblyInput = navigation.HTTPModule

// NewRuntime 返回宿主统一安装的本模块贡献。
func NewRuntime(navigation AssemblyInput, mutationGuard extensionapi.HTTPMutationGuard) (extensionapi.Runtime, error) {
	return extensionapi.Runtime{
		Contribution: navigation.Contribution,
		HTTP:         modulehttp.HumaRegistration(navigation.Operations, mutationGuard),
	}, nil
}

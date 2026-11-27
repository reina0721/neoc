// Package consolebinding 把模块完成品接入 Console 的候选代。
package consolebinding

import (
	"github.com/reina0721/neoc/internal/console/extensionapi"
	"github.com/reina0721/neoc/internal/console/modules/organization"
	modulehttp "github.com/reina0721/neoc/internal/console/modules/organization/binding/http"
)

// AssemblyInput 是产品完成局部装配后可交给接线阶段的模块值。
type AssemblyInput = organization.HTTPModule

// NewRuntime 返回宿主统一安装的本模块贡献。
func NewRuntime(organization AssemblyInput, mutationGuard extensionapi.HTTPMutationGuard) (extensionapi.Runtime, error) {
	return extensionapi.Runtime{
		Contribution: organization.Contribution,
		HTTP:         modulehttp.HumaRegistration(organization.Operations, mutationGuard),
	}, nil
}

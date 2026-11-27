package permissionbinding

import "github.com/reina0721/neoc/internal/permission"

// Definitions 提供隔离消费方的报表权限，扩展只声明它实际使用的入口。
func Definitions() []permission.Definition {
	return []permission.Definition{{
		Key: "reports:inspect", OwnerModuleID: "reports",
		DescriptionMessageID: "permission.reports.inspect", Risk: permission.RiskStandard,
	}}
}

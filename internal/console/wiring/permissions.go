package wiring

import (
	"github.com/reina0721/neoc/internal/console/modules"
	"github.com/reina0721/neoc/internal/permission"
)

// PermissionRegistration 保留声明来源，供组合根核对权限归属及开发授权。
type PermissionRegistration struct {
	Owner             module.ID
	Definitions       []permission.Definition
	DevelopmentGrants []string
}

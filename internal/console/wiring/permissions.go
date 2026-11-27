package wiring

import (
	"github.com/rin721/go-scaffold-template/internal/console/modules"
	"github.com/rin721/go-scaffold-template/internal/permission"
)

// PermissionRegistration 保留声明来源，供组合根核对权限归属及开发授权。
type PermissionRegistration struct {
	Owner             module.ID
	Definitions       []permission.Definition
	DevelopmentGrants []string
}

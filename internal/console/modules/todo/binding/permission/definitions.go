// Package permission 声明 Todo 模块拥有的权限完成品。
package permission

import (
	"github.com/rin721/go-scaffold-template/internal/console/modules/todo/model"
	permissioncatalog "github.com/rin721/go-scaffold-template/internal/permission"
)

const (
	// Read 授权读取 Todo。
	Read = "todos:read"
	// Write 授权修改 Todo。
	Write = "todos:write"
)

// Definitions 返回 Todo 当前真实 operation 使用的精确权限定义。
func Definitions() []permissioncatalog.Definition {
	return []permissioncatalog.Definition{
		{Key: Read, OwnerModuleID: model.ModuleID, DescriptionMessageID: "permission.todo.read", Risk: permissioncatalog.RiskStandard},
		{Key: Write, OwnerModuleID: model.ModuleID, DescriptionMessageID: "permission.todo.write", Risk: permissioncatalog.RiskElevated},
	}
}

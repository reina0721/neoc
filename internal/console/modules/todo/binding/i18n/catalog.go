// Package i18nbinding 提供 Todo 的内嵌消息。
package i18nbinding

import (
	"embed"

	"github.com/rin721/go-scaffold-template/internal/console/modules/todo/model"
	"github.com/rin721/go-scaffold-template/pkg/i18n"
)

//go:embed locales/messages.*
var messages embed.FS

// Messages 返回 Todo 拥有的语言资源。
func Messages() i18n.Source {
	return i18n.Source{Owner: model.ModuleID, Files: messages}
}

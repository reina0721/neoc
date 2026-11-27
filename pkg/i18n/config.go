package i18n

import (
	"io/fs"

	"golang.org/x/text/language"
)

// MissingBehavior 表示翻译资源缺失时的处理策略。
type MissingBehavior string

const (
	// MissingBehaviorError 表示缺失翻译时返回错误。
	MissingBehaviorError MissingBehavior = missingBehaviorErrorValue
	// MissingBehaviorUseID 表示缺失翻译时返回消息 ID。
	MissingBehaviorUseID MissingBehavior = missingBehaviorUseIDValue
)

// Config 定义 Translator 构造参数。
type Config struct {
	DefaultLanguage string
	// Catalog 是随程序发布的只读消息目录，外部文件可覆盖其中的同语言消息。
	Catalog Catalog
	// MessageFiles 按顺序加载。MessageFS 为空时，路径由操作系统解析。
	MessageFiles    []string
	MessageFS       fs.FS
	MissingBehavior MissingBehavior
}

type resolvedConfig struct {
	DefaultLanguage language.Tag
	Catalog         Catalog
	MessageFiles    []string
	MessageFS       fs.FS
	MissingBehavior MissingBehavior
}

package i18n

import (
	"fmt"
	"io/fs"
	"path"
	"strings"

	goi18n "github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
)

const (
	messageDirectory  = "locales"
	messageFilePrefix = "messages."
)

// Source 声明一个模块拥有的内嵌消息文件，路径为 locales/messages.<language>.<format>。
type Source struct {
	Owner string
	Files fs.FS
}

// Catalog 保存启动时解析并校验的只读消息，零值表示空目录。
type Catalog struct {
	files []*goi18n.MessageFile
}

// BuildCatalog 按所有者收集内嵌消息，同一语言和消息 ID 在目录中只能出现一次。
func BuildCatalog(sources ...Source) (Catalog, error) {
	parser := newBundle(language.Und)
	type messageKey struct {
		language language.Tag
		id       string
	}
	origins := make(map[messageKey]string)
	owners := make(map[string]struct{})
	var catalog Catalog
	for _, source := range sources {
		if strings.TrimSpace(source.Owner) == "" || source.Files == nil {
			return Catalog{}, fmt.Errorf("i18n source needs an owner and a filesystem")
		}
		if _, exists := owners[source.Owner]; exists {
			return Catalog{}, fmt.Errorf("duplicate i18n source owner %q", source.Owner)
		}
		owners[source.Owner] = struct{}{}
		entries, err := fs.ReadDir(source.Files, messageDirectory)
		if err != nil {
			return Catalog{}, fmt.Errorf("read i18n source %q: %w", source.Owner, err)
		}
		previousCount := len(catalog.files)
		for _, entry := range entries {
			if !strings.HasPrefix(entry.Name(), messageFilePrefix) {
				continue
			}
			file, err := readSourceFile(parser, source.Files, entry.Name())
			if err != nil {
				return Catalog{}, fmt.Errorf("load i18n source %q: %w", source.Owner, err)
			}
			origin := source.Owner + "/" + file.Path
			for _, message := range file.Messages {
				key := messageKey{language: file.Tag, id: message.ID}
				if previous, exists := origins[key]; exists {
					return Catalog{}, fmt.Errorf("duplicate i18n message %q for %s in %s and %s", key.id, key.language, previous, origin)
				}
				origins[key] = origin
			}
			catalog.files = append(catalog.files, file)
		}
		if len(catalog.files) == previousCount {
			return Catalog{}, fmt.Errorf("i18n source %q has no message files", source.Owner)
		}
	}
	return catalog, nil
}

func readSourceFile(parser *goi18n.Bundle, files fs.FS, name string) (*goi18n.MessageFile, error) {
	filePath := path.Join(messageDirectory, name)
	if err := validateMessageFile(filePath); err != nil {
		return nil, err
	}
	languageName := strings.TrimSuffix(strings.TrimPrefix(name, messageFilePrefix), path.Ext(name))
	if _, err := language.Parse(languageName); err != nil {
		return nil, fmt.Errorf("parse language of %q: %w", filePath, err)
	}
	file, err := parser.LoadMessageFileFS(files, filePath)
	if err != nil {
		return nil, err
	}
	for _, message := range file.Messages {
		if strings.TrimSpace(message.ID) == "" || goi18n.NewMessageTemplate(message) == nil {
			return nil, fmt.Errorf("invalid message %q in %q", message.ID, filePath)
		}
	}
	return file, nil
}

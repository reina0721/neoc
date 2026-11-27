package i18n

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestCatalogFreezesMessagesAndAllowsOrderedOverrides(t *testing.T) {
	const chineseFile = "locales/messages.zh-CN.yaml"
	source := fstest.MapFS{
		chineseFile:                {Data: []byte("hello: 你好\nbase-only: 内嵌消息\n")},
		"locales/messages.en.json": {Data: []byte(`{"hello":"Hello"}`)},
	}
	catalog, err := BuildCatalog(Source{Owner: "demo", Files: source})
	if err != nil {
		t.Fatal(err)
	}
	source[chineseFile].Data = []byte("hello: 变更后的源文件\n")
	base, err := New(&Config{Catalog: catalog})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := base.Translate("", Text("hello")); err != nil || got != "你好" {
		t.Fatalf("内嵌消息发生变化，得到 %q 和 %v", got, err)
	}

	overrides, err := New(&Config{
		Catalog: catalog,
		MessageFS: fstest.MapFS{
			"first.zh-CN.yaml":  {Data: []byte("hello: 第一次覆盖\n")},
			"second.zh-CN.yaml": {Data: []byte("hello: 最后一次覆盖\n")},
		},
		MessageFiles: []string{"first.zh-CN.yaml", "second.zh-CN.yaml"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ language, message, want string }{
		{"zh-CN", "hello", "最后一次覆盖"},
		{"zh-CN", "base-only", "内嵌消息"},
		{"en", "hello", "Hello"},
	} {
		if got, err := overrides.Translate(test.language, Text(test.message)); err != nil || got != test.want {
			t.Fatalf("Translate(%q, %q) = %q, %v，期望 %q", test.language, test.message, got, err, test.want)
		}
	}
	if got, err := base.Translate("", Text("hello")); err != nil || got != "你好" {
		t.Fatalf("外部覆盖修改了其他翻译器的目录，得到 %q 和 %v", got, err)
	}
}

func TestCatalogRejectsDuplicateMessages(t *testing.T) {
	files := fstest.MapFS{"locales/messages.zh-CN.yaml": {Data: []byte("hello: 你好\n")}}
	_, err := BuildCatalog(Source{Owner: "first", Files: files}, Source{Owner: "second", Files: files})
	if err == nil || !strings.Contains(err.Error(), `"hello" for zh-CN in first/`) || !strings.Contains(err.Error(), "and second/") {
		t.Fatalf("重复消息的错误应包含消息、语言与两个所有者，得到 %v", err)
	}
}

func TestCatalogRejectsMalformedContributions(t *testing.T) {
	for _, test := range []struct{ filename, content, want string }{
		{"messages.@.yaml", "hello: 你好", "parse language"},
		{"messages.zh-CN.yaml", "]", "load i18n source"},
		{"messages.zh-CN.yaml", "hello: ''", "invalid message"},
		{"note.yaml", "hello: 你好", "has no message files"},
	} {
		t.Run(test.filename, func(t *testing.T) {
			_, err := BuildCatalog(Source{Owner: "demo", Files: fstest.MapFS{
				"locales/" + test.filename: {Data: []byte(test.content)},
			}})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("BuildCatalog() = %v，期望包含 %q", err, test.want)
			}
		})
	}
}

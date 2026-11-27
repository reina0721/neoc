package console

import (
	"testing"

	"github.com/rin721/go-scaffold-template/pkg/i18n"
)

func TestSelectedTodoMessages(t *testing.T) {
	text, err := translateTodoMessage(t)
	if err != nil || text != "Todo 不存在" {
		t.Fatalf("已选择 Todo 的中文翻译 = %q, %v", text, err)
	}
}

func TestOmittedTodoMessages(t *testing.T) {
	text, err := translateTodoMessage(t)
	if err == nil || text != "" {
		t.Fatalf("已摘除 Todo 的消息仍可读取：%q, %v", text, err)
	}
}

func translateTodoMessage(t *testing.T) (string, error) {
	t.Helper()
	t.Chdir(t.TempDir())
	blueprint, err := newApplicationBlueprint()
	if err != nil {
		t.Fatal(err)
	}
	translator, err := i18n.New(&i18n.Config{Catalog: blueprint.messages})
	if err != nil {
		t.Fatal(err)
	}
	return translator.Translate("zh-CN", i18n.Text("todo.error.todo_not_found"))
}

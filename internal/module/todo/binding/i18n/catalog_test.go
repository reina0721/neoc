package i18nbinding

import (
	"testing"

	"github.com/rin721/go-scaffold-template/pkg/i18n"
)

func TestTodoMessagesAreAvailableOutsideSourceDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	catalog, err := i18n.BuildCatalog(Messages())
	if err != nil {
		t.Fatal(err)
	}
	translator, err := i18n.New(&i18n.Config{Catalog: catalog})
	if err != nil {
		t.Fatal(err)
	}
	text, err := translator.Translate("zh-CN", i18n.Text("todo.error.todo_not_found"))
	if err != nil || text != "Todo 不存在" {
		t.Fatalf("Todo 内嵌消息 = %q, %v", text, err)
	}
}

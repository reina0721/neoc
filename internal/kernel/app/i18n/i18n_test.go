package i18n

import (
	"testing"

	"github.com/reina0721/neoc/internal/kernel/config"
	pkgi18n "github.com/reina0721/neoc/pkg/i18n"
)

func TestOpenBindsTranslatorToGenerationConfiguration(t *testing.T) {
	binding, err := Configuration()
	if err != nil || binding.CapabilityID != string(ID) || binding.ConfigPath != ConfigPath {
		t.Fatalf("配置绑定 = %#v, %v", binding, err)
	}
	snapshot, err := config.New(config.MapSource("i18n", map[string]any{"i18n": map[string]any{"missingBehavior": string(pkgi18n.MissingBehaviorUseID)}})).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	useID, err := Open(t.Context(), snapshot, pkgi18n.Catalog{})
	if err != nil {
		t.Fatal(err)
	}
	strict, err := Open(t.Context(), config.Snapshot{}, pkgi18n.Catalog{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strict.Translate("zh-CN", pkgi18n.Text("missing")); err == nil {
		t.Fatal("缺少翻译时预期错误")
	}
	if text, err := useID.Translate("zh-CN", pkgi18n.Text("missing")); err != nil || text != "missing" {
		t.Fatalf("前一代译者 = %q, %v", text, err)
	}
}

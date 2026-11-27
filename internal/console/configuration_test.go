package console

import (
	"slices"
	"strings"
	"testing"

	"github.com/rin721/go-scaffold-template/internal/console/catalog"
	"github.com/rin721/go-scaffold-template/internal/permission"
)

func TestApplicationFeaturesUseProductSelection(t *testing.T) {
	features, err := applicationFeatures(nil)
	if err != nil || len(features) != 0 {
		t.Fatalf("未选择业务模块却得到运行接线 %v，error = %v", features, err)
	}
	if _, err := applicationFeatures([]catalog.Feature{{ID: "missing-runtime"}}); err == nil || !strings.Contains(err.Error(), "missing-runtime") {
		t.Fatalf("所选模块缺少运行工厂时未报告其 ID，error = %v", err)
	}
}

func testApplicationFeatures(t *testing.T) []applicationFeature {
	t.Helper()
	features, err := applicationFeatures(catalog.SelectedFeatures())
	if err != nil {
		t.Fatal(err)
	}
	return features
}

func TestDeclaringFeaturePermissionDoesNotGrantAnonymousAccess(t *testing.T) {
	const key = "example:admin"
	features := []applicationFeature{{permissions: []permission.Definition{{
		Key: key, OwnerModuleID: "example", DescriptionMessageID: "permission.example.admin", Risk: permission.RiskElevated,
	}}}}
	catalog, err := applicationPermissionCatalog(features)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := catalog.Lookup(key); !ok {
		t.Fatal("权限目录未收录模块声明")
	}
	if slices.Contains(developmentGrants(features), key) {
		t.Fatal("权限声明被隐式授予匿名用户")
	}
}

func TestApplicationOwnedConfigurationBindingsAreCompleteAndOrdered(t *testing.T) {
	want := []struct {
		capabilityID string
		configPath   string
	}{
		{capabilityID: "module.auth", configPath: "auth"},
		{capabilityID: "module.iam", configPath: "iam"},
		{capabilityID: "module.migration", configPath: "migration"},
		{capabilityID: "module.todo", configPath: "todo"},
		{capabilityID: "module.ops.management", configPath: "management"},
		{capabilityID: "observability.telemetry", configPath: "observability"},
		{capabilityID: "application.alerting", configPath: "alerting"},
		{capabilityID: "application.webui.hosting", configPath: "webui"},
	}

	bindings := applicationOwnedConfigurationBindings(testApplicationFeatures(t))
	if len(bindings) != len(want) {
		t.Fatalf("bindings = %#v", bindings)
	}
	for index, expected := range want {
		if bindings[index].CapabilityID != expected.capabilityID || bindings[index].ConfigPath != expected.configPath {
			t.Fatalf("binding %d = %#v, want %#v", index, bindings[index], expected)
		}
	}
}

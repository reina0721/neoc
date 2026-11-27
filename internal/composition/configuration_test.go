package composition

import (
	"slices"
	"testing"

	"github.com/rin721/go-scaffold-template/internal/permission"
)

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

	bindings := applicationOwnedConfigurationBindings(applicationFeatures())
	if len(bindings) != len(want) {
		t.Fatalf("bindings = %#v", bindings)
	}
	for index, expected := range want {
		if bindings[index].CapabilityID != expected.capabilityID || bindings[index].ConfigPath != expected.configPath {
			t.Fatalf("binding %d = %#v, want %#v", index, bindings[index], expected)
		}
	}
}

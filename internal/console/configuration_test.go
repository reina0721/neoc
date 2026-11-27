package console

import (
	"slices"
	"testing"

	"github.com/reina0721/neoc/internal/console/wiring"
	"github.com/reina0721/neoc/internal/permission"
)

func TestDeclaredPermissionRequiresExplicitDevelopmentGrant(t *testing.T) {
	const key = "iam:account:read"
	blueprint, err := newApplicationBlueprint()
	if err != nil {
		t.Fatal(err)
	}
	if _, found := blueprint.permissions.Lookup(key); !found {
		t.Fatalf("已选择的 IAM 权限 %s 未进入目录", key)
	}
	if slices.Contains(blueprint.developmentGrants, key) {
		t.Fatalf("IAM 权限 %s 被隐式授予匿名用户", key)
	}
}

func TestExtensionPermissionsRejectIncorrectOwnership(t *testing.T) {
	definition := permission.Definition{Key: "reports:read", OwnerModuleID: "reports", DescriptionMessageID: "permission.reports.read", Risk: permission.RiskStandard}
	for name, registrations := range map[string][]wiring.PermissionRegistration{
		"定义归属不同":         {{Owner: "another", Definitions: []permission.Definition{definition}}},
		"给其他模块的权限授予开发授权": {{Owner: "reports", Definitions: []permission.Definition{definition}}, {Owner: "another", DevelopmentGrants: []string{"reports:read"}}},
		"给未声明的权限授予开发授权":  {{Owner: "reports", DevelopmentGrants: []string{"reports:write"}}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, grants, err := applicationPermissions(registrations); err == nil || len(grants) != 0 {
				t.Fatalf("错误的权限归属未被拒绝：%v，%v", grants, err)
			}
		})
	}
}

func TestApplicationOwnedConfigurationBindingsAreCompleteAndOrdered(t *testing.T) {
	want := []struct {
		capabilityID string
		configPath   string
	}{
		{capabilityID: "module.iam", configPath: "iam"},
		{capabilityID: "module.auth", configPath: "auth"},
		{capabilityID: "module.migration", configPath: "migration"},
		{capabilityID: "module.ops.management", configPath: "management"},
		{capabilityID: "module.todo", configPath: "todo"},
		{capabilityID: "extensions", configPath: "extensions"},
		{capabilityID: "observability.telemetry", configPath: "observability"},
		{capabilityID: "application.alerting", configPath: "alerting"},
		{capabilityID: "application.webui.hosting", configPath: "webui"},
	}

	blueprint, err := newApplicationBlueprint()
	if err != nil {
		t.Fatal(err)
	}
	bindings := blueprint.configurationBindings()
	if len(bindings) != len(want) {
		t.Fatalf("bindings = %#v", bindings)
	}
	for index, expected := range want {
		if bindings[index].CapabilityID != expected.capabilityID || bindings[index].ConfigPath != expected.configPath {
			t.Fatalf("binding %d = %#v, want %#v", index, bindings[index], expected)
		}
	}
}

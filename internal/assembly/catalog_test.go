package assembly

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/neoc/internal/kernel/config"
	"github.com/reina0721/neoc/pkg/extension"
)

func TestCatalogResolveKeepsCompiledOwnershipAndReportsUnsafeSelection(t *testing.T) {
	catalog, err := NewCatalog([]Module{
		{Module: extension.Module{ID: "admin", Required: true, DefaultEnabled: true}},
		{Module: extension.Module{ID: "reports", DefaultEnabled: false}, ScheduleTasks: []string{"reports.scan"}, MessageRoutes: []string{"reports.created"}},
		{Module: extension.Module{ID: "export", DefaultEnabled: false, DependsOn: []ID{"reports"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defaults, err := catalog.Resolve(config.Snapshot{})
	if err != nil || !slices.Equal(defaults.IDs(), []ID{"admin"}) {
		t.Fatalf("默认选择 = %v，错误 %v", defaults.IDs(), err)
	}
	if !slices.Equal(catalog.All().IDs(), []ID{"admin", "export", "reports"}) {
		t.Fatalf("编译全集 = %v", catalog.All().IDs())
	}
	owner, exists := catalog.Lookup("reports")
	if !exists || len(owner.ScheduleTasks) != 1 || len(owner.MessageRoutes) != 1 {
		t.Fatalf("编译期 owner 丢失：%+v，%t", owner, exists)
	}
	owner.ScheduleTasks[0] = "mutated"
	if stored, _ := catalog.Lookup("reports"); stored.ScheduleTasks[0] != "reports.scan" {
		t.Fatal("Lookup 暴露了可修改的目录引用")
	}
	t.Setenv("ASSEMBLY_TEST_EXTENSIONS__REPORTS__ENABLED", "true")
	snapshot, err := config.New(config.EnvSource("ASSEMBLY_TEST_")).Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	withReports, err := catalog.Resolve(snapshot)
	if err != nil || !slices.Equal(withReports.IDs(), []ID{"admin", "reports"}) {
		t.Fatalf("环境变量选择 = %v，错误 %v", withReports.IDs(), err)
	}
	rejections := []struct {
		name   string
		inputs map[string]any
		reason RejectionReason
		module ID
		want   string
	}{
		{"unknown", map[string]any{"sensitive-name": map[string]any{"enabled": true}}, UnknownExtension, "", "compiled IDs: admin, export, reports"},
		{"malformed", map[string]any{"reports": map[string]any{"enabled": "sensitive-value"}}, InvalidConfiguration, "reports", "extensions.reports.enabled must be a boolean"},
		{"unknown field", map[string]any{"reports": map[string]any{"enabled": true, "enableded": true}}, InvalidConfiguration, "reports", "accepts only the enabled field"},
		{"required", map[string]any{"admin": map[string]any{"enabled": false}}, RequiredExtension, "admin", `cannot disable required extension "admin"`},
		{"dependency", map[string]any{"export": map[string]any{"enabled": true}}, MissingDependency, "export", `extension "export" requires enabled extension "reports". Set extensions.reports.enabled to true`},
	}
	for _, test := range rejections {
		t.Run(test.name, func(t *testing.T) {
			snapshot, err := config.New(config.MapSource("test", map[string]any{ConfigPath: test.inputs})).Load(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			err = catalog.Configuration().Validate(snapshot)
			var rejected *SelectionError
			if !errors.As(err, &rejected) || rejected.Reason != test.reason || rejected.Module != test.module ||
				strings.Contains(err.Error(), "sensitive") || !strings.Contains(err.Error(), test.want) || !strings.Contains(err.Error(), string(test.reason)) {
				t.Fatalf("停用拒绝错误不正确或回显配置：%v", err)
			}
		})
	}
}

func TestCatalogValidatesCompiledDependencyAndBindingOwnership(t *testing.T) {
	tests := []struct {
		name    string
		modules []Module
		want    string
	}{
		{"missing", []Module{{Module: extension.Module{ID: "first", DependsOn: []ID{"second"}}}}, "missing dependency"},
		{"cycle", []Module{{Module: extension.Module{ID: "first", DependsOn: []ID{"second"}}}, {Module: extension.Module{ID: "second", DependsOn: []ID{"first"}}}}, "cycle"},
		{"task owner", []Module{{Module: extension.Module{ID: "first"}, ScheduleTasks: []string{"scan"}}, {Module: extension.Module{ID: "second"}, ScheduleTasks: []string{"scan"}}}, "same schedule task"},
		{"route owner", []Module{{Module: extension.Module{ID: "first"}, MessageRoutes: []string{"queue"}}, {Module: extension.Module{ID: "second"}, MessageRoutes: []string{"queue"}}}, "same messaging route"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NewCatalog(test.modules); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("编译期目录值不完整，错误 %v，期望 %q", err, test.want)
			}
		})
	}
}

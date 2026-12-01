package extension_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/reina0721/neoc/pkg/extension"
)

func TestSelectionIsIndependentOfInputsAndOtherResolutions(t *testing.T) {
	modules := []extension.Module{
		{ID: "store", Required: true, DefaultEnabled: true},
		{ID: "report", DependsOn: []extension.ID{"store"}},
		{ID: "export", DependsOn: []extension.ID{"report"}},
	}
	catalog, err := extension.NewCatalog(modules)
	if err != nil {
		t.Fatal(err)
	}
	modules[1].DependsOn[0] = "missing"
	overrides := map[extension.ID]bool{"report": true, "export": true}
	active, err := catalog.Resolve(overrides)
	if err != nil {
		t.Fatal(err)
	}
	overrides["report"] = false
	_, err = catalog.Resolve(overrides)
	var rejected *extension.SelectionError
	if !errors.As(err, &rejected) || rejected.Reason != extension.MissingDependency || rejected.Module != "export" || rejected.Dependency != "report" {
		t.Fatalf("拒绝依赖 = %v", err)
	}
	active.IDs()[0] = "other"
	if !slices.Equal(active.IDs(), []extension.ID{"export", "report", "store"}) {
		t.Fatalf("已提交选集变化：%v", active.IDs())
	}
	defaults, err := catalog.Resolve(nil)
	if err != nil || !slices.Equal(defaults.IDs(), []extension.ID{"store"}) {
		t.Fatalf("编译预设 = %v, %v", defaults.IDs(), err)
	}
	for _, tc := range []struct {
		id      extension.ID
		enabled bool
		reason  extension.RejectionReason
	}{
		{"store", false, extension.RequiredExtension}, {"missing", true, extension.UnknownExtension},
	} {
		_, err := catalog.Resolve(map[extension.ID]bool{tc.id: tc.enabled})
		if !errors.As(err, &rejected) || rejected.Reason != tc.reason {
			t.Fatalf("开关 %q 拒绝 = %v", tc.id, err)
		}
	}
}

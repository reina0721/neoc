package projectlayout

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func testLayout() Layout {
	return Layout{
		SchemaVersion: 1,
		Roots:         Roots{WebUI: "webui", Modules: "internal/console/modules", Tools: ".tools/bin", Release: "dist"},
		WebUI:         WebUILayout{ModuleFacet: "binding/webui/web", Source: "webui/src", PlatformStyles: "webui/src/styles.css", RegistryOutput: "webui/src/generated/webui-registry.ts", SpecOutput: "webui/src/generated/openapi-spec.ts"},
		GeneratedArtifacts: GeneratedArtifacts{
			OpenAPI: "api/openapi.yaml", OperationInventory: "internal/transport/http/api/operation_inventory.gen.go",
			ConsoleWiring: "internal/console/wiring", ConsoleHTTPCatalog: "internal/console/httpcatalog",
		},
	}
}

func TestLoadRejectsUnknownFieldsAndUnsafePaths(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "webui", "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	valid := testLayout()
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(valid.Roots.Modules)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "webui", "src", "styles.css"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(valid)
	if err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(root, "layout.json")
	if err := os.WriteFile(manifest, encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root, manifest); err != nil {
		t.Fatalf("Load(valid) error = %v", err)
	}
	unknown := string(encoded[:len(encoded)-1]) + `,"unexpected":"value"}`
	if err := os.WriteFile(manifest, []byte(unknown), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root, manifest); err == nil {
		t.Fatal("Load(unknown field) error = nil")
	}
	unsafe := valid
	unsafe.Roots.WebUI = "../webui"
	encoded, err = json.Marshal(unsafe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root, manifest); err == nil {
		t.Fatal("Load(unsafe) error = nil")
	}
	overlapping := valid
	overlapping.GeneratedArtifacts.ConsoleWiring = valid.Roots.Modules + "/wiring"
	if err := overlapping.Validate(root); err == nil {
		t.Fatal("生成目录不能位于模块发现目录中")
	}
}

func TestFindRepositoryRootWithBackendOnlyLayout(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	manifest := filepath.Join(root, filepath.FromSlash(DefaultManifestPath))
	if err := os.MkdirAll(filepath.Dir(manifest), 0o755); err != nil {
		t.Fatal(err)
	}
	layout := testLayout()
	encoded, err := json.Marshal(layout)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := FindRepositoryRoot(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("缺少模块根目录时应拒绝加载布局，得到 %v", err)
	}
	modulesRoot := filepath.Join(root, filepath.FromSlash(layout.Roots.Modules))
	if err := os.MkdirAll(modulesRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	found, loaded, err := FindRepositoryRoot(modulesRoot)
	if err != nil || found != root || loaded.GeneratedArtifacts != layout.GeneratedArtifacts {
		t.Fatalf("仅含 Go 源码的布局未能解析，得到 %q、%+v、%v", found, loaded.GeneratedArtifacts, err)
	}
	if err := loaded.ValidateWebUIRoot(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("使用前端资产时应拒绝缺少 WebUI 根目录的布局，得到 %v", err)
	}
}

func TestModuleWebRootUsesDeclaredFacet(t *testing.T) {
	t.Parallel()
	layout := Layout{Roots: Roots{Modules: "src/apps"}, WebUI: WebUILayout{ModuleFacet: "ui/facet"}}
	want := filepath.Join("repo", "src", "apps", "catalog", "ui", "facet")
	want, err := filepath.Abs(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := layout.ModuleWebRoot("repo", "catalog")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(got) != filepath.Clean(want) {
		t.Fatalf("ModuleWebRoot() = %q, want %q", got, want)
	}
}

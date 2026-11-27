package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rin721/go-scaffold-template/internal/projectlayout"
)

func TestParseManifestRejectsInvalidDeclarations(t *testing.T) {
	tests := []struct {
		name    string
		version int
		id      string
		facets  string
		want    string
	}{
		{"未知版本", 2, "sample", `{"permissions":true}`, "unsupported extension manifest version"},
		{"声明与目录不一致", 1, "other", `{"permissions":true}`, "matching its directory"},
		{"非法目录名", 1, "sa_Mple", `{"permissions":true}`, "a valid name"},
		{"未知贡献", 1, "sample", `{"scheduler":true}`, "unknown field"},
		{"HTTP 不接受任意包", 1, "sample", `{"http":"../webui"}`, "unsupported HTTP declaration path"},
		{"选配 HTTP 缺少运行绑定", 1, "sample", `{"http":"binding/http"}`, "must provide a runtime factory"},
		{"未知运行依赖", 1, "sample", `{"runtime":["redis"]}`, "unknown runtime dependency"},
		{"重复运行依赖", 1, "sample", `{"runtime":["clock","clock"]}`, "duplicate runtime dependency"},
		{"没有贡献", 1, "sample", `{}`, "must declare at least one facet"},
		{"没有权限定义就发放开发授权", 1, "sample", `{"developmentGrants":true}`, "must own permissions"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			raw := fmt.Appendf(nil, `{"schemaVersion":%d,"id":%q,"facets":%s}`, test.version, test.id, test.facets)
			_, err := parseManifest("sample", raw)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("parseManifest() = %v, want %q", err, test.want)
			}
		})
	}
}

func TestParseManifestRequiresConsoleOwnedHTTPDeclaration(t *testing.T) {
	content := []byte(`{"schemaVersion":1,"id":"auth","facets":{"permissions":true}}`)
	if _, err := parseManifest("auth", content); err == nil || !strings.Contains(err.Error(), "must declare the HTTP contract") {
		t.Fatalf("parseManifest() = %v, want missing auth HTTP contract", err)
	}
}

func TestReadManifestsRejectsMissingRequiredExtension(t *testing.T) {
	root := t.TempDir()
	for _, id := range requiredExtensions[1:] {
		writeTestManifest(t, root, id, requiredTestFacets(id))
	}
	if _, err := readManifests(root); err == nil || !strings.Contains(err.Error(), "missing required Console extension \"auth\"") {
		t.Fatalf("readManifests() = %v, want missing auth", err)
	}
}

func TestGenerateDetectsMissingAndStaleFilesAndRebuildsFromManifests(t *testing.T) {
	root := t.TempDir()
	const modulePath = "example.com/test-console"
	layout := projectlayout.Layout{Roots: projectlayout.Roots{
		Modules:           "internal/module",
		ConsoleExtensions: "internal/console/extensions",
	}}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module "+modulePath+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	extensions := filepath.Join(root, filepath.FromSlash(layout.Roots.ConsoleExtensions))
	for _, id := range requiredExtensions {
		writeTestManifest(t, extensions, id, requiredTestFacets(id))
	}
	writeTestManifest(t, extensions, "zero", `{"runtime":[]}`)
	writeTestManifest(t, extensions, "ordered", `{"runtime":["clock","snapshot"]}`)
	writeTestManifest(t, extensions, "http-runtime", `{"http":"binding/http","runtime":[]}`)

	const runtimeOutput = "internal/console/extension_runtime.gen.go"
	name := filepath.Join(root, filepath.FromSlash(runtimeOutput))
	if err := generate(root, layout, true); err == nil || !strings.Contains(err.Error(), "extension_runtime.gen.go") {
		t.Fatalf("check missing outputs = %v", err)
	}
	if _, err := os.Stat(name); !os.IsNotExist(err) {
		t.Fatalf("check should leave missing outputs untouched, stat = %v", err)
	}
	if err := generate(root, layout, false); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	code := string(original)
	for _, expected := range []string{
		"ordered_extension.NewRuntime(deps.Clock, deps.Snapshot)",
		"zero_extension.NewRuntime()",
		`"example.com/test-console/internal/console/extensions/ordered"`,
		"runtime extension http-runtime declares HTTP without a runtime registration",
		"runtime extension zero returned an undeclared runtime HTTP registration",
	} {
		if !strings.Contains(code, expected) {
			t.Fatalf("generated runtime is missing %q:\n%s", expected, code)
		}
	}
	if strings.Index(code, "ordered_extension.NewRuntime") >= strings.Index(code, "zero_extension.NewRuntime") {
		t.Fatalf("generated runtime is not ordered by extension id:\n%s", code)
	}

	stale := []byte("package console\n")
	if err := os.WriteFile(name, stale, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := generate(root, layout, true); err == nil || !strings.Contains(err.Error(), "extension_runtime.gen.go") {
		t.Fatalf("check stale output = %v", err)
	}
	contents, err := os.ReadFile(name)
	if err != nil || string(contents) != string(stale) {
		t.Fatalf("check changed stale output to %q: %v", contents, err)
	}
	if err := generate(root, layout, false); err != nil {
		t.Fatal(err)
	}
	contents, err = os.ReadFile(name)
	if err != nil || string(contents) != code {
		t.Fatalf("regeneration changed original output to %q: %v", contents, err)
	}
	if err := generate(root, layout, true); err != nil {
		t.Fatalf("check fresh output: %v", err)
	}
}

func requiredTestFacets(id string) string {
	if rootBindsHTTP(id) {
		return `{"http":"binding/http"}`
	}
	return `{"permissions":true}`
}

func writeTestManifest(t *testing.T, root, id, facets string) {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := fmt.Appendf(nil, `{"schemaVersion":1,"id":%q,"facets":%s}`, id, facets)
	if err := os.WriteFile(filepath.Join(dir, manifestName), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

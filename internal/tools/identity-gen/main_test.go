package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testManifest = `schema_version: 1
display_name: Sample-App
repository: team/sample-app
environment_prefix: SAMPLE_
config_filename: sample.yaml
`

func TestIdentityGenerationRenamesModuleAndDetectsDrift(t *testing.T) {
	root := newFixture(t)
	sourcePath := "internal/tools/example/testdata/sample.go"
	source := `package example
import (
	lib "github.com/example/source/pkg"
	owned "github.com/team/sample-app/partly-renamed"
	_ "github.com/example/source-addon"
)
const sample = "github.com/example/source/pkg"
`
	writeFixture(t, root, sourcePath, source)
	writeFixture(t, root, "pkg/nested/go.mod", "module example.net/independent\n")
	writeFixture(t, root, "pkg/nested/independent.go", source)

	if _, err := run(root, false); err == nil || !strings.Contains(err.Error(), "go.mod") {
		t.Fatalf("check 应报告尚未同步的 go.mod，实际错误 %v", err)
	}
	assertFileContains(t, root, "go.mod", "module github.com/example/source")
	if _, err := os.Stat(filepath.Join(root, "cmd/app/identity.gen.go")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("check 创建了生成文件，Stat 返回 %v", err)
	}

	if updated, err := run(root, true); err != nil || updated == 0 {
		t.Fatalf("write 更新 %d 个文件，错误 %v", updated, err)
	}
	assertFileContains(t, root, "go.mod", "module github.com/team/sample-app // 保留说明")
	assertFileContains(t, root, sourcePath, `lib "github.com/team/sample-app/pkg"`)
	assertFileContains(t, root, sourcePath, `owned "github.com/team/sample-app/partly-renamed"`)
	assertFileContains(t, root, sourcePath, `_ "github.com/example/source-addon"`)
	assertFileContains(t, root, sourcePath, `const sample = "github.com/example/source/pkg"`)
	assertFileContains(t, root, "pkg/nested/independent.go", `lib "github.com/example/source/pkg"`)
	assertFileContains(t, root, "cmd/app/identity.gen.go", `"SAMPLE_"`)
	assertFileContains(t, root, "Dockerfile", "ENTRYPOINT [\"/app/sample-app\"]")
	assertFileContains(t, root, "Dockerfile", "config.example.yaml /app/sample.yaml")
	assertFileContains(t, root, ".gitignore", "/sample.yaml\n/config.yaml\n")
	assertFileContains(t, root, ".dockerignore", "sample.yaml\nconfig.yaml\n")
	assertFileContains(t, root, "config.example.yaml", "namespace: sample-app:scheduler")
	assertFileContains(t, root, "config.example.yaml", "SAMPLE_DATABASE__DRIVER")
	assertFileContains(t, root, "internal/transport/http/identity.gen.go", `"__Host-sample-app_iam_session"`)
	assertFileContains(t, root, "internal/console/modules/iam/service/identity.gen.go", `"__Host-sample-app_iam_session"`)
	assertFileContains(t, root, settingsWebRoot+"/identity.gen.ts", `export const projectRepositoryURL = "https://github.com/team/sample-app";`)

	if _, err := run(root, false); err != nil {
		t.Fatal(err)
	}
	if updated, err := run(root, true); err != nil || updated != 0 {
		t.Fatalf("重复 write 更新 %d 个文件，错误 %v", updated, err)
	}

	path := ".goreleaser.yaml"
	current, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	drifted := bytes.Replace(current, []byte(`project_name: "sample-app"`), []byte("project_name: drift"), 1)
	writeFixture(t, root, path, string(drifted))
	if _, err := run(root, false); err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("check 应报告 %s 漂移，实际错误 %v", path, err)
	}
	assertFileContains(t, root, path, "project_name: drift")
}

func TestIdentityGenerationPreflightsAllTargetsBeforeWriting(t *testing.T) {
	root := newFixture(t)
	writeFixture(t, root, ".goreleaser.yaml", "project_name: stale\n")
	if _, err := run(root, true); err == nil || !strings.Contains(err.Error(), "release-project") {
		t.Fatalf("缺少托管标记时错误 %v", err)
	}
	assertFileContains(t, root, "go.mod", "module github.com/example/source")
	assertFileContains(t, root, "Dockerfile", "obsolete")
	if _, err := os.Stat(filepath.Join(root, "cmd/app/identity.gen.go")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("预检失败时不应写入生成文件，Stat 返回 %v", err)
	}
}

func TestParseIdentityRejectsInvalidManifest(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		want    string
	}{
		{name: "unknown", content: testManifest + "extra: value\n", want: "extra"},
		{name: "duplicated", content: testManifest + "display_name: Other\n", want: "display_name"},
		{name: "extra document", content: testManifest + "---\n{}\n", want: "一个 YAML 文档"},
		{name: "unsafe repository", content: strings.Replace(testManifest, "team/sample-app", "team/../other", 1), want: "repository"},
		{name: "trailing repository dot", content: strings.Replace(testManifest, "team/sample-app", "team/sample-app.", 1), want: "repository"},
		{name: "reserved repository", content: strings.Replace(testManifest, "team/sample-app", "team/NUL.pkg", 1), want: "repository"},
		{name: "reserved owner", content: strings.Replace(testManifest, "team/sample-app", "com1/sample-app", 1), want: "repository"},
		{name: "config directory", content: strings.Replace(testManifest, "sample.yaml", "../sample.yaml", 1), want: "config_filename"},
		{name: "config example", content: strings.Replace(testManifest, "sample.yaml", "CONFIG.EXAMPLE.yaml", 1), want: "config_filename"},
		{name: "reserved config filename", content: strings.Replace(testManifest, "sample.yaml", "Aux.yaml", 1), want: "config_filename"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseIdentity([]byte(tc.content)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("期望错误包含 %q，收到 %v", tc.want, err)
			}
		})
	}
}

func TestIdentityGenerationQuotesYAMLMachineNames(t *testing.T) {
	root := newFixture(t)
	writeFixture(t, root, manifestPath, strings.Replace(testManifest, "Sample-App", "True", 1))
	if _, err := run(root, true); err != nil {
		t.Fatal(err)
	}
	assertFileContains(t, root, ".goreleaser.yaml", `project_name: "true"`)
	assertFileContains(t, root, ".goreleaser.yaml", `binary: "true"`)
	assertFileContains(t, root, "config.example.yaml", `serviceName: "true"`)
}

func TestReplaceImportsSortsOnlyTouchedDeclaration(t *testing.T) {
	const before = `package probe

// 这一行说明 import 分组。
import (
	local "github.com/alpha/source/pkg" // 项目包用途。
	_ "github.com/middle/dependency"
)

const body=  "格式保留"
`
	const want = `package probe

// 这一行说明 import 分组。
import (
	_ "github.com/middle/dependency"
	local "github.com/zulu/target/pkg" // 项目包用途。
)

const body=  "格式保留"
`
	content, err := replaceImports("probe.go", []byte(before), "github.com/alpha/source", "github.com/zulu/target")
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != want {
		t.Fatalf("import 排序得到 %q，期望 %q", content, want)
	}
}

func TestRenderManagedBlocksPreservesUnmanagedLines(t *testing.T) {
	blocks := []managedBlock{{id: "test", content: "  current: yes"}}
	current := "locked: true\r\n  # identity:begin test\r\n  stale: yes\r\n  # identity:end test\r\nmanual: true"
	got, err := renderManagedBlocks([]byte(current), blocks)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(current, "  stale: yes", "  current: yes", 1); string(got) != want {
		t.Fatalf("托管内容变更为 %q，期望 %q", got, want)
	}
	if _, err := renderManagedBlocks([]byte(current+"\r\n"+current), blocks); err == nil {
		t.Fatal("应拒绝重复的身份块")
	}
}

func newFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFixture(t, root, manifestPath, testManifest)
	writeFixture(t, root, "go.mod", "module github.com/example/source // 保留说明\n\ngo 1.26.6\n")
	identity, err := parseIdentity([]byte(testManifest))
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"cmd", "components", "internal", "pkg"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range identity.generatedFiles() {
		if err := os.MkdirAll(filepath.Join(root, filepath.Dir(filepath.FromSlash(file.path))), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range identity.managedFiles() {
		var content strings.Builder
		content.WriteString("# 手写内容\n")
		for _, block := range file.blocks {
			content.WriteString(beginBlock + block.id + "\nobsolete\n" + endBlock + block.id + "\n")
		}
		writeFixture(t, root, file.path, content.String())
	}
	return root
}

func writeFixture(t *testing.T, root, path, content string) {
	t.Helper()
	name := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertFileContains(t *testing.T, root, path, expected string) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), expected) {
		t.Fatalf("%s 缺少 %q，内容为 %s", path, expected, content)
	}
}

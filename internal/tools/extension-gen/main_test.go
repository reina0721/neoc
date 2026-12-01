package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/reina0721/neoc/internal/assembly"
	"github.com/reina0721/neoc/internal/console/productpolicy"
	"github.com/reina0721/neoc/internal/projectlayout"
)

func TestParseManifestRejectsInvalidDeclarations(t *testing.T) {
	tests := []struct {
		name    string
		version int
		id      string
		facets  string
		want    string
	}{
		{"未知版本", 1, "sample", `{"permissions":true}`, "unsupported extension manifest version"},
		{"声明与目录不一致", 3, "other", `{"permissions":true}`, "matching its directory"},
		{"非法目录名", 3, "sa_Mple", `{"permissions":true}`, "a valid name"},
		{"未知贡献", 3, "sample", `{"scheduler":true}`, "unknown field"},
		{"HTTP 不接受任意包", 3, "sample", `{"http":"../webui"}`, "unsupported HTTP declaration path"},
		{"HTTP 缺少运行绑定", 3, "sample", `{"http":"binding/http"}`, "must provide a runtime factory"},
		{"非法 phase 工厂名", 3, "sample", `{"runtime":{"binding":"binding/console","factory":"factory"}}`, "invalid factory"},
		{"缺少 inputs", 3, "sample", `{"cli":{"binding":"binding/cli","factory":"New"}}`, "must declare inputs"},
		{"非法端口引用", 3, "sample", `{"runtime":{"binding":"binding/console","factory":"NewRuntime","inputs":[{"port":"clock"}]}}`, "invalid port reference"},
		{"配置阶段禁止按模块调用端口", 3, "sample", `{"configuration":{"binding":"binding/config","factory":"Binding","inputs":[{"port":"host.Open","forModule":true}]}}`, "requires an error-returning factory stage"},
		{"重复绑定输入端口", 3, "sample", `{"runtime":{"binding":"binding/console","factory":"NewRuntime","inputs":[{"port":"host.Clock"},{"port":"host.Clock"}]}}`, "repeats a port binding"},
		{"重复提供端口键", 3, "sample", `{"runtime":{"binding":"binding/console","factory":"NewRuntime","provides":{"key":"First","key":"Second"}}}`, "duplicate manifest field"},
		{"没有贡献", 3, "sample", `{}`, "must declare at least one facet"},
		{"没有权限定义就发放开发授权", 3, "sample", `{"developmentGrants":true}`, "must own permissions"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			raw := fmt.Appendf(nil, `{"schemaVersion":%d,"id":%q,"defaultEnabled":true,"facets":%s}`, test.version, test.id, test.facets)
			_, err := parseManifest("sample", raw)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("parseManifest() = %v, want %q", err, test.want)
			}
		})
	}
}

func TestParseManifestRequiresExplicitDefault(t *testing.T) {
	content := []byte(`{"schemaVersion":3,"id":"sample","facets":{"permissions":true}}`)
	if _, err := parseManifest("sample", content); err == nil || !strings.Contains(err.Error(), "defaultEnabled") {
		t.Fatalf("缺少启用默认值时应拒绝声明，实际 %v", err)
	}
}

func TestReadManifestsRejectsMissingRequiredExtension(t *testing.T) {
	root := t.TempDir()
	required := productpolicy.Required()
	for _, id := range required[1:] {
		writeTestManifest(t, root, id, `{"permissions":true}`)
	}
	if _, err := readManifests(root); err == nil || !strings.Contains(err.Error(), "missing required Console extension \"auth\"") {
		t.Fatalf("缺少必备模块目录时未拒绝生成：%v", err)
	}
	if err := os.Mkdir(filepath.Join(root, "auth"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := readManifests(root); err == nil || !strings.Contains(err.Error(), "missing required Console extension \"auth\"") {
		t.Fatalf("只有必备模块目录而缺少清单时未拒绝生成：%v", err)
	}
}

func TestReadManifestsSkipsTodoWithoutManifest(t *testing.T) {
	root := t.TempDir()
	for _, id := range productpolicy.Required() {
		writeTestManifest(t, root, id, `{"permissions":true}`)
	}
	writeTestManifest(t, root, "todo", `{"permissions":true}`)
	todoSource := filepath.Join(root, "todo", "module.go")
	writeTestFile(t, todoSource, "package todo\n")
	isTodo := func(manifest extensionManifest) bool { return manifest.ID == "todo" }
	manifests, err := readManifests(root)
	if err != nil || !slices.ContainsFunc(manifests, isTodo) {
		t.Fatalf("读取 Todo 清单：%v，%v", manifests, err)
	}
	if err := os.Remove(filepath.Join(root, "todo", manifestName)); err != nil {
		t.Fatal(err)
	}
	manifests, err = readManifests(root)
	if err != nil || slices.ContainsFunc(manifests, isTodo) {
		t.Fatalf("清单移除后仍装配 Todo：%v，%v", manifests, err)
	}
	if _, err := os.Stat(todoSource); err != nil {
		t.Fatalf("读取清单改变了 Todo 源码：%v", err)
	}
}

func TestReadManifestsRejectsInvalidOptionalManifest(t *testing.T) {
	root := t.TempDir()
	for _, id := range productpolicy.Required() {
		writeTestManifest(t, root, id, `{"permissions":true}`)
	}
	manifestPath := filepath.Join(root, "todo", manifestName)
	if err := os.MkdirAll(manifestPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := readManifests(root); err == nil || !strings.Contains(err.Error(), "must be a regular file") {
		t.Fatalf("非普通文件的可选模块清单未拒绝生成：%v", err)
	}
	if err := os.Remove(manifestPath); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, manifestPath, "{")
	if _, err := readManifests(root); err == nil || !strings.Contains(err.Error(), "decode extension manifest") {
		t.Fatalf("无效的可选模块清单未拒绝生成：%v", err)
	}
}

func TestGenerateUsesPhaseGraphAndDetectsDrift(t *testing.T) {
	root := t.TempDir()
	const modulePath = "example.com/test-console"
	layout := projectlayout.Layout{
		Roots: projectlayout.Roots{Modules: "product/modules"},
		GeneratedArtifacts: projectlayout.GeneratedArtifacts{
			ConsoleWiring: "generated/wiring", ConsoleHTTPCatalog: "generated/httpcatalog",
		},
	}
	writeTestFile(t, filepath.Join(root, "go.mod"), "module "+modulePath+"\n")
	writeTestFile(t, filepath.Join(root, "generated/wiring/runtime.go"), `package wiring
type ConfigurationInputs struct{}
type CLIInputs struct{OpenFor string}
type RuntimeDependencies struct{Clock, Snapshot string}
`)
	modules := filepath.Join(root, filepath.FromSlash(layout.Roots.Modules))
	for _, id := range productpolicy.Required() {
		writeTestManifest(t, modules, id, `{"permissions":true}`)
	}
	writeTestManifest(t, modules, "iam", `{"cli":{"binding":"binding/cli","factory":"New","inputs":[]}}`)
	writeTestFile(t, filepath.Join(modules, "iam/binding/cli/commands.go"), "package clibinding\nfunc New() (string,error){return \"\", nil}")
	writeTestManifest(t, modules, "zero", `{"runtime":{"binding":"binding/console","factory":"NewRuntime","inputs":[]}}`)
	writeTestFile(t, filepath.Join(modules, "zero/binding/console/runtime.go"), "package zero\nfunc NewRuntime() (string,error){return \"\", nil}")
	writeTestManifest(t, modules, "ordered", `{"runtime":{"binding":"binding/console","factory":"NewRuntime","inputs":[{"port":"host.Clock"},{"port":"host.Snapshot"}]},"cli":{"binding":"binding/console","factory":"NewCLI","inputs":[{"port":"host.OpenFor","forModule":true}]}}`)
	writeTestFile(t, filepath.Join(modules, "ordered/binding/console/runtime.go"), `package ordered
func NewRuntime(first,second string) (string,error) {return "", nil}
func NewCLI(open string) (string,error) {return "", nil}
`)
	writeTestManifest(t, modules, "http-runtime", `{"http":"binding/http","runtime":{"binding":"binding/console","factory":"NewRuntime","inputs":[]}}`)
	writeTestFile(t, filepath.Join(modules, "http-runtime/binding/console/runtime.go"), "package httpRuntime\nfunc NewRuntime() (string,error){return \"\", nil}")
	writeTestManifest(t, modules, "producer", `{"runtime":{"binding":"binding/console","factory":"NewRuntime","inputs":[{"port":"host.Clock"}],"provides":{"shared":"Clock"}}}`)
	writeTestFile(t, filepath.Join(modules, "producer/binding/console/runtime.go"), `package producer
type Output struct{Clock string}
func NewRuntime(clock string) (Output,error) {return Output{Clock:clock}, nil}
`)
	writeTestManifest(t, modules, "consumer", `{"runtime":{"binding":"binding/console","factory":"NewRuntime","inputs":[{"port":"port.shared"}]}}`)
	writeTestFile(t, filepath.Join(modules, "consumer/binding/console/runtime.go"), "package consumer\nfunc NewRuntime(other string) (string,error){return other,nil}")

	name := filepath.Join(root, filepath.FromSlash(layout.GeneratedArtifacts.ConsoleWiring), "runtime.gen.go")
	if err := generate(root, layout, true); err == nil || !strings.Contains(err.Error(), "runtime.gen.go") || !strings.Contains(err.Error(), "registrations.gen.go") {
		t.Fatalf("check missing outputs = %v", err)
	}
	if _, err := os.Stat(name); !os.IsNotExist(err) {
		t.Fatalf("check should leave missing outputs untouched, stat = %v", err)
	}
	if err := generate(root, layout, false); err != nil {
		t.Fatal(err)
	}
	code := readTestFile(t, name)
	for _, expected := range []string{
		"package wiring",
		"ordered_runtime.NewRuntime(host.Clock, host.Snapshot)",
		"zero_runtime.NewRuntime()",
		`"example.com/test-console/product/modules/ordered/binding/console"`,
		"runtime extension http-runtime declares HTTP without a runtime registration",
		"runtime extension zero returned an undeclared runtime HTTP registration",
		`if selection.Enabled("ordered")`,
		"consumer_runtime.NewRuntime(provided3.Clock)",
	} {
		if !strings.Contains(code, expected) {
			t.Fatalf("generated runtime is missing %q:\n%s", expected, code)
		}
	}
	if strings.Index(code, "producer_runtime.NewRuntime") >= strings.Index(code, "consumer_runtime.NewRuntime") {
		t.Fatalf("typed provider must run before its consumer:\n%s", code)
	}
	httpPath := filepath.Join(root, filepath.FromSlash(layout.GeneratedArtifacts.ConsoleHTTPCatalog), "registrations.gen.go")
	http := readTestFile(t, httpPath)
	if !strings.Contains(http, `"example.com/test-console/product/modules/http-runtime/binding/http"`) ||
		strings.Contains(http, "/binding/console") {
		t.Fatalf("HTTP 声明必须独立于运行工厂：\n%s", http)
	}
	cli := readTestFile(t, filepath.Join(root, filepath.FromSlash(layout.GeneratedArtifacts.ConsoleWiring), "cli.gen.go"))
	const portCheck = "if host.OpenFor == nil"
	const portCall = `ordered_cli.NewCLI(host.OpenFor("ordered"))`
	if !strings.Contains(cli, portCheck) || !strings.Contains(cli, portCall) ||
		strings.Index(cli, portCheck) >= strings.Index(cli, portCall) ||
		!strings.Contains(cli, `host.Guard("ordered", bound)`) ||
		strings.Contains(cli, `host.Guard("iam", bound)`) || strings.Contains(cli, "*Application") {
		t.Fatalf("生成的 CLI 必须通过窄调用端口装配：\n%s", cli)
	}

	// 同类型的两个形参交换名称后，接线仍按清单中的端口顺序。
	orderedFile := filepath.Join(modules, "ordered/binding/console/runtime.go")
	writeTestFile(t, orderedFile, strings.Replace(readTestFile(t, orderedFile), "first,second", "second,first", 1))
	if err := generate(root, layout, true); err != nil {
		t.Fatalf("形参改名改变了生成结果：%v", err)
	}
	const stale = "package wiring\n"
	writeTestFile(t, name, stale)
	if err := generate(root, layout, true); err == nil || !strings.Contains(err.Error(), "runtime.gen.go") {
		t.Fatalf("check stale output = %v", err)
	}
	if contents := readTestFile(t, name); contents != stale {
		t.Fatalf("check changed stale output to %q", contents)
	}
	if err := generate(root, layout, false); err != nil {
		t.Fatal(err)
	}
	if contents := readTestFile(t, name); contents != code {
		t.Fatalf("regeneration changed original output to %q", contents)
	}
	if err := generate(root, layout, true); err != nil {
		t.Fatalf("check fresh output: %v", err)
	}
}

func TestExplicitInputsValidateGoArityAndVariadicModuleCall(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "runtime.go"), "package binding\nfunc Runtime(_ string, more ...string) (string,error){return \"\",nil}")
	factory := phaseFactory{Factory: "Runtime", Inputs: []portReference{{Port: "host.First"}}}
	if err := resolveFactory(dir, &factory, runtimePhase); err == nil || !strings.Contains(err.Error(), "1 inputs for 2 factory parameters") {
		t.Fatalf("输入个数校验 = %v", err)
	}
	factory.Inputs = append(factory.Inputs, portReference{Port: "host.More", ForModule: true})
	if err := resolveFactory(dir, &factory, runtimePhase); err == nil || !strings.Contains(err.Error(), "variadic") {
		t.Fatalf("可变参数模块工厂 = %v", err)
	}
}

func TestPhaseGraphReportsOwnershipErrors(t *testing.T) {
	factory := func(inputs []portReference, outputs map[string]string) extensionFacets {
		return extensionFacets{Runtime: &phaseFactory{Inputs: inputs, Provides: outputs}}
	}
	for _, tc := range []struct {
		name string
		one  extensionFacets
		two  extensionFacets
		want []string
	}{
		{"缺端口", factory([]portReference{{Port: "port.missing"}}, nil), factory(nil, nil), []string{"one", "port.missing", "missing"}},
		{"重端口", factory(nil, map[string]string{"shared": "Port"}), factory(nil, map[string]string{"shared": "Port"}), []string{"one", "two", "shared", "both"}},
		{"跨模块环", factory([]portReference{{Port: "port.second"}}, map[string]string{"first": "Port"}), factory([]portReference{{Port: "port.first"}}, map[string]string{"second": "Port"}), []string{"one", "two", "port.first", "port.second", "cycle"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := planStage(runtimePhase, []extensionManifest{{ID: "one", Facets: tc.one}, {ID: "two", Facets: tc.two}}, nil)
			if err == nil {
				t.Fatal("不兼容的依赖图未被拒绝")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("诊断 %q 缺少 %q", err, want)
				}
			}
		})
	}
}

func TestPlanStagesDerivesActivationDependenciesFromExecutionPorts(t *testing.T) {
	factory := func(input, output string) *phaseFactory {
		result := &phaseFactory{}
		if input != "" {
			result.Inputs = []portReference{{Port: "port." + input}}
		}
		if output != "" {
			result.Provides = map[string]string{output: "Port"}
		}
		return result
	}
	enabled := true
	manifest := func(id string, facets extensionFacets) extensionManifest {
		return extensionManifest{ID: id, DefaultEnabled: &enabled, Facets: facets}
	}
	_, modules, err := planStages([]extensionManifest{
		manifest("consumer", extensionFacets{
			Configuration: factory("metadata", ""),
			CLI:           factory("command-port", ""),
			Runtime:       factory("runtime-port", ""),
		}),
		manifest("metadata-owner", extensionFacets{Configuration: factory("", "metadata")}),
		manifest("command-owner", extensionFacets{CLI: factory("", "command-port")}),
		manifest("runtime-owner", extensionFacets{Runtime: factory("", "runtime-port")}),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := assembly.NewCatalog(modules)
	if err != nil {
		t.Fatal(err)
	}
	consumer, ok := catalog.Lookup("consumer")
	if !ok || !slices.Equal(consumer.DependsOn, []assembly.ID{"command-owner", "runtime-owner"}) {
		t.Fatalf("consumer 启用依赖 = %v，期望仅命令与运行端口的提供方", consumer.DependsOn)
	}
}

func writeTestManifest(t *testing.T, root, id, facets string) {
	t.Helper()
	writeTestFile(t, filepath.Join(root, id, manifestName), fmt.Sprintf(`{"schemaVersion":3,"id":%q,"defaultEnabled":true,"facets":%s}`, id, facets))
}

func writeTestFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

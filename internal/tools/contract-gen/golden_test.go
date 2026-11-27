package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeneratorDependencyClosureExcludesRuntime(t *testing.T) {
	moduleCommand := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Path}}")
	moduleCommand.Env = append(os.Environ(), "GOWORK=off")
	module, err := moduleCommand.CombinedOutput()
	if err != nil {
		t.Fatalf("读取 contract-gen 所在 Go module：%v\n%s", err, module)
	}
	command := exec.CommandContext(t.Context(), "go", "list", "-deps", ".")
	command.Env = moduleCommand.Env
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("读取 contract-gen 的依赖闭包：%v\n%s", err, output)
	}
	project := strings.TrimSpace(string(module)) + "/"
	for _, dependency := range strings.Fields(string(output)) {
		if dependency == project+"internal/console" ||
			strings.HasPrefix(dependency, project+"internal/console/wiring") ||
			strings.HasPrefix(dependency, project+"internal/console/extensionapi") ||
			strings.HasPrefix(dependency, project+"internal/kernel") ||
			strings.HasPrefix(dependency, project+"pkg/database") ||
			strings.HasPrefix(dependency, project+"components/") ||
			strings.HasPrefix(dependency, "gorm.io/") ||
			strings.HasPrefix(dependency, "github.com/rabbitmq/") {
			t.Errorf("静态协议生成器引入运行期包 %s", dependency)
			continue
		}
		if modulePath, ok := strings.CutPrefix(dependency, project+"internal/console/modules/"); ok {
			_, subpackage, _ := strings.Cut(modulePath, "/")
			role, _, _ := strings.Cut(subpackage, "/")
			switch role {
			case "", "repo", "service", "handler", "adapter":
				t.Errorf("静态协议生成器引入业务运行期包 %s", dependency)
			case "binding":
				if subpackage == "binding/console" || strings.HasPrefix(subpackage, "binding/console/") {
					t.Errorf("静态协议生成器引入模块装配工厂 %s", dependency)
				}
			}
		}
	}
}

func TestGeneratorMatchesCommittedArtifacts(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	openapi := filepath.Join(dir, "openapi.yaml")
	inventory := filepath.Join(dir, "operations.go")
	if err := run(openapi, inventory, "api"); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{openapi, filepath.Join(root, "api", "openapi.yaml")}, {inventory, filepath.Join(root, "internal", "transport", "http", "api", "operation_inventory.gen.go")}} {
		generated, err := os.ReadFile(pair[0])
		if err != nil {
			t.Fatal(err)
		}
		committed, err := os.ReadFile(pair[1])
		if err != nil {
			t.Fatal(err)
		}
		if string(generated) != string(committed) {
			t.Errorf("generated artifact differs: %s", pair[1])
		}
	}
}

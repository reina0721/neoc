package composition

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reina0721/neoc/internal/kernel/config"
	pkgcli "github.com/reina0721/neoc/pkg/cli"
)

func TestComposeBootstrapGeneratesAllServiceSectionsWithoutKernel(t *testing.T) {
	bootstrap, err := ComposeBootstrap(pkgcli.Config{Name: "test", DisableInteractiveHome: true}, BootstrapOptions{})
	if err != nil {
		t.Fatalf("ComposeBootstrap() error = %v", err)
	}
	directory := t.TempDir()
	cliTarget := filepath.Join(directory, "cli.yaml")
	var stdout bytes.Buffer
	if err := bootstrap.CLI.RunWithIO(t.Context(), []string{"config", "init", "-o", cliTarget}, strings.NewReader(""), &stdout, io.Discard); err != nil {
		t.Fatalf("config init error = %v", err)
	}
	if stdout.Len() == 0 {
		t.Fatal("config init stdout is empty")
	}
	directTarget := filepath.Join(directory, "direct.yaml")
	if _, err := bootstrap.Configuration.Generate(t.Context(), config.GenerateRequest{Path: directTarget}); err != nil {
		t.Fatalf("Configuration.Generate() error = %v", err)
	}
	cliPayload, err := os.ReadFile(cliTarget)
	if err != nil {
		t.Fatalf("ReadFile(CLI) error = %v", err)
	}
	directPayload, err := os.ReadFile(directTarget)
	if err != nil {
		t.Fatalf("ReadFile(direct) error = %v", err)
	}
	if !bytes.Equal(cliPayload, directPayload) {
		t.Fatalf("CLI and direct generation differ:\nCLI:\n%s\ndirect:\n%s", cliPayload, directPayload)
	}
	previous := -1
	for _, section := range []string{"logger:", "database:", "cache:", "i18n:", "storage:", "execution:", "scheduler:", "messaging:", "http:"} {
		index := bytes.Index(cliPayload, []byte(section))
		if index <= previous {
			t.Fatalf("generated section %s is missing or out of order:\n%s", section, cliPayload)
		}
		previous = index
	}
}

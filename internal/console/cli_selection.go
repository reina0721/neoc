package console

import (
	"fmt"

	"github.com/reina0721/neoc/internal/assembly"
	kernelcli "github.com/reina0721/neoc/internal/kernel/cli"
)

// commandScope 让一次命令的准入和资源装配观察同一份配置。
type commandScope struct {
	load func() (commandConfiguration, error)
}

func (scope commandScope) forExtension(id assembly.ID) (commandConfiguration, error) {
	command, err := scope.load()
	if err != nil {
		return commandConfiguration{}, err
	}
	if !command.selected.Enabled(id) {
		return commandConfiguration{}, fmt.Errorf("extension %q is disabled in CLI configuration %s", id, command.snapshot.Digest())
	}
	return command, nil
}

func (scope commandScope) guard(id assembly.ID, contract kernelcli.Contract) kernelcli.Contract {
	return kernelcli.BeforeExecution(contract, func() error {
		_, err := scope.forExtension(id)
		return err
	})
}

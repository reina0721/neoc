// Package cli 组合产品的 CLI 命令声明，并在命令执行时检查模块准入。
package cli

import (
	"fmt"
	"reflect"
	"slices"

	pkgcli "github.com/reina0721/neoc/pkg/cli"
)

// Contract 向启动前 CLI 贡献一个或多个项目自有命令声明。
type Contract interface {
	Commands() ([]pkgcli.CommandSpec, error)
}

// ContractFunc 把函数适配为 CLI Contract。
type ContractFunc func() ([]pkgcli.CommandSpec, error)

// Commands 调用被适配的命令声明函数。
func (f ContractFunc) Commands() ([]pkgcli.CommandSpec, error) { return f() }

// BeforeExecution 为契约中的每个可执行命令安装准入检查。帮助和命令发现只消费声明。
func BeforeExecution(contract Contract, check func() error) Contract {
	return ContractFunc(func() ([]pkgcli.CommandSpec, error) {
		if isNilContract(contract) || check == nil {
			return nil, fmt.Errorf("CLI command contract and admission check are required")
		}
		specs, err := contract.Commands()
		if err != nil {
			return nil, err
		}
		return guardedCommands(specs, check), nil
	})
}

func guardedCommands(specs []pkgcli.CommandSpec, check func() error) []pkgcli.CommandSpec {
	guarded := slices.Clone(specs)
	for i := range guarded {
		spec := &guarded[i]
		spec.Commands = guardedCommands(spec.Commands, check)
		if run := spec.Run; run != nil {
			spec.Run = func(ctx *pkgcli.Context) error {
				if err := check(); err != nil {
					return err
				}
				return run(ctx)
			}
		}
	}
	return guarded
}

// NewApp 按 Contract 和 CommandSpec 声明顺序构造完整 CLI App。
func NewApp(cfg pkgcli.Config, contracts ...Contract) (pkgcli.App, error) {
	app, err := pkgcli.NewApp(cfg)
	if err != nil {
		return nil, err
	}
	for index, contract := range contracts {
		if isNilContract(contract) {
			return nil, fmt.Errorf("CLI contract %d is nil", index)
		}
		commands, err := contract.Commands()
		if err != nil {
			return nil, fmt.Errorf("load CLI contract %d: %w", index, err)
		}
		if len(commands) == 0 {
			return nil, fmt.Errorf("CLI contract %d returned no commands", index)
		}
		for commandIndex, command := range commands {
			if err := app.AddCommand(command); err != nil {
				return nil, fmt.Errorf("register CLI contract %d command %d: %w", index, commandIndex, err)
			}
		}
	}
	return app, nil
}

func isNilContract(contract Contract) bool {
	if contract == nil {
		return true
	}
	value := reflect.ValueOf(contract)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

package clibinding

import (
	"fmt"

	kernelcli "github.com/reina0721/neoc/internal/kernel/cli"
	"github.com/reina0721/neoc/pkg/cli"
)

// New 提供不申请任何资源的命令，验证宿主统一执行启用检查。
func New() (kernelcli.Contract, error) {
	return kernelcli.ContractFunc(func() ([]cli.CommandSpec, error) {
		return []cli.CommandSpec{{
			Name: "inspection", Description: "输出巡检命令的可用状态", Mode: cli.CommandModeApplication,
			SideEffect: cli.SideEffectNone, Positional: cli.PositionalNone,
			Run: func(ctx *cli.Context) error {
				_, err := fmt.Fprintln(ctx.Stdout, "inspection available")
				return err
			},
		}}, nil
	}), nil
}

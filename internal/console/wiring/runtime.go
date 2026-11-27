// Package wiring 连接编译期声明与组合根显式借出的宿主端口。
package wiring

import (
	"github.com/reina0721/neoc/internal/assembly"
	"github.com/reina0721/neoc/internal/console/extensionapi"
	authbinding "github.com/reina0721/neoc/internal/console/modules/auth/binding/console"
	iamcli "github.com/reina0721/neoc/internal/console/modules/iam/binding/cli"
	iambinding "github.com/reina0721/neoc/internal/console/modules/iam/binding/console"
	migrationcli "github.com/reina0721/neoc/internal/console/modules/migration/binding/cli"
	navigationbinding "github.com/reina0721/neoc/internal/console/modules/navigation/binding/console"
	opsbinding "github.com/reina0721/neoc/internal/console/modules/ops/binding/console"
	organizationbinding "github.com/reina0721/neoc/internal/console/modules/organization/binding/console"
	kernelcli "github.com/reina0721/neoc/internal/kernel/cli"
	"github.com/reina0721/neoc/internal/kernel/config"
	"github.com/reina0721/neoc/pkg/clock"
	"github.com/reina0721/neoc/pkg/execution"
	"github.com/reina0721/neoc/pkg/i18n"
	"github.com/reina0721/neoc/pkg/idgen"
)

// ConfigurationInputs 是配置阶段可借用的宿主端口。
type ConfigurationInputs struct {
	DevelopmentGrants []string
}

// CLIInputs 是命令注册阶段可借用的宿主端口。
type CLIInputs struct {
	OpenFor   func(assembly.ID) extensionapi.OpenInvocation
	Guard     func(assembly.ID, kernelcli.Contract) kernelcli.Contract
	IAM       iamcli.Executor
	Migration migrationcli.Executor
}

// RuntimeDependencies 是候选代中宿主提供的有类型端口。
// 工厂只收到清单列出的参数，资源仍由当代宿主拥有。
type RuntimeDependencies struct {
	Snapshot        config.Snapshot
	Database        extensionapi.DatabaseAccess
	Clock           clock.Clock
	IDGenerator     idgen.Generator
	Execution       execution.OperationExecutor
	Translator      i18n.Translator
	AuthorizeAction extensionapi.AuthorizeAction
	MutationGuard   extensionapi.HTTPMutationGuard

	Auth         authbinding.AssemblyInput
	IAM          iambinding.AssemblyInput
	Navigation   navigationbinding.AssemblyInput
	Organization organizationbinding.AssemblyInput
	Ops          opsbinding.AssemblyInput
}

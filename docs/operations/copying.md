# 派生 Console 产品

新 Go 工程可直接导入底座的公开包。[工程底座与产品](../architecture/README.md#工程底座与产品)说明如何从后台任务开始。本文适用于需要独立维护整个 Console 产品源码的团队；这种派生方式还需自行管理产品身份、数据和后续更新。

## 复制输入

只从已验证的 release tag/commit 导出 tracked files，不复制工作目录、`.git`、本地配置、`.data`、凭据、缓存或构建产物：

```bash
git archive --format=tar --output=go-scaffold-template.tar <release-tag>
mkdir <target-directory>
tar -xf go-scaffold-template.tar -C <target-directory>
```

`.scaffold/identity.yaml` 是迁移清单，不是长期 generator authority。复制者必须逐项确定并审阅：目标 module path、应用名/描述、binary、环境变量前缀、配置文件名、OCI source、CI repository guard 和来源记录。

## 迁移规则

1. 先记录 source repository、tag、完整 commit、复制日期和 archive checksum 到 `docs/scaffold-baseline.md`。
2. 按 manifest 的 owner 范围做受控替换；不要对历史证据或第三方文本执行盲目全局替换。
3. 迁移 `go.mod` 与全部当前 Go import，并同步 architecture/boundary tests 中的 module identity。
4. 同步 `cmd/app`、Dockerfile、GoReleaser、CI、README、`.gitignore` 与配置示例的运行身份。
5. 选择保留 Todo 或完整移除 Todo。新业务模块必须位于 `internal/module/<name>`；`internal/console` 只提取最小 capability 并装配模块。
6. 初始化新的 Git 仓库且不继承 source remote；提交 identity migration 后，为目标项目配置自己的 remote，再制作需要绑定 source commit 的本地 RC。GoReleaser 不得依赖源仓库 remote，也不得靠硬编码 source owner/name 推断目标身份。
7. 禁止 `replace`、`go.work` 或相对路径连接 source checkout；运行 manifest 中的全部验证，并扫描 source module、应用名、环境前缀和配置名残留。

### 在源码副本中摘除 Todo

默认产品随附 Todo。要裁剪后端，在 `internal/console/catalog/catalog.go` 的产品选择中移除 `todo(),`。物理移除时，同时在 `internal/console/features.go` 取走 `catalog.Todo: todoFeature` 工厂关联，删除 `internal/console/catalog/todo.go`、`internal/console/todo*.go` 与 `internal/module/todo/`。其余模块继续通过原有装配入口工作。

在副本中重新生成 HTTP 契约、编译并用新配置验证。仅含 Go 后端的副本使用相同命令。

```powershell
go generate ./...
go build ./...
```

仓库的 `go test ./internal/tools/scaffold-verify -run '^TestTodoSourceRemoval$' -count=1` 会在独立临时副本执行这一裁剪，用新 SQLite 库验证 CLI、权限、迁移、API 和其余模块的真实 HTTP 请求。现有配置和示例配置属于完整产品，复制者应对照裁剪后 `config init` 的输出调整配置；已部署数据的处置需要单独决定。完整 Console 的产品级测试和示例文档也应按新产品范围调整。

# 派生 Console 产品

新 Go 工程可直接导入底座的公开包。[工程底座与产品](../architecture/README.md#工程底座与产品)说明如何从后台任务开始。本文适用于需要独立维护整个 Console 产品源码的团队；这种派生方式还需自行管理产品身份、数据和后续更新。

## 复制输入

只从已验证的 release tag/commit 导出 tracked files，不复制工作目录、`.git`、本地配置、`.data`、凭据、缓存或构建产物：

```bash
git archive --format=tar --output=neo-c.tar <source-ref>
mkdir <target-directory>
tar -xf neo-c.tar -C <target-directory>
```

## 配置派生产品身份

在源码副本中编辑 `.scaffold/identity.yaml`，设置目标仓库、显示名、环境变量前缀和配置文件名。生成器根据仓库推导 Go module，根据显示名推导可执行文件名。随后在副本根目录运行：

```bash
go run ./internal/tools/identity-gen --write
go generate ./internal/transport/http/api
go run ./internal/tools/identity-gen --check
go mod tidy -diff
go test ./...
go build ./...
```

生成器同步 Go module 和项目内导入，以及运行时和交付文件中的身份字段。审阅生成差异及文档示例后，为派生项目配置自己的 Git remote。随派生源码保留 `LICENSE` 与 `NOTICE`。独立副本的构建依赖应由自己的 module 解析。

### 在源码副本中摘除 Todo

只需关闭部署中的 Todo 时，设置 [`extensions.todo.enabled`](../configuration/README.md#扩展启用)。派生产品可移除 `internal/console/modules/todo/extension.json` 保留未编译的源码，也可移除整个 `internal/console/modules/todo/`。源码裁剪后重新生成接线，并从部署配置中移除对应扩展、配置节和权限引用。必备模块由 Console 产品策略维护。

在副本中重新生成 HTTP 契约、编译并用新配置验证。仅含 Go 后端的副本使用相同命令。

```powershell
go generate ./internal/transport/http/api
go build ./...
```

仓库的 `go test ./internal/tools/scaffold-verify -run '^TestTodoSourceRemoval$' -count=1` 分别在临时副本验证这两种裁剪，用新 SQLite 库验证 CLI、权限、迁移、API 和其余模块的真实 HTTP 请求。现有配置和示例配置属于完整产品，复制者应对照裁剪后 `config init` 的输出调整配置；已部署数据的处置需要单独决定。完整 Console 的产品级测试和示例文档也应按新产品范围调整。

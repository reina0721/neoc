# Neo-C · Go 工程底座与 Console 产品

构建期仓库布局由 `.scaffold/layout.json` 统一声明；WebUI、代码生成、工具和 release 脚本不得各自复制路径约定。

Neo-C 的仓库和 Go module 使用 `github.com/reina0721/neoc`，可执行文件名为 `neo-c`。显示名、仓库、环境变量前缀 `APP_` 和默认配置文件 `config.yaml` 统一声明于 [项目身份清单](.scaffold/identity.yaml)，Go module 与可执行文件名由清单推导。根 Go 工程使用显式 composition root 串联配置、日志、数据库、迁移、HTTP、management、后台任务、定时调度、消息系统和业务模块。当前默认应用包含 IAM、Organization、Navigation 与 Todo 垂直切片。

## 当前项目目标语境（Agent 必读）

Neo-C 处于**开发阶段**，尚未正式发布。本仓库维护单一 Go module。其他工程可直接使用公开的进程宿主与可选组件。Console 是第一个完整产品，拥有账号、组织、导航和管理接口。测试还在临时 Go module 中装配独立 Worker 和 HTTP＋SQLite 服务，检查真实运行行为与导入边界。包的分工和依赖方向见[架构说明](docs/architecture/README.md)。

- `origin/main` 是共享开发基线，不等于正式 release；只有后续经明确确认产生的首个正式 tag/release 才冻结首发 migration、API 和配置兼容基线。
- 开发期间以单一当前基线维护模块归属、schema、命名和装配方式。演进记录由 Git 保存，主题文档描述当前设计和用法。
- “首发前可重整 baseline”不授权删除本地数据库、配置或其他用户数据。任何重建都必须先只读确认目标、说明损失与恢复方式，并获得当次明确授权。
- Todo 是默认启用的学习型业务切片。部署时可用配置关闭，派生产品也可在源码层摘除。关闭运行入口会保留已有数据与编译入产品的迁移契约。
- 研究和计划必须区分当前已实现、首发目标与未来设想。详细范围、项目身份和交付状态见[项目范围与当前状态](docs/repository-scope.md)。

公共 `pkg/extension` 负责解析产品提供的模块目录与启用选择。Console 在产品根显式构造必备模块，v3 清单用有序 `inputs` 将端口交给可选工厂。每项业务的实现与清单放在同一个目录，例如 [Todo](internal/console/modules/todo/README.md)。增删编译入产品的模块后，在仓库根运行 `go generate ./internal/transport/http/api` 更新 Go 接线与 HTTP 契约。已编译的可选模块可通过 `extensions.<id>.enabled` 在运行中切换。候选配置校验失败时，当前服务继续使用上一次成功提交的选集。见[配置说明](docs/configuration/README.md#扩展启用)。

## 五分钟本地启动

在仓库根运行 `go test ./internal/tools/scaffold-verify -run '^(TestIndependentWorker|TestIndependentHTTPService)$' -count=1` 可验证仓外消费。测试为消费方创建独立的 `go.mod`。Worker 验收覆盖最小入口、[单机定时调度](internal/tools/scaffold-verify/testdata/scheduledworker/worker.go)和[Redis 执行权](internal/tools/scaffold-verify/testdata/rediscoordination/contenders.go)。[HTTP 服务验收](internal/tools/scaffold-verify/http_test.go)覆盖真实监听、SQLite 迁移和重启后的数据读取。

运行 Console 后端时，安装 `go.mod` 指定的 Go 版本，在 PowerShell 中执行以下命令。此源码树提供后端，关闭静态页面托管，并为本次首次设置生成随机口令。

```powershell
$env:APP_WEBUI__HOSTING__ENABLED = 'false'
$env:APP_IAM__LOCAL__SETUPTOKEN = [guid]::NewGuid().ToString('N')
go run ./cmd/app config init
go run ./cmd/app db migrate up
go run ./cmd/app
```

升级已有数据库时，先运行 `iam catalog status`。若返回 `needs-sync`，确认受影响的 owner 数量后执行 `iam catalog sync`，再启动新版本。升级与备份恢复流程见[迁移与回滚](docs/operations/migration-and-rollback.md)。

启动成功后，日志中应能看到 `application generation started` 与 `application ready`。默认 management readiness 地址：

```powershell
Invoke-RestMethod http://127.0.0.1:9090/readyz
```

停止服务使用 `Ctrl+C`，正常退出会打印 draining/stopped 相关日志。

## Console 的 WebUI 托管

本源码树保留了 Go 托管端、HTTP manifest 和各业务模块的页面声明，完整前端根目录缺失。上述后端启动命令关闭静态托管，API 与管理监听仍可使用。拥有 WebUI 源码或构建产物时，运行方式、首次设置和 HTTPS Session 见 [WebUI 本地启动指南](docs/getting-started/webui.md)。

如果本地已经存在 `config.yaml`，`config init` 会拒绝覆盖。不要为了“重新生成”随手使用 `--force`；需要对比时先输出到临时路径，详细关系见 [本地启动指南](docs/getting-started/local-development.md) 与 [配置说明](docs/configuration/README.md)。

## 项目手册

完整文档从 [docs/README.md](docs/README.md) 进入，按项目真实使用路径连续组织：认识项目、启动项目、使用能力、开发业务、接入基础设施、理解架构、扩展能力、调试排障、运行维护和深入底层设计。

| 阅读节点 | 入口 |
| --- | --- |
| 本地启动与首次迁移 | [本地启动指南](docs/getting-started/local-development.md) |
| 项目范围、当前实现与未决边界 | [项目范围与当前状态](docs/repository-scope.md) |
| WebUI、Todo/API 和 management 首次验收 | [首次使用与最小验收](docs/getting-started/first-use.md) |
| 配置来源、环境变量和默认配置生成 | [配置说明](docs/configuration/README.md) |
| 应用模块、日志、执行、调度和消息开发 | [开发指南](docs/development/README.md) |
| 宿主、资源、Application Generation 和模块边界 | [架构说明](docs/architecture/README.md) |
| 通用能力选型、第三方边界与架构复核 | [技术选型与架构复核基线](docs/architecture/technology-selection.md) |
| API 路由与契约生成结果 | [API 文档](api/README.md) |
| 构建、迁移、发布、复制、安全、排障和运行维护 | [运维文档](docs/operations/README.md) |
| 当前运行能力、外部资源和验证状态 | [运行能力矩阵](docs/operations/runtime-capabilities.md) |

## 架构摘要

应用入口 `cmd/app` 负责进程 I/O、基线日志和信号处理。`internal/console` 装配 Bootstrap CLI、migration one-shot 与长期 Service。Service 用 Application Generation 提交同一配置快照解析的扩展选集，协调资源复用、HTTP listener、调度和消息准入。

配置严格按 owner 注册，未知配置节会在资源副作用前失败；`config init`、`db migrate` 和长期 Service 必须识别同一套应用配置节，避免“生成的配置自己不能启动”的漂移。

日志是开发必备能力。开发阶段默认可见 debug 级别日志，业务和基础设施代码必须遵守 [开发日志规范](docs/development/logging.md)，在真正决定处理策略的边界记录，避免泄露凭据或重复打印同一错误链。

## 文档权威边界

- 当前怎么启动、配置、开发和运维，以根 README 与 [项目手册](docs/README.md) 下的主题文档为准。
- `pkg/**/README.md` 与 `internal/**/README.md` 是局部包说明，由主题文档链接进入，不作为全局阅读入口。
- 新增或修改能力时，按[文档治理规范](docs/development/documentation-governance.md)同步更新对应主题。局部 README 说明本包或本模块的实现边界并链接主题文档。

## License

Copyright 2026 Rin721.

This project is licensed under the Apache License 2.0.

You are free to use, modify, distribute, and use this project
for commercial purposes subject to the terms of the license.

See [LICENSE](./LICENSE) and [NOTICE](./NOTICE) for details.

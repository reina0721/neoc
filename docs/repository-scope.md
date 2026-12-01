# 项目范围与当前状态

本文说明 Neo-C 当前的仓库边界，以及代码和交付链已经验证的能力。

## 当前目标语境

Neo-C 处于开发阶段。仓库在单一 Go module 内维护可独立消费的工程底座。产品显式选择运行宿主、可选组件与自身业务。Console 是仓内产品，独立 Worker 和 HTTP＋SQLite 服务通过临时 module 与本地 `replace` 验收框架的公开 API。`origin/main` 是共享开发基线，当前尚无正式 release 或已确认的外部生产兼容对象。

该语境产生以下当前约束：

| 主题 | 当前结论 |
| --- | --- |
| 首发前演进 | 模块 owner、schema、命名或装配错误应直接收敛为干净单轨 baseline，不为未发布历史保留 alias、旧入口或自动升级链。 |
| 文档维护 | Git 保存演进记录。源码、migration 和主题文档表达当前基线。 |
| 本地运行数据 | `.data/`、本地配置和其它未跟踪运行数据仍属于用户；即使没有正式 release，也不得未经当次确认自动删除、覆盖或迁移。 |
| 兼容冻结点 | 首个经确认的正式 tag/release 冻结首发 migration、API 和配置兼容基线；此后破坏性变化必须重新研究版本与迁移策略。 |
| Todo 定位 | Todo 是默认启用的学习型业务示例。部署可切换其运行入口，源码派生可摘除整个模块。 |

若发现正式发布、外部消费者、生产数据库或兼容承诺的新证据，相关任务必须刷新本语境并回到研究阶段，不能继续套用“首发前可重整 baseline”的结论。

## 当前状态矩阵

| 范围 | 当前状态 | 当前证据 | 不应声称 |
| --- | --- | --- | --- |
| 独立消费者 | 仓外工程可选择任务监督、代际换代、定时调度、HTTP 和数据库，并通过 `pkg/extension` 解析模块目录 | [Worker 验收](../internal/tools/scaffold-verify/worker_test.go)与[HTTP＋SQLite 验收](../internal/tools/scaffold-verify/http_test.go)分别编译入口并检查实际依赖 | 独立发布、长期版本兼容仍待首发决策 |
| Console 产品扩展 | 模块清单生成 Go 接线，决定当前二进制含有哪些模块。配置决定已编译的可选模块在当前代是否启用。默认启用 Todo，禁用时保留数据和迁移契约 | [公开目录](../pkg/extension)与[候选代切换验收](../internal/console/extension_selection_test.go)、[源码摘除验收](../internal/tools/scaffold-verify/todo_removal_test.go)、[扩展接入验收](../internal/tools/scaffold-verify/extension_test.go) | 部署时安装新二进制插件属于另一个产品范围 |
| 根 Go 工程 | 当前 root build、Go quality、CLI、API、migration 和 release 配置的事实范围 | `go.mod`、`cmd/app`、`internal/console`、`.github/workflows` | 不应把其它前端或历史目录自动视为同一运行时 |
| Admin WebUI | 当前工作树包含 Go 托管端、模块 WebUI 声明和 HTTP manifest。完整 Admin WebUI 根目录缺失 | `internal/webuihost`、`internal/webui`、`internal/console/modules/*/binding/webui` | 依赖前端源码和资源的生成、构建与浏览器验收需要在提供对应资源后执行 |
| 独立前端 | 当前工作树没有独立前端根目录 | 根目录与 Go 构建入口 | 不属于本次后端交付 |
| 项目身份 | 显示名为 Neo-C，仓库为 `reina0721/neoc`，Go module 为 `github.com/reina0721/neoc`，可执行文件和镜像名为 `neo-c` | `.scaffold/identity.yaml` 和 `go run ./internal/tools/identity-gen --check` | 正式发布在首发验收后另行确认 |

## 当前运行边界

- 本地后端启动和 WebUI 两种模式启动路径见[五分钟本地启动](../README.md#五分钟本地启动)。
- WebUI 质量门禁验证静态生成、lint、类型、测试和 build，不启动后端，不代表浏览器 E2E 或生产静态托管已经完成。
- API、CLI、management、数据库迁移和外部资源的当前行为必须回到对应主题文档与代码入口确认。

## 变更规则

项目阶段、兼容对象、实现范围、构建入口、前端集成方式、产物身份或生产交付方式变化时，同步更新本文和对应主题。涉及破坏性变更时，先确认影响和处置方式。

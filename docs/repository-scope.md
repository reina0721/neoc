# 项目范围与当前状态

本文是仓库边界的当前 authority。它描述代码和交付链已经证明的状态，不把目录存在、历史记录或目标设计当成已集成能力。

## 当前目标语境

本仓库在单一 Go module 内维护可独立消费的工程底座。产品显式选择运行宿主、可选组件与自身业务。Console 是仓内产品，Worker 是使用临时独立 module 和本地 `replace` 验收的第二种消费方式。首发前的 `origin/main` 是共享开发基线，当前尚无正式 release 或已确认的外部生产兼容对象。

该语境产生以下当前约束：

| 主题 | 当前结论 |
| --- | --- |
| 首发前演进 | 模块 owner、schema、命名或装配错误应直接收敛为干净单轨 baseline，不为未发布历史保留 alias、旧入口或自动升级链。 |
| 历史证据 | Git 与 `docs/changes/` 保留为什么变化；当前源码、migration 和主题文档只表达首发目标状态。 |
| 本地运行数据 | `.data/`、本地配置和其它未跟踪运行数据仍属于用户；即使没有正式 release，也不得未经当次确认自动删除、覆盖或迁移。 |
| 兼容冻结点 | 首个经确认的正式 tag/release 冻结首发 migration、API 和配置兼容基线；此后破坏性变化必须重新研究版本与迁移策略。 |
| Todo 定位 | Todo 是默认保留、可完整删除的学习型业务示例，不是底座依赖；保留或移除由明确产品范围决定。 |

若发现正式发布、外部消费者、生产数据库或兼容承诺的新证据，相关任务必须刷新本语境并回到研究阶段，不能继续套用“首发前可重整 baseline”的结论。

## 当前状态矩阵

| 范围 | 当前状态 | 当前证据 | 不应声称 |
| --- | --- | --- | --- |
| 独立消费者 | 后台工程可按需选择任务监督、代际换代、本地定时调度或 Redis 执行权 | [仓外消费者验收](../internal/tools/scaffold-verify/worker_test.go)分别编译入口并检查实际依赖 | 独立发布、长期版本兼容仍待首发决策 |
| Console 产品扩展 | 每项业务在自己的目录交付实现与清单。默认选中 Todo。只摘除其清单或整目录后，重新生成即可运行其余服务 | [两种摘除验收](../internal/tools/scaffold-verify/todo_removal_test.go)、[新增扩展验收](../internal/tools/scaffold-verify/extension_test.go) | 部署时安装、独立发行业务插件属于另一个产品范围 |
| 根 Go 工程 | 当前 root build、Go quality、CLI、API、migration 和 release 配置的事实范围 | `go.mod`、`cmd/app`、`internal/console`、`.github/workflows` | 不应把其它前端或历史目录自动视为同一运行时 |
| Admin WebUI | 当前工作树包含 Go 托管端、模块 WebUI 声明和 HTTP manifest。完整 Admin WebUI 根目录缺失 | `internal/webuihost`、`internal/webui`、`internal/console/modules/*/binding/webui` | 依赖前端源码和资源的生成、构建与浏览器验收需要在提供对应资源后执行 |
| 独立前端 | 当前工作树没有独立前端根目录 | 根目录与 Go 构建入口 | 不属于本次后端交付 |
| `old-backend/` | 按文档治理范围明确排除，不属于当前 authority、链接图或 docs guard 扫描 | 本文的范围声明与 `docs/documentation.yaml` | 本任务不审计、修改、迁移或删除其内部内容 |
| Git/产物身份 | Git remote 为 `reina0721/community-go`；Go module、Docker 与 `.scaffold/identity.yaml` 仍是 `go-scaffold-template` | `git remote`、`go.mod`、`.scaffold/identity.yaml` | 不应把身份迁移描述为已完成；迁移需单独决策和验证 |

## 当前运行边界

- 本地后端启动和 WebUI 两种模式启动路径见[五分钟本地启动](../README.md#五分钟本地启动)。
- WebUI 质量门禁验证静态生成、lint、类型、测试和 build，不启动后端，不代表浏览器 E2E 或生产静态托管已经完成。
- API、CLI、management、数据库迁移和外部资源的当前行为必须回到对应主题文档与代码入口确认。
- `docs/changes/` 和 `docs/research/` 是证据层；它们不替代本文或其它当前主题 authority。
- 导入基线和任务来源见[脚手架基线来源](scaffold-baseline.md)，不作为当前实现说明。

## 变更规则

如果项目阶段、兼容对象、实现范围、构建入口、前端集成方式、产物身份或生产交付方式发生变化，必须更新本文并提交文档影响记录；如果目标超出本次已确认范围，应先创建新的研究/计划变更。

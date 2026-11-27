# 架构说明

本目录是当前架构阅读入口。项目采用显式 composition root，把启动期 immutable `applicationBlueprint`、底层能力、Application Generation、业务模块和进程生命周期连接成单轨运行模型；构建期只发现受控产品目录中的声明。运行期通过普通 Go 调用装配。

## 阅读主线

1. [当前运行结构](#当前运行结构)：先确认入口、composition、Application Generation、模块和 `pkg` 的实际关系。
2. [应用模块边界](../../internal/module/README.md)：业务模块如何收口 Model、Service、Adapter、Handler、binding 和 contribution。
3. [Kernel 与 App 组件装配](../../internal/kernel/README.md)：底层组件如何通过 Plan、typed Input、Lease、Replacement、生命周期和重载治理进入进程。
4. [Kernel App 组件开发](../../internal/kernel/app/README.md)：跨业务复用且由进程统一选择的底层能力如何声明、构造、输出和验证。
5. [技术选型与架构复核基线](technology-selection.md)：判断现有能力应保留、升级、替换、自研还是通过架构重构解决，并记录当前候选与实施顺序。
6. [pkg 封装规范与能力清单](../../pkg/README.md)：面向业务模块开放的项目自有能力、第三方封装边界和暂缓路线。
7. [应用模块开发指南](../development/application-module-development.md)：新增模块时如何做能力评估、选择模块专属 Adapter 或底层 Capability，并接入 HTTP/config/cli/migration/i18n/schedule/message binding。

## 工程底座与产品

| 职责 | 所有者与依赖方向 |
| --- | --- |
| 基础库 | `pkg/clock`、`pkg/idgen`、`pkg/validation` 可按需导入。调用方声明需要的行为，产品选择默认实现。 |
| 宿主 | `pkg/supervisor` 负责进程就绪、任务取消和有界退出，最小 Worker 仅需标准库与该包。 |
| 可选组件 | `components/reload` 管理候选发布与退役，`components/httpserver` 持有监听入口及流量统计，`components/scheduler` 管理定时触发、执行准入、取消与终结。产品可分别选择。 |
| 业务 | `internal/module/<业务>` 拥有用例和规则。Organization 由用例划定事务边界，SQL 仓储实现操作，账号查询通过独立依赖提供。 |
| 产品 | `internal/console` 显式选择能力与业务。静态 `catalog` 供生成器和产品装配同时读取，当代处理器与资源由 Console 绑定。 |

[独立 Worker](../../internal/tools/scaffold-verify/testdata/worker/worker.go) 展示最小接入，[换代验收](../../internal/tools/scaffold-verify/testdata/worker/reload_test.go) 展示按需添加组件。[单机调度 Worker](../../internal/tools/scaffold-verify/testdata/scheduledworker/worker.go) 将同一 Scheduler 交给 Supervisor；Console 通过 Kernel 适配器和 Generation 承担跨组件发布顺序。分布式任务可显式选择 `pkg/coordination/redislease`，由创建 Redis 客户端的一方关闭连接池。

### 用消费场景确定分层

| 层次 | 消费场景和保证 | 所有者与替换边界 |
| --- | --- | --- |
| 工程运行底座 | 最小 Worker 与 Console 共用进程就绪、取消和有界停止。定时 Worker 与 Console 还共用调度运行时。 | 调用方选择组件。时钟是构造参数，Kernel 的 Logger 替换使用同一 Plan 的类型化绑定，调度由显式选择的宿主管理。 |
| Console 产品装配 | 一份模块声明分别供离线协议、启动配置、一次性 CLI 和长期服务使用。只有实际发布的入口需要运行工厂。 | Blueprint 持有代码声明和内嵌语言目录。单次命令持有各自的资源，Generation 持有当代租约和处理器，扩展只借用所需能力。 |

目录顺序可以决定无依赖声明的稳定输出。身份到组织的账号查询端口，以及 HTTP、消息和调度之间的准入与退役顺序由 Console 明确编排。调用期的 `context.Context` 负责取消、截止时间和请求元数据。仓外 Worker 的编译依赖检查、Console 的新增与摘除测试、候选代失败后的旧监听和旧租约测试分别验证这些边界。

## 当前运行结构

- `cmd/app` 只负责进程 I/O、基线日志、参数分支和信号入口。
- `internal/console` 是 Console 产品的 composition root，显式装配 Bootstrap CLI、migration one-shot 与长期 Service。
- `Application.New` 一次构造并校验 `applicationBlueprint`，冻结权限目录、开发默认授权、语言资源、WebUI 与 HTTP 操作策略；长期 Service 的所有 Generation 与 one-shot CLI 都只引用该 Blueprint。
- 长期 Service 通过 Application Generation 管理配置快照、资源复用、runtime module/Handler、listener、HTTP route、定时任务、消息 Consumer 准入、compatibility、ready 状态和优雅停止。
- 进程入口选择一次业务时钟。一次性命令从 Kernel 取得该值，Service 将同一个值传入每次构造的 Generation。业务时钟没有关闭权或换代过程；数据库等动态资源继续按租约与候选状态治理。
- 业务模块位于 `internal/module/<name>`，用类型化端口交付业务贡献。扩展目录中的工厂在产品侧连接业务端口，目录发现仅发生在构建期。
- `pkg/<name>` 只暴露项目自有能力契约；第三方具体类型留在 Adapter 或 Kernel App 实现内。

## 关键边界

| 边界 | 当前规则 |
| --- | --- |
| 进程入口 | `cmd/app` 不装配业务对象；所有模式进入 `internal/console.Application`。 |
| 配置 owner | `internal/console/configuration.go` 集中应用配置节，Kernel composition 补齐底层配置节；未知配置在资源副作用前失败。 |
| 产品选择 | `internal/console/extensions/<业务ID>/extension.json` 声明该业务参与的入口。生成器按类型生成静态协议与产品接线，组合根在调用或换代时注入工厂需要的能力。 |
| HTTP 契约 | `catalog.HTTPRegistrations` 向离线生成器提供与应用蓝图同源的无资源声明，`internal/transport/http` 绑定运行路由。 |
| 模块贡献 | `module.Contribution` 只输出 Participant、Schedule Binding 和 Message Contribution；composition 校验后集中安装。 |
| 技术与承载架构 | 先按[技术选型与架构复核基线](technology-selection.md)比较成熟候选和实际收益；现有 Kernel/Generation 形态不是不可调整前提。 |
| 底层能力 | 只有跨业务复用且由进程统一选择、并且确有进程级生命周期治理收益的资源进入 `pkg -> internal/kernel/app -> internal/kernel/composition`。 |
| 历史设计 | `docs/research/**` 和 `docs/changes/**` 保留研究与任务证据；当前架构以本页链接的正式主题为准。 |

## 生命周期治理

Console 在 `applicationBlueprint` 上构造换代工厂，用 `reload.Coordinator` 管理当代资源和退役，用 `httpserver.ListenerHub` 管理 HTTP 监听。候选 Generation 从同一配置快照构造 Logger、Database、Cache、I18n、Storage、Execution、Scheduler、Messaging、IAM、Organization、Navigation、Todo、Auth、Ops、HTTP route 和 management route，并引用启动期 Blueprint；Prepare 失败时 current 不变，Commit 后旧代排空并释放资源，清理失败进入 cleanup debt 并撤销 readiness。Navigation 每次 Manifest 请求读取当前数据库策略并投影 Blueprint 的静态 Catalog，不创建 watcher、cache 或独立生命周期资源。

one-shot CLI 走 Bootstrap 或 invocation-scoped Kernel 路径，不启动长期 watcher、HTTP listener、schedule 或 messaging Consumer。

## 当前权威与历史证据

当前架构说明以本页链接的主题文档为准。历史研究和设计过程保存在 [研究档案](../research/README.md) 与 [任务级变更记录](../changes/README.md)，用于解释决策来源和验证证据，不作为并列的当前规范。新增架构能力必须同步更新本页或对应主题页，不能只在最近代码目录旁新增说明。

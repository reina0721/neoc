# 应用模块开发指南

本文是当前项目新增应用模块的权威开发入口。目录职责和允许依赖见 [`internal/console/modules`](../../internal/console/modules/README.md)，当前与暂缓的底层 Capability 见 [`pkg`](../../pkg/README.md)，资源的打开、借用和关闭见 [Console 资源适配](../../internal/kernel/app/README.md)。

应用模块是一个进程内的业务单元。模块持有模型、用例及其适配器，产品组合根负责提供具体依赖并连接入口。

新增业务能力必须先完整收口到 `internal/console/modules/<name>`。这里的“完整”指 model、repo、service、handler、Adapter、binding、配置、migration/运行单元与 contribution 等真实职责都由该模块拥有，不要求为不存在的职责制造空目录。只有能力评估同时证明资源跨业务复用且由进程统一选择，再把资源的配置、打开和关闭集中在产品装配位置。

需要幂等 / 失败重试 / 执行记录的业务操作，接入 `execution` 能力的方法见 [业务模块接入 execution 能力](./execution-capability.md)（声明式命名策略、`OperationExecutor` 用法、错误语义、观测与多实例边界）。

需要 cron / fixedDelay 触发的业务任务，通过 `module.Contribution.Schedules` 接入，完整声明、策略与恢复语义见 [业务模块接入定时调度能力](./scheduled-task-capability.md)。模块不得自行创建 scheduler、Redis client 或隐式注册流程。

需要生产或消费外部消息时，通过 `module.Contribution.Messages` 声明 Contract/Binding，完整生产、消费、可靠性与
Provider 边界见[业务模块接入消息系统适配能力](./messaging-capability.md)。模块不得创建 Broker Client、直接 ack/nack
或建立隐式订阅。

## 适用语境与证据边界

本指南按变更语义触发，不只在用户明确说“新增应用模块”时生效。以下任一情况都必须先回到本指南完成能力与 owner 评估：

- 新增业务领域、用例、Service、Repository、Handler、HTTP/CLI/WebUI 入口或模块目录；
- 在既有模块中新增第三方 SDK、Client、持久连接、goroutine、缓存、migration、定时任务或消息 Producer/Consumer；
- 把模块专属能力提升为 `pkg` 或 Kernel Capability，或者让 composition 开始选择新的进程级资源；
- 改变配置 section、资源关闭权、reload 分类、跨模块协作、错误/一致性语义或运行诊断 owner。

只修改局部纯算法、文案或无副作用映射，且没有改变上述边界时，可以引用既有评估并说明为什么无需重做；不能用“没有新建目录”或“只在现有模块加代码”规避本指南。

项目规范的“已命中”必须绑定相应证据：

- package/import、第三方类型泄漏、配置 owner、契约生成和日志旁路等结构规则，以当前测试或扫描器覆盖到目标文件并通过为证据；
- 生命周期、取消、失败、重载、协议与产品行为，以对应单元、集成、进程或外部协议验证为证据；
- 研究结论、人工审查和外部环境状态只能证明其实际覆盖范围，不能用 `go test ./...` 或文档中的“必须”替代。

验证命令通过前，必须先确认门禁确实发现了本次新增的模块、Binding、配置节、资源或入口。硬编码既有模块清单的测试只能证明该清单，不能自动证明未来模块也受保护。

## 1. 开始条件

收到“新增应用模块”请求后，不先复制 Todo 目录，也不先创建空 Handler、Repository、配置或 CLI。研究阶段先写清：

- 业务能力名称、actor、触发条件、成功结果和不变量；
- 输入缺失、重复、冲突、取消和依赖失败的语义；
- 真实需要的 HTTP、Application CLI、后台运行单元或其他入口；
- 数据所有权、事务范围、一致性和迁移要求；
- 所有外部副作用和依赖能力；
- 验收示例与明确非目标。

如果这些问题不足以判断依赖、资源和失败边界，继续研究，不预建模块骨架。

## 2. 必答能力评估

开始实现前，根据实际用例完成以下评估。记录现有能力的复用证据以及新增依赖的选择理由。

| 维度 | 必答问题 | 交付结果 |
| --- | --- | --- |
| 用例 | 哪个 actor 触发什么行为，有哪些外部副作用 | 用例、约束与非目标 |
| 现有能力 | `pkg` 和 production composition 已有哪些能力可复用 | 能力、入口与代码证据 |
| 新能力 | 是否新增外部系统、SDK、协议或跨模块能力 | 有/无及理由 |
| 技术候选 | 标准库、成熟第三方与当前自研实现分别能否满足需求 | 候选、版本、安全/维护证据与取舍 |
| 归属 | 是否只服务本模块；若拟升级底层，是否同时有跨业务消费者和进程统一选择证据 | 唯一语义 owner 与分类矩阵结论 |
| 资源 | 是否有连接、Client、listener、订阅、goroutine、缓存或派生句柄 | 构造和释放 owner |
| 运行 | 是否需要 Start、Ready、Health、Run、Stop、Wait | 运行 owner 和顺序 |
| 配置 | 是否有配置、Secret、Defaults、严格校验和变化分类 | section owner 与失败语义 |
| 出口 | 普通接口、稳定 facade 还是 Lease Access | 最小调用契约 |
| Reload | 新旧实例能否并存、排空和回滚，还是只能重启 | 适用策略与证据 |
| 契约适配 | 当前项目契约能否表达全部保证 | 适用、不适用或待研究 |
| 架构适配 | 当前模块、Kernel、Generation 与 composition 边界是否适合作为承载基础 | 保留、局部调整或架构重构及收益 |
| 失败 | 取消、超时、重试、幂等、背压、降级和清理错误如何处理 | 可识别错误与诊断 |
| 日志 | 哪些生命周期、外部结果和状态变化必须记录；谁是唯一 owner；level、字段、脱敏和验证是什么 | 引用[开发日志规范](logging.md)的事件与验收清单 |
| 影响 | composition、Host、HTTP、CLI、配置、迁移和测试受何影响 | 文件与验收清单 |

能力评估的第一步是核对真实代码，而不是只读能力名称：

1. 从 [Console 资源准备](../../internal/console/generation_prepare_resources.go) 和[模块装配](../../internal/console/generation_modules.go) 对照产品打开的资源与模块实际消费的端口。
2. 从 [`pkg/README.md`](../../pkg/README.md) 确认项目能力契约、第三方边界和暂缓路线。
3. 从[技术选型与架构复核基线](../architecture/technology-selection.md)确认成熟方案优先、候选核验、承载架构复核和决策输出要求。
4. 追踪候选能力的构造位置、调用方、配置、资源 owner、停止和测试。
5. 只在现有能力确实不满足真实用例时提出新 Capability。

每项明显通用能力都必须输出 `保留 / 升级 / 替换 / 合理自研 / 退役 / 架构重构` 中的一项明确结论。建议第三方方案时同时写明项目内职责、接入 package、谁拥有资源和哪些技术类型不能越界；保留自研时必须说明成熟候选不适用的证据、维护责任与退出条件。

## 3. 能力归属决策

对每项依赖作出以下四类结论之一。

### 3.1 复用现有 Capability

composition root 从现有稳定能力取出模块真正需要的最小接口并显式注入。跨模块协作由使用方定义端口，产品在构造时提供相应实现。

### 3.2 模块专属 Adapter 或运行单元

只服务单个业务语义、没有跨模块稳定契约价值的第三方 SDK、Client 或协议转换，留在 `internal/console/modules/<name>/adapter/<technology>`。Adapter 依赖并实现模块调用方定义的窄 port；第三方类型、错误、配置对象、Option、Client 和关闭权不得越过 Adapter package。模块的 Model、Service、binding、`Dependencies`、`Module` 与 contribution 只暴露标准库或项目自有类型，composition 不得穿透模块根导入其私有 Adapter。

模块专属 cache、goroutine、migration、非消息协议消费者循环、索引同步或清理任务以有明确 owner 的 binding/contribution/Participant 接入应用；统一消息 Consumer 的协议循环由 Messaging Component 拥有，模块只贡献 Handler Binding。拥有第三方 SDK 或 goroutine 本身不构成 Kernel Capability 升级理由。

### 3.3 跨业务且由进程统一选择的底层 Capability

满足以下两项时，产品组合根统一接管共享资源。Console 的资源适配器位于 `internal/kernel/app/<name>`。

1. 已有跨业务消费者或资源语义明确不属于任何单一业务模块；“未来可能复用”不算证据。
2. 实现、配置、资源 identity、生命周期或替换策略必须由进程 composition 统一选择，模块不能各自安全构造。

只满足跨业务复用但不需要进程选择的普通库，可以评估进入 `pkg`，但不得虚构 Kernel App 组件。只服务一个模块，即使拥有 SDK、Client、cache、连接或 goroutine，也继续收口在该模块并通过 contribution/Participant 管理生命周期。

业务专属与底层 Capability 是互斥分类。当前 Observability 同时覆盖 Auth/Todo 业务 HTTP 与 Ops management/diagnostics，且 registry/provider/exporter 由进程统一选择和治理，因此 Console 打开并持有观测资源，Ops 消费指标和诊断端口。能力状态和验证边界见[运行能力矩阵](../operations/runtime-capabilities.md)。

### 3.4 证据不足

不能确定调用语义、资源 owner、一致性或失败保证时，保持研究状态。不得用占位 Adapter、空生命周期 Hook、虚构配置或 `TODO` 冒充接入完成。

## 4. 模块开发路径

能力评估通过后，按真实复杂度建立模块，不为了目录对称创建空层：

```text
internal/console/modules/<capability>/
├── extension.json  # 产品选择与入口声明
├── model/          # 业务状态、值与不变量
├── service/        # 用例与调用方拥有的窄 port
├── adapter/        # 仅模块专属第三方实现；不得向外泄漏技术类型
├── repo/           # 持久化 Adapter；仅在真实需要时建立
├── httpcontract/   # 纯协议 DTO 与窄操作接口
├── handler/        # HTTP 操作实现、DTO 映射、错误呈现、请求窄端口
├── middleware/     # 模块拥有的 HTTP 横切策略
├── binding/
│   ├── config/     # 模块配置 owner
│   ├── migration/  # 模块拥有的迁移 SQL 与版本表
│   ├── console/    # 需要注入产品能力时提供运行或命令工厂
│   ├── http/       # Huma typed input/output、metadata 与无资源 registration
│   └── cli/        # 模块自有 CLI Handler/已绑定命令 contract
└── module.go       # 纯内存局部装配与 contribution 输出
```

Todo 是当前完整示例，但只复制依赖方向和验证方法，不复制业务字段或无关入口：

```text
model <- service <- handler <- module.go <- internal/console
service <- repo <- module.go
httpcontract <- handler
httpcontract <- binding/http <- internal/console/httpcatalog
```

开发顺序：

1. 用 Model 表达业务状态与不变量；没有独立领域行为时不制造空领域层。
2. Service 定义用例和自己需要的 Repository、跨模块、Clock、ID 等窄 port。
3. 先用 fake port、固定时间和固定 ID 验证成功、冲突、依赖失败、取消与超时。
4. 实现实际需要的数据库、缓存、远程协议或其他 Adapter，并验证第三方错误转换、exported 类型、配置和资源边界；模块 `repo` 可在 `pkg/database` 的租约 callback 内直接使用 GORM concrete record，但不得把 GORM 类型带入 Service、Model、port 或 composition。只有跨业务复用与进程统一选择两项均有证据时才走完整底层 Capability 路径。
5. 根据用例实现 HTTP、CLI 或后台入口。普通 HTTP 模块在 `httpcontract` 定义操作接口与协议 DTO，由 `handler` 实现操作并负责映射、错误呈现和主体访问。`binding/http` 拥有 Huma typed input/output、operation metadata 与无资源 registration。不同入口直接复用同一 Service。
6. `module.go` 只做无 I/O、无 goroutine、无资源探测的局部装配，并返回窄 Handler/Service 与完成品 contribution。
7. `internal/console` 显式选择模块、适配最小 Capability、连接跨模块 port、聚合模块基础契约与运行期 handler、合并 contribution 并建立 Host；`internal/tools/contract-gen` 从模块契约生成 `api/openapi.yaml` 与 operation inventory，`internal/transport/http` 只把完整契约绑定一次路由与校验。

HTTP 的固定构造顺序是 `模块顶层 typed Handler + binding Huma registration → composition 显式聚合 → transport 统一安装 operation metadata、Problem、OperationGate 与 chi route → application Router → Server`。registration 必须能在没有数据库、缓存、网络客户端或业务 Service 的 build mode 下构造 OpenAPI；运行期依赖只允许被 handler closure 捕获。`none`、`bearerAuth`、`webuiSession` 只描述认证 profile，Bearer header、Cookie、Origin 与 CSRF 细节由 Auth 来源或具体模块拥有，transport 不按 URL 前缀猜测。新增模块不得复制 Router、OpenAPI、operation 表或另建协议 DSL。

### 产品扩展目录

每个模块的实现和 `extension.json` 都在 `internal/console/modules/<业务ID>/`。清单的 ID 等于目录名，使用 `schemaVersion: 3`。清单是否存在决定模块是否编译入产品。必备模块由 [Console 产品策略](../../internal/console/productpolicy/policy.go) 指定，缺失时生成失败。可选模块生效状态由 `extensions.<id>.enabled` 决定，省略会采用清单的默认值。关闭运行入口会保留配置、权限、翻译和迁移契约。

例如，一个只发布权限的模块可以提供 `binding/permission.Definitions()`，并声明：

```json
{"schemaVersion": 3, "id": "reports", "defaultEnabled": true, "facets": {"permissions": true}}
```

| 清单字段 | 接入契约 |
| --- | --- |
| `defaultEnabled`、`dependsOn` | 顶层必填的布尔启用默认值，以及按需声明的模块依赖。当前候选启用模块时，声明的依赖也必须启用。 |
| `scheduleTasks`、`messageRoutes` | 顶层声明 Task ID 和消息 Route ID 归属。运行工厂交付相应任务或消息绑定，宿主在开启准入前核对归属。 |
| `facets.http` | 静态协议路径为 `binding/http` 或 `binding/http/contract`，提供无资源的 `Registration()`。可选模块工厂负责提供运行处理器，必备模块由 Console 组合同一声明与实际处理器。 |
| `facets.permissions`、`migrations`、`webui`、`i18n` | 值为 `true` 时，从对应 binding 读取 `Definitions()`、`Set()`、`Binding()`、`Messages()`。 |
| `facets.developmentGrants` | 由 `binding/console` 提供 `DevelopmentGrants()`。Blueprint 校验授权归属。 |
| `facets.configuration`、`cli`、`runtime` | 每个工厂填写 `binding`、`factory` 和有序的 `inputs`。每个 Go 形参对应一项 `{"port":"host.<字段>"}` 或 `{"port":"port.<端口>"}`，无参填写 `[]`。带 `forModule: true` 的宿主函数先接收模块 ID，如 Todo 的 `OpenFor`。`provides` 将本阶段工厂结果的字段导出为命名端口。CLI 和运行期跨模块端口同时产生启用依赖，配置端口只决定编译目录的装配次序。必备模块的运行依赖由产品根直接传给构造器。 |

从 [Todo](../../internal/console/modules/todo/extension.json) 查看配置、CLI 与运行工厂的完整接线，从 [Inspection 验收模块](../../internal/tools/scaffold-verify/testdata/runtimeextension/inspection/extension.json) 查看带任务的新增模块。需要在关闭时停止的后台工作接入 Scheduler 或 Messaging，由宿主协调准入和排空。

修改清单、静态 HTTP 契约或工厂签名后，在根目录执行 `go generate ./internal/transport/http/api` 更新 Go 接线、OpenAPI 和 operation inventory。检查命令为 `go run ./internal/tools/extension-gen --check`。运行时使用已编译目录。

### 4.1 统一 binding 契约清单

业务模块按需提供以下 binding / 接入契约，每类的声明位置、接入方式、维护位置统一如下。仅按真实需要建立对应的 binding，不为了目录对称创建空层。

| Binding / 契约 | 声明位置 | 接入方式 | 维护位置 |
| --- | --- | --- | --- |
| HTTP binding | `httpcontract`（操作接口与 DTO），`handler`（实现与映射），`binding/http`（Huma 声明） | 产品目录为生成器提供静态 registration，运行时用同一声明绑定处理器 | `internal/console/modules/<name>` |
| config binding | `binding/config` | composition 连接模块 Config | `internal/console/modules/<name>/binding/config` |
| cli binding | `binding/cli` | cmd（command）装配 | `internal/console/modules/<name>/binding/cli` |
| migration binding | `binding/migration` 的独立 Set/版本表/checksum | composition 显式注册到 application Migration Catalog | `internal/console/modules/<name>/binding/migration` |
| permission binding | `binding/permission` 的精确 Key/owner/description message ID | composition 显式聚合 Permission Catalog，并校验 operation/WebUI 引用 | `internal/console/modules/<name>/binding/permission` |
| i18n binding | `binding/i18n`（`Messages() i18n.Source` 与模块内嵌资源） | 启动蓝图聚合语言目录，再按模块注入 `pkg/i18n.Translator` | `internal/console/modules/<name>/binding/i18n` 与模块内语言资源 |
| middleware | `middleware/`（横切策略） | composition 挂载 | `internal/console/modules/<name>/middleware` |
| WebUI binding | `binding/webui`（Route/Navigation/Locale/MockSource + 分区注入点 HeaderActions/SidebarPanels/PageHeaderItems/FooterStatusItems 与 ActionPermissions；Route 可声明 WorkspaceTabPolicy 成独立工作区） | 产品清单选择 WebUI 声明；生成 `webuiRegistry` 与 `webuiZoneRegistry`，Manifest 按 access/availability 投影 | `internal/console/modules/<name>/binding/webui/web`（页面、zone 组件、locale、mock、CSS Module） |
| schedule binding | `module.go` 构造 `pkg/schedule.Binding` | `module.Contribution.Schedules`，由 application composition 统一聚合 | 模块 Service 与 `module.go` |
| message binding | 模块 `binding/message` 或 `module.go` 构造 `pkg/messaging` Contract/Producer/Consumer Binding | `module.Contribution.Messages`，由 application composition 聚合 Catalog、解析 Route 并注入窄 Publisher | 模块 wire contract、payload Adapter、Service Handler 与 `module.go` |

**新增业务模块必须接入的基础契约**：

- 暴露 HTTP operation 时，纯协议包应能独立于 Service、仓储和运行处理器导入。普通模块使用 `httpcontract` 和 `binding/http`。Auth 与 IAM 在 `binding/http/contract` 管理其协议声明和类型。蓝图与生成器从 `internal/console/httpcatalog` 读取同一产品选择，运行工厂用同一声明绑定当代处理器。
- 审计与会话示例：`auth.audit.list`（审计只读查询）、`iam.sessions.list/revoke`（会话集中管理）均按本节接入——Auth/IAM 各自扩展 `binding/http`、`binding/permission` 与 migration（Auth 新增 `auth_schema_migrations`），沿用 `webuiSession`/protected policy 与精确权限键；审计的持久化 Sink 由 Auth 模块内部装配（composition 只注入数据库租约，不 import 模块 adapter）。
- 业务操作审计：IAM/Organization/Navigation 在写操作完成边界经**模块自有窄 `OperationAuditWriter` port** 记录低敏操作审计；模块不 import Auth 实现，composition 是唯一连接点（把 Auth `OperationAuditWriter` 适配为各模块 port）。成功与最终失败都记录，审计写与业务事务解耦（失败低敏上报但不回滚业务结果）。
- 实体生命周期与乐观并发：IAM 账号资料更新/归档、角色资料更新/归档复用既有 `iam:account:write`/`iam:role:write` 与 optimistic version 协议——展示字段更新（改名）不触发授权 revision、归档走完整授权发布链路；Organization 分配改造为 `expectedVersion` 全量替换（冲突 409）。业务实体「状态/归档/改名」等生命周期操作与本模块业务规则同层实现，不开绕 Catalog 权限键或第二套授权。
- 若 operation 使用权限：模块贡献当前真实精确权限定义；禁止通配符、未知引用、预留未来模块 key，Catalog 也不承担角色关系。授权执行由 IAM 的 Casbin evaluator（`internal/console/modules/iam/adapter/casbin`）承担：模块只定义 `binding/permission` 的 Key，管理员经 IAM 动态分配把这些 Key 授予业务角色，Auth 通过 `DecisionPoint` 逐 operation 判断；业务模块不得自建第二套授权判断或直接读取 IAM 角色关系。
- 若拥有数据库 schema：每个模块使用自己的版本表和 source，显式注册到 Migration Catalog；执行顺序按 ModuleID 确定，不建立跨 set 事务或扫描目录自动注册。
- 若有用户可见翻译：必须提供 i18n binding（自有语言资源 + `binding/i18n`），经产品启动蓝图聚合后通过注入的 `pkg/i18n.Translator` 消费；不得绕过注入直接读 `pkg/i18n` 默认配置。
- `module.go` 只做纯内存装配并返回窄 Handler/Service 与 contribution；`internal/console` 是唯一跨模块连接点。
- 配置边界：`pkg/*` 只提供通用能力和基础默认；`kernel/app/*` 负责应用层默认与装配，不隐式依赖 `pkg/*.DefaultConfig()`。
- 若声明定时任务：业务逻辑留在模块 Service，`module.go` 只构造不可变 Binding；触发、并发、协调、Execution、Tracing、健康与 Generation 切换均由统一底层能力负责。
- 若声明消息生产/消费：payload 编解码与业务 Handler 留在模块，`module.go` 只构造不可变 Contract/Binding；Provider、confirm、ack/retry/DLX、Execution、Tracing、健康与 Consumer 代际均由统一消息能力负责。
- 若提供浏览器界面：除了 Route/Navigation/Locale/MockSource，还需要按需声明分区注入点（顶栏快捷入口、侧边栏辅助面板、页头注入、页签操作、底部状态）与页面内动作的权限钩子（`ActionPermissions`）；分区与交互规范的完整契约见 [WebUI 开发指南](webui.md) 的「骨架分区注入点（zone）与交互规范」节。轻量接入只写模块自身 Binding 与 `web/` facet（zone 组件、locale、mock），不修改宿主核心/SDK adapter/生成器源码；SDK capability 主版本变化是独立平台事件。

## 5. 资源和运行 owner

一个功能可以同时包含底层共享资源和模块专属运行单元，必须分别确定 owner：

- 共享连接、连接池、可换代 Client 或稳定能力出口只有同时跨业务复用且由进程统一选择时才由产品打开并控制关闭时机；
- 业务 Handler、migration、索引任务和模块 Cleanup 由模块 contribution 声明；统一消息 Consumer 协议循环由 Messaging Component 管理，其他模块专属运行单元由 Host/Supervisor 管理；
- listener、Server 和进程级 runner 由 application owner 管理，模块不自行创建第二套 Server；
- 创建资源的一方负责关闭，借用者不获得共享资源 `Close` 权；
- 每个 goroutine 必须能指出 owner、取消来源和 Wait 位置；
- Stop、Wait、Close 同时失败时保留主错误与全部清理错误。

构造阶段只建立普通对象图，不能访问数据库、网络、打开 listener 或启动 goroutine。需要依赖已启动资源的探测、migration 和长期运行必须进入显式生命周期阶段。

## 6. 资源所有权与运行期边界

| 业务需要 | 产品如何接入 | 谁负责释放 |
| --- | --- | --- |
| 时钟、ID、只读翻译目录 | 通过构造参数传递。固定值由产品选择，跟随配置改变的值在候选代创建 | 按具体类型判断，纯内存只读值随引用释放 |
| 数据库、缓存、对象存储 | 资源适配器通过 `Configuration` 提供校验与默认值，通过 `Open` 返回本次实例的窄端口及关闭函数 | Generation 或一次命令持有关闭权。模块在受控回调内借用资源 |
| HTTP、消息消费、定时任务 | 模块交付有类型的处理器，产品核对编译声明与有效选集，准备完毕后统一开启准入 | 产品先停止接收新工作，排空在途调用后再释放该代资源 |
| 已有资源需要排他接管 | 在产品中明确接管顺序及失败时恢复旧入口的条件 | 支持有界排空时由相关组件接管，无法安全热切换的配置通过重启生效 |

同一个请求从鉴权到业务调用使用同一代的模块和端口。候选和当前代可以安全共用的资源由 Console 按配置身份持有租约。具体行为见[资源准备](../../internal/console/generation_prepare_resources.go)、[发布](../../internal/console/generation_publish.go)和[退役](../../internal/console/generation_retire.go)。

## 7. 当前契约不适用时

出现以下任一事实时，明确记录“当前契约不适用”，停止能力实现并建立独立研究或 ADR：

- 新旧资源不能并存，但需求要求不中断切换；
- 需要排他资源 Handoff、消费者组原子交接或监听端口移交；
- 需要资源自身 Native Atomic Reload；
- 需要提交后的观察期、自动回切或跨代结果比较；
- 需要跨多个资源提交的原子性，现有产品编排无法保证；
- 无法确定借用对象、派生句柄、活跃请求或后台任务的排空边界；
- 失败、重试、幂等、补偿、一致性或恢复保证尚未定义。

升级流程：

1. 在当前模块研究中记录具体用例、缺口和受影响契约。
2. 比较 Application Generation、显式重启、模块级受管运行单元和专用 Handoff 四条路径。
3. 改变公共生命周期、依赖模型或资源切换语义时，更新对应主题并验证新边界。
4. 难以逆转的长期决策使用 ADR。
5. 新方案确认前，模块任务保持待确认，不增加空 Hook、静默回退或临时兼容层。

## 8. 典型能力示例

以下示例展示当前能力或后续能力必须回答的问题和所有权拆分。项目已经实现 RabbitMQ 消息适配；邮件、搜索仍未选择
通用 Capability，真实任务必须重新研究技术选型和契约。

### 8.1 消息系统

当前消息能力采用 `pkg/messaging -> internal/kernel/app/messaging -> internal/console` 单轨：模块声明 Contract、
Producer/Consumer Binding 与 Handler；composition 显式聚合并选择命名 Provider；Messaging Component 拥有连接、
confirm、ack/retry/DLX、恢复循环和 Consumer handoff。当前生产 Provider 为 RabbitMQ 4.3，公共语义是 Broker confirm
与 at-least-once，不承诺 Outbox/Inbox、事务发布或 exactly-once。

完整接入、配置、错误映射、多实例幂等边界和后续 Provider 扩展条件以[消息系统适配能力](./messaging-capability.md)为准。
如果真实用例要求 Kafka transaction、NATS Stream/Consumer、分区全序、数据库事务原子发布或跨进程 exactly-once，
当前契约不适用，必须建立新的研究与变更，不得把 RabbitMQ 语义或普通进程内实例切换扩大解释。

### 8.2 邮件

无长期资源的同步 API 调用可以是窄项目 Adapter；持久连接、模板缓存、异步投递队列和重试 Worker 会引入资源与长期运行 owner。

研究必须区分：

- “发送请求已接受”与“邮件最终送达”；
- 模板、附件、地址和敏感字段的所有权；
- 幂等键、限流、可重试错误和永久失败；
- 同步失败、异步补偿和投递诊断；
- Client 连接、队列和 Worker 的关闭与排空。

### 8.3 搜索

共享搜索 Client 只有同时跨业务复用并由进程统一选择时才是底层 Capability；查询模型、索引文档转换、增量同步和重建任务属于拥有数据语义的模块。

研究必须回答：

- Database 与索引之间的一致性目标和延迟窗口；
- 写入失败、重复事件、乱序和补偿；
- 全量重建、断点恢复和流量切换；
- 索引 schema/version、别名和回滚；
- 查询不可用时失败还是可观测降级。

需要原子索引或别名切换时，必须验证具体搜索系统的原生保证；它属于搜索服务自身的一致性语义。

### 8.4 i18n 接入规范

模块在 `binding/i18n` 使用 `go:embed` 携带语言文件，提供 `Messages() i18n.Source`，并在产品清单中设置 `"i18n": true`。启动时 Blueprint 校验并冻结已编译模块的语言目录，各代按配置构造译者。Handler 使用注入的 `pkg/i18n.Translator`；消息 ID 由所属模块定义，例如 `todo.error.todo_not_found`。业务翻译随二进制交付。部署者需要覆盖文案时，通过 `i18n.messageFiles` 指定外部文件。

## 9. 验证与完成标准

模块最低验证按实际入口和资源选择，不为目录完整制造无关测试：

- Model/Service 成功、输入、冲突、依赖失败、取消和超时测试；
- Repository/远程 Adapter 的转换、错误链、第三方类型零泄漏、资源借用与清理合约；
- HTTP/CLI/后台入口的协议边界和同一 Service 复用；
- route、command、module ID、Participant owner 和 import 架构检查；
- startup、ready、运行失败、反向停止、超时和资源泄漏测试；
- 严格配置校验、密钥处理、需要重启或候选切换的行为测试；
- 真实垂直切片验收及当前文档同步；
- 搜索确认没有旧入口、重复客户端、旁路构造或失效文档。

## 11. 页面工作台与权限描述键

- WebUI 页面优先使用平台组合：目录工作台（搜索树与 `InspectorPanel`，见部门页）、名录表格（`DataTable` 与行菜单，见岗位页）、选择器和编辑器两栏（见账号组织分配页）、设置行（见设置中心）。平台组件用法见 [WebUI 开发指南](webui.md)。
- 权限目录描述键统一为模块自有命名空间：`binding/permission/definitions.go` 的 `DescriptionMessageID` 使用 `permission.<module>.<rest>`，模块需在自有 webui locale 提供 `webui.<module>.permission.<rest>` 双语键（如 `webui.iam.permission.account.read`）；前端经 `@webui/sdk/i18n` 的 `translateOptional`/`ensureRouteLocale` 解析，缺失时回落目录键而不是显示「翻译资源缺失」。新增权限定义时必须成对补齐这两类键。
- 模块页面新增用户可见文案只进自有 locale（zh/en 成对），组件源码禁止中文与绕过翻译的用户文案（i18n 契约 lint 守护）。
- 列表页查询条统一用平台 `FilterBar`：筛选与排序并入同一行（行内标签 + 原生 select/input，input 可带 placeholder），结果计数/清除右对齐；不要在 FilterBar 之外再堆一行排序控件。批量操作使用 `BulkActionBar`（可选常驻禁用态，未选择时可发现不可点，如会话批量吊销）。行级操作列通过 `DataTable` 的 `renderRowMenu` + `rowMenuHeader` 提供可见表头与「1 主操作 + …」折叠；默认不启用 `columnVisibility` 空工具栏，避免表格上方无效留白（列配置能力按需以行内形态回归）。登录/初始化等空白布局页面复用 `.auth-panel` + `auth-section` 分组与密码显隐模式，不要自绘第二套表单。
- 跨实体筛选优先复用既有契约：会话列表已支持 `accountId` 查询参数（未传时回落当前账号），前端直接接线（账号下拉 + URL 参数），不要为同一能力新增重复接口。
- 批量操作契约：逐账号复用既有单实体安全语义（owner 不变量/安全 revision/session 撤销/审计），单个失败不中止，响应返回 `processed/failed` 与逐条稳定错误码（如 `not_found`/`owner_invariant`），不得把部分失败吞成成功或整体失败；前端经 `BulkActionBar` 附加动作 + 行选择呈现（先确认，后展示结果统计）。
- 列表筛选条：业务筛选放 `FilterBar` 左侧 `fields`，排序/次要控件放右侧 `trailingFields`（平台按此分组布局），不要让全部控件一字铺满整行；行级操作列通过 `rowMenuHeader` 提供可见表头，主操作与「…」使用带边界 chip 以增强可发现性。
- 列表页筛选与表格同卡呈现（不要把筛选做成独立卡片叠加在列表卡之上）；仪表盘等高信息页优先把「快照型」数据放在首屏上部并控制统计卡高度，避免首屏只露出标题。
- 复合控件（HeroUI Select 等）在多列受限容器内必须保持自身下拉 affordance（如 trigger 内 chevron），出现「行尾孤立箭头」即视为布局缺陷；本地持久化的互斥选项页（如语言）在没有显式选择时应与宿主解析逻辑一致地给出默认选中项。
- 菜单/分组标题文案要短且语义自足（如「身份与权限」而非「身份与权限管理」）：菜单标签占用侧栏固定宽度，过长会截断；标题文案只改模块自有 locale 值即可，无需改生成产物或后端声明。

构建通过不能替代资源生命周期或产品验收。交付必须区分已通过、未执行和被外部环境阻断的验证。

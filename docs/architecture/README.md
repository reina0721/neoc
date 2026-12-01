# 架构说明

本目录是当前架构阅读入口。构建工具从受控产品目录编译模块清单、阶段依赖和普通 Go 工厂调用。启动期 `applicationBlueprint` 冻结编译目录和静态契约。Console 根据同一份配置快照选择当前代的模块并注入有类型的宿主能力。

## 阅读主线

1. [当前运行结构](#当前运行结构)：先确认入口、composition、Application Generation、模块和 `pkg` 的实际关系。
2. [应用模块边界](../../internal/console/modules/README.md)：业务模块如何收口 Model、Service、Adapter、Handler、binding 和 contribution。
3. [Kernel 与 App 组件装配](../../internal/kernel/README.md)：基础设施如何从已校验的配置直接构造，以及进程、当代实例和调用各自的持有期限。
4. [Kernel App 组件开发](../../internal/kernel/app/README.md)：跨业务复用且由进程统一选择的底层能力如何声明、构造、输出和验证。
5. [技术选型与架构复核基线](technology-selection.md)：判断现有能力应保留、升级、替换、自研还是通过架构重构解决，并记录当前候选与实施顺序。
6. [pkg 封装规范与能力清单](../../pkg/README.md)：面向业务模块开放的项目自有能力、第三方封装边界和暂缓路线。
7. [应用模块开发指南](../development/application-module-development.md)：新增模块时如何做能力评估、选择模块专属 Adapter 或底层 Capability，并接入 HTTP/config/cli/migration/i18n/schedule/message binding。

## 工程底座与产品

| 职责 | 所有者与依赖方向 |
| --- | --- |
| 基础库 | `pkg/clock`、`pkg/idgen`、`pkg/validation` 可按需导入。调用方声明需要的行为，产品选择默认实现。 |
| 模块目录 | `pkg/extension` 用模块 ID、必备项、默认值和依赖解析启用选集。包仅依赖 Go 标准库。YAML 解码、任务与消息的归属校验由产品承担。 |
| 宿主 | `pkg/supervisor` 负责进程就绪、任务取消和有界退出，最小 Worker 仅需标准库与该包。 |
| 可选组件 | `components/reload` 管理候选发布与退役，`components/httpserver` 持有监听入口及流量统计，`components/scheduler` 管理定时触发、执行准入、取消与终结。产品可分别选择。 |
| 业务 | `internal/console/modules/<业务>` 拥有用例和规则。Organization 由用例划定事务边界，SQL 仓储实现操作，账号查询通过独立依赖提供。 |
| 产品 | `internal/console` 选择底层能力并管理发布。生成的 `httpcatalog` 提供全部已编译协议和按选集过滤的协议，`wiring` 按阶段将宿主与模块端口交给工厂。 |

[独立 Worker](../../internal/tools/scaffold-verify/testdata/worker/worker.go) 展示最小接入，[换代验收](../../internal/tools/scaffold-verify/testdata/worker/reload_test.go) 展示按需添加组件。[单机调度 Worker](../../internal/tools/scaffold-verify/testdata/scheduledworker/worker.go) 将同一 Scheduler 交给 Supervisor；Console 由 Generation 协调调度器和其他入口的发布顺序。分布式任务可显式选择 `pkg/coordination/redislease`，由创建 Redis 客户端的一方关闭连接池。

读取一次实际业务可从 [Todo 清单](../../internal/console/modules/todo/extension.json) 开始。[运行工厂](../../internal/console/modules/todo/binding/console/runtime.go) 将当前代的数据库、时钟、ID 与授权能力交给用例。[启动期蓝图](../../internal/console/blueprint.go) 另行冻结可离线读取的声明。

第二个产品用同一套公共 API 提供笔记的 HTTP 写读，自行选择 SQLite、迁移和巡检。它和 Console 扩展导入同一个巡检任务包，各自注入读取迁移版本的函数。任务可以在两个产品中独立启停，两个产品的路由、账号与数据库生命周期各有自己的所有者。见 [HTTP 服务装配](../../internal/tools/scaffold-verify/testdata/independenthttp/service.go)、[共享巡检任务](../../internal/tools/scaffold-verify/testdata/independenthttp/inspection/task.go)和 [Console 接线](../../internal/tools/scaffold-verify/testdata/runtimeextension/inspection/binding/console/runtime.go)。

### 用消费场景确定分层

| 层次 | 消费场景和保证 | 所有者与替换边界 |
| --- | --- | --- |
| 工程运行底座 | 最小 Worker 与 Console 共用进程就绪、取消和有界停止。定时 Worker 与 Console 还共用调度运行时。 | 调用方选择组件。时钟与 ID 生成器是构造参数，Logger 在候选成功提交时切换，调度由显式选择的宿主管理。 |
| Console 产品装配 | 配置生成、离线协议和迁移读取已编译目录。一次性命令读取当前配置判断是否可执行。Service 只构造选中的运行工厂。 | Blueprint 持有静态权限和语言目录。单次命令持有短期资源，Generation 持有当代租约、有效操作目录和处理器。 |

必备模块由产品根直接构造并交付绑定。可选工厂通过 v3 清单按顺序列出输入端口。生成器校验阶段依赖和端口归属，Go 编译器校验调用类型。HTTP、消息和调度之间的准入与退役由 Console 明确编排。调用期的 `context.Context` 负责取消、截止时间和请求元数据。仓外 Worker 编译、Console 扩展接入和候选代回滚测试分别验证这些边界。

## 当前运行结构

- `cmd/app` 只负责进程 I/O、基线日志、参数分支和信号入口。
- `internal/console` 是 Console 产品的 composition root，显式装配 Bootstrap CLI、migration one-shot 与长期 Service。
- `Application.New` 构造 `applicationBlueprint`，持有编译模块目录、权限、开发默认授权、语言资源、WebUI 与完整 HTTP 契约。Service 和业务 CLI 根据候选配置解析选集和有效操作策略。
- 长期 Service 的 [Prepare](../../internal/console/generation.go) 从配置快照准备候选资源、模块和监听。[Commit](../../internal/console/generation_publish.go) 协调发布与准入，[Abort、Retire 和 Stop](../../internal/console/generation_retire.go) 处理候选失败、旧代排空与资源释放。
- 进程入口统一选择时钟与 ID 生成器。业务 CLI、IAM、Organization、Todo 和 HTTP 中间件通过各自的构造参数取得所需能力。重载沿用同一实例，数据库等动态资源仍按代际租约管理。
- `internal/console/modules/<id>/extension.json` 声明编译入口、阶段工厂、默认启用状态及依赖。配置的 `extensions.<id>.enabled` 选择候选代的可选模块。
- `pkg/<name>` 只暴露项目自有能力契约；第三方具体类型留在 Adapter 或 Kernel App 实现内。

## 关键边界

| 边界 | 当前规则 |
| --- | --- |
| 进程入口 | `cmd/app` 不装配业务对象；所有模式进入 `internal/console.Application`。 |
| 配置 owner | `internal/console/configuration.go` 集中应用配置节，Kernel composition 补齐底层配置节；未知配置在资源副作用前失败。 |
| 产品选择 | 构建阶段校验依赖和工厂参数，生成 Go 调用。运行阶段解析配置，校验必备模块和依赖项，对候选代调用已启用的工厂。 |
| HTTP 契约 | `httpcatalog.Registrations` 提供已编译模块的无资源声明供离线生成。运行路由、有效授权策略和 WebUI 入口按候选代选集装配。 |
| 模块贡献 | `module.Contribution` 只输出 Participant、Schedule Binding 和 Message Contribution；composition 校验后集中安装。 |
| 技术与承载架构 | 先按[技术选型与架构复核基线](technology-selection.md)比较成熟候选和实际收益；现有 Kernel/Generation 形态不是不可调整前提。 |
| 底层能力 | 只有跨业务复用且由进程统一选择、并且确有进程级生命周期治理收益的资源进入 `pkg -> internal/kernel/app -> internal/kernel/composition`。 |

## 生命周期治理

Console 用 `reload.Coordinator` 管理候选发布和旧代退役。候选根据已验证的配置快照取得基础设施租约，构造启用模块并准备业务与管理监听。发布时协调两组监听、调度与消息准入。候选被拒后恢复旧代准入，旧代清理失败则保留已提交的新代并撤销 readiness。Navigation 每次生成 Manifest 时读取数据库策略，在编译目录上投影当前启用的入口。

IAM 密码重置与 Todo 命令共用一次调用的完整配置校验、数据库兼容检查和资源清理。IAM 命令打开 Logger 和 Database，Todo 执行时再打开 Execution。命令结束或局部构造失败时，宿主逆序释放资源。冷启动与候选代只校验 IAM 权限目录，升级已有数据库由 `iam catalog status/sync` 显式完成。运行期关闭模块保留编译入产品的迁移契约和数据。`db migrate up` 独立执行 SQL，可在空数据库上初始化。

### 本地代际基准

在 Windows amd64、Go 1.27.4、i5-12400 上，对 `af66a9bd` 和本轮实现运行同一份 [BenchmarkGeneration](../../internal/console/generation_benchmark_test.go)。每组 5 次，重复 3 组，取各项中位数。SQLite 已迁移，使用真实回环监听。计时只包含协调器首次发布或仅修改 Todo 配置后的换代，排除了建库、写配置和最终停机。

| 场景 | 耗时，重构前 → 后 | 堆分配次数，前 → 后 | 发布记录的构造 / 复用数，前后相同 |
| --- | ---: | ---: | ---: |
| 首次发布 | 95.7 → 93.4 ms | 29,170 → 27,206 | 18 / 0 |
| 仅变更 Todo 配置 | 95.2 → 84.6 ms | 25,584 → 24,949 | 11 / 7 |

可用 `go test ./internal/console -run '^$' -bench '^BenchmarkGeneration$' -benchtime=5x -count=3` 复测。表中耗时是这台机器的观测值，生产延迟仍取决于资源后端和在途工作。

## 架构文档维护

新增架构能力时，同步更新本页或对应主题文档。

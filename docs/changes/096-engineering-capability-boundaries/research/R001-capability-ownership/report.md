# R001 四项工程能力的依赖与所有权

## 范围与方法

2026-11-27 在干净的 `804acdf8` 工作树上，从公开构造函数追到真实调用方，再从 Generation 的候选构造追到退役。用 `go list -deps <包>` 区分编译依赖、运行选择和实际业务调用。仅检查保留的源码。094 支持区分声明与选择，095 的仓外 Worker 验证了进程与换代能力；这两项证据没有验证仓外定时调度。[094 研究](../../../094-application-feature-selection/research/R001-application-selection/report.md) · [095 研究](../../../095-independent-go-foundation/research/R001-host-and-product/report.md)

## 当前事实

| 能力 | 打开、使用与关闭 | 能从仓外单独选择到哪里 |
| --- | --- | --- |
| 数据库 | 一次性 Compose 安装数据库和缓存；Service 按配置节摘要借用或构建池。Kernel 就绪检查连通性，Console 检查选中业务的 schema。业务仓储在借用或事务范围内使用连接；旧代退役才归还自己的引用。 | `pkg/database.NewGORM` 已能直接创建与关闭资源，`pkg/database/migrate` 能接收调用方的迁移集。GORM 工厂同时导入 SQLite、MySQL、PostgreSQL 驱动。Console 转发层的一个直接成因是 Kernel 重新命名了回调参数的 Client 类型。 [资源入口](../../../../../pkg/database/database.go) · [Kernel 租约](../../../../../internal/kernel/app/database/database.go) · [转发](../../../../../internal/console/database.go) · [产品迁移选择](../../../../../internal/console/migration.go) |
| 缓存与协调 | Cache 资源创建一个 go-redis 客户端池，交给 KV Store 和 Redis 租约实现，退役时关闭一次。默认禁用。Ready 校验资源结构，运行期 Redis 故障由使用方按策略处理。生产接线中 Scheduler 领取协调能力，未找到业务模块通过该 Cache 读写类型化 KV。 | `pkg/cache.New[T]` 接受 RemoteStore，`pkg/cache/redisstore.New` 借用客户提供的 client；只有 Redis 子包引入 go-redis。执行权接口 `pkg/coordination.Manager` 也已公开，但令牌匹配、续期和释放的 Redis 实现在 Kernel 的 cache 包内。 [KV 入口](../../../../../pkg/cache/cache.go) · [Redis Store](../../../../../pkg/cache/redisstore/redisstore.go) · [共享资源](../../../../../internal/kernel/app/cache/cache.go) · [基线租约实现](https://github.com/reina0721/community-go/blob/804acdf8470d261fe90d2db76028a63fbd5a44ec/internal/kernel/app/cache/coordination.go) |
| 调度 | Console 收集模块 Binding，取缓存协调器，交给 Kernel 的 Scheduler。它创建 gocron 实例，准备时校验任务，激活后才准入；经 Execution 运行并记录诊断，退役时撤销准入、取消、等待、关闭。当前构造即使只有本地任务也要求传 Manager 和完整 Telemetry，而实际调度只调用其 Observe 方法。 | `pkg/schedule` 只用标准库，能声明任务。可运行的引擎、并发限制和执行权状态机都在 `internal/kernel/app/schedule`。其实际编译依赖含 gocron，不含 Redis SDK、GORM 或 AMQP。默认调度关闭，生产模块未贡献任务。 [任务契约](../../../../../pkg/schedule/schedule.go) · [基线引擎](https://github.com/reina0721/community-go/blob/804acdf8470d261fe90d2db76028a63fbd5a44ec/internal/kernel/app/schedule/engine.go) · [基线运行时](https://github.com/reina0721/community-go/blob/804acdf8470d261fe90d2db76028a63fbd5a44ec/internal/kernel/app/schedule/schedule.go) · [产品接线](../../../../../internal/console/generation.go) |
| 消息 | Console 显式安装 RabbitMQ 工厂，构造候选，冻结模块消息声明，切换消费者准入，待旧 HTTP 排空后关闭旧发布者和提供方。运维读取诊断。默认关闭且没有生产模块贡献发布或消费绑定。显式关闭时不会开启 broker 连接，但 Console 二进制仍编译 AMQP SDK。 | `pkg/messaging` 的声明和 Publisher 只用标准库；私有通用运行时没有直接引入 AMQP。RabbitMQ 适配器反向使用私有运行时的 Factory、Route、Disposition 等类型，Route 带 exchange、queue、死信等物理字段；冻结阶段按 RabbitMQ 重投次数加一校验总投递数。实际投递的 Execution 限制为一次尝试。 [Publisher](../../../../../pkg/messaging/publisher.go) · [提供方接口](../../../../../internal/kernel/app/messaging/provider.go) · [冻结与投递](../../../../../internal/kernel/app/messaging/messaging.go) · [RabbitMQ](../../../../../internal/kernel/app/messaging/rabbitmq/rabbitmq.go) |

四个 Kernel 适配包均不导入 Console。限制来自 Go 的 `internal` 可见性、对 Kernel 配置和租约的依赖，以及产品在同一处组合资源。一次性 Compose 成组安装数据库、缓存，Service 则按摘要共享这两类资源，每代单建调度和消息运行时。现有 `components/reload` 与 `components/httpserver` 可以分别导入，两者均不引入这四种驱动。业务是否选择能力，需要同时看声明、装配和使用点。[一次性装配](../../../../../internal/kernel/composition/composition.go) · [静态配置登记](../../../../../internal/kernel/composition/bootstrap.go) · [模块贡献](../../../../../internal/module/contracts.go) · [换代](../../../../../components/reload/coordinator.go) · [监听](../../../../../components/httpserver/listener_hub.go)

## 取舍与限制

- **数据库与 KV 保留。** 已有可测试的公开资源与借用边界。按 SQL 驱动缩减编译产物、消除纯类型转发各有独立收益，但均非独立定时 Worker 的前置条件。保留业务选择迁移、各自定义仓储端口的方式。
- **调度运行时架构重构，Redis 租约适配器迁出。** 标准库计时器足以执行简单周期循环，但无现有 cron 规则、完成后间隔及任务准入语义。复用锁定的 gocron 引擎、Execution 和租约接口，把项目特有的候选失败与任务治理放在公开组件中。Redis 适配器只借用客户端；Kernel 仍负责在有效资源租约内转发，不需要第二个连接池。Redis 的单主令牌与 TTL 能约束对当前键的操作，异步主从切换仍可能产生并发持有者。[gocron v2.22.0](https://github.com/go-co-op/gocron/blob/v2.22.0/scheduler.go) · [Redis 租约边界](https://redis.io/docs/latest/develop/clients/patterns/distributed-locks/)
- **消息暂缓公开运行时。** 缺少另一个真实消费者和可重复的真实 broker 验证。把私有 provider 原样公开会把 AMQP 拓扑写入通用 API。未来出现独立消息 Worker 时，先分清业务投递策略与提供方的映射，再以真实 broker 验证 confirm、消费确认、重投、死信、重连、取消与候选失败。当前 Freeze 进入 Bind 时没有调用方 context，这是公开运行时前应验证的启动取消边界。[RabbitMQ 的两种确认](https://www.rabbitmq.com/docs/confirms)
- **沿用既有依赖。** 本次没有增加或升级驱动。基线使用 GORM v1.31.2、go-redis v9.22.0、gocron v2.22.0、amqp091-go v1.14.0。关注点是包可见性、可观察的资源所有权与替换代价。本次没有实施新的依赖安全审计或生产容量、故障转移认证。[锁定版本](../../../../../go.mod)

## 验证基线与未知项

- 已复跑数据库、缓存、Redis Store、协调契约及两类 Kernel 适配包的 Go 测试。SQLite 使用临时库，Redis 协议测试使用 miniredis。`pkg/database/migrate` 在此次包测试中仅编译，自身无测试文件。Console 的候选 schema 拒绝、旧数据库租约、同摘要资源复用及提交失败保留监听测试通过。
- 调度的完成后间隔、竞争与恢复、失败候选和 Console 故障通报等定向回归通过。代码审查另发现取得租约后安装任务失败会在到达 Release 前返回。该路径是待补的失败验收，尚未以故障注入复现。
- 公开消息契约、私有运行时、fake 和 RabbitMQ 适配器的包测试及竞态检查通过。带 integration 标签的真实 broker 用例因缺少测试地址跳过；没有把模拟投递计作 broker 验收。
- 095 的 `TestIndependentWorker` 本次复跑通过。它运行的是最小进程与文件换代样例；仓外调度、共享 Redis 的两个竞争者属于下一轮验收。结果仅适用于本快照与受控测试环境。[独立 Worker 测试](../../../../../internal/tools/scaffold-verify/worker_test.go)

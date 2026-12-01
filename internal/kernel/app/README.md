# Console 基础设施组件

这里的组件把配置快照和产品选择的依赖转换为业务可用的端口。每个构造函数以 Go 参数列出所需依赖。模块的路由、命令、权限、迁移和任务声明由 Console 的模块装配处理。[产品模块指南](../../../docs/development/application-module-development.md)

## 普通 Go 依赖

Clock 与 ID Generator 由进程入口选择，作为普通 Go 接口传入 Console、Worker 或测试。HTTP 请求、CLI 调用与换代可以共用同一个时钟。只读译者同样可以由配置与消息目录直接构造；旧代持有的译者继续服务已经开始的调用。[进程入口](../../../cmd/app/main.go) · [译者构造](i18n/open.go)

## 取得与归还资源

数据库组件提供 `database.Open(ctx, snapshot)`。成功时返回 Access 和关闭函数。Access 的 `Use`、`Ping` 和 `WithinTx` 供调用方操作实例，拥有者负责关闭连接池。借用结束时，逃逸的数据库客户端、事务和会话受各自的作用域约束。[数据库组件](database/open.go) · [数据库 API](../../../pkg/database/README.md)

资源需要保护并发借用时，`owned.Resource` 在关闭期间拒绝新借用，等待已开始的回调退出。若等待超过预算，仍保留终结责任；终结动作已经完成后，重复关闭返回同一结果。构造期间取得的部分资源由构造方释放，启动失败同时保留主错误与清理错误。[借用与终结](owned/resource.go) · [消息 Provider 的准备与回收](messaging/messaging.go)

## Console 选择的生命周期

| 能力 | 作用范围与约束 |
| --- | --- |
| 日志 | 按配置节复用输出。服务发布时更新进程稳定的日志目标，停机恢复基线。基线与配置化输出各自有关闭责任。 |
| 数据库和缓存 | 配置摘要相同的代可以共享连接。数据库启动时 Ping；Redis 初始就绪与实际请求连通性各有独立诊断。 |
| i18n、storage、execution | 根据各自配置节复用。storage 根据路由借用客户端；execution 的 memory backend 状态依赖实例寿命。 |
| Metrics | 在服务进程内复用注册表，使请求计数在换代间连续。 |
| Telemetry、告警 | 每代独占，分别拥有追踪处理器和启用时的告警队列。退役由组件排空导出或投递工作。 |
| 调度与消息 | 每代持有配置、任务与订阅。调度 Hub 和消息 Hub 由进程持有，协调准入移交与旧代排空。 |
| HTTP | 业务和管理监听由外层 ListenerHub 持有；处理器随代切换。 |

按配置摘要复用还要求构造依赖跨代稳定。例如 execution 接收进程稳定日志入口，telemetry 接收进程级 metrics，同时持有自己的 exporter。产品在准备阶段登记新打开的实例和引用；在提交阶段集中开放入口；在退役阶段归还引用。[资源装配](../../console/generation_prepare_resources.go) · [代际资源池](../../console/generation_resources.go) · [调度器](../../../components/scheduler/scheduler.go) · [消息运行时](messaging/README.md)

## 新增组件时

先确定调用方需要的端口和资源的拥有者。可配置组件提供静态配置绑定供 `config init` 与候选校验读取。构造函数解码相同的配置，完成资源打开和必需的就绪检查；持有网络连接、文件或 goroutine 时，应交付有界退出路径。组件输出交给产品装配，资源配置变更后的复用、重建与发布时机在实际消费场景里验证。

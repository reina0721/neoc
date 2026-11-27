# coordination

`pkg/coordination` 定义跨进程执行权的获取、续租、释放和稳定错误契约。使用 Redis 时，装配方将现有客户端交给 `redislease.New`，取得一个 `coordination.Manager`。该适配器只借用连接，创建客户端的一方应在执行权使用方停止后关闭它。Console 让 KV 和执行权共享同一连接池。[独立消费者](../../internal/tools/scaffold-verify/testdata/rediscoordination/contenders.go)

租约保证与故障恢复边界见 [业务模块接入定时调度能力](../../docs/development/scheduled-task-capability.md) 和 [定时任务运维](../../docs/operations/scheduled-tasks.md)。

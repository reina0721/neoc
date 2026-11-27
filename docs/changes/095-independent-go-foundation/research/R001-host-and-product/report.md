# R001 工程宿主与产品边界

在 `6135c1e5`，`go list -deps ./internal/tools/contract-gen` 包含 125 个仓内包，包含 IAM 仓储、数据库与 RabbitMQ。`pkg/supervisor` 生产依赖仅含标准库。`ActiveGeneration` 强制提供 HTTP 地址与连接计数。Organization 服务直接消费具体 Store 和 Unit。094 的结论适用于产品内摘除，并未验证新工程独立消费。

Kratos Gateway 自行构造 server 再交给 App 管理。Caddy 反代在实际消费点选择默认 transport。Gitea 由 service 协调需要共同回滚的写入。由此建议沿用 Supervisor 与 Huma、保留现有数据库驱动和原子事务，在产品选择与运行时之间拆出静态协议边界。上述案例支持职责划分，无法证明当前项目的候选失败和清理行为；实施须用两个消费者验证。[Gateway](https://github.com/go-kratos/gateway/blob/a553bef5c1a8cc03ae3d114e5e578c51b8ac06a0/cmd/gateway/main.go#L88-L161) · [Caddy](https://github.com/caddyserver/caddy/blob/v2.10.2/modules/caddyhttp/reverseproxy/reverseproxy.go#L217-L299) · [Gitea](https://docs.gitea.com/1.26/contributing/guidelines-backend/#package-dependencies)

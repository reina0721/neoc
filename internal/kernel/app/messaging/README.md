# Messaging Kernel App

本组件把 `pkg/messaging` Catalog 装配到命名 Provider，并拥有 Provider connection、Publisher confirm、Consumer
channel、恢复循环、Execution/Telemetry 协作和 Generation handoff。业务模块不得导入本目录。

- `Config`：定义命名 Provider、逻辑 Route、confirm/handoff/shutdown timeout 与恢复退避；默认 disabled。
- `Output.Publisher`：只向 composition 提供 generation-local 业务发布出口，不暴露关闭权。
- `Output.Control`：供 composition 冻结 Catalog、开放 Publisher、准备和发布 Consumer 准入，以及读取健康与诊断。
- `Provider`：内部 SPI；当前生产实现位于 `rabbitmq`，`fake` 只用于确定性状态机测试和显式测试 composition。
- `Hub`：先暂停旧消费者，再准备新订阅。候选发布成功后才允许新消费者处理和确认投递。失败时取消候选订阅、恢复旧消费者，未确认投递由 broker 重新入队。

RabbitMQ Adapter 只 passive probe topology，不创建生产资源。公共开发入口见
[消息系统适配能力](../../../../docs/development/messaging-capability.md)，运维入口见
[消息系统运维](../../../../docs/operations/messaging.md)。

# Console 消息运行时

`messaging.Open` 根据配置快照和本代的执行器、遥测、时钟、日志与 Provider 工厂创建候选。构造器拥有已经打开的 Provider；后续 Provider 构造失败时，已取得的资源会被释放，清理错误与准备错误一并返回。[构造入口](open.go) · [资源实现](messaging.go)

业务模块通过公开的消息契约和生产者、消费者绑定参与。产品将启用模块的贡献汇成目录，由 `Output.Control.Freeze` 在启动订阅前检验。业务代码获得当代的 `Output.Publisher`，Provider 的关闭权留在拥有者。[消息能力开发](../../../../docs/development/messaging-capability.md)

## 消息在何时可见

1. 候选准备完成后，宿主开放该代 Publisher 并协调切换。旧代消费者先停止接收，然后候选准备订阅，处理与确认投递仍由发布门禁控制。
2. 业务与管理监听均已通过校验，调度准入切换成功，宿主发布新的 HTTP 视图。消息 Hub 随后打开候选消费者。
3. 提交失败时回收未发布的订阅，尝试恢复旧消费者。恢复使用候选配置中的 `messaging.handoffTimeout` 作为独立预算。若恢复仍失败，协调器保留候选的清理责任，诊断反映失败阶段。
4. 已发布的新代开始服务后，旧 Publisher 可继续服务已经在运行的旧请求。退役先排空入口与后台使用，再关闭 Provider。

这个边界保护单进程的代际交接。消息确认、重新投递和幂等处理还取决于 Provider、broker 配置以及业务处理结果。[消息 Hub](hub.go) · [Console 发布顺序](../../../console/generation_publish.go) · [消息运维](../../../../docs/operations/messaging.md)

生产 RabbitMQ 适配器按配置检查 topology。Fake Provider 用于确定性验证候选拒绝、订阅准入与恢复。真实 broker 验收使用独立的集成测试和预置拓扑。[RabbitMQ 集成测试](rabbitmq/rabbitmq_integration_test.go)

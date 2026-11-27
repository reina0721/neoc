# 任务与证据

- [x] R001 已追踪四条链的公开入口、生产接线、包闭包与终结者；记录了仓外 Worker 基线、临时数据库、模拟 Redis 与真实 RabbitMQ 用例跳过的证据。[研究报告](research/R001-capability-ownership/report.md)
- [x] P01 依据 R001 完成[需求](requirements/README.md)、[设计](design/README.md)与[验收矩阵](design/verification.md)。修订验收用仓外工程实际选择能力、Console 切换同一实现及失败收尾检验两层职责。
- [x] C01 用户在修订报告后明确要求实施 T01–T04。当前 revision 为 `804acdf8`，工作树只有本轮 096 草案，基线未漂移。
- [x] T01 基于 C01 定下两条[实际接线路径](design/runtime-boundaries.md)。仓外由 Supervisor 激活和终结；Console 经 Kernel 准备候选并在发布时启用。同一套 `Prepare/Activate/Deactivate/Stop/Diagnostics` 接口供两侧使用。记录生成前默认配置、OpenAPI 和操作清单的 SHA-256，按各入口分开检查编译闭包。
- [x] T02 基于 T01 将引擎与调度实现迁至公开组件。仓外 Supervisor 实际运行 fixed-delay 作业并读回临时输出。测试分别观察准备阶段零执行、首轮完成后的间隔、停止取消与后续零准入。缺少必需协调器在准备阶段被拒。调度两包通过四轮竞态测试，包括激活和停止竞争、短等待和迟到的租约。[仓外验收](../../../internal/tools/scaffold-verify/worker_test.go) · [失败与终结回归](../../../components/scheduler/lifecycle_test.go)
- [x] T03 基于 T01 将 Redis 执行权实现提到公开叶子包。仓外仅选择协调时，编译闭包不含 KV 或 Scheduler。受控故障复现任务移除和安装失败，各自有界释放已取得的租约，一并保留操作和清理错误。真实 Redis 的双客户端竞争、续期与过期接管验证见下。[租约适配器](../../../pkg/coordination/redislease/redislease.go) · [真实服务用例](../../../pkg/coordination/redislease/redislease_integration_test.go)
- [x] T04 合并 T02 和 T03 后，Console 的拒绝候选、重新发布及共享池退役通过。阻塞实际租约释放命令，分别耗尽组件预算与调用方预算，再解除阻塞，确认 KV 可用直到租约归还且池只关闭一次。此用例通过六轮竞态测试。已同步范围、架构与使用说明。[Console 回归](../../../internal/console/scheduler_test.go) · [文档影响](documentation-impact.yaml)

## 验证记录

- Go 1.26.6，Windows/amd64。`TestIndependentWorker` 为三个入口分别创建临时 module，执行 `go list -deps`、构建与运行。单机调度入口排除仓内 `internal`、HTTP 监听组件、SQL 驱动、Redis SDK 和 AMQP。原最小宿主及文件换代也通过。
- `go test -race` 覆盖公共调度器、Kernel 适配、Cache、协调租约和消息包。Console 的跨 CLI/HTTP 固定时钟、旧数据库借用、失败候选保留两个监听及调度故障通报通过。独立源码副本的 `TestTodoSourceRemoval` 通过。
- 真实 Redis 7.0.15 在 WSL 中经临时 Unix socket 提供服务。`TestRedisLeaseIntegration` 使用独立客户端重复三次，旧 token 无法续期或释放新租约。模拟 Redis 另覆盖断连恢复和错误分类。RabbitMQ 适配器单测及竞态通过，带 `integration` 的真实 broker 测试因未配置 `RABBITMQ_MESSAGING_URI` 跳过。
- `go build ./...`、`go vet ./...` 和 `go generate ./...` 通过。两次从应用入口生成的默认配置 SHA-256 同为 `a7b3083d39e4d36dd34d538cabd08f759077a11cc85da6c4f3cc99e7c514ae1c`。OpenAPI 为 `d2907153415683aebd2e01d940fbd94eb37cb9b9d2cbcb558fc03c3cd0dd36a1`，操作清单为 `7d9491078dd3425af2b1f31ab05455dbb7f6c736b3af05f99a8c5cb15210d797`，均与基线一致。
- `go test -p 4 -count=1 ./...` 最后一次执行有四项失败。三个 WebUI 注册表用例需要缺失的 `webui/`，一个图标一致性用例需要其中的前端清单，与 095 基线相同。仅跳过这四个测试再次运行全仓，92 个含测试的包全部通过。较早一轮还遇到既有 Kernel watcher 取消时序问题，单独重复十次复现一次，与变更包无依赖关系。
- `scripts/Verify-Docs.ps1 -BaseRef 804acdf8` 报告既有前端入口和历史变更链接缺失。096 的 51 个本地相对链接与两份 YAML 单独校验通过。

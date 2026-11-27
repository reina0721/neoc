# 交付与运维

质量、生成和交付脚本使用 `.scaffold/layout.json` 的路径声明；运行时监听地址仍属于应用配置，不由项目布局清单承载。

本目录汇集构建、迁移、发布、复制、安全、调度、消息、排障和运行维护说明。其它使用入口见[项目手册](../README.md)。

## 运行路径

1. [构建与容器](build-and-container.md)：本地构建、跨平台构建、容器验证和 CI 证据边界。
2. [数据库迁移与回滚](migration-and-rollback.md)：迁移状态、前滚、回滚、dirty 处理和生产约束。
3. [本地候选与正式发布](release.md)：本地候选、发布约束、Release 证据和不允许冒充的门禁。
4. [派生 Console 产品](copying.md)说明源码派生后的身份、配置和验证要求。
5. [安全响应](security.md)：凭据、漏洞、安全修复和低敏交付边界。
6. [定时任务运维](scheduled-tasks.md)：调度配置、执行权、健康、恢复观察和多实例边界。
7. [消息系统运维](messaging.md)：Provider 配置、RabbitMQ topology、恢复、DLX 和真实协议门禁。
8. [运行能力矩阵](runtime-capabilities.md)：Cache、Storage、Observability、Execution、WebUI 等能力的配置、资源和验证边界。

## 排障入口

- 启动前配置、未知字段、环境变量覆盖和 reload 语义见 [配置说明](../configuration/README.md)。
- Service readiness、diagnostics、management listener 和构建信息从本目录与 Ops 模块说明进入。
- 日志级别、唯一错误 owner、字段脱敏和验证要求见 [开发日志规范](../development/logging.md)。
- execution、schedule、messaging 的业务接入语义分别回到 [execution 能力](../development/execution-capability.md)、[定时调度能力](../development/scheduled-task-capability.md) 和 [消息系统适配能力](../development/messaging-capability.md)。

所有命令都从仓库根目录运行。Linux、容器、PostgreSQL/MySQL 和 keyless release 的最终证据来自 CI；没有对应日志时不得用 cross-build 或未运行的 workflow 代替。

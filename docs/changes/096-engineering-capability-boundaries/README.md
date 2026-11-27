# 096 独立调度与工程能力分层

状态为**两轮实施与专项验收完成**。基线为 `804acdf8`。仓外 Worker 和 Console 已使用同一调度器。全仓检查受保留工作树中的前端与历史文档缺项影响，详情见[任务及验证记录](tasks.md)。

独立工程可以直接运行本地定时任务，也可以单独借用自己的 Redis 客户端协调执行权。Console 保有模块选择、候选发布顺序及共享池的关闭权。数据库与 KV 沿用公开入口，消息运行时继续由产品装配。

1. [研究报告与依赖证据](research/R001-capability-ownership/report.md)
2. [使用方需求](requirements/README.md)
3. [分层与验收设计](design/README.md)
4. [任务及确认状态](tasks.md)

当前已实现范围见[项目范围](../../repository-scope.md)。本计划承接 [095 独立工程底座](../095-independent-go-foundation/README.md)。

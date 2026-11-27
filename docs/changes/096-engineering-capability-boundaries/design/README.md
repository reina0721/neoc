# 设计摘要

[R001](../research/R001-capability-ownership/report.md) 表明需要迁出的行为集中在调度运行和 Redis 执行权。其余两条链已能区分公开调用、私有宿主接线和产品策略。

- [目标分层、生命周期与失败语义](runtime-boundaries.md)
- [独立消费、故障与兼容验收矩阵](verification.md)

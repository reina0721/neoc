# 数据库迁移与回滚

本文是部署、发布和生产回滚场景的迁移权威说明。本地首次启动使用 [本地启动指南](../getting-started/local-development.md)：`config init -> db migrate up -> Service`。

## 部署顺序

1. 备份数据库并验证恢复路径。
2. 使用与目标二进制相同版本的 artifact 执行 `db migrate status`。
3. 在受控 one-shot job 中执行 `db migrate up`。
4. 再次执行 `status`，要求每个 set 的 version 精确等于各自 target、`dirty=false`、completion 已完成且聚合 `compatible=true`。
5. 启动 Service；Service 只读检查兼容性，不执行 DDL。

```powershell
./neo-c.exe db migrate status
./neo-c.exe db migrate up
```

`status` 和 `up` 都会在 one-shot operation 边界输出结构化日志：start 为 Debug，成功兼容完成为 Info，
dirty/incompatible 等需要人工动作的完成态为 Warn，最终失败为 Error。CLI 的 JSON 结果仍只写 stdout；运行日志写入
配置 logger 或入口基线 stderr，不得与机器可解析输出混在一起。

CLI 输出 `sets[]`，每项包含 `moduleId`、`setName` 和版本及兼容状态。默认产品包含 Auth、IAM、Organization、Navigation 和 Todo，应用要求当前二进制包含的 set 精确兼容。运行期关闭 Todo 仍检查其迁移 set，并保留已有数据。源码裁剪后，新库只登记编译保留的 set。

产品级预检独立于 Todo 的选择。若检测到已退休的 `schema_migrations`、`webui_users` 或 `webui_sessions`，`status/up` 会在创建 runner 或执行 SQL 前返回 `pre_release_baseline_reset_required`。项目不会自动删除、改写或迁移本地数据；先停止操作，确认是否保留数据并制定显式方案。

## 失败处理

- lock timeout：确认没有存活 migration owner，再重试同一版本；不要并发执行第二套客户端。
- dirty version：停止发布并保留现场。当前 CLI 不暴露 `force`，不得直接篡改版本表冒充成功。
- completion required：按错误中的 module identity 执行该模块明确记录的数据完成流程；不要用默认用户或时间推断业务值。
- DSN/权限/网络失败：修复外部条件后重新执行 `status`，错误日志只看 `operation`、`phase`、`error_type` 和
  `cause_type`；不得粘贴完整 DSN、凭据、SQL body 或未经审查的错误文本。

## 回滚与 forward-fix

当前生产接口只提供 `up/status/version`，不提供自动 `down`。应用回滚必须满足旧二进制仍兼容当前 schema；不满足时停止流量切换，优先发布 forward-fix。确需数据库恢复时，只能使用部署前验证过的备份恢复流程，并由数据库 owner 审批。不得把仓库中的 `.down.sql` 当作自动生产回滚授权。

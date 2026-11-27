# 任务与证据

- [x] R001 研究门禁通过。见[研究报告](research/R001-host-and-product/report.md)。
- [x] P01 用户在报告后明确确认 T01–T04。实施基线为 `6135c1e5`，工作树干净，与研究快照一致。
- [x] T01 更新[目标与范围](../../repository-scope.md)。`TestIndependentWorker` 在独立临时 module 中使用本地 replace，验证任务就绪、实际工作、取消退出与依赖闭包。最小 Worker 不引入 `net/http`；选择文件换代后仍无 Console、IAM、WebUI、HTTP 监听组件、SQL 或 RabbitMQ。
- [x] T02 Console 与生成器读取同一选择。生成器仓内编译依赖从 125 个降到 27 个（均含自身）。`TestGeneratorDependencyClosureExcludesRuntime` 与 `TestGeneratorMatchesCommittedArtifacts` 通过。无前端目录的仓库根执行 `go generate ./...` 后，OpenAPI 和 inventory 与实施前逐字节一致。物理摘除见 T04。
- [x] T03 进程只按需选择换代或监听。独立 Worker 的真实输出文件在候选失败后继续可写，成功切换后旧句柄关闭，停止后再次请求清理成功。Console 的 `TestApplicationGenerationFailedAdmissionKeepsBothPublishedListeners`、数据库租约、地址冲突和长连接排空测试通过。调度候选失败与中途取消时旧准入仍然可用；同址并发候选和关闭未发布监听器有单独测试。
- [x] T04 Organization 用例持有事务和仓储端口。`TestReplaceAssignmentRollsBackAfterDepartmentAndPositionWrites` 在新 SQLite 中验证部分写入失败后版本、部门和岗位一同回滚，再重试提交。默认产品 HTTP 验收覆盖账号缺失 404 与组织关系读回。`TestApplicationClockReachesCLIAndServiceAcrossGenerations` 通过。`TestTodoSourceRemoval` 在物理移除 Todo 后重新生成、构建、启动，验证 `/readyz`、Todo 404、命令、权限、迁移以及保留模块的真实请求。

## 验证记录

- `go build ./...`、`go vet ./...`、`go generate ./...`、身份清单校验均通过。OpenAPI 的 SHA-256 为 `d2907153415683aebd2e01d940fbd94eb37cb9b9d2cbcb558fc03c3cd0dd36a1`，操作清单为 `7d9491078dd3425af2b1f31ab05455dbb7f6c736b3af05f99a8c5cb15210d797`。
- `go test -p 4 -count=1 ./...` 剩四项失败。三项 WebUI registry 测试需要缺失的前端根目录，图标一致性测试需要缺失的前端 registry。这与 094 已记录的工作树限制一致。只排除这四个用例后，90 个含测试的包全部通过。测试使用临时路径与临时数据库。
- `go test -race` 已覆盖公开组件、Supervisor、调度、Organization 事务包和 Console 的失败候选、旧库租约、地址切换、跨入口时钟。文档检查只报告既有前端与历史变更目录缺失产生的断链。095 变更文档的相对链接已单独验收。

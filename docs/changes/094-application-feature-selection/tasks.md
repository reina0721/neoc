# 任务清单

- [x] R001 完成装配事实研究。证据见 [R001](research/R001-application-selection/report.md)。
- [x] P01 根据 R001 形成双轮计划。用户在计划报告后明确确认 T01、T02、T03，实施入口增量检查为基线未漂移。
- [x] T01 在 P01 后统一应用时钟选择。证据为 `TestApplicationClockReachesCLIAndServiceAcrossGenerations` 的真实 SQLite、Todo CLI 与 HTTP、Organization 写入以及成功换代前后时间断言。缺失时钟和 typed nil 的负向测试通过。
- [x] T02 在 P01 后收口 Todo 产品选择、静态与运行接线及开发授权。默认 OpenAPI/inventory 与已提交产物一致。配置测试覆盖已有开发默认值、显式缩减、显式空授权和新增权限不自动授予匿名主体。
- [x] T03 在 T01、T02 后完成源码摘除与 Organization 缺少账号目录的验证。`TestTodoSourceRemoval` 重建并启动临时副本，核验命令、配置、生成物、迁移、权限目录、Todo 404 和四个保留模块的 HTTP 请求。三张旧基线标记在含 Todo 和无可选模块的临时 SQLite 库上均阻止 status/up 写入。默认产品的旧代数据库隔离经真实连接验证。

## 验证记录

- `go build ./...`、`go vet ./...`、改动文件的 gofmt 检查和 `git diff --check` 通过。
- `go test -count=1 ./...` 的最终未过滤运行有四项测试失败。三项 WebUI registry 测试需要工作树中已缺失的 WebUI 根目录；图标目录一致性测试需要已缺失的前端图标文件。源码摘除验收和默认后端进程测试均通过。使用 `go test -p 4 -count=1 -skip` 仅排除上述四个用例后，88 个含测试的包全部通过。
- 另一轮并行回归中，已有的 `TestWatchRecoversAfterRestartRequiredCandidateIsRestored` 在取消 watcher 时偶发一次退出错误。该测试和 watcher 实现与本次基线一致，定向重跑十次通过。
- `scripts/Verify-Docs.ps1` 报告工作树缺失的历史影响记录、前端说明和指向它们的链接。094 变更包内的相对文档链接单独检查通过。验收仅针对后端；源码副本使用独立的新配置和数据库，关闭 WebUI 托管。

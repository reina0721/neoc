# OpenAPI 模块

本模块在 Neo-C Console 的 `/openapi` 提供 API 文档和在线调试，数据来自公开 HTTP 契约 `api/openapi.yaml`。

- 纯 WebUI 模块：无后端 service/repo/migration/operation；契约快照是构建期生成物（`webui generate` 输出 `webui/src/generated/openapi-spec.ts`），三态数据源环境（server-hosted / separated / mock）下浏览一致、mock 零请求。
- 界面：工作台包含可搜索资源树 `ApiTree`、多标签 `WorkspaceTabs`、请求面板 `RequestPane` 和响应面板 `ResponsePane`。两块面板之间可拖动调整高度，组件使用 HeroUI v3 和 `@webui/sdk/ui`。
- 能力（提取自 Apifox）：文档查看（说明/参数表/请求体与返回示例 JSON 高亮/响应表）；在线调试（参数 Field 行、Body JSON/form-文件/urlencoded、Headers、Cookies、Auth、发送）；执行语义同源 fetch（bearer 内存 token、webuiSession Cookie + CSRF、mock 禁用）；深链 `?op=&mode=`；Cmd+K 快速跳转（CommandPalette）。
- 路由与菜单：`/openapi` 对应 `openapi.docs` 顶级菜单项，访问需要 `iam.session.read`。未登录时隐藏菜单并跳转 `/login`。接入流程见 [WebUI 开发指南](../../../../docs/development/webui.md)。

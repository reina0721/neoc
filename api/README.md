# HTTP API 契约

`api/openapi.yaml` 是公开 HTTP operation、路径、请求/响应 schema、security 与兼容性的产物，由项目生成器从各模块的代码优先（code-first）契约声明生成。生成器从 `.scaffold/layout.json` 读取默认输出路径，只含 Go 源码的副本也能执行默认命令。独立比对产物时可运行 `internal/tools/contract-gen`，并通过 `-output-openapi` 和 `-output-inventory` 将结果写到临时目录。

## 权威与生成

1. 普通业务模块在 `httpcontract` 定义窄操作接口和协议 DTO，`handler` 实现操作并负责映射、错误呈现与主体访问。`binding/http` 拥有 Huma typed input/output 与无资源 registration。Auth 与 IAM 将对应的纯协议声明放在 `binding/http/contract`。同一 registration 声明 schema、route、security 与 policy metadata，IAM 的 Cookie、Origin 和 CSRF 由其 Session 协议边界处理。
2. 在仓库根目录执行：

   ```powershell
   go generate ./internal/transport/http/api
   ```

   该入口先运行 `extension-gen`，将产品目录中声明的 HTTP binding 写成 `catalog.HTTPRegistrations()` 的静态接线。随后 `contract-gen` 读取这些无资源声明，生成以下产物：

   - `api/openapi.yaml` —— 公开契约产物；
   - `internal/transport/http/api/operation_inventory.gen.go` —— operation identity 与 policy inventory。

3. 审阅 Go 接线和 API 产物。使用 `go run ./internal/tools/extension-gen --check` 校验前者，`go test ./internal/tools/contract-gen` 逐字比对后者并检查离线依赖闭包。
4. 生成器输出必须与既有契约语义兼容：CI 用 `oasdiff breaking` 对照上一个已提交 `api/openapi.yaml` 基线，新增公共破坏必须先采用版本/弃用策略并记录决策，不能简单更新一份副本绕过。
5. 浏览器契约快照：`go run ./cmd/app webui generate` 从本文件渲染 `webui/src/generated/openapi-spec.ts`（JSON 对象，Admin WebUI 的 openapi 模块以「API 文档 + 在线调试」后台模块展示与执行该契约，075/007——层级分类多页面：总览 → 分类接口列表 → 接口文档/调试页 + 独立数据模型页）。该快照是同一产物的 JSON 变换，不是第二份权威；`webui generate --check` 严格比对，避免与契约漂移。

## 运行期绑定

同一个 operation ID 只能对应一个 method/path，每个 method/path 也只能注册一次。生成阶段报告冲突双方。候选代将实际注册的业务路由与 Blueprint 逐项核对，检查 ID、method、path、认证方式、policy、scope 与 action。缺失、多出或变更操作会拒绝此次发布，当前代继续服务。management 监听独立装配。

`internal/transport/http` 是唯一 route binding owner：Huma 从模块无资源 registration 生成 schema/校验并绑定 chi route，transport 统一执行 operation gate、Huma 校验错误到项目 Problem 的转换和问题呈现。运行时路由、静态 OpenAPI、policy 与 observability inventory 消费同一 registration authority；不再存在自研 contract DSL、dispatcher、重复 kin-openapi validation 或手工 codec/renderer。新增业务模块不复制 Router、validator 或 method/path。

当前公开契约聚合 Auth、IAM、Organization、Navigation 与 Todo。Auth 提供低敏审计只读查询（`auth.audit.list`，`auth:audit:read`）——subject/resource 只返回摘要，不做删除/篡改，支持按 operation/action/resourceType/outcome/actorKind/时间窗过滤；该查询同时承载 065 业务操作审计事件（IAM/Organization/Navigation 写操作经窄 port 注入同一审计面，不新增公共写 operation）。IAM 拥有账号、角色、权限、账号会话集中管理、机器访问令牌与 MFA/TOTP operation，使用 `iam:account:*`、`iam:role:*`、`iam:session:*`、`iam:api-token:read/write` 与自助键（`iam:account:self:*`、`iam:api-token:*`）等精确权限；066 起提供账号/角色资料更新与归档（复用 `iam:account:write`/`iam:role:write`，归档为终态）；会话列表/吊销（`iam.sessions.list/revoke`）只暴露 SessionID 摘要、支持分页与 status 过滤；076 起增加影响分析反向查询与账号多维过滤；078 起增加 API-Token 管理面（`iam.api-tokens.list/create/rotate/revoke`，access token 明文只在创建/轮换响应一次）与 MFA 自助绑定/登录第二步（`iam.login.mfa-verify`，`mfa_required` 挑战 + TOTP/恢复码）；080 起扩展令牌生命周期（`iam.api-tokens.update/disable/enable` 与 `status` 过滤参数，权限知情创建：token scope 受限于创建者当前有效权限）；084 起增加账号批量操作（`iam.accounts.status.batch` 与 `iam.accounts.archive.batch`，`POST /api/v1/iam/accounts/batch-status|batch-archive`，`iam:account:write`）：逐账号复用既有安全语义（owner 不变量/安全 revision/session 撤销/审计），单个失败不中止，响应返回 `processed/failed` 与逐条稳定错误码。Organization 拥有部门、岗位和账号组织分配 operation，使用 `organization:department:*` 与 `organization:position:*` 精确权限；分配写入使用 `expectedVersion` 乐观锁（冲突 409）；组织关系只作为目录数据，不进入 Auth decision。076 起 Organization 全部 operation 使用 `webuiSession` 认证 profile，mutation 请求要求 Origin 与 Session 绑定的 CSRF token（与 Navigation 一致，经 composition 注入的 IAM 守卫校验）。Navigation 使用 `navigation:menu:read/write` 管理已注册菜单策略，修改请求使用 `webuiSession`、Origin 与 Session 绑定的 CSRF token；它不提供动态 Route 或第二套角色菜单授权。

- operation ID 与模块 registration 是 HTTP 完成品的稳定 owner；静态 catalog 拒绝重复 ID 和不完整的项目 metadata。
- `none`、`bearerAuth`、`webuiSession` 是有限 security profile。OpenAPI 只声明 scheme，operation gate 从 composition 注入的 Auth 来源认证一次并写入 Principal；transport 不硬编码 URL 前缀、Cookie、Origin 或 CSRF。
- 受保护 operation 的精确 scope 必须存在于 Permission Catalog；菜单隐藏不替代服务端授权。

- 普通业务模块顶层 handler 使用模块自有 `httpcontract` 中的操作接口与协议 DTO，不依赖全局生成包、不 import `binding/**` 或 `internal/transport/**`。需要直接拥有 Cookie/Header 协议状态的身份边界可以在模块 `binding/http` 内集中实现，但不得把该例外扩散到其他模块或下沉到 Service。
- Huma 核心 typed API 只允许出现在模块 `binding/http` 与 transport 接入边界；Router adapter 只由 `internal/transport/http/humabinding` 拥有，Service、Model 与顶层 handler 不导入 Huma。Huma 的传递依赖不会成为项目业务契约。

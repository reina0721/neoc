# 配置说明

本文是应用配置来源、生成方式、环境变量覆盖和配置节 ownership 的当前权威说明。本地首次启动见 [本地启动指南](../getting-started/local-development.md)。

## 配置来源

默认配置文件是仓库根目录的 `config.yaml`。应用按声明顺序合并配置来源：

```text
FileSource -> EnvSource
```

因此环境变量覆盖文件。环境变量使用 `APP_` 前缀，嵌套字段用双下划线分隔，例如：

```powershell
$env:APP_DATABASE__DSN = '.data/app.db'
$env:APP_LOGGER__LEVEL = 'debug'
$env:APP_HTTP__ADDR = '127.0.0.1:8081'
$env:APP_IAM__LOCAL__SETUPTOKEN = '<从密钥管理系统注入>'
$env:APP_SCHEDULER__ENABLED = 'true'
$env:APP_MESSAGING__PROVIDERS__PRIMARY__RABBITMQ__URI = 'amqps://<user>:<password>@broker.example:5671/'
```

配置解析是 strict 的：未知配置节、未知字段、重复逻辑路径、大小写别名和错误类型都会在创建资源或绑定 listener 前失败。

## 生成配置与示例文件

首次本地开发推荐使用：

```powershell
go run ./cmd/app config init
```

该命令聚合所有配置 owner 的默认值，并用同一套 binder 与 validator 做回环校验。默认目标已存在时会拒绝覆盖。

需要生成到其他路径：

```powershell
go run ./cmd/app config init --output .data/generated-config.yaml
```

`config.example.yaml` 是带注释的字段参考，不是第二套启动权威。可以手工复制它，但复制后仍要执行 `db migrate up` 再启动 Service。

模块内置翻译随二进制交付，默认配置无需填写源码路径。`i18n.messageFiles` 按配置顺序加载部署者的外部覆盖，后读文件的同语言、同 ID 文案生效。文件不可读或内容无效会返回错误。仅修改文件正文不会触发配置换代，重启可以重新读取。

## 配置节 ownership

| 配置节 | Owner | 主要用途 |
| --- | --- | --- |
| `logger` | Kernel Logger App | 进程日志级别、编码、输出路径 |
| `database` | Kernel Database App | 数据库 driver、DSN、连接池和 ping timeout |
| `migration` | Migration 模块 | one-shot migration 锁等待和操作期限 |
| `cache` | Kernel Cache App | 缓存 backend 与 Redis 参数 |
| `i18n` | Kernel I18n App | 默认语言、选中模块的内嵌翻译、外部消息文件覆盖和缺失翻译策略 |
| `storage` | Kernel Storage App | 本地、S3、MinIO 对象存储配置 |
| `execution` | Kernel Execution App | 单进程幂等、同步记录与完整重试预算的命名策略 |
| `extensions` | Console 扩展目录 | 选择当前二进制内可选模块的运行期启用状态 |
| `scheduler` | Application Schedule Component | cron/fixedDelay、全局并发、关闭预算、执行权租约与任务级运维覆盖 |
| `messaging` | Application Messaging Component | 命名 Provider、逻辑 Route、confirm/handoff/恢复与 RabbitMQ topology 要求 |
| `todo` | Todo 模块 | Todo 业务约束 |
| `auth` | Auth 模块 | development-anonymous 或 JWT 鉴权配置 |
| `iam` | IAM 模块 | 本地 setup、登录锁定、Session timeout 安全预算、密码策略（`local.passwordPolicy`：`minLength`/`maxLength` 默认 15/128、`requireComplexity` 默认 false、`historySize`/`maxPasswordAge` 默认关闭）、会话上限（`local.maxSessionsPerAccount` 默认 0=不限，超限主动剔最旧）与 API 令牌（`local.apiTokenMaxPerAccount` 默认 5、`local.apiTokenDefaultTTL` 默认永不过期） |
| `http` | Kernel HTTP composition | 业务 HTTP listener 与请求治理 |
| `management` | Ops 模块 | management listener、readiness、metrics access |
| `observability` | Kernel Observability composition | service name、tracing exporter 与采样参数 |
| `alerting` | Kernel Alerting App（`application.alerting`） | 安全告警 webhook 通道（默认关闭；webhookUrl/signingKey 属配置秘密） |
| `webui` | 应用 WebUI 托管组件（`internal/webuihost`） | 托管开关、托管目录（默认 `webui/dist`）、托管前构建脚本路径与运行时 |

Bootstrap CLI、migration one-shot、业务 CLI 和长期 Service 校验同一组配置 owner。业务 CLI 只启动命令使用的 Logger、Database 和 Execution，时钟与 ID 生成器由入口直接提供。源码裁剪 Todo 后，新生成的配置会移除 Todo 节及产品为本地匿名用户授予的两项 Todo 权限。`auth.anonymousScopes` 的显式列表完整替代产品默认值，开发匿名模式会拒绝空列表。

## 扩展启用

把以下配置写入 `config.yaml` 可关闭默认启用的 Todo。

```yaml
extensions:
  todo:
    enabled: false
```

省略模块条目时采用编译时默认值。环境变量覆盖形式为 `APP_EXTENSIONS__TODO__ENABLED=false`，与其他配置应用同样的覆盖规则。未知模块、缺失或非布尔的 `enabled`、关闭必备模块、启用模块依赖已关闭的模块，都会拒绝候选。依赖项须显式启用。

长期 Service 通过配置文件监听提交新选集。关闭后的模块没有当代 HTTP 路由、WebUI 入口、任务或消费者。模块的 CLI 命令仍可发现，调用时按当前配置明确拒绝执行。配置 owner、权限定义、内嵌翻译、迁移契约与已保存数据随编译产物保留。再次启用使用已有数据。

独立业务命令在标准错误日志中报告本次配置的路径、`config_digest` 和 `enabled_extensions`。命令帮助读取编译目录。服务的 management `/diagnostics` 返回当前发布代 `generation`、`configDigest`、`enabledExtensions` 和最近候选的 `lastRejectionReason`。新代发布后，如果旧代未在期限内排空，检查 `retiringGeneration`、`retiringRequests`、`cleanupRequired` 与 `lastFailureType`。

## WebUI 托管

`webui.hosting.enabled`（默认 `true`）选择 WebUI 运行模式：`true` 为 Go 服务单进程托管（模式 B，业务 listener 同时提供页面与 API），`false` 为前后端分离开发模式（模式 A，Vite 提供页面）。

- `webui.hosting.dir`（默认 `webui/dist`）是托管目录，默认值必须与布局清单（`.scaffold/layout.json` 的 `roots.webui` + `/dist`）一致，由 `./scripts/Verify-Quality.ps1` / `verify-quality.sh` 中的 `project-layout --check-webui` 守护；生产 Service 不运行期读取布局清单。
- `webui.hosting.buildScript` 与 `buildRuntime`（默认 node）声明托管前构建脚本：业务模块 WebUI 产物生成 -> 依赖安装（frozen lockfile）-> 构建打包。`go run ./cmd/app webui build` 显式执行；development 环境下产物缺失时 Service 启动前自动执行一次；`logger.environment: production` 时缺产物快速失败。
- 同源请求不依赖 `http.cors.allowedOrigins`；Session Cookie 带 `Secure` 属性，纯 HTTP 仅限 loopback，生产部署需 TLS 终结。启动与切换步骤见 [WebUI 本地启动指南](../getting-started/webui.md)。

## HTTP 入口保护

`http.rateLimit.mode` 只接受 `local` 或 `disabled`。默认 `local` 使用当前 Application Generation 私有的进程级 token bucket，要求 `requestsPerSecond` 与 `burst` 都为正；reload 后新代从完整 burst 开始，旧代独立排空。`disabled` 只关闭速率门禁，`maxInFlight` 的非阻塞 503 过载门禁仍然生效。`http.rateLimit.routes` 是按路径前缀覆盖全局速率的可选规则（默认空=不启用）：命中路径使用独立 token bucket（如 `/api/v1/iam/login`、`/api/v1/iam/setup` 施加更严限流，与账号级锁定构成「IP+账号」双维度），未命中继续使用全局规则。`100/200/128` 是待按真实容量和 SLO 校准的脚手架起点，不代表跨副本、按主体或按路由的业务 quota；management listener 不经过该 application 入口策略。

## Tracing

`observability.tracing.enabled` 默认为 `false`。启用后必须提供合法 endpoint、采样和批处理参数。生产环境优先使用安全传输；HTTP endpoint 只适合明确受控的本地或测试环境，并需要显式配置 `insecure: true`。

## 定时调度

`scheduler.enabled` 默认为 `false`。业务任务在清单的 `scheduleTasks` 声明归属，运行工厂通过 `module.Contribution.Schedules` 提供真实任务。配置可按 Task ID 覆盖启用状态和协调不可用策略。已关闭模块的任务配置暂不参与候选装配，未知 Task ID 会拒绝候选。

严格分布式任务需要 `cache.driver: redis`。Redis 暂时不可用时不会默认降级为本地执行，而是按任务声明进入 `skip`、`pause` 或 `fail`；best-effort 任务只有显式声明 `local` 才允许弱化。配置字段、声明示例和保证边界见 [定时调度能力](../development/scheduled-task-capability.md)。

## Execution

`execution.driver` 当前支持 `memory` 与 `disabled`。默认策略及 `policies.<name>` 使用 `retryMaxAttempts`、`retryInitialDelayMs`、`retryMaxDelayMs`、`retryJitterFactor`、`retryAttemptTimeoutMs` 和 `retryTotalTimeoutMs`。旧 wait/timeout、recovery 与 async 字段已经删除，strict binder 会拒绝它们；已有本地配置应根据 `config.example.yaml` 迁移，或在备份后重新运行 `config init` 生成。

memory backend 只在单进程内可见，记录同步写入，不提供外部持久化、恢复回放或分布式幂等保证。

## 密钥与环境差异

密码、Token、Access Key、完整生产 DSN 和私有证书不要写入配置文件或提交历史。使用环境变量注入敏感值，并让部署系统负责密钥来源。配置错误和日志也不得输出完整 DSN 或凭据。

## 消息系统

`messaging.enabled` 默认为 `false`。路由归属由模块清单的 `messageRoutes` 声明，启用的模块经
`module.Contribution.Messages` 提供 Producer 或 Consumer。只有已关闭模块所拥有的 Route 可保留配置而暂不装配。未知、未使用或策略冲突会拒绝候选。当前生产 Provider 为 RabbitMQ，应用只验证 topology。配置字段、Binding
示例、`delivery-limit` 换算和可靠性边界见[消息系统适配能力](../development/messaging-capability.md)。

## Reload 行为

长期 Service 监听配置文件变化，并将文件与进程继承的环境变量合并为候选快照。未变化的共享资源按配置节摘要复用，模块对象图和运行准入按候选代重建。候选校验或构造失败时继续使用旧代。切换成功后等待旧请求及任务排空。旧代清理失败时保留已提交的新代，readiness 下降并阻止下一次 reload。切换数据库或消息路由时，数据仍由各后端持有。reload 的底层机制见 [Kernel 运行与配置](../../internal/kernel/README.md)。

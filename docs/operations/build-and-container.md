# 构建与容器

## 本机构建

Windows 执行：

```powershell
./scripts/Verify-Quality.ps1
```

Linux 执行：

```bash
bash scripts/verify-quality.sh
```

两个入口检查项目身份、扩展接线，以及 OpenAPI 与 operation inventory 的生成结果。修改 `.scaffold/identity.yaml` 后，先运行 `go run ./internal/tools/identity-gen --write`，再运行 `go generate ./internal/transport/http/api`。只修改扩展时，运行后一个命令即可。质量入口还验证格式、`go.mod`、test、race、vet、CGO-free build 和产物跟踪规则。安全扫描由独立 CI 门禁执行。

WebUI 入口 `./scripts/Verify-WebUI.ps1` 与 `bash scripts/verify-webui.sh` 执行生成检查、冻结安装、lint、模块 lint、typecheck、test 和 build，需要完整 WebUI 源码。文档入口 `./scripts/Verify-Docs.ps1` 与 `bash scripts/verify-docs.sh` 校验文档入口、链接和索引。

`.github/workflows/quality.yml` 分别提供 Windows/Linux Go、WebUI 和 Docs 静态 job；正式 release job 也会在 Go/WebUI gate 前运行 Linux Docs 和 WebUI 静态入口。Playwright E2E、视觉、外部协议和容器 runtime 仍是独立验收，不因这些静态 job 通过而自动完成。

## OCI image

`Dockerfile` 的 builder、webui 与 distroless runtime 都按 digest 固定。webui 构建 stage（`webui-build`，node:24-bookworm）在镜像构建期执行冻结安装与 `pnpm build`，把 `webui/dist` 复制进 runtime；registry 与 tsconfig 是已提交且经质量门禁校验的生成物，stage 不做代码生成。运行层使用 `nonroot`、没有 shell；镜像不内置凭据，也不把 migration 或 WebUI 构建隐藏在 Service startup 中。

```bash
docker build \
  --build-arg VERSION=v1.0.0-rc.1 \
  --build-arg COMMIT="$(git rev-parse HEAD)" \
  --build-arg BUILD_TIME="$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
  --build-arg DIRTY=false \
  -t neo-c:v1.0.0-rc.1 .
bash scripts/container-smoke.sh neo-c:v1.0.0-rc.1
```

`container-smoke.sh` 在 management 探针之后断言模式 B：业务 listener（8080）首页返回应用 HTML，且 `/api/v1` 路径不回退 HTML。生产编排必须显式提供只读配置、可写数据卷、business/management 网络政策以及外部 probe。distroless 镜像没有 shell，所以不要添加依赖容器内 `curl` 的 `HEALTHCHECK`；使用 `/startupz`、`/livez` 和 `/readyz` 的外部探针。

SQLite 需要把 `/app/.data` 挂为 nonroot 可写卷。根文件系统应保持 read-only，并为确有需要的临时文件提供受限 tmpfs。SIGTERM 的成功标准是停止 admission、完成有界 drain 并以 0 退出。

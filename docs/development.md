> 归属：[文档总索引](./README.md)

# 构建、验证与发布

## 一、双二进制静态可复现编译

两个二进制均支持零 CGO、去路径与去构建 ID 的确定性编译：

- 编译常驻服务端：`go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o dist/eucli-serviced.exe ./cmd/eucli-serviced`
- 编译配套薄 CLI：`go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o dist/eucli-service.exe ./cmd/eucli-service`

## 二、分层验证体系

所有本地与云端门禁统一收口在 `eucli-run.json`：

- **快速本地闭环（`verify-fast`）**：双模块 `golangci-lint`（含薄 CLI 禁引 `internal/server` 的 `depguard` 墙）、`gitleaks` 三模式脱敏扫描、`edm` 一跳严格文档门禁、`verify-test-system` 全套元自检（含 `TPL-01`、`CI-01`/`CI-02`、`AP-01` 与 `SIZE-01`），以及单元、CLI 契约、属性/模糊与 `.dev-tools` 测试。
- **全量离线验收（`verify-all-local`）**：在快速闭环之上追加双二进制实机鉴权与双通道隔离 E2E、多实例隔离与孙进程回收、测试数据生命周期、双二进制（服务端 + 薄 CLI）逐字节可复现构建校验、性能基准（`atom-verify-benchmark`）及按仓定制占位提示（`verify-placeholders`）。
- **默认云端路由（`verify-all`）**：经 `ci-route` 接管或触发双平台 GitHub Actions CI（Linux 含 `-race` 竞态检测与三平台双二进制交叉编译探针）。

## 三、手动云端发布

`.github/workflows/release.yml` 仅允许手动 `workflow_dispatch` 触发（默认 `dry_run=true` 预演，严禁绑定 `push` 或 `tags`），在三平台分别完成双二进制确定性构建，并复用薄 CLI 领域发布流完成打包与离线校验。

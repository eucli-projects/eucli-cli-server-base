# Changelog

本仓库遵循三段式语义化版本规范（`MAJOR.MINOR.PATCH`），每次发版同步打对应 `vX.Y.Z` Git 标签并在本文件记录面向下游的变更摘要。

## [0.5.1] - 2026-12-31

- 优化 `.github/workflows/ci.yml` 与 `.github/workflows/release.yml` 的 `actions/setup-go` 配置：由精确读取 `go-version-file: go.mod` 改为向上兼容范围 `go-version: '^1.24.0'`，在云端构建机直接命中预装 Go 工具链，省去每次现场下载解压耗时。

## [0.5.0] - 2026-12-26

- 对齐上游 `eucli-test-base@0.8.0` 与 `eucli-cli-base@0.5.0`：将原先内嵌在 `verify-test-system` 中的技术栈有界静态检查拆离为两颗平级「通用基线 + 高信息量模板提示」原子——`verify-lint-baseline`（`atom-verify-lint-baseline`，递归扫描全仓 Rust/TS/Python 严格 Lint 基线）与 `verify-timeout-baseline`（`atom-verify-timeout-baseline`，无 `tsconfig.json` 前置地全仓扫描非测试 Go 与 JS/TS 一刀切硬编码超时字面量），统一接入 `verify-static`。
- 同步 `common/toolutil` 跨原子共享源码扫描与路径解析原语，`verify-test-system` 回归纯技术栈无关元自检；同步更新根 `README.md`、`.dev-tools/README.md` 与 `.dev-tools/common/README.md` 一跳索引。

## [0.4.0] - 2026-12-26

- 对齐上游 `eucli-test-base@0.7.0` 与 `eucli-cli-base@0.4.0`：升级 `common/toolutil/placeholder.go`（新增占位编号 `Checklist` 与 `BaselineNoticeSpec` / `PrintBaselineNotice` 通用基线模板提示原语），同步引入跨清单版本一致性与单一事实源通用基线验证原子 `verify-ssot`（注册为 `atom-verify-ssot` 并接入 `verify-static`，自动校验 `eucli-templates.json` 与 `version.json` 一致性）。
- 为 `verify-build-cache` 与 `verify-path-centralization` 两颗占位补充 3 项结构化核查清单，继续按需裁剪纯 UI 占位 `verify-visual-tokens`；同步更新根 `README.md`、`.dev-tools/README.md` 与 `.dev-tools/common/README.md` 一跳索引。

## [0.3.0] - 2026-12-26

- 对齐上游 `eucli-test-base@0.6.0` 与 `eucli-cli-base@0.3.0`：同步引入可运行去硬编码占位入口 `verify-path-centralization`（路径与文件名函数化归口，注册为 `atom-verify-path-centralization` 并接入 `verify-placeholders`），同步补齐根 `README.md` 与 `.dev-tools/README.md` 一跳索引；本仓为无界面 CLI + 服务端模板，按需裁剪上游 `verify-visual-tokens` 占位。

## [0.2.0] - 2026-12-26

- 对齐上游 `eucli-test-base@0.5.0` 与 `eucli-cli-base@0.2.0`：同步升级 `.dev-tools/` 元自检 `verify-test-system`（新增 `SIZE-01` 跨语言单文件行数上限 1000/1500、`CI-01` 并发组事件隔离、`CI-02` 禁功能分支 `push`+`pull_request` 双触发、`AP-01` 一刀切硬编码超时反模式、`LINT-09/10/11` 多栈静态检查与 `ISO-02` 跨语言同级隔离）。
- 同步升级 `common/toolutil`（`PlaceholderSpec` / `RunPlaceholder`）、`common/localinst`（Unix 进程组 `SIGKILL` 清扫修复与性能基线回归辅助 `BaselineSpec` / `CompareBaseline`）、`common/actionrunner`（`RunShell`）及 `verify-repro-build`（通用命令与归档差异比对模式）。
- 新增跨语言性能基准验收原子 `verify-benchmark`（`atom-verify-benchmark`）及 6 颗适用于 CLI+服务端形态的可运行定制占位入口（`verify-functional`、`verify-data-migration`、`verify-extension-install`、`verify-subprocess-safety`、`verify-security-policy`、`verify-build-cache`），经 `verify-placeholders` 接入 `verify-instances-local`；同时完整保留本模板内置的实机双二进制服务端鉴权隔离验收（不引入 `verify-service-auth` 占位，亦不引入纯前端 `verify-frontend-governance`）。

## [0.1.0] - 2026-12-25

- 初始化纯标准库 Go 常驻服务端 + 薄 CLI 双二进制参考模板（`cmd/eucli-serviced` 与 `cmd/eucli-service`），单向承接 `eucli-repo-base@0.1.0`、`eucli-test-base@0.1.0` 与 `eucli-cli-base@0.1.0`。
- 内置双二进制物理隔离（`depguard` 静态禁引服务端包）、持久化监听地址与 `0600` Bearer 密钥、stdout 就绪信号、外部 API 与管理通道物理隔离、单/多服务端连接模式（多服务端严禁默认目标）、分级超时预算、七项 CLI 本体规范及全套实机鉴权隔离验收测试。

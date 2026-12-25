> 归属：[文档总索引](./README.md)

# 模板克隆与改名指南

基于 `eucli-cli-server-base` 启动新的「常驻服务端 + 薄 CLI」项目时，按以下六步完成身份替换即可投入业务开发：

## 一、六处必改身份与印记清单

1. **双二进制身份单一事实源**：修改 `internal/identity/identity.go` 中的服务端/CLI 二进制名、便携数据目录名、环境变量名、锁文件名、默认端口、就绪信号前缀，并按业务场景确定 `DefaultServerMode`（多服务端用 `ModeMultiServer`，全局单服务端可切为 `ModeSingleServer`）。
2. **Go 模块、入口目录与静态隔离规则**：更新根 `go.mod`、`embed.go` 包名，重命名 `cmd/eucli-serviced/` 与 `cmd/eucli-service/`，同步更新 `.golangci.yml` 中的 `depguard` 隔离目标路径（保持薄 CLI 严禁导入 `internal/server`）。
3. **版本与云端发布配置**：更新 `version.json`、`eucli-cli.json`、`.github/workflows/ci.yml` 与 `.github/workflows/release.yml` 中的构建目标路径与产物名称。
4. **模板版本印记**：编辑 `eucli-templates.json`——移除模板仓专用的 `self` 字段，在 `templates` 中登记 `"eucli-cli-server-base": "<当前对齐版本号>"`；日后上游发布新版本时按 `git diff v旧..v新` 差量合并并更新印记。
5. **动作与忽略配置**：更新 `eucli-run.json` 中的编译与双二进制可复现构建目标，同步 `.gitignore` 与 `.gitleaks.toml` 的便携数据目录忽略项。
6. **文档与内嵌指南**：更新 `README.md`、`docs/overview.md`、`docs/usage.md`，按需在 `internal/guide/` 增补业务专题。

## 二、业务扩展建议

- 服务端业务路由与持久化逻辑统一落在 `internal/server/`，共享线级 DTO 留在 `internal/protocol/`，薄 CLI 子命令按职责落在 `internal/cli/`；
- 保留 `tests/cli_contract_test.go` 与 `tests/service_e2e_test.go`，持续守护「禁藏 serve、禁后台自拉起、冷启动持久化、401 鉴权与双通道隔离」不退化。

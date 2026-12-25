# Changelog

本仓库遵循三段式语义化版本规范（`MAJOR.MINOR.PATCH`），每次发版同步打对应 `vX.Y.Z` Git 标签并在本文件记录面向下游的变更摘要。

## [0.1.0] - 2026-12-25

- 初始化纯标准库 Go 常驻服务端 + 薄 CLI 双二进制参考模板（`cmd/eucli-serviced` 与 `cmd/eucli-service`），单向承接 `eucli-repo-base@0.1.0`、`eucli-test-base@0.1.0` 与 `eucli-cli-base@0.1.0`。
- 内置双二进制物理隔离（`depguard` 静态禁引服务端包）、持久化监听地址与 `0600` Bearer 密钥、stdout 就绪信号、外部 API 与管理通道物理隔离、单/多服务端连接模式（多服务端严禁默认目标）、分级超时预算、七项 CLI 本体规范及全套实机鉴权隔离验收测试。

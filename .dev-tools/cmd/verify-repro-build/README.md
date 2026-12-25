> 归属：[开发工具总索引](../../README.md)

# `verify-repro-build`：构建可复现性验收原子

在两处独立临时输出目录与独立编译缓存中执行两次静态可复现编译（`CGO_ENABLED=0 -trimpath -buildvcs=false -ldflags="-s -w -buildid="`），比对产出二进制的流式 SHA-256 逐字节一致并核验源码树零污染。

## 调用方式

完整参数见 `go -C .dev-tools run ./cmd/verify-repro-build --help`。

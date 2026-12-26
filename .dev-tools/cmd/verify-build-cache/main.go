package main

import (
	"io"
	"os"

	"eucli-cli-server-base-devtools/common/toolutil"
)

var spec = toolutil.PlaceholderSpec{
	Name:        "verify-build-cache",
	Title:       "云端构建缓存配置与同仓互通",
	WhenNeeded:  "存在云端重编译或依赖安装（尤其是同时具备日常 CI 与发版工作流）的仓库需要",
	WhatToBuild: "按本仓实际技术栈核对并固化各工作流的依赖/编译缓存策略，确保日常 CI 与发版流复用一致的缓存键与依赖路径，并避免跨分支污染",
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	return toolutil.RunPlaceholder(spec, args, stdout, stderr)
}

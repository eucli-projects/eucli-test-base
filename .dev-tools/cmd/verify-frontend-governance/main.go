package main

import (
	"io"
	"os"

	"eucli-test-base-devtools/common/toolutil"
)

var spec = toolutil.PlaceholderSpec{
	Name:        "verify-frontend-governance",
	Title:       "前端与客户端代码治理及状态刷新校验",
	WhenNeeded:  "仅包含 React/前端 UI 或桌面宿主+渲染双层的仓库需要",
	WhatToBuild: "按本仓前端/客户端目录补齐静态治理与防回归测试（业务层禁 React useEffect、禁原生命令式定时器、宿主与渲染层禁直接互引，以及状态刷新与缓存失效防静默失效校验）",
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	return toolutil.RunPlaceholder(spec, args, stdout, stderr)
}

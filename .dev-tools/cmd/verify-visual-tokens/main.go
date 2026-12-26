package main

import (
	"io"
	"os"

	"eucli-test-base-devtools/common/toolutil"
)

var spec = toolutil.PlaceholderSpec{
	Name:        "verify-visual-tokens",
	Title:       "视觉色号与间距设计令牌化（去硬编码）",
	WhenNeeded:  "包含图形界面、前端样式或主题系统的仓库需要；无界面纯后端/纯 CLI 仓直接删除",
	WhatToBuild: "按本仓实际 UI 技术栈落地静态门禁或样式单测，拦截组件与样式中裸写色号与固定间距字面量，强制统一走设计令牌/主题变量（落位后删除本占位）",
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	return toolutil.RunPlaceholder(spec, args, stdout, stderr)
}

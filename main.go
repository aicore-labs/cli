// Command agentstudio-ext 是 Agent Studio 扩展的开发工具入口。
//
// 逻辑放在 commands 子包，main 只负责把进程参数与标准流交给 cli.Run。
package main

import (
	"os"

	cli "github.com/aicore-labs/cli/commands"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}

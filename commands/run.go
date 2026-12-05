// Package cli 实现 aiext：扩展包的校验、查看、打包与签名。
//
// 所有规则复用 github.com/aicore-labs/ext（install/manifest/bundle/signature），
// CLI 只负责参数解析、输出格式与退出码，避免出现第二套校验实现。
package cli

import (
	"fmt"
	"io"
)

// 进程退出码。
const (
	// ExitOK 表示命令成功。
	ExitOK = 0
	// ExitFailure 表示校验或业务失败。
	ExitFailure = 1
	// ExitUsage 表示参数或用法错误。
	ExitUsage = 2
)

const usageText = `aiext — Agent Studio 扩展开发工具

用法：
  aiext <command> [options] [target]

命令：
  创建
    create [dir] [--id <id>] [--template <name>] [--ui <template>]
                 交互选择模板，或用 --template/--ui 全非交互创建扩展
  开发
    run [dir] [--list] [--method <name>] [--params <json>|--params-file <path|->]
                 本地拉起扩展进程并调用桥接方法
  检查
    check [dir|zip] [--json | --quiet]
                 校验扩展包清单与文件布局，并打印摘要
  构建
    types [dir|zip] --lang ts|go|python [--out <path>] [--package <name>] [--check]
                 从清单生成 TS/Go/Python 类型与常量
    pack [dir] [-o <zip|dir>] [--ignore <file>] [--sign] [--json]
                 校验并写出确定性 zip（默认 dist/<id>-<version>.zip）
    sign [dir|zip] [--key <pem>] [--publisher <id>] [--key-id <id>]
                 为扩展包写入 signature.json
    keygen [--out <file>]
                 生成 Ed25519 私钥（PKCS8 PEM，默认 keys/ed25519.pem）
  其他
    version [--json]                  打印版本信息
    help [command]                    查看命令帮助

签名参数按 flag > 环境变量（AIEXT_KEY/AIEXT_PUBLISHER/AIEXT_KEY_ID）> .aiext.json 解析。

退出码：
  0  成功
  1  校验或业务失败
  2  参数或用法错误
`

// Run 分发子命令并返回进程退出码。
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usageText)
		return ExitUsage
	}

	command, rest := args[0], args[1:]
	switch command {
	case "-h", "--help":
		fmt.Fprint(stdout, usageText)
		return ExitOK
	case "--version":
		return runVersion(nil, stdout, stderr)
	}
	return dispatch(command, rest, stdout, stderr)
}

func dispatch(command string, args []string, stdout, stderr io.Writer) int {
	switch command {
	case "help":
		return runHelp(args, stdout, stderr)
	case "create":
		return runCreate(args, stdout, stderr)
	case "run":
		return runExtension(args, stdout, stderr)
	case "check":
		return runCheck(args, stdout, stderr)
	case "types":
		return runTypes(args, stdout, stderr)
	case "pack":
		return runPack(args, stdout, stderr)
	case "sign":
		return runSign(args, stdout, stderr)
	case "keygen":
		return runKeygen(args, stdout, stderr)
	case "version":
		return runVersion(args, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", command, usageText)
		return ExitUsage
	}
}

func runHelp(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usageText)
		return ExitOK
	}
	if len(args) > 1 {
		fmt.Fprintln(stderr, "error: help accepts at most one <command>")
		return ExitUsage
	}
	command := args[0]
	if command == "help" || command == "-h" || command == "--help" {
		fmt.Fprint(stdout, usageText)
		return ExitOK
	}
	if !knownCommand(command) {
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", command, usageText)
		return ExitUsage
	}
	return dispatch(command, []string{"-h"}, stdout, stdout)
}

func knownCommand(command string) bool {
	switch command {
	case "create", "run", "check", "types", "pack", "sign", "keygen", "version":
		return true
	default:
		return false
	}
}

// Package cli 实现 aiext：扩展的创建、开发调试、校验、打包与签名。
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
  create [dir]                   创建扩展
  dev [dir]                      开发调试：热重载、桥接调用
  check [dir|zip]                校验扩展目录或 zip
  types [dir|zip] --lang ...     生成 TypeScript/Go/Python 类型
  pack [dir]                     打包为 zip
  sign [dir|zip]                 签名；--init-key 生成密钥

全局选项：
  -h, --help                     查看帮助
  --version [--json]             打印版本信息

各命令的完整 flag：aiext <command> -h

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
		return runVersion(rest, stdout, stderr)
	}
	return dispatch(command, rest, stdout, stderr)
}

func dispatch(command string, args []string, stdout, stderr io.Writer) int {
	switch command {
	case "create":
		return runCreate(args, stdout, stderr)
	case "dev":
		return runDev(args, stdout, stderr)
	case "check":
		return runCheck(args, stdout, stderr)
	case "types":
		return runTypes(args, stdout, stderr)
	case "pack":
		return runPack(args, stdout, stderr)
	case "sign":
		return runSign(args, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", command, usageText)
		return ExitUsage
	}
}

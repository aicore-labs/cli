// Package cli 实现 agentstudio-ext：扩展包的校验、查看、打包与签名。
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

const usageText = `agentstudio-ext — Agent Studio 扩展开发工具

用法：
  agentstudio-ext <command> [options] <target>

命令：
  create   <template> <dir> --id <id> [--name <name>] [--version 0.1.0]
                                                 从内嵌模板生成扩展工程
  run      <dir> [--method <name>] [--params <json>] [--timeout 10s] [--command <override>] [--json]
                                                 本地拉起扩展进程并调用桥接方法
  validate <dir|zip> [--json]                     校验扩展包清单与文件布局
  inspect  <zip|dir> [--json]                     查看扩展包清单摘要
  types    <dir|zip> --lang ts|go|python          从清单生成 TS/Go/Python 类型与常量
           [--out <path>] [--package <name>] [--check]
  pack     <dir> -o <zip> [--ignore <file>] [--sign --key <pem> --publisher <id> [--key-id <id>]]
                                                  校验并写出确定性 zip
  sign     <dir|zip> --key <pem> --publisher <id> [--key-id <id>]
                                                  为扩展包写入 signature.json
  keygen   --out <file>                           生成 Ed25519 私钥（PKCS8 PEM）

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
	case "-h", "--help", "help":
		fmt.Fprint(stdout, usageText)
		return ExitOK
	case "create":
		return runCreate(rest, stdout, stderr)
	case "run":
		return runExtension(rest, stdout, stderr)
	case "validate":
		return runValidate(rest, stdout, stderr)
	case "inspect":
		return runInspect(rest, stdout, stderr)
	case "types":
		return runTypes(rest, stdout, stderr)
	case "pack":
		return runPack(rest, stdout, stderr)
	case "sign":
		return runSign(rest, stdout, stderr)
	case "keygen":
		return runKeygen(rest, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", command, usageText)
		return ExitUsage
	}
}

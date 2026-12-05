package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
)

// newFlagSet 创建子命令参数集，Usage 打印该子命令的一行用法。
func newFlagSet(name, usage string, stderr io.Writer) *flag.FlagSet {
	set := flag.NewFlagSet(name, flag.ContinueOnError)
	set.SetOutput(stderr)
	set.Usage = func() {
		fmt.Fprintln(stderr, usage)
		fmt.Fprintln(stderr, "\noptions:")
		set.PrintDefaults()
	}
	return set
}

// stringListFlag collects a repeatable string flag.
type stringListFlag []string

func (values *stringListFlag) String() string {
	return strings.Join(*values, " ")
}

func (values *stringListFlag) Set(value string) error {
	*values = append(*values, value)
	return nil
}

// parseFlagsWithPositional 允许位置参数写在选项之前。
//
// flag 包遇到第一个非选项参数就停止解析，而本工具的习惯写法是
// "pack <dir> -o out.zip"；这里循环解析剩余片段并把位置参数收集起来。
func parseFlagsWithPositional(set *flag.FlagSet, args []string) (positionals []string, code int, ok bool) {
	for {
		if err := set.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, ExitOK, false
			}
			set.Usage()
			return nil, ExitUsage, false
		}
		remaining := set.Args()
		if len(remaining) == 0 {
			return positionals, ExitOK, true
		}
		positionals = append(positionals, remaining[0])
		args = remaining[1:]
	}
}

// usageErrorf 打印参数错误并附带用法。
func usageErrorf(set *flag.FlagSet, stderr io.Writer, format string, args ...any) int {
	fmt.Fprintf(stderr, "error: "+format+"\n", args...)
	set.Usage()
	return ExitUsage
}

// failf 打印业务错误。
func failf(stderr io.Writer, format string, args ...any) int {
	fmt.Fprintf(stderr, "error: "+format+"\n", args...)
	return ExitFailure
}

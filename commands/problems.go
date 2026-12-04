package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/aicore-labs/ext/manifest"
)

// problemsOf 把错误展开为可读的问题列表；清单错误逐条展开。
func problemsOf(err error) []string {
	var invalid *manifest.ValidationError
	if errors.As(err, &invalid) {
		return invalid.Problems
	}
	return []string{err.Error()}
}

// reportError 打印校验失败详情并返回业务失败码。
func reportError(stderr io.Writer, target string, err error) int {
	var invalid *manifest.ValidationError
	if errors.As(err, &invalid) {
		fmt.Fprintf(stderr, "invalid package %s:\n", target)
		for _, problem := range invalid.Problems {
			fmt.Fprintf(stderr, "  - %s\n", problem)
		}
		return ExitFailure
	}
	return failf(stderr, "%v", err)
}

// writeJSON 输出缩进 JSON，便于脚本与人工阅读。
func writeJSON(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

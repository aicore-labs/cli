package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ignoreFileName 是扩展包根目录下的忽略文件。
const ignoreFileName = ".extensionignore"

// ignoreRules 是 .extensionignore 的匹配集合。
//
// 只支持四种写法（详见 README）："/path" 根锚定精确路径、含 "/" 的相对
// 路径、以 "/" 结尾的目录前缀、以及不含 "/" 的 path.Match 基本名通配。
// 不做完整 .gitignore 语义，避免语义漂移。
type ignoreRules struct {
	patterns []string
}

// loadIgnoreRules 合并包根目录的 .extensionignore 与 --ignore 指定的文件。
func loadIgnoreRules(root, extra string) (ignoreRules, error) {
	rules, err := readIgnoreFile(filepath.Join(root, ignoreFileName), true)
	if err != nil {
		return ignoreRules{}, err
	}
	if extra == "" {
		return rules, nil
	}
	extras, err := readIgnoreFile(extra, false)
	if err != nil {
		return ignoreRules{}, err
	}
	rules.patterns = append(rules.patterns, extras.patterns...)
	return rules, nil
}

func readIgnoreFile(path string, optional bool) (ignoreRules, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if optional && errors.Is(err, fs.ErrNotExist) {
			return ignoreRules{}, nil
		}
		return ignoreRules{}, fmt.Errorf("read ignore file %q: %w", path, err)
	}
	return parseIgnoreFile(data, path)
}

func parseIgnoreFile(data []byte, source string) (ignoreRules, error) {
	var rules ignoreRules
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	for index, line := range lines {
		pattern := strings.TrimSpace(line)
		if pattern == "" || strings.HasPrefix(pattern, "#") {
			continue
		}
		pattern = filepath.ToSlash(pattern)
		if !strings.Contains(pattern, "/") {
			if _, err := path.Match(pattern, "probe"); err != nil {
				return ignoreRules{}, fmt.Errorf("%s:%d: invalid ignore pattern %q", source, index+1, pattern)
			}
		}
		rules.patterns = append(rules.patterns, pattern)
	}
	return rules, nil
}

// excluded 判断相对路径是否命中忽略规则。
func (r ignoreRules) excluded(relative, name string) bool {
	for _, pattern := range r.patterns {
		switch {
		case strings.HasPrefix(pattern, "/"):
			if relative == strings.TrimPrefix(pattern, "/") {
				return true
			}
		case strings.HasSuffix(pattern, "/"):
			prefix := strings.TrimSuffix(pattern, "/")
			if relative == prefix || strings.HasPrefix(relative, prefix+"/") {
				return true
			}
		case strings.Contains(pattern, "/"):
			if relative == pattern {
				return true
			}
		default:
			if matched, err := path.Match(pattern, name); err == nil && matched {
				return true
			}
		}
	}
	return false
}

package cli

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// collectPackageFiles 返回要写入 zip 的相对路径（slash 分隔、已排序）。
//
// excludePath 是输出 zip 自身：输出落在包目录内时不能把上一次的产物打进去。
func collectPackageFiles(root, ignoreFile, excludePath string) ([]string, error) {
	rules, err := loadIgnoreRules(root, ignoreFile)
	if err != nil {
		return nil, err
	}
	excluded, err := absolutePath(excludePath)
	if err != nil {
		return nil, err
	}
	return walkPackageFiles(root, excluded, func(relative, name string, isDir bool) (bool, error) {
		if isDir {
			return skipDirectory(name) || rules.excluded(relative, name), nil
		}
		return skipFile(name) || rules.excluded(relative, name), nil
	})
}

// collectAllFiles 收集目录内全部普通文件，用于重签已有 zip 时保持内容一致。
func collectAllFiles(root string) ([]string, error) {
	return walkPackageFiles(root, "", func(string, string, bool) (bool, error) {
		return false, nil
	})
}

// walkPackageFiles 遍历包内普通文件；filter 返回 true 表示跳过。
//
// 任何符号链接或特殊文件都会直接报错，避免把包外内容打进 zip。
func walkPackageFiles(root, excludeAbs string, filter func(relative, name string, isDir bool) (bool, error)) ([]string, error) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve package root: %w", err)
	}

	files := make([]string, 0, 16)
	walkErr := filepath.WalkDir(rootAbs, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if current == rootAbs {
			return nil
		}
		relativePath, err := filepath.Rel(rootAbs, current)
		if err != nil {
			return err
		}
		relative := filepath.ToSlash(relativePath)
		if excludeAbs != "" && filepath.Clean(current) == excludeAbs {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink is not allowed in an extension package: %s", relative)
		}
		if entry.IsDir() {
			skip, filterErr := filter(relative, entry.Name(), true)
			if filterErr != nil {
				return filterErr
			}
			if skip {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unsupported file type in extension package: %s", relative)
		}
		skip, filterErr := filter(relative, entry.Name(), false)
		if filterErr != nil {
			return filterErr
		}
		if !skip {
			files = append(files, relative)
		}
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	sort.Strings(files)
	return files, nil
}

// skipDirectory 是内置忽略的目录名：版本库与依赖目录。
func skipDirectory(name string) bool {
	return name == ".git" || name == "node_modules"
}

// skipFile 是内置忽略的文件：系统噪音、忽略文件自身与日志。
func skipFile(name string) bool {
	return name == ".DS_Store" || name == ignoreFileName || strings.HasSuffix(name, ".log")
}

// copyTree 把选中的文件复制到目标目录，用于签名前隔离源目录。
func copyTree(root, destination string, relatives []string) error {
	for _, relative := range relatives {
		source := filepath.Join(root, filepath.FromSlash(relative))
		target := filepath.Join(destination, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("create directory for %s: %w", relative, err)
		}
		if err := copyFile(source, target); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(source, target string) error {
	input, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("open %s: %w", source, err)
	}
	defer func() { _ = input.Close() }()

	output, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("create %s: %w", target, err)
	}
	if _, err := io.Copy(output, input); err != nil {
		_ = output.Close()
		return fmt.Errorf("copy %s: %w", target, err)
	}
	if err := output.Close(); err != nil {
		return fmt.Errorf("close %s: %w", target, err)
	}
	return nil
}

func absolutePath(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	abs, err := filepath.Abs(value)
	if err != nil {
		return "", fmt.Errorf("resolve %q: %w", value, err)
	}
	return abs, nil
}

// Package templates 内嵌 agentstudio-ext create 使用的扩展模板。
//
// 每个模板是 files 下的一个目录，自带 manifest.json、.extensionignore 与
// README.md；生成后的清单仍要经过 manifest.Parse，模板本身不复制校验规则。
package templates

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

//go:embed all:files
var content embed.FS

// rootDir 是模板在 embed.FS 中的根目录。
const rootDir = "files"

// FS 返回以模板名为根的只读文件系统，例如 FS()/process-python/manifest.json。
func FS() fs.FS {
	sub, err := fs.Sub(content, rootDir)
	if err != nil {
		panic("templates: embedded template files are missing: " + err.Error())
	}
	return sub
}

// Names 返回全部模板名（顶层目录），按字典序排列。
func Names() []string {
	entries, err := fs.ReadDir(FS(), ".")
	if err != nil {
		panic("templates: read embedded files: " + err.Error())
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names
}

// Exists 判断模板是否存在；非法名字直接返回 false。
func Exists(name string) bool {
	if !validName(name) {
		return false
	}
	info, err := fs.Stat(FS(), name)
	return err == nil && info.IsDir()
}

// Read 读取模板内的一个文件。
//
// filePath 必须是模板内的相对路径（slash 分隔）；出现 ".."、反斜杠或绝对
// 路径时直接拒绝，避免模板访问逃逸到嵌入树之外。
func Read(name, filePath string) ([]byte, error) {
	if !validName(name) {
		return nil, fmt.Errorf("templates: unknown template %q", name)
	}
	cleaned, err := cleanRelative(filePath)
	if err != nil {
		return nil, fmt.Errorf("templates: %s/%s: %w", name, filePath, err)
	}
	return fs.ReadFile(FS(), path.Join(name, cleaned))
}

func validName(name string) bool {
	if name == "" || strings.ContainsAny(name, `/\`) {
		return false
	}
	return fs.ValidPath(name) && name != "." && name != ".."
}

func cleanRelative(filePath string) (string, error) {
	if filePath == "" {
		return "", fmt.Errorf("path is empty")
	}
	if strings.ContainsRune(filePath, '\\') {
		return "", fmt.Errorf("path must use '/' separators")
	}
	if path.IsAbs(filePath) || strings.HasPrefix(filePath, "/") {
		return "", fmt.Errorf("path must be relative")
	}
	cleaned := path.Clean(filePath)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || !fs.ValidPath(cleaned) {
		return "", fmt.Errorf("path escapes the template")
	}
	return cleaned, nil
}

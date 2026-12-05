package cli

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/aicore-labs/ext/manifest"
)

// commandSpec 是解析后的进程启动命令。
type commandSpec struct {
	path string
	args []string
}

// resolveProcessCommand 按 runtime.kind 解析可执行文件与参数。
func resolveProcessCommand(item manifest.Manifest, root, override string) (commandSpec, error) {
	if override != "" {
		parts, err := splitCommandLine(override)
		if err != nil {
			return commandSpec{}, err
		}
		if len(parts) == 0 {
			return commandSpec{}, errors.New("--command is empty")
		}
		return commandSpec{path: parts[0], args: parts[1:]}, nil
	}

	process := item.Process
	args := append([]string{}, process.Args...)
	entry := filepath.Join(root, filepath.FromSlash(process.Entry))
	kind := ""
	if item.Runtime != nil {
		kind = item.Runtime.Kind
	}

	switch kind {
	case manifest.RuntimePython:
		if path, ok := pythonVenvInterpreter(root); ok {
			return commandSpec{path: path, args: append([]string{entry}, args...)}, nil
		}
		path, err := lookPathWithFallback("python", "py")
		if err != nil {
			return commandSpec{}, err
		}
		return commandSpec{path: path, args: append([]string{entry}, args...)}, nil
	case manifest.RuntimeNode:
		path, err := lookPathWithFallback("node")
		if err != nil {
			return commandSpec{}, err
		}
		return commandSpec{path: path, args: append([]string{entry}, args...)}, nil
	case manifest.RuntimeBinary:
		binary := filepath.Join(root, filepath.FromSlash(expandPlatformEntry(process.Entry)))
		if _, err := os.Stat(binary); err != nil {
			return commandSpec{}, fmt.Errorf(
				"no %s/%s binary at %s; build it first with --build <command> (aiext dev also builds Go projects with go.mod + process/)",
				runtime.GOOS, runtime.GOARCH, binary)
		}
		return commandSpec{path: binary, args: args}, nil
	case manifest.RuntimeSystem:
		if _, err := os.Stat(entry); err == nil {
			return commandSpec{path: entry, args: args}, nil
		}
		return commandSpec{path: process.Entry, args: args}, nil
	default:
		return commandSpec{}, fmt.Errorf("runtime.kind %q cannot be run here; pass --command", kind)
	}
}

// expandPlatformEntry 替换 binary 运行时 entry 里的平台占位符。
//
// ${exe} 是**可执行文件后缀**（Windows 为 .exe，其他平台为空），与宿主
// core 仓库的 backend/biz/extension/resolver.go 保持一致。
func expandPlatformEntry(entry string) string {
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	replacer := strings.NewReplacer("${os}", runtime.GOOS, "${arch}", runtime.GOARCH, "${exe}", suffix)
	return replacer.Replace(entry)
}

func lookPathWithFallback(names ...string) (string, error) {
	attempts := make([]string, 0, len(names))
	for _, name := range names {
		if name == "py" && runtime.GOOS != "windows" {
			continue
		}
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
		attempts = append(attempts, name)
	}
	return "", fmt.Errorf("none of %s found on PATH; install the runtime or pass --command",
		strings.Join(attempts, ", "))
}

// splitCommandLine 按 POSIX 风格拆分带引号的命令行。
func splitCommandLine(input string) ([]string, error) {
	parts := make([]string, 0, 4)
	current := strings.Builder{}
	quote := rune(0)
	quoted := false
	flush := func() {
		if quoted || current.Len() > 0 {
			parts = append(parts, current.String())
			current.Reset()
			quoted = false
		}
	}
	for _, char := range input {
		switch {
		case quote != 0:
			if char == quote {
				quote = 0
				continue
			}
			current.WriteRune(char)
		case char == '"' || char == '\'':
			quote = char
			quoted = true
		case char == ' ' || char == '\t':
			flush()
		default:
			current.WriteRune(char)
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated %q in --command", string(quote))
	}
	flush()
	return parts, nil
}

// processWorkingDirectory 优先使用 process.cwd，否则用包根目录。
func processWorkingDirectory(item manifest.Manifest, root string) string {
	if item.Process != nil && item.Process.Cwd != "" {
		return filepath.Join(root, filepath.FromSlash(item.Process.Cwd))
	}
	return root
}

// processEnvironment 继承当前环境，再叠加清单 env 与宿主注入的变量。
func processEnvironment(item manifest.Manifest, root, dataDirectory string) []string {
	environment := os.Environ()
	for name, value := range item.Process.Env {
		environment = append(environment, name+"="+value)
	}
	if item.Runtime != nil && item.Runtime.Kind == manifest.RuntimePython {
		if venvDir, ok := pythonVenvDir(root); ok {
			environment = replaceEnv(environment, pythonVenvVars(venvDir))
		}
	}
	return append(environment,
		"AGENT_STUDIO_EXTENSION_ID="+item.ID,
		"AGENT_STUDIO_EXTENSION_ROOT="+root,
		"AGENT_STUDIO_EXTENSION_VERSION="+item.Version,
		"AGENT_STUDIO_EXTENSION_DATA="+dataDirectory,
		"AGENT_STUDIO_EXTENSION_TOKEN="+randomToken(),
	)
}

// replaceEnv 删除同名变量后追加 additions，避免 PATH 等重复项。
func replaceEnv(base, additions []string) []string {
	replaced := make(map[string]bool, len(additions))
	for _, entry := range additions {
		if key, _, ok := strings.Cut(entry, "="); ok {
			replaced[envKey(key)] = true
		}
	}
	result := make([]string, 0, len(base)+len(additions))
	for _, entry := range base {
		if key, _, ok := strings.Cut(entry, "="); ok && replaced[envKey(key)] {
			continue
		}
		result = append(result, entry)
	}
	return append(result, additions...)
}

func envKey(key string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(key)
	}
	return key
}

func randomToken() string {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return "00000000000000000000000000000000"
	}
	return hex.EncodeToString(buffer)
}

package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// SDK 来源与已发布的包名。
const (
	sdkSourceAuto     = "auto"
	sdkSourceLocal    = "local"
	sdkSourceRegistry = "registry"
	sdkSourceGitHub   = "github"

	uiPackage      = "@aicore-labs/ui-sdk"
	processPackage = "@aicore-labs/node-sdk"

	goSDKModule = "github.com/aicore-labs/go-sdk"

	// pythonSDKWheelURL 是 PyPI 发布前 Python 模板使用的 GitHub Release wheel。
	pythonSDKWheelURL    = "https://github.com/aicore-labs/py-sdk/releases/download/v0.1.1/aicore_py_sdk-0.1.1-py3-none-any.whl"
	pythonSDKRequirement = "aicore-py-sdk>=0.1.1"
)

// sdkLayout 是一个检出里的 SDK 目录集合。
type sdkLayout struct {
	root string
}

func (layout sdkLayout) uiDir() string      { return filepath.Join(layout.root, "ui-sdk") }
func (layout sdkLayout) processDir() string { return filepath.Join(layout.root, "node-sdk") }
func (layout sdkLayout) goDir() string      { return filepath.Join(layout.root, "go-sdk") }

// pythonDir 优先 py-sdk（仓库默认检出名），也接受 py_sdk 目录。
func (layout sdkLayout) pythonDir() string {
	for _, name := range []string{"py-sdk", "py_sdk"} {
		if info, err := os.Stat(filepath.Join(layout.root, name)); err == nil && info.IsDir() {
			return filepath.Join(layout.root, name)
		}
	}
	return filepath.Join(layout.root, "py-sdk")
}

// errInvalidSDKSource 表示 --sdk / 环境变量 / 配置里的来源取值非法。
var errInvalidSDKSource = errors.New("invalid sdk source")

// resolveCreateSDKSource 按 flag > 环境变量 > .aiext.json 解析 SDK 来源。
//
// auto 对 python 默认使用 GitHub Release wheel；显式配置 root 或 --sdk local
// 时才使用本地检出。其它模板先从 sdks/ 找本地检出，找不到再回退 registry。
func resolveCreateSDKSource(target, template, flagSource, flagRoot string) (string, string, error) {
	parsed, _, err := loadConfig(configDirForTarget(target))
	if err != nil {
		return "", "", err
	}
	value := firstNonEmpty(flagSource, os.Getenv("AIEXT_SDK_SOURCE"), parsed.SDK.Source)
	source, err := normalizeSDKSource(value)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", errInvalidSDKSource, err)
	}
	root := firstNonEmpty(flagRoot, os.Getenv("AIEXT_SDK_ROOT"), parsed.SDK.Root)

	switch source {
	case sdkSourceRegistry:
		return sdkSourceRegistry, "", nil
	case sdkSourceGitHub:
		if template != "python" {
			return "", "", fmt.Errorf("%w: --sdk github is only supported by the python template", errInvalidSDKSource)
		}
		return sdkSourceGitHub, "", nil
	case sdkSourceLocal:
		layout, err := resolveSDKLayout(root)
		if err != nil {
			return "", "", err
		}
		return sdkSourceLocal, layout.root, nil
	default:
		if root != "" {
			layout, err := layoutAt(root)
			if err != nil {
				return "", "", err
			}
			return sdkSourceLocal, layout.root, nil
		}
		if template == "python" {
			return sdkSourceGitHub, "", nil
		}
		layout, err := resolveSDKLayout("")
		if err != nil {
			return sdkSourceRegistry, "", nil
		}
		return sdkSourceLocal, layout.root, nil
	}
}

// applySDKSource 按解析后的 SDK 来源把生成的依赖指向 registry 或本地 SDK 检出。
func applySDKSource(target string, options createOptions, stderr io.Writer) error {
	if options.sdkSource == sdkSourceRegistry {
		warnUnpublishedRegistryPackages(options.template, stderr)
		return nil
	}
	if options.sdkSource == sdkSourceGitHub {
		return writePythonSDKGitHubNote(target)
	}

	layout, err := resolveSDKLayout(options.sdkRoot)
	if err != nil {
		return err
	}
	packagePath := filepath.Join(target, "package.json")
	switch options.template {
	case "remote-ui", "ui-server":
		return rewriteJSONDependencies(packagePath, map[string]string{
			uiPackage: fileSpec(layout.uiDir()),
		})
	case "node":
		return rewriteJSONDependencies(packagePath, map[string]string{
			processPackage: fileSpec(layout.processDir()),
			uiPackage:      fileSpec(layout.uiDir()),
		})
	case "python":
		if err := rewriteJSONDependencies(packagePath, map[string]string{
			uiPackage: fileSpec(layout.uiDir()),
		}); err != nil {
			return err
		}
		return writePythonSDKNote(layout, target)
	case "go":
		if err := rewriteJSONDependencies(packagePath, map[string]string{
			uiPackage: fileSpec(layout.uiDir()),
		}); err != nil {
			return err
		}
		return rewriteGoModReplace(filepath.Join(target, "go.mod"), layout.goDir())
	default:
		return nil
	}
}

// writePythonSDKConfig 记录 SDK 来源，供 dev 重建 .venv 时复用。
func writePythonSDKConfig(target string, options createOptions) error {
	if options.template != "python" {
		return nil
	}
	document, _, err := loadConfig(configDirForTarget(target))
	if err != nil {
		return err
	}
	document.SDK.Source = options.sdkSource
	document.SDK.Root = options.sdkRoot
	encoded, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", configFileName, err)
	}
	encoded = append(encoded, '\n')
	path := filepath.Join(target, configFileName)
	if err := os.WriteFile(path, encoded, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// warnUnpublishedRegistryPackages 提醒尚未发布到 registry 的运行时包。
func warnUnpublishedRegistryPackages(template string, stderr io.Writer) {
	switch template {
	case "node":
		fmt.Fprintln(stderr, "warning: "+processPackage+" is not published yet;")
		fmt.Fprintln(stderr, "         npm install will fail until it is, or re-run create with --sdk local.")
	case "python":
		fmt.Fprintln(stderr, "warning: aicore-py-sdk is not published on PyPI yet;")
		fmt.Fprintln(stderr, "         pip install will fail until it is, or re-run create with --sdk github.")
	}
}

// resolveSDKLayout 使用 --sdk-root，否则从工作目录与可执行文件位置向上查找 sdks 目录。
func resolveSDKLayout(explicit string) (sdkLayout, error) {
	if explicit != "" {
		return layoutAt(explicit)
	}
	for _, start := range candidateStarts() {
		for directory := start; ; directory = filepath.Dir(directory) {
			if layout, err := layoutAt(filepath.Join(directory, "sdks")); err == nil {
				return layout, nil
			}
			parent := filepath.Dir(directory)
			if parent == directory {
				break
			}
		}
	}
	return sdkLayout{}, errors.New("cannot locate the Agent Studio SDK checkouts: no sdks directory with " +
		"go-sdk, node-sdk, py-sdk or ui-sdk above the working directory or the executable; " +
		"clone the SDK repositories into sdks/ or pass --sdk-root <path>")
}

func layoutAt(root string) (sdkLayout, error) {
	if root == "" {
		return sdkLayout{}, errors.New("sdk root is empty")
	}
	for _, name := range []string{"go-sdk", "node-sdk", "py-sdk", "py_sdk", "ui-sdk"} {
		if info, err := os.Stat(filepath.Join(root, name)); err == nil && info.IsDir() {
			return sdkLayout{root: root}, nil
		}
	}
	return sdkLayout{}, fmt.Errorf("%s does not contain any of go-sdk, node-sdk, py-sdk or ui-sdk", root)
}

func candidateStarts() []string {
	starts := make([]string, 0, 2)
	if workingDirectory, err := os.Getwd(); err == nil {
		starts = append(starts, workingDirectory)
	}
	if executable, err := os.Executable(); err == nil {
		starts = append(starts, filepath.Dir(executable))
	}
	return starts
}

// fileSpec 生成 npm 的 file: 依赖写法；forward slash 在 Windows 上同样有效。
func fileSpec(directory string) string {
	return "file:" + filepath.ToSlash(directory)
}

// rewriteJSONDependencies 把 package.json 里的依赖指向本地 SDK。
func rewriteJSONDependencies(path string, replacements map[string]string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	var document map[string]any
	if err := json.Unmarshal(data, &document); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	rewritten := 0
	for _, section := range []string{"dependencies", "devDependencies", "peerDependencies", "optionalDependencies"} {
		entries, ok := document[section].(map[string]any)
		if !ok {
			continue
		}
		for name, replacement := range replacements {
			if _, present := entries[name]; present {
				entries[name] = replacement
				rewritten++
			}
		}
	}
	if rewritten == 0 {
		return fmt.Errorf("%s declares none of the Agent Studio SDK packages", path)
	}
	encoded, err := encodeJSONDocument(document)
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	if err := os.WriteFile(path, encoded, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// writePythonSDKNote 记录本地 SDK 的安装命令。
func writePythonSDKNote(layout sdkLayout, target string) error {
	pythonDir := filepath.ToSlash(layout.pythonDir())
	content := "# Local SDK install\n\n" +
		"This project was created with `--sdk local`, so `aicore_py_sdk`\n" +
		"comes from the checkout instead of a registry:\n\n" +
		"```bash\npip install -e " + pythonDir + "\n```\n\n" +
		"`aiext dev` creates `.venv` and installs this checkout automatically.\n\n" +
		"Without installing, add `" + pythonDir + "` to `PYTHONPATH` so `import aicore_py_sdk` resolves.\n"
	destination := filepath.Join(target, "process", "SDK_LOCAL.md")
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(destination), err)
	}
	if err := os.WriteFile(destination, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", destination, err)
	}
	return nil
}

// writePythonSDKGitHubNote 记录 GitHub Release wheel 依赖。
func writePythonSDKGitHubNote(target string) error {
	content := "# GitHub SDK install\n\n" +
		"This project uses the `aicore-py-sdk` GitHub Release wheel:\n\n" +
		"```text\n" + pythonSDKWheelURL + "\n```\n\n" +
		"`aiext dev` installs it into `.venv` from `requirements.txt`.\n"
	destination := filepath.Join(target, "process", "SDK_GITHUB.md")
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(destination), err)
	}
	if err := os.WriteFile(destination, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", destination, err)
	}
	return nil
}

// rewriteGoModReplace 把 go.mod 的 replace 指向检出的 SDK；缺失时追加。
func rewriteGoModReplace(path, sdkDirectory string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	prefix := "replace " + goSDKModule + " =>"
	replacement := prefix + " " + filepath.ToSlash(sdkDirectory)
	lines := strings.Split(string(data), "\n")
	found := false
	for index, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), prefix) {
			lines[index] = replacement
			found = true
		}
	}
	var updated string
	if found {
		updated = strings.Join(lines, "\n")
	} else {
		updated = strings.TrimRight(string(data), "\n") + "\n\n" + replacement + "\n"
	}
	if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

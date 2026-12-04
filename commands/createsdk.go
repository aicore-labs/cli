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
	sdkSourceLocal    = "local"
	sdkSourceRegistry = "registry"

	uiPackage      = "@aicore-labs/ui-sdk"
	processPackage = "@aicore-labs/node-sdk"

	goSDKModule = "github.com/aicore-labs/go-sdk"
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

// applySDKSource 按 --sdk-source 改写依赖，或复制静态 UI 需要的 SDK 构建。
func applySDKSource(target string, options createOptions, stderr io.Writer) error {
	if options.sdkSource == sdkSourceRegistry {
		fmt.Fprintln(stderr, "warning: "+uiPackage+" and "+processPackage+` are not published yet;`)
		fmt.Fprintln(stderr, "         installs will fail until they are, or re-run create with --sdk-source local.")
		return nil
	}

	layout, err := resolveSDKLayout(options.sdkRoot)
	if err != nil {
		return err
	}
	switch options.template {
	case "remote-ui":
		// The remote page owns its own bundler; no dependency lives in the package.
		return nil
	case "ui-server":
		return rewriteJSONDependencies(filepath.Join(target, "package.json"), map[string]string{
			uiPackage: fileSpec(layout.uiDir()),
		})
	case "process-ts":
		if err := rewriteJSONDependencies(filepath.Join(target, "package.json"), map[string]string{
			processPackage: fileSpec(layout.processDir()),
			uiPackage:      fileSpec(layout.uiDir()),
		}); err != nil {
			return err
		}
		return copyUISDK(layout, target)
	case "process-python":
		if err := copyUISDK(layout, target); err != nil {
			return err
		}
		return writePythonSDKNote(layout, target)
	case "process-go":
		if err := copyUISDK(layout, target); err != nil {
			return err
		}
		return rewriteGoModReplace(filepath.Join(target, "go.mod"), layout.goDir())
	default:
		return nil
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
	encoded, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	if err := os.WriteFile(path, append(encoded, '\n'), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// copyUISDK 复制 UI SDK 的 ESM 构建，供无打包步骤的静态 UI 使用。
//
// dist 是多文件 ESM（index.js 引用 client.js 等兄弟文件），必须整体复制；
// 只复制 index.js 会让 iframe 在加载时 404。
func copyUISDK(layout sdkLayout, target string) error {
	sourceDir := filepath.Join(layout.uiDir(), "dist")
	entries, err := os.ReadDir(sourceDir)
	if err != nil {
		return fmt.Errorf("UI SDK build is missing at %s: run `npm install` and `npm run build` in %s first "+
			"(or pass --sdk-root pointing at a built checkout)", sourceDir, layout.uiDir())
	}
	destinationDir := filepath.Join(target, "ui", "vendor")
	if err := os.MkdirAll(destinationDir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", destinationDir, err)
	}
	copied := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".js") {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(sourceDir, entry.Name()))
		if readErr != nil {
			return fmt.Errorf("read %s: %w", entry.Name(), readErr)
		}
		if writeErr := os.WriteFile(filepath.Join(destinationDir, entry.Name()), data, 0o644); writeErr != nil {
			return fmt.Errorf("write %s: %w", entry.Name(), writeErr)
		}
		copied++
	}
	if copied == 0 {
		return fmt.Errorf("UI SDK build has no .js files in %s: run `npm run build` in %s",
			sourceDir, layout.uiDir())
	}
	return nil
}

// writePythonSDKNote 记录本地 SDK 的安装命令。
func writePythonSDKNote(layout sdkLayout, target string) error {
	pythonDir := filepath.ToSlash(layout.pythonDir())
	content := "# Local SDK install\n\n" +
		"This project was created with `--sdk-source local`, so `py_sdk`\n" +
		"comes from the checkout instead of a registry:\n\n" +
		"```bash\npip install -e " + pythonDir + "\n```\n\n" +
		"Without installing, add `" + pythonDir + "` to `PYTHONPATH` so `import py_sdk` resolves.\n"
	destination := filepath.Join(target, "process", "SDK_LOCAL.md")
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(destination), err)
	}
	if err := os.WriteFile(destination, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", destination, err)
	}
	return nil
}

// rewriteGoModReplace 把 go.mod 的 replace 指向检出的 SDK。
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
	if !found {
		return fmt.Errorf("%s has no %q directive to rewrite", path, prefix)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

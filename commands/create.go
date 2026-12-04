package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/aicore-labs/cli/templates"
	"github.com/aicore-labs/ext/manifest"
)

const usageCreate = "usage: aiext create <dir> --id <id> [--name <name>] " +
	"[--version 0.1.0] [--sdk-source local|registry] [--sdk-root <path>]"

// extensionIDPattern 与 backend manifest 的 id 规则保持一致，只用于提前报错。
var extensionIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,63}$`)

// createOptions 是 create 子命令的输入。
type createOptions struct {
	template  string
	dir       string
	id        string
	name      string
	version   string
	sdkSource string
	sdkRoot   string
}

func runCreate(args []string, stdout, stderr io.Writer) int {
	set := newFlagSet("create", usageCreate, stderr)
	id := set.String("id", "", "extension id, e.g. com.example.hello")
	name := set.String("name", "", "display name (defaults to the id)")
	version := set.String("version", "0.1.0", "extension version (SemVer)")
	sdkSource := set.String("sdk-source", sdkSourceRegistry, "registry (published packages) or local (SDK checkouts)")
	sdkRoot := set.String("sdk-root", "", "checkout root containing go-sdk, node-sdk, py-sdk and ui-sdk (local source)")

	positionals, code, ok := parseFlagsWithPositional(set, args)
	if !ok {
		return code
	}
	if len(positionals) != 1 {
		return usageErrorf(set, stderr, "create requires exactly one argument: <dir>")
	}
	if *id == "" {
		return usageErrorf(set, stderr, "--id <id> is required")
	}
	if *sdkSource != sdkSourceLocal && *sdkSource != sdkSourceRegistry {
		return usageErrorf(set, stderr, "--sdk-source must be %q or %q, got %q", sdkSourceLocal, sdkSourceRegistry, *sdkSource)
	}
	if !extensionIDPattern.MatchString(*id) {
		return failf(stderr, "invalid extension id %q: must match %s", *id, extensionIDPattern.String())
	}
	if !uiTerminalFunc() {
		return usageErrorf(set, stderr, "create is interactive: run it in a terminal to pick the template and UI framework")
	}
	template, err := selectTemplateFunc(stdout, templates.Names())
	if err != nil {
		return failf(stderr, "%v", err)
	}

	options := createOptions{
		template:  template,
		dir:       positionals[0],
		id:        *id,
		name:      *name,
		version:   *version,
		sdkSource: *sdkSource,
		sdkRoot:   *sdkRoot,
	}
	if options.name == "" {
		options.name = options.id
	}
	if err := createExtension(options, stdout, stderr); err != nil {
		return failf(stderr, "%v", err)
	}
	return ExitOK
}

// createExtension 复制模板、替换占位符、按 SDK 来源改写依赖并校验收尾清单。
func createExtension(options createOptions, stdout, stderr io.Writer) error {
	target, err := filepath.Abs(options.dir)
	if err != nil {
		return fmt.Errorf("resolve %s: %w", options.dir, err)
	}
	created, err := prepareTarget(target)
	if err != nil {
		return err
	}

	values := map[string]string{"{{ID}}": options.id, "{{NAME}}": options.name, "{{VERSION}}": options.version}
	if err := uiScaffoldFunc(target); err != nil {
		return discardOnFailure(target, created, err)
	}
	if err := writeTemplate(target, options.template, values); err != nil {
		return discardOnFailure(target, created, err)
	}
	if err := extensionizeUI(target, options); err != nil {
		return discardOnFailure(target, created, err)
	}
	if err := verifyGeneratedManifest(target); err != nil {
		return discardOnFailure(target, created, err)
	}
	if err := applySDKSource(target, options, stderr); err != nil {
		return discardOnFailure(target, created, err)
	}

	fmt.Fprintf(stdout, "created %s template %s@%s in %s\n", options.template, options.id, options.version, target)
	printNextSteps(stdout, options)
	return nil
}

// discardOnFailure 删除本次新建的目录，避免留下半成品；已存在的空目录保持原样。
func discardOnFailure(target string, created bool, cause error) error {
	if created {
		_ = os.RemoveAll(target)
	}
	return cause
}

// prepareTarget 要求目标是空目录或不存在，返回是否由本次调用创建。
func prepareTarget(target string) (bool, error) {
	info, err := os.Stat(target)
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(target, 0o755); err != nil {
			return false, fmt.Errorf("create %s: %w", target, err)
		}
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect %s: %w", target, err)
	}
	if !info.IsDir() {
		return false, fmt.Errorf("%s already exists and is not a directory", target)
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return false, fmt.Errorf("read %s: %w", target, err)
	}
	if len(entries) > 0 {
		return false, fmt.Errorf("%s is not empty; pick a new directory or clear it first", target)
	}
	return false, nil
}

// templateSuffix 标记只在脚手架里使用的文件名；生成时去掉后缀。
//
// 例如 go 模板的 go.mod.tmpl / main.go.tmpl 不能在仓库里以真名存在：
// 含 go.mod 的目录是独立模块，go:embed 会整目录跳过；而独立模块之外的 .go
// 文件又会被仓库的 go build ./... 收进去。
const templateSuffix = ".tmpl"

// writeTemplate 把模板树写入目标目录，并对每个文件做占位符替换。
//
// 模板只提供清单、运行时与忽略规则；UI 工程由 create-vite 生成。
func writeTemplate(target, name string, values map[string]string) error {
	source := templates.FS()
	return fs.WalkDir(source, name, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative := strings.TrimPrefix(strings.TrimPrefix(current, name), "/")
		destination := target
		if relative != "" {
			destination = filepath.Join(target, filepath.FromSlash(generatedPath(relative)))
		}
		if entry.IsDir() {
			return os.MkdirAll(destination, 0o755)
		}
		data, err := fs.ReadFile(source, current)
		if err != nil {
			return fmt.Errorf("read template file %s: %w", current, err)
		}
		if err := os.WriteFile(destination, replacePlaceholders(string(data), values), fileMode(relative)); err != nil {
			return fmt.Errorf("write %s: %w", destination, err)
		}
		return nil
	})
}

func generatedPath(relative string) string {
	return strings.TrimSuffix(relative, templateSuffix)
}

func replacePlaceholders(text string, values map[string]string) []byte {
	pairs := make([]string, 0, len(values)*2)
	for placeholder, value := range values {
		pairs = append(pairs, placeholder, value)
	}
	return []byte(strings.NewReplacer(pairs...).Replace(text))
}

func fileMode(relative string) os.FileMode {
	switch filepath.Ext(relative) {
	case ".sh", ".ps1":
		return 0o755
	default:
		return 0o644
	}
}

// verifyGeneratedManifest 用宿主同一套解析规则校验生成的清单。
func verifyGeneratedManifest(target string) error {
	data, err := os.ReadFile(filepath.Join(target, "manifest.json"))
	if err != nil {
		return fmt.Errorf("read generated manifest: %w", err)
	}
	if _, err := manifest.Parse(data); err != nil {
		return fmt.Errorf("generated manifest is invalid: %w", err)
	}
	return nil
}

// printNextSteps 按模板打印后续命令。
func printNextSteps(out io.Writer, options createOptions) {
	fmt.Fprintln(out, "\nnext steps:")
	for index, step := range nextSteps(options) {
		fmt.Fprintf(out, "  %d. %s\n", index+1, step)
	}
}

func nextSteps(options createOptions) []string {
	root := options.dir
	archive := fmt.Sprintf("dist/%s-%s.zip", options.id, options.version)
	runEcho := fmt.Sprintf("aiext run %s --method echo --params \"{\\\"value\\\":\\\"hi\\\"}\"", root)

	steps := map[string][]string{
		"remote-ui": {
			fmt.Sprintf("cd %s && npm install && npm run build", root),
			fmt.Sprintf("deploy %s/ui to the HTTPS origin in ui.url and keep ui.allowedOrigins in sync", root),
			fmt.Sprintf("aiext validate %s", root),
			fmt.Sprintf("aiext pack %s -o %s", root, archive),
		},
		"ui-server": {
			fmt.Sprintf("cd %s && npm install && npm run build", root),
			fmt.Sprintf("aiext validate %s", root),
			fmt.Sprintf("aiext pack %s -o %s", root, archive),
		},
		"node": {
			fmt.Sprintf("cd %s && npm install && npm run build", root),
			runEcho,
			fmt.Sprintf("aiext validate %s", root),
			fmt.Sprintf("aiext pack %s -o %s", root, archive),
		},
		"python": {
			fmt.Sprintf("cd %s && pip install -e <sdk-root>/py-sdk (see process/SDK_LOCAL.md)", root),
			fmt.Sprintf("cd %s && npm install && npm run build", root),
			runEcho,
			fmt.Sprintf("aiext validate %s", root),
			fmt.Sprintf("aiext pack %s -o %s", root, archive),
		},
		"go": {
			fmt.Sprintf("cd %s && npm install && npm run build", root),
			fmt.Sprintf("cd %s && ./build.ps1 (Windows) or ./build.sh", root),
			runEcho,
			fmt.Sprintf("aiext validate %s", root),
			fmt.Sprintf("aiext pack %s -o %s", root, archive),
		},
	}
	return steps[options.template]
}

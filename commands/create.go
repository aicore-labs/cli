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

const usageCreate = "usage: aiext create [<dir>] [--id <id>] [--name <name>] [--version 0.1.0] " +
	"[--template remote-ui|ui-server|node|python|go] [--ui <create-vite-template>] [--ui-arg <flag>] " +
	"[--install] [--start] [--sdk auto|local|registry|github] [--sdk-root <path>] [--python <exe>]"

// extensionIDPattern 与 backend manifest 的 id 规则保持一致，只用于提前报错。
var extensionIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,63}$`)

// createOptions 是 create 子命令的输入。
type createOptions struct {
	template   string
	uiTemplate string
	uiArgs     []string
	dir        string
	id         string
	name       string
	version    string
	sdkSource  string
	sdkRoot    string
	python     string
	install    bool
	start      bool
}

func runCreate(args []string, stdout, stderr io.Writer) int {
	set := newFlagSet("create", usageCreate, stderr)
	idFlag := set.String("id", "", "extension id, e.g. com.example.hello (defaults to the directory name)")
	name := set.String("name", "", "display name (defaults to the id)")
	version := set.String("version", "0.1.0", "extension version (SemVer)")
	templateFlag := set.String("template", "", "extension template: remote-ui, ui-server, node, python or go")
	uiTemplate := set.String("ui", "", "create-vite template, e.g. react-ts (needed for non-interactive runs)")
	var uiArgs stringListFlag
	set.Var(&uiArgs, "ui-arg", "extra create-vite boolean flag (repeatable), e.g. --ui-arg=--eslint")
	install := set.Bool("install", false, "install UI and runtime dependencies after the extension is generated")
	start := set.Bool("start", false, "install dependencies and start development after the extension is generated")
	sdkSource := set.String("sdk", "", "auto (python uses GitHub; other templates use local checkouts or registry), local, registry or github")
	sdkRoot := set.String("sdk-root", "", "checkout root containing go-sdk, node-sdk, py-sdk and ui-sdk")
	pythonFlag := set.String("python", "", "base Python interpreter for the python template's .venv (default: python or py)")

	positionals, code, ok := parseFlagsWithPositional(set, args)
	if !ok {
		return code
	}
	if len(positionals) > 1 {
		return usageErrorf(set, stderr, "create accepts at most one <dir> argument")
	}
	if err := validateUIArgs(uiArgs); err != nil {
		return usageErrorf(set, stderr, "%v", err)
	}
	target := targetOrDefault(firstPositional(positionals))

	id := strings.TrimSpace(*idFlag)
	if id == "" {
		id = deriveExtensionID(target)
		if id == "" {
			return usageErrorf(set, stderr, "cannot derive a valid id from %q; pass --id <id>", target)
		}
	}
	if !extensionIDPattern.MatchString(id) {
		return failf(stderr, "invalid extension id %q: must match %s", id, extensionIDPattern.String())
	}

	interactive := uiTerminalFunc()
	templateName := strings.TrimSpace(*templateFlag)
	ui := strings.TrimSpace(*uiTemplate)
	if !interactive && (templateName == "" || ui == "") {
		return usageErrorf(set, stderr, "create needs --template and --ui in a non-interactive terminal")
	}
	if templateName != "" {
		if !templateAllowed(templateName) {
			return usageErrorf(set, stderr, "--template must be one of %s, got %q",
				strings.Join(templates.Names(), ", "), templateName)
		}
	} else {
		var err error
		templateName, err = selectTemplateFunc(stdout, templates.Names())
		if err != nil {
			return failf(stderr, "%v", err)
		}
	}

	source, root, err := resolveCreateSDKSource(target, templateName, *sdkSource, *sdkRoot)
	if errors.Is(err, errInvalidSDKSource) {
		return usageErrorf(set, stderr, "%v", err)
	}
	if err != nil {
		return failf(stderr, "%v", err)
	}
	switch source {
	case sdkSourceRegistry:
		fmt.Fprintln(stderr, "sdk source: registry (published packages)")
	case sdkSourceGitHub:
		fmt.Fprintln(stderr, "sdk source: github (release wheel)")
	default:
		fmt.Fprintf(stderr, "sdk source: local (%s)\n", root)
	}

	options := createOptions{
		template:   templateName,
		uiTemplate: ui,
		uiArgs:     append([]string(nil), uiArgs...),
		dir:        target,
		id:         id,
		name:       *name,
		version:    *version,
		sdkSource:  source,
		sdkRoot:    root,
		python:     *pythonFlag,
		install:    *install,
		start:      *start,
	}
	if options.name == "" {
		options.name = options.id
	}
	if err := createExtension(options, stdout, stderr); err != nil {
		return failf(stderr, "%v", err)
	}
	return ExitOK
}

func templateAllowed(name string) bool {
	for _, candidate := range templates.Names() {
		if candidate == name {
			return true
		}
	}
	return false
}

// deriveExtensionID 从目录名清洗出一个合法 id；目录名不可用时返回空串。
func deriveExtensionID(target string) string {
	absolute, err := filepath.Abs(target)
	if err != nil {
		return ""
	}
	base := strings.ToLower(filepath.Base(absolute))
	var builder strings.Builder
	for _, char := range base {
		switch {
		case char >= 'a' && char <= 'z', char >= '0' && char <= '9', char == '.', char == '_', char == '-':
			builder.WriteRune(char)
		default:
			builder.WriteByte('-')
		}
	}
	value := strings.Trim(builder.String(), ".-_")
	if !extensionIDPattern.MatchString(value) {
		return ""
	}
	return value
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

	pythonRequirement := "# aicore-py-sdk is installed from the local SDK checkout by aiext"
	switch options.sdkSource {
	case sdkSourceRegistry:
		pythonRequirement = pythonSDKRequirement
	case sdkSourceGitHub:
		pythonRequirement = "aicore-py-sdk @ " + pythonSDKWheelURL
	}
	values := map[string]string{
		"{{ID}}":                 options.id,
		"{{NAME}}":               options.name,
		"{{VERSION}}":            options.version,
		"{{PY_SDK_REQUIREMENT}}": pythonRequirement,
	}
	scaffold := scaffoldOptions{template: options.uiTemplate, uiArgs: options.uiArgs}
	if err := uiScaffoldFunc(target, scaffold); err != nil {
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
	if err := writePythonSDKConfig(target, options); err != nil {
		return discardOnFailure(target, created, err)
	}

	fmt.Fprintf(stdout, "created %s template %s@%s in %s\n", options.template, options.id, options.version, target)

	action, err := resolvePostCreate(options, stdout)
	if err != nil {
		return err
	}
	if err := runPostCreate(target, action, options, stderr); err != nil {
		return err
	}
	if action != postCreateStart {
		printNextSteps(stdout, options, action == postCreateInstall)
	}
	return nil
}

// resolvePostCreate prefers explicit flags and only asks on a real terminal.
func resolvePostCreate(options createOptions, out io.Writer) (postCreateAction, error) {
	if options.start {
		return postCreateStart, nil
	}
	if options.install {
		return postCreateInstall, nil
	}
	if !uiTerminalFunc() {
		return postCreateNone, nil
	}
	return uiPostCreateFunc(out, options.template)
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
func printNextSteps(out io.Writer, options createOptions, installed bool) {
	fmt.Fprintln(out, "\nnext steps:")
	for index, step := range nextSteps(options, installed) {
		fmt.Fprintf(out, "  %d. %s\n", index+1, step)
	}
}

func nextSteps(options createOptions, installed bool) []string {
	root := options.dir
	develop := fmt.Sprintf("cd %s && aiext dev", root)
	pack := fmt.Sprintf("aiext pack %s", root)

	if options.template == "remote-ui" {
		buildUI := fmt.Sprintf("cd %s && npm install && npm run build", root)
		if installed {
			buildUI = fmt.Sprintf("cd %s && npm run build", root)
		}
		return []string{
			buildUI,
			fmt.Sprintf("deploy %s/ui to the HTTPS origin in ui.url and keep ui.allowedOrigins in sync", root),
			fmt.Sprintf("aiext check %s", root),
			pack,
		}
	}

	return []string{develop, pack}
}

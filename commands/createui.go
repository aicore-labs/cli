package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/aicore-labs/ext/manifest"
)

// createVitePackage tracks the latest create-vite release. A preflight checks
// the flags aiext relies on, and extensionizeUI validates the generated layout,
// so a template change degrades to a clear error or the stock page instead of a
// broken package.
const createVitePackage = "create-vite@latest"

// Test seams: tests replace the scaffolder, the template picker, the terminal
// probe, the create-vite preflight and the post-create steps.
var (
	uiScaffoldFunc     = scaffoldCreateVite
	uiTerminalFunc     = stdinIsTerminal
	selectTemplateFunc = promptTemplateSelection
	uiPreflightFunc    = preflightCreateVite
	uiPostCreateFunc   = promptPostCreate
	uiInstallFunc      = runNPMInstall
	uiStartFunc        = runAIExtDev
)

// stdinIsTerminal reports whether both stdin and stdout are attached to a terminal.
func stdinIsTerminal() bool {
	in, err := os.Stdin.Stat()
	if err != nil || in.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	out, err := os.Stdout.Stat()
	return err == nil && out.Mode()&os.ModeCharDevice != 0
}

// promptTemplateSelection asks the user to pick one of the embedded templates.
// Invalid input re-prompts; EOF without a selection is an error.
func promptTemplateSelection(out io.Writer, names []string) (string, error) {
	fmt.Fprintln(out, "select a template:")
	for index, name := range names {
		fmt.Fprintf(out, "  %d) %s\n", index+1, name)
	}
	reader := bufio.NewReader(os.Stdin)
	for {
		fmt.Fprintf(out, "template [1-%d]: ", len(names))
		line, err := reader.ReadString('\n')
		if err != nil && line == "" {
			return "", fmt.Errorf("read template selection: %w", err)
		}
		choice := strings.TrimSpace(line)
		if number, err := strconv.Atoi(choice); err == nil && number >= 1 && number <= len(names) {
			return names[number-1], nil
		}
		for _, name := range names {
			if choice == name {
				return name, nil
			}
		}
		if choice == "" {
			return "", errors.New("no template selected")
		}
		fmt.Fprintf(out, "invalid selection %q, try again\n", choice)
	}
}

// scaffoldOptions is the create-vite invocation aiext needs.
//
// An empty template keeps create-vite's full interactive flow; a non-empty
// template turns every prompt off so scripts can pass the template explicitly.
type scaffoldOptions struct {
	template string
	uiArgs   []string
}

// managedUIFlags are create-vite flags aiext controls itself.
var managedUIFlags = map[string]string{
	"--template":       "use --ui <template> instead",
	"-t":               "use --ui <template> instead",
	"--immediate":      "use --start instead",
	"-i":               "use --start instead",
	"--no-immediate":   "aiext always disables create-vite's install/start step",
	"--interactive":    "aiext chooses interactive mode from --ui and the terminal",
	"--no-interactive": "aiext chooses interactive mode from --ui and the terminal",
	"--overwrite":      "create requires an empty target directory",
	"--help":           "use aiext create -h",
	"-h":               "use aiext create -h",
	"--":               "positional arguments are not forwarded",
}

// createViteArgs builds the npx argument list for one scaffold run.
//
// --no-immediate is always set: create-vite must stop after writing files so
// aiext can add the SDK, patch the build and only then offer install/start.
// --no-interactive is only set when aiext already chose the template; the
// interactive path keeps every create-vite prompt (framework, variant, custom
// starters, linter, DevTools) intact.
func createViteArgs(options scaffoldOptions) ([]string, error) {
	args := []string{"--yes", createVitePackage, ".", "--no-immediate"}
	if options.template != "" {
		args = append(args, "--no-interactive", "--template", options.template)
	}
	for _, arg := range options.uiArgs {
		if err := validateUIArg(arg); err != nil {
			return nil, err
		}
		args = append(args, arg)
	}
	return args, nil
}

// validateUIArgs rejects extra create-vite flags that aiext must control.
func validateUIArgs(args []string) error {
	for _, arg := range args {
		if err := validateUIArg(arg); err != nil {
			return err
		}
	}
	return nil
}

func validateUIArg(arg string) error {
	if arg == "" {
		return errors.New("--ui-arg must not be empty")
	}
	if !strings.HasPrefix(arg, "-") {
		return fmt.Errorf("--ui-arg %q must be a create-vite flag, not a value or path", arg)
	}
	name := arg
	if index := strings.IndexByte(name, '='); index >= 0 {
		name = name[:index]
	}
	if reason, ok := managedUIFlags[name]; ok {
		return fmt.Errorf("--ui-arg %q is managed by aiext: %s", name, reason)
	}
	for _, short := range []string{"-t", "-i", "-h"} {
		if name != short && strings.HasPrefix(name, short) {
			return fmt.Errorf("--ui-arg %q is managed by aiext: use the long form", name)
		}
	}
	return nil
}

// checkCreateViteHelp verifies the flags aiext relies on are still documented.
func checkCreateViteHelp(help string) error {
	for _, flag := range []string{"--template", "--no-interactive", "--no-immediate"} {
		if !strings.Contains(help, flag) {
			return fmt.Errorf("create-vite@latest no longer supports %s; update aiext before running create", flag)
		}
	}
	return nil
}

// preflightCreateVite fails before scaffolding when create-vite's CLI drifted.
func preflightCreateVite() error {
	npx, err := exec.LookPath("npx")
	if err != nil {
		return errors.New("npx was not found: aiext create runs create-vite@latest, which needs Node.js and npm on PATH")
	}
	command := exec.Command(npx, "--yes", createVitePackage, "--help")
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = strings.TrimSpace(stdout.String())
		}
		return fmt.Errorf("create-vite preflight failed: %w: %s", err, message)
	}
	return checkCreateViteHelp(stdout.String())
}

// scaffoldCreateVite runs create-vite in a staging directory, then moves the
// files up and rewrites package.json.name for the target.
//
// Staging keeps a failed or cancelled scaffold from leaving a half project in
// the target.
func scaffoldCreateVite(target string, options scaffoldOptions) error {
	npx, err := exec.LookPath("npx")
	if err != nil {
		return errors.New("npx was not found: aiext create runs create-vite@latest, which needs Node.js and npm on PATH")
	}
	args, err := createViteArgs(options)
	if err != nil {
		return err
	}
	if err := uiPreflightFunc(); err != nil {
		return err
	}
	staging := filepath.Join(target, "aiext-scaffold")
	if err := os.RemoveAll(staging); err != nil {
		return fmt.Errorf("clear scaffold staging directory: %w", err)
	}
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return fmt.Errorf("create scaffold staging directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(staging) }()

	command := exec.Command(npx, args...)
	command.Dir = staging
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("create-vite failed: %w", err)
	}
	if err := moveDirectoryEntries(staging, target); err != nil {
		return err
	}
	return rewritePackageName(target)
}

// postCreateAction is the optional work aiext runs after the extension is
// generated: installing dependencies and/or starting the UI dev server.
type postCreateAction int

const (
	postCreateNone postCreateAction = iota
	postCreateInstall
	postCreateStart
)

// promptPostCreate asks how to finish the generated project. EOF defaults to
// doing nothing so a piped stdin can never block create.
func promptPostCreate(out io.Writer, template string) (postCreateAction, error) {
	fmt.Fprintln(out, "after creating the extension:")
	fmt.Fprintln(out, "  1) do nothing")
	if template == "python" {
		fmt.Fprintln(out, "  2) npm install, create .venv and install Python dependencies")
		fmt.Fprintln(out, "  3) npm install, install Python dependencies, then start development")
	} else {
		fmt.Fprintln(out, "  2) npm install")
		fmt.Fprintln(out, "  3) npm install, then start development")
	}
	reader := bufio.NewReader(os.Stdin)
	for {
		fmt.Fprint(out, "choice [1-3]: ")
		line, err := reader.ReadString('\n')
		if err != nil && line == "" {
			if errors.Is(err, io.EOF) {
				return postCreateNone, nil
			}
			return postCreateNone, fmt.Errorf("read post-create choice: %w", err)
		}
		switch strings.TrimSpace(line) {
		case "", "1":
			return postCreateNone, nil
		case "2":
			return postCreateInstall, nil
		case "3":
			return postCreateStart, nil
		}
		fmt.Fprintf(out, "invalid selection %q, try again\n", strings.TrimSpace(line))
	}
}

// runPostCreate installs dependencies and optionally starts development.
func runPostCreate(target string, action postCreateAction, options createOptions, stderr io.Writer) error {
	if action == postCreateNone {
		return nil
	}
	if err := uiInstallFunc(target); err != nil {
		return err
	}
	if options.template == "python" {
		if err := pythonEnvFunc(context.Background(), pythonEnvOptions{
			root:       target,
			python:     options.python,
			sdkSource:  options.sdkSource,
			sdkRoot:    options.sdkRoot,
			constraint: pythonRuntimeConstraint(target),
			stderr:     stderr,
		}); err != nil {
			return err
		}
	}
	if action == postCreateStart {
		if options.template == "remote-ui" {
			return runNPMRunDev(target)
		}
		return uiStartFunc(target)
	}
	return nil
}

// pythonRuntimeConstraint 读取生成清单里的 Python 版本约束。
func pythonRuntimeConstraint(target string) string {
	data, err := os.ReadFile(filepath.Join(target, "manifest.json"))
	if err != nil {
		return ""
	}
	item, err := manifest.Parse(data)
	if err != nil || item.Runtime == nil {
		return ""
	}
	return item.Runtime.Constraint
}

func runNPMInstall(target string) error {
	npm, err := exec.LookPath("npm")
	if err != nil {
		return errors.New("npm was not found: install dependencies needs Node.js and npm on PATH")
	}
	command := exec.Command(npm, "install")
	command.Dir = target
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("npm install failed: %w", err)
	}
	return nil
}

func runAIExtDev(target string) error {
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate aiext: %w", err)
	}
	command := exec.Command(executable, "dev", target)
	command.Dir = target
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("aiext dev failed: %w", err)
	}
	return nil
}

func runNPMRunDev(target string) error {
	npm, err := exec.LookPath("npm")
	if err != nil {
		return errors.New("npm was not found: starting the dev server needs Node.js and npm on PATH")
	}
	command := exec.Command(npm, "run", "dev")
	command.Dir = target
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("npm run dev failed: %w", err)
	}
	return nil
}

func moveDirectoryEntries(source, target string) error {
	entries, err := os.ReadDir(source)
	if err != nil {
		return fmt.Errorf("read scaffold directory: %w", err)
	}
	for _, entry := range entries {
		from := filepath.Join(source, entry.Name())
		to := filepath.Join(target, entry.Name())
		if err := os.Rename(from, to); err != nil {
			return fmt.Errorf("move scaffold entry %s: %w", entry.Name(), err)
		}
	}
	return nil
}

// rewritePackageName replaces the staging package name with the target name.
func rewritePackageName(target string) error {
	path := filepath.Join(target, "package.json")
	document, err := readJSONDocument(path)
	if err != nil {
		return err
	}
	document["name"] = npmPackageName(target)
	return writeJSONDocument(path, document)
}

func npmPackageName(target string) string {
	absolute, err := filepath.Abs(target)
	if err != nil {
		return "extension"
	}
	base := strings.ToLower(filepath.Base(absolute))
	var builder strings.Builder
	for _, char := range base {
		switch {
		case char >= 'a' && char <= 'z', char >= '0' && char <= '9', char == '-', char == '_', char == '.':
			builder.WriteRune(char)
		default:
			builder.WriteByte('-')
		}
	}
	name := strings.Trim(builder.String(), ".-_")
	if name == "" {
		return "extension"
	}
	return name
}

// extensionizeUI turns the create-vite project in target into a UI that the
// host can pack: build output goes to ui/, the SDK dependency is declared, and
// the package builds before check/pack.
func extensionizeUI(target string, options createOptions) error {
	packagePath := filepath.Join(target, "package.json")
	document, err := readJSONDocument(packagePath)
	if err != nil {
		return err
	}
	if !declaresVite(document) {
		return errors.New("the selected create-vite template does not use Vite; pick a Vite template in create-vite")
	}

	dependencies := childMap(document, "dependencies")
	devDependencies := childMap(document, "devDependencies")
	dependencies[uiPackage] = "^0.1.0"
	if options.template == "node" {
		dependencies[processPackage] = "^0.1.0"
		if _, ok := devDependencies["@types/node"]; !ok {
			devDependencies["@types/node"] = "^22.20.7"
		}
		if _, ok := devDependencies["typescript"]; !ok {
			devDependencies["typescript"] = "^5.9.3"
		}
	}

	scripts := childMap(document, "scripts")
	if _, ok := scripts["dev"]; !ok {
		scripts["dev"] = "vite"
	}
	buildUI, err := patchedViteBuild(scripts["build"])
	if err != nil {
		return err
	}
	if options.template == "node" {
		scripts["build:ui"] = buildUI
		scripts["build:process"] = "tsc -p process/tsconfig.json"
		scripts["build"] = "npm run build:process && npm run build:ui"
		scripts["typecheck:process"] = "tsc -p process/tsconfig.json --noEmit"
	} else {
		scripts["build"] = buildUI
	}
	if err := writeJSONDocument(packagePath, document); err != nil {
		return err
	}
	if err := writeDelegatedExtensionSample(target, devDependencies); err != nil {
		return err
	}
	if err := writeFrameworkSample(target, document); err != nil {
		return err
	}
	if options.template == "go" {
		if err := appendGitIgnore(target, "bin/"); err != nil {
			return err
		}
	}
	if options.template == "python" {
		if err := appendGitIgnore(target, ".venv/"); err != nil {
			return err
		}
		if err := appendGitIgnore(target, ".aiext.json"); err != nil {
			return err
		}
	}
	return writeDelegatedReadme(target, options)
}

// appendGitIgnore adds a line to create-vite's .gitignore once.
func appendGitIgnore(target, line string) error {
	path := filepath.Join(target, ".gitignore")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return os.WriteFile(path, []byte(line+"\n"), 0o644)
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	content := string(data)
	for _, existing := range strings.Split(content, "\n") {
		if strings.TrimSpace(existing) == line {
			return nil
		}
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	content += line + "\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// patchedViteBuild keeps any tsc/vue-tsc step from create-vite and points the
// Vite build at the packaged ui/ directory with relative asset URLs.
func patchedViteBuild(existing any) (string, error) {
	const viteBuild = "vite build --base=./ --outDir=ui --emptyOutDir"
	script, _ := existing.(string)
	if strings.TrimSpace(script) == "" {
		return viteBuild, nil
	}
	if !strings.Contains(script, "vite build") {
		return "", fmt.Errorf("the generated build script %q does not call \"vite build\"; "+
			"aiext can only package Vite builds (pick a Vite template in create-vite)", script)
	}
	return strings.ReplaceAll(script, "vite build", viteBuild), nil
}

func declaresVite(document map[string]any) bool {
	for _, section := range []string{"dependencies", "devDependencies"} {
		entries, ok := document[section].(map[string]any)
		if !ok {
			continue
		}
		if _, ok := entries["vite"]; ok {
			return true
		}
	}
	return false
}

// childMap returns document[key] as an object, creating it when absent.
func childMap(document map[string]any, key string) map[string]any {
	if existing, ok := document[key].(map[string]any); ok {
		return existing
	}
	created := make(map[string]any)
	document[key] = created
	return created
}

func readJSONDocument(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var document map[string]any
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return document, nil
}

func writeJSONDocument(path string, document map[string]any) error {
	encoded, err := encodeJSONDocument(document)
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	if err := os.WriteFile(path, encoded, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// encodeJSONDocument keeps scripts readable: encoding/json escapes "&" to
// "\u0026" by default, which would turn "&&" in npm scripts into noise.
func encodeJSONDocument(document map[string]any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(document); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// writeDelegatedExtensionSample drops a framework-agnostic connect() wrapper
// next to the generated app so wiring the host is one import away.
func writeDelegatedExtensionSample(target string, devDependencies map[string]any) error {
	sourceDirectory := filepath.Join(target, "src")
	info, err := os.Stat(sourceDirectory)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("the generated UI has no src/ directory; aiext expects the standard create-vite layout")
	}
	extension := ".ts"
	content := typedExtensionSample
	if _, ok := devDependencies["typescript"]; !ok {
		extension = ".js"
		content = plainExtensionSample
	}
	path := filepath.Join(sourceDirectory, "extension"+extension)
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

const typedExtensionSample = `import { connect } from '@aicore-labs/ui-sdk'

export type ExtensionClient = Awaited<ReturnType<typeof connect>>

let pending: Promise<ExtensionClient> | undefined

/** Connects to the host once; call it after the iframe was created. */
export function extension(): Promise<ExtensionClient> {
  pending ??= connect()
  return pending
}
`

const plainExtensionSample = `import { connect } from '@aicore-labs/ui-sdk'

let pending

/** Connects to the host once; call it after the iframe was created. */
export function extension() {
  pending ??= connect()
  return pending
}
`

// writeDelegatedReadme replaces the create-vite boilerplate with host-specific
// build, dev and packaging instructions.
func writeDelegatedReadme(target string, options createOptions) error {
	name := options.name
	if name == "" {
		name = options.id
	}
	if options.template == "remote-ui" {
		content := strings.ReplaceAll(remoteReadmeTemplate, "~", "`")
		content = fmt.Sprintf(content, name)
		return os.WriteFile(filepath.Join(target, "README.md"), []byte(content), 0o644)
	}
	var processLayout, processBuild, processSteps string
	switch options.template {
	case "node":
		processLayout = "- `process/` — Node bridge handlers, compiled to `process/dist/main.js` by `aiext dev` / `aiext pack`\n"
		processBuild = "`aiext dev` compiles the process, starts the UI dev server and points `ui.devUrl` at it; `aiext pack` compiles the process and UI before packing."
		processSteps = "## Run the bridge\n\n~~~bash\naiext dev . --once --method echo --params-file params.json\n~~~\n\nFor a standalone process bridge, use `aiext dev . --bridge`.\n\n"
	case "python":
		processLayout = "- `process/main.py` — Python bridge handlers; `aiext dev` creates `.venv` and installs the SDK\n"
		processBuild = "`aiext dev` creates `.venv`, installs Python dependencies, runs the process from `process/main.py` and starts the UI dev server; `aiext pack` builds the UI before packing."
		processSteps = "## Run the bridge\n\n~~~bash\naiext dev . --once --method echo --params-file params.json\n~~~\n\n`aiext dev` creates `.venv` and installs the SDK/requirements when missing. For a standalone process bridge, use `aiext dev . --bridge`.\n\n"
	case "go":
		processLayout = "- `process/` — Go bridge compiled to `bin/<os>/<arch>/extension<ext>` by `aiext dev` / `aiext pack`\n"
		processBuild = "`aiext dev` compiles the Go process, starts the UI dev server and points `ui.devUrl` at it; `aiext pack` compiles the process and UI before packing."
		processSteps = "## Run the bridge\n\n~~~bash\naiext dev . --once --method echo --params-file params.json\n~~~\n\nFor a standalone process bridge, use `aiext dev . --bridge`.\n\n"
	}
	content := strings.ReplaceAll(delegatedReadmeTemplate, "~", "`")
	content = fmt.Sprintf(content, name, options.template, processLayout, processBuild, processSteps)
	return os.WriteFile(filepath.Join(target, "README.md"), []byte(content), 0o644)
}

const remoteReadmeTemplate = `# %s (remote-ui)

Scaffolded by ~aiext create~ with a create-vite UI project. The manifest keeps
~ui.type: remote~: the page is served from your own HTTPS origin, not from the
package.

## Layout

- ~manifest.json~ — ~ui.url~ / ~ui.allowedOrigins~ point at your origin
- ~src/~, ~index.html~, ~vite.config.*~ — UI source, not packaged
- ~ui/~ — Vite build output to deploy, not packaged

## Build

~~~bash
npm install
npm run build
~~~

## Deploy

Upload ~ui/~ to the HTTPS origin behind ~ui.url~ and keep ~ui.allowedOrigins~ in
sync. Update ~ui.url~ before packing; the zip ships ~manifest.json~ only.

## Connect to the host

~src/extension.ts~ (~src/extension.js~ for JS presets) wraps ~connect()~ from
~@aicore-labs/ui-sdk~:

~~~ts
import { extension } from './extension'

const ext = await extension()
~~~

The host only embeds the page when its origin matches ~ui.allowedOrigins~. Use
~ext.settings.get()~, ~ext.storage.get/set~ (needs ~permissions.storage: "host"~)
and ~ext.onTheme(...)~; declare ~permissions.network~ for any external APIs.

The generated page (~src/App.tsx~, ~src/App.jsx~ or ~src/App.vue~) is a working
example: it connects, mirrors the host theme, keeps a counter in host storage
and calls ~notify~ / ~window.popout~. ~permissions.notifications: true~ is
already declared; ~window.popout~ is allowed unless you set ~ui.allowPopout: false~.

## Develop

~~~bash
npm run dev
~~~

Expose the dev server over HTTPS (for example with a tunnel) and point ~ui.url~
at it while iterating.

## Check and pack

~~~bash
aiext check .
aiext pack .
~~~

Bundle every dependency: no CDN imports, no inline scripts, no ~eval~.
`

const delegatedReadmeTemplate = `# %s (%s)

Scaffolded by ~aiext create~ with a [create-vite](https://github.com/vitejs/vite/tree/main/packages/create-vite) UI project.

## Layout

- ~manifest.json~ — extension manifest; ~ui.entry~ is ~ui/index.html~
- ~src/~, ~index.html~, ~vite.config.*~ — UI source, not packaged
- ~ui/~ — Vite build output, packaged
%s
## Build

~~~bash
npm install
~~~

~aiext pack~ builds the process and UI before packing. Run ~npm run build~ only
when you want the UI output without packaging.

%s

The UI build script runs ~vite build --base=./ --outDir=ui --emptyOutDir~:
~base: './'~ keeps assets relative to the loopback origin the host serves, and
~outDir: 'ui'~ matches ~ui.entry~.

## Connect to the host

~src/extension.ts~ (~src/extension.js~ for JS presets) wraps ~connect()~ from
~@aicore-labs/ui-sdk~:

~~~ts
import { extension } from './extension'

const ext = await extension()
~~~

The promise resolves after the ~ext/hello~ → ~host/init~ handshake. Use
~ext.settings.get()~, ~ext.storage.get/set~ (needs ~permissions.storage: "host"~)
and ~ext.onTheme(...)~; declare ~permissions.network~ for any external APIs.

The generated page (~src/App.tsx~, ~src/App.jsx~ or ~src/App.vue~) is a working
example: it connects, mirrors the host theme, keeps a counter in host storage
and calls ~notify~ / ~window.popout~. ~permissions.notifications: true~ is
already declared; ~window.popout~ is allowed unless you set ~ui.allowPopout: false~.

## Develop

~~~bash
aiext dev
~~~

~aiext dev~ installs UI dependencies when needed, builds ~ui/entry~ once so the
host can install the folder, starts Vite on ~http://127.0.0.1:5173~ and writes
~ui.devUrl~ to ~manifest.json~. Packages with a process also get it built
first. Add the folder printed by the command as a development extension once;
the host loads the Vite URL and reloads UI changes automatically. Ctrl+C stops
Vite and restores ~manifest.json~.

Process sources rebuild on save and the host restarts the extension when the
binary changes.

%s## Check and pack

~~~bash
aiext check .
aiext pack .
~~~

~aiext pack~ builds the process and UI and removes the temporary ~ui.devUrl~
before writing the zip.

The host CSP is ~script-src 'self'~: no CDN imports, no inline scripts, no ~eval~.
Bundle every dependency and ship fonts/images from the package.
`

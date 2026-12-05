package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// createVitePackage tracks the latest create-vite release. extensionizeUI
// validates the generated layout, so a template change degrades to a clear
// error or the stock create-vite page instead of a broken package.
const createVitePackage = "create-vite@latest"

// Test seams: tests replace the scaffolder, the template picker and the
// terminal probe.
var (
	uiScaffoldFunc     = scaffoldCreateVite
	uiTerminalFunc     = stdinIsTerminal
	selectTemplateFunc = promptTemplateSelection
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

// scaffoldCreateVite runs create-vite inside target.
//
// When template is set the scaffold runs in a staging directory with a valid
// package name, so create-vite never falls back to an interactive prompt; the
// files are then moved up and package.json.name is rewritten for the target.
func scaffoldCreateVite(target, template string) error {
	npx, err := exec.LookPath("npx")
	if err != nil {
		return errors.New("npx was not found: aiext create runs create-vite@latest, which needs Node.js and npm on PATH")
	}
	directory := target
	staging := ""
	if template != "" {
		staging = filepath.Join(target, "aiext-scaffold")
		if err := os.MkdirAll(staging, 0o755); err != nil {
			return fmt.Errorf("create scaffold staging directory: %w", err)
		}
		defer func() { _ = os.RemoveAll(staging) }()
		directory = staging
	}
	args := []string{"--yes", createVitePackage, "."}
	if template != "" {
		args = append(args, "--template", template)
	}
	command := exec.Command(npx, args...)
	command.Dir = directory
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("create-vite failed: %w", err)
	}
	if staging == "" {
		return nil
	}
	if err := moveDirectoryEntries(staging, target); err != nil {
		return err
	}
	return rewritePackageName(target)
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
	return writeDelegatedReadme(target, options)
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
		processLayout = "- `process/` — Node bridge handlers, compiled to `process/dist/main.js` by `npm run build:process`\n"
		processBuild = "`npm run build` compiles the process first, then the UI (`build:process` → `build:ui`)."
		processSteps = "## Run the bridge\n\n~~~bash\naiext dev . --once --method echo --params \"{\\\"value\\\":\\\"hi\\\"}\"\n~~~\n\n"
	case "python":
		processLayout = "- `process/main.py` — Python bridge handlers (install the SDK as described in `process/SDK_LOCAL.md`)\n"
		processBuild = "`npm run build` only builds the UI; the Python process runs from `process/main.py`."
		processSteps = "## Run the bridge\n\n~~~bash\npip install -e <sdk-root>/py-sdk  # or add it to PYTHONPATH\naiext dev . --once --method echo --params \"{\\\"value\\\":\\\"hi\\\"}\"\n~~~\n\n"
	case "go":
		processLayout = "- `process/` + `build.ps1` / `build.sh` — Go bridge compiled to `bin/<os>/<arch>/extension<ext>`\n"
		processBuild = "`npm run build` only builds the UI; run `./build.ps1` (Windows) or `./build.sh` for the Go process."
		processSteps = "## Run the bridge\n\n~~~bash\n./build.ps1  # Windows, or ./build.sh\naiext dev . --once --method echo --params \"{\\\"value\\\":\\\"hi\\\"}\"\n~~~\n\n"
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
npm run build
~~~

%s

The build script runs ~vite build --base=./ --outDir=ui --emptyOutDir~:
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
npm run dev
~~~

Add ~ui.devUrl: "http://localhost:5173"~ to ~manifest.json~, install the
folder as an unpacked extension, and remove ~ui.devUrl~ before packing.
The host watches development folders automatically; there is no toggle.

For the process, run ~aiext dev~ to keep it alive and restart on source changes,
or ~aiext dev --once --method echo~ for a one-shot call.

%s## Check and pack

~~~bash
npm run build
aiext check .
aiext pack .
~~~

The host CSP is ~script-src 'self'~: no CDN imports, no inline scripts, no ~eval~.
Bundle every dependency and ship fonts/images from the package.
`

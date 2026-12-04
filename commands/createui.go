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

// createVitePackage pins the scaffolder major so template layouts stay stable.
const createVitePackage = "create-vite@7"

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

// scaffoldCreateVite runs create-vite inside target and hands it the terminal,
// so the user picks the framework and variant in create-vite's own prompts.
func scaffoldCreateVite(target string) error {
	npx, err := exec.LookPath("npx")
	if err != nil {
		return errors.New("npx was not found: create-vite needs Node.js 20.19+ and npm on PATH")
	}
	command := exec.Command(npx, "--yes", createVitePackage, ".")
	command.Dir = target
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("create-vite failed: %w", err)
	}
	return nil
}

// extensionizeUI turns the create-vite project in target into a UI that the
// host can pack: build output goes to ui/, the SDK dependency is declared, and
// the package builds before validate/pack.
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
		content = fmt.Sprintf(content, name, options.id, options.version)
		return os.WriteFile(filepath.Join(target, "README.md"), []byte(content), 0o644)
	}
	var processLayout, processBuild, processSteps string
	switch options.template {
	case "node":
		processLayout = "- `process/` — Node bridge handlers, compiled to `process/dist/main.js` by `npm run build:process`\n"
		processBuild = "`npm run build` compiles the process first, then the UI (`build:process` → `build:ui`)."
		processSteps = "## Run the bridge\n\n~~~bash\naiext run . --method echo --params \"{\\\"value\\\":\\\"hi\\\"}\"\n~~~\n\n"
	case "python":
		processLayout = "- `process/main.py` — Python bridge handlers (install the SDK as described in `process/SDK_LOCAL.md`)\n"
		processBuild = "`npm run build` only builds the UI; the Python process runs from `process/main.py`."
		processSteps = "## Run the bridge\n\n~~~bash\npip install -e <sdk-root>/py-sdk  # or add it to PYTHONPATH\naiext run . --method echo --params \"{\\\"value\\\":\\\"hi\\\"}\"\n~~~\n\n"
	case "go":
		processLayout = "- `process/` + `build.ps1` / `build.sh` — Go bridge compiled to `bin/<os>/<arch>/extension<ext>`\n"
		processBuild = "`npm run build` only builds the UI; run `./build.ps1` (Windows) or `./build.sh` for the Go process."
		processSteps = "## Run the bridge\n\n~~~bash\n./build.ps1  # Windows, or ./build.sh\naiext run . --method echo --params \"{\\\"value\\\":\\\"hi\\\"}\"\n~~~\n\n"
	}
	content := strings.ReplaceAll(delegatedReadmeTemplate, "~", "`")
	content = fmt.Sprintf(content, name, options.template, processLayout, processBuild, processSteps, options.id, options.version)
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

## Develop

~~~bash
npm run dev
~~~

Expose the dev server over HTTPS (for example with a tunnel) and point ~ui.url~
at it while iterating.

## Validate and pack

~~~bash
aiext validate .
aiext pack . -o dist/%s-%s.zip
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

## Develop

~~~bash
npm run dev
~~~

Add ~ui.devUrl: "http://localhost:5173"~ to ~manifest.json~, install the
folder as an unpacked extension, and remove ~ui.devUrl~ before packing.

%s## Validate and pack

~~~bash
npm run build
aiext validate .
aiext pack . -o dist/%s-%s.zip
~~~

The host CSP is ~script-src 'self'~: no CDN imports, no inline scripts, no ~eval~.
Bundle every dependency and ship fonts/images from the package.
`

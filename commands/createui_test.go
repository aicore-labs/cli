package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aicore-labs/cli/templates"
	"github.com/aicore-labs/ext/manifest"
)

type scaffoldCall struct {
	target   string
	template string
	uiArgs   []string
}

// stubUIScaffold replaces create-vite with a fixture tree and records the call.
func stubUIScaffold(t *testing.T, files map[string]string) *[]scaffoldCall {
	t.Helper()
	calls := &[]scaffoldCall{}
	previous := uiScaffoldFunc
	uiScaffoldFunc = func(target string, options scaffoldOptions) error {
		*calls = append(*calls, scaffoldCall{
			target:   target,
			template: options.template,
			uiArgs:   append([]string(nil), options.uiArgs...),
		})
		return writeTree(target, files)
	}
	t.Cleanup(func() { uiScaffoldFunc = previous })
	return calls
}

func stubInteractiveTerminal(t *testing.T, interactive bool) {
	t.Helper()
	previous := uiTerminalFunc
	uiTerminalFunc = func() bool { return interactive }
	previousPrompt := uiPostCreateFunc
	uiPostCreateFunc = func(io.Writer, string) (postCreateAction, error) { return postCreateNone, nil }
	t.Cleanup(func() {
		uiTerminalFunc = previous
		uiPostCreateFunc = previousPrompt
	})
}

func stubPostCreate(t *testing.T, action postCreateAction) {
	t.Helper()
	previous := uiPostCreateFunc
	uiPostCreateFunc = func(io.Writer, string) (postCreateAction, error) { return action, nil }
	t.Cleanup(func() { uiPostCreateFunc = previous })
}

// stubPostCreateRunners records npm install/start calls instead of running npm.
func stubPostCreateRunners(t *testing.T, calls *[]string) {
	t.Helper()
	previousInstall := uiInstallFunc
	previousStart := uiStartFunc
	previousPython := pythonEnvFunc
	uiInstallFunc = func(target string) error {
		*calls = append(*calls, "install:"+target)
		return nil
	}
	uiStartFunc = func(target string) error {
		*calls = append(*calls, "start:"+target)
		return nil
	}
	pythonEnvFunc = func(_ context.Context, options pythonEnvOptions) error {
		*calls = append(*calls, "python:"+options.root)
		return nil
	}
	t.Cleanup(func() {
		uiInstallFunc = previousInstall
		uiStartFunc = previousStart
		pythonEnvFunc = previousPython
	})
}

// stubTemplateSelection returns the chosen template and records the offered names.
func stubTemplateSelection(t *testing.T, name string) *[][]string {
	t.Helper()
	seen := &[][]string{}
	previous := selectTemplateFunc
	selectTemplateFunc = func(_ io.Writer, names []string) (string, error) {
		*seen = append(*seen, append([]string(nil), names...))
		return name, nil
	}
	t.Cleanup(func() { selectTemplateFunc = previous })
	return seen
}

func stubTemplateSelectionError(t *testing.T, cause error) {
	t.Helper()
	previous := selectTemplateFunc
	selectTemplateFunc = func(io.Writer, []string) (string, error) {
		return "", cause
	}
	t.Cleanup(func() { selectTemplateFunc = previous })
}

func writeTree(root string, files map[string]string) error {
	for name, content := range files {
		target := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// createViteReactTree mirrors the files a react-ts create-vite run leaves behind.
func createViteReactTree() map[string]string {
	return map[string]string{
		"package.json": `{
  "name": "demo",
  "private": true,
  "version": "0.0.0",
  "type": "module",
  "scripts": {
    "dev": "vite",
    "build": "tsc -b && vite build",
    "lint": "eslint ."
  },
  "dependencies": {
    "react": "^19.1.0",
    "react-dom": "^19.1.0"
  },
  "devDependencies": {
    "@vitejs/plugin-react": "^5.0.4",
    "typescript": "~5.9.3",
    "vite": "^7.1.5"
  }
}
`,
		"index.html":        "<div id=\"root\">create-vite</div>\n",
		"vite.config.ts":    "// create-vite config\nexport default {}\n",
		"tsconfig.json":     "{}\n",
		"tsconfig.app.json": "{}\n",
		"eslint.config.js":  "export default []\n",
		".gitignore":        "node_modules\n",
		"src/main.tsx":      "// create-vite entry\n",
		"src/App.tsx":       "export default function App() { return null }\n",
	}
}

// createViteReactJSTree mirrors the files a react (JavaScript) create-vite run
// leaves behind: no TypeScript dependency, App.jsx instead of App.tsx.
func createViteReactJSTree() map[string]string {
	return map[string]string{
		"package.json": `{
  "name": "demo",
  "private": true,
  "version": "0.0.0",
  "type": "module",
  "scripts": {
    "dev": "vite",
    "build": "vite build",
    "lint": "eslint ."
  },
  "dependencies": {
    "react": "^19.1.0",
    "react-dom": "^19.1.0"
  },
  "devDependencies": {
    "@vitejs/plugin-react": "^5.0.4",
    "vite": "^7.1.5"
  }
}
`,
		"index.html":     "<div id=\"root\">create-vite</div>\n",
		"vite.config.js": "// create-vite config\nexport default {}\n",
		"src/main.jsx":   "// create-vite entry\n",
		"src/App.jsx":    "export default function App() { return null }\n",
		"src/App.css":    "/* create-vite style */\n",
	}
}

// createViteVueTree mirrors a vue-ts or vue create-vite run.
func createViteVueTree(typescript bool) map[string]string {
	build := "vite build"
	devDependencies := `"@vitejs/plugin-vue": "^6.0.1",
    "vite": "^7.1.5"`
	if typescript {
		build = "vue-tsc -b && vite build"
		devDependencies = `"@vitejs/plugin-vue": "^6.0.1",
    "@vue/tsconfig": "^0.8.0",
    "typescript": "~5.9.3",
    "vite": "^7.1.5",
    "vue-tsc": "^3.0.5"`
	}
	return map[string]string{
		"package.json": fmt.Sprintf(`{
  "name": "demo",
  "private": true,
  "version": "0.0.0",
  "type": "module",
  "scripts": {
    "dev": "vite",
    "build": %q
  },
  "dependencies": {
    "vue": "^3.5.18"
  },
  "devDependencies": {
    %s
  }
}
`, build, devDependencies),
		"index.html":                    "<div id=\"app\">create-vite</div>\n",
		"vite.config.ts":                "// create-vite config\nexport default {}\n",
		"tsconfig.json":                 "{}\n",
		"tsconfig.app.json":             "{}\n",
		"src/main.ts":                   "// create-vite entry\n",
		"src/App.vue":                   "<template><div>create-vite</div></template>\n",
		"src/style.css":                 "/* create-vite style */\n",
		"src/components/HelloWorld.vue": "<template><h1>Hello</h1></template>\n",
	}
}

// createViteSvelteTree is a Vite framework without a maintained page sample.
func createViteSvelteTree() map[string]string {
	return map[string]string{
		"package.json": `{
  "name": "demo",
  "private": true,
  "version": "0.0.0",
  "type": "module",
  "scripts": {
    "dev": "vite",
    "build": "vite build"
  },
  "devDependencies": {
    "@sveltejs/vite-plugin-svelte": "^6.1.0",
    "svelte": "^5.35.0",
    "typescript": "~5.9.3",
    "vite": "^7.1.5"
  }
}
`,
		"index.html":     "<div id=\"app\">create-vite</div>\n",
		"vite.config.ts": "// create-vite config\nexport default {}\n",
		"src/main.ts":    "// create-vite entry\n",
		"src/App.svelte": "<h1>create-vite</h1>\n",
	}
}

func assertFileEquals(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(data) != want {
		t.Fatalf("%s was overwritten by the built-in template:\n%s", path, data)
	}
}

func assertFileMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("%s should not exist (err=%v)", path, err)
	}
}

func TestCreateRequiresInteractiveTerminal(t *testing.T) {
	stubInteractiveTerminal(t, false)
	target := filepath.Join(t.TempDir(), "app")
	code, _, stderr := runCLI("create", target, "--id", "com.example.demo")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitUsage, stderr)
	}
	if !strings.Contains(stderr, "interactive") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
	assertFileMissing(t, target)
}

func TestCreatePromptsForTemplate(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, true)
	seen := stubTemplateSelection(t, "ui-server")
	stubUIScaffold(t, createViteReactTree())
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--sdk", "local", "--sdk-root", root)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	if len(*seen) != 1 {
		t.Fatalf("template prompt calls = %d, want 1", len(*seen))
	}
	offered := (*seen)[0]
	if len(offered) != len(templates.Names()) {
		t.Fatalf("offered templates = %v, want %v", offered, templates.Names())
	}
	for index, name := range templates.Names() {
		if offered[index] != name {
			t.Fatalf("offered templates = %v, want %v", offered, templates.Names())
		}
	}
}

func TestMoveScaffoldAndRewritePackageName(t *testing.T) {
	source := t.TempDir()
	writeFiles(t, source, map[string]string{
		"package.json": `{"name":"aiext-scaffold"}`,
		"src/main.tsx": "// entry\n",
	})
	target := filepath.Join(t.TempDir(), "My Extension")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatalf("create target: %v", err)
	}

	if err := moveDirectoryEntries(source, target); err != nil {
		t.Fatalf("move entries: %v", err)
	}
	if err := rewritePackageName(target); err != nil {
		t.Fatalf("rewrite package name: %v", err)
	}
	assertFileExists(t, filepath.Join(target, "src", "main.tsx"))
	assertFileContains(t, filepath.Join(target, "package.json"), `"name": "my-extension"`)
}

func TestCreateUIServerExtensionizes(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, true)
	stubTemplateSelection(t, "ui-server")
	calls := stubUIScaffold(t, createViteReactTree())
	target := filepath.Join(t.TempDir(), "app")

	code, stdout, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--sdk", "local", "--sdk-root", root)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	if len(*calls) != 1 {
		t.Fatalf("scaffold calls = %d, want 1", len(*calls))
	}

	packagePath := filepath.Join(target, "package.json")
	assertFileContains(t, packagePath, `"@aicore-labs/ui-sdk": "file:`)
	assertFileContains(t, packagePath, "tsc -b && vite build --base=./ --outDir=ui --emptyOutDir")
	assertFileContains(t, filepath.Join(target, "src", "extension.ts"), "connect()")
	assertFileContains(t, filepath.Join(target, "README.md"), "create-vite")
	assertFileContains(t, filepath.Join(target, "README.md"), "--outDir=ui")
	assertFileContains(t, filepath.Join(target, "README.md"), "aiext check")
	assertFileContains(t, filepath.Join(target, ".extensionignore"), "src/")
	if !strings.Contains(stdout, "aiext pack") {
		t.Fatalf("next steps do not build the UI: %q", stdout)
	}

	// create-vite output must survive untouched.
	assertFileEquals(t, filepath.Join(target, "index.html"), "<div id=\"root\">create-vite</div>\n")
	assertFileEquals(t, filepath.Join(target, "vite.config.ts"), "// create-vite config\nexport default {}\n")
	assertFileEquals(t, filepath.Join(target, "src", "main.tsx"), "// create-vite entry\n")

	data, err := os.ReadFile(filepath.Join(target, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	if _, err := manifest.Parse(data); err != nil {
		t.Fatalf("generated manifest: %v", err)
	}
}

func TestCreateSeedsReactPageSample(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, true)
	stubTemplateSelection(t, "ui-server")
	stubUIScaffold(t, createViteReactTree())
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--sdk", "local", "--sdk-root", root)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}

	app := filepath.Join(target, "src", "App.tsx")
	assertFileContains(t, app, "extension()")
	assertFileContains(t, app, "ext.storage.get('count')")
	assertFileContains(t, app, ".notify({")
	assertFileContains(t, app, "window.popout()")
	assertFileContains(t, filepath.Join(target, "src", "App.css"), ".app-actions")
	assertFileEquals(t, filepath.Join(target, "src", "main.tsx"), "// create-vite entry\n")
}

func TestCreateSeedsJavaScriptPageSample(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, true)
	stubTemplateSelection(t, "ui-server")
	stubUIScaffold(t, createViteReactJSTree())
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--sdk", "local", "--sdk-root", root)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}

	assertFileContains(t, filepath.Join(target, "src", "App.jsx"), "extension()")
	assertFileExists(t, filepath.Join(target, "src", "extension.js"))
	assertFileMissing(t, filepath.Join(target, "src", "App.tsx"))
}

func TestCreateSeedsVuePageSample(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		typescript bool
		want       string
	}{
		{name: "typescript", typescript: true, want: `<script setup lang="ts">`},
		{name: "javascript", typescript: false, want: "<script setup>"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			root := fakeSDKRoot(t)
			stubInteractiveTerminal(t, true)
			stubTemplateSelection(t, "ui-server")
			stubUIScaffold(t, createViteVueTree(testCase.typescript))
			target := filepath.Join(t.TempDir(), "app")

			code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
				"--sdk", "local", "--sdk-root", root)
			if code != ExitOK {
				t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
			}

			app := filepath.Join(target, "src", "App.vue")
			assertFileContains(t, app, testCase.want)
			assertFileContains(t, app, "onMounted")
			assertFileContains(t, app, "storage.set('count'")
			assertFileEquals(t, filepath.Join(target, "src", "main.ts"), "// create-vite entry\n")
		})
	}
}

func TestCreateLeavesUnknownFrameworkPageAlone(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, true)
	stubTemplateSelection(t, "ui-server")
	stubUIScaffold(t, createViteSvelteTree())
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--sdk", "local", "--sdk-root", root)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}

	assertFileEquals(t, filepath.Join(target, "src", "App.svelte"), "<h1>create-vite</h1>\n")
	assertFileMissing(t, filepath.Join(target, "src", "App.tsx"))
	assertFileMissing(t, filepath.Join(target, "src", "App.vue"))
}

func TestCreateTSMergesProcessBuild(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, true)
	stubTemplateSelection(t, "node")
	stubUIScaffold(t, createViteReactTree())
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--sdk", "local", "--sdk-root", root)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}

	packagePath := filepath.Join(target, "package.json")
	assertFileContains(t, packagePath, `"@aicore-labs/node-sdk": "file:`)
	assertFileContains(t, packagePath, `"@aicore-labs/ui-sdk": "file:`)
	assertFileContains(t, packagePath, `"@types/node"`)
	assertFileContains(t, packagePath, "tsc -p process/tsconfig.json")
	assertFileContains(t, packagePath, "npm run build:process && npm run build:ui")
	assertFileExists(t, filepath.Join(target, "process", "main.ts"))
	assertFileExists(t, filepath.Join(target, "process", "tsconfig.json"))
	assertFileMissing(t, filepath.Join(target, "ui"))
}

func TestCreatePythonAddsLocalSDKNote(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, true)
	stubTemplateSelection(t, "python")
	stubUIScaffold(t, createViteReactTree())
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--sdk", "local", "--sdk-root", root)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}

	assertFileContains(t, filepath.Join(target, "package.json"), `"@aicore-labs/ui-sdk": "file:`)
	assertFileContains(t, filepath.Join(target, "process", "SDK_LOCAL.md"), "pip install -e")
	assertFileExists(t, filepath.Join(target, "process", "main.py"))
	assertFileMissing(t, filepath.Join(target, "ui"))
}

func TestCreatePythonInstallCreatesVenv(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, false)
	stubUIScaffold(t, createViteReactTree())
	calls := []string{}
	stubPostCreateRunners(t, &calls)
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--template", "python", "--ui", "react-ts",
		"--install", "--sdk", "local", "--sdk-root", root)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	if got := strings.Join(calls, ","); got != "install:"+target+",python:"+target {
		t.Fatalf("post-create calls = %q", got)
	}
	assertFileContains(t, filepath.Join(target, ".aiext.json"), `"source": "local"`)
	assertFileContains(t, filepath.Join(target, "requirements.txt"), "local SDK checkout")
	assertFileContains(t, filepath.Join(target, ".gitignore"), ".venv/")
	assertFileContains(t, filepath.Join(target, ".gitignore"), ".aiext.json")
	assertFileContains(t, filepath.Join(target, ".extensionignore"), ".venv/")
}

func TestCreatePythonRegistryWritesSDKRequirement(t *testing.T) {
	stubInteractiveTerminal(t, false)
	stubUIScaffold(t, createViteReactTree())
	calls := []string{}
	stubPostCreateRunners(t, &calls)
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--template", "python", "--ui", "react-ts",
		"--install", "--sdk", "registry")
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	if !strings.Contains(stderr, "aicore-py-sdk is not published") {
		t.Fatalf("missing registry warning: %q", stderr)
	}
	assertFileContains(t, filepath.Join(target, "requirements.txt"), "aicore-py-sdk>=0.1.1")
	assertFileContains(t, filepath.Join(target, ".aiext.json"), `"source": "registry"`)
}

func TestCreatePythonGitHubWritesWheelURL(t *testing.T) {
	stubInteractiveTerminal(t, false)
	stubUIScaffold(t, createViteReactTree())
	calls := []string{}
	stubPostCreateRunners(t, &calls)
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--template", "python", "--ui", "react-ts",
		"--install", "--sdk", "github")
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	if strings.Contains(stderr, "not published") {
		t.Fatalf("github source should not warn about PyPI: %q", stderr)
	}
	assertFileContains(t, filepath.Join(target, "requirements.txt"), "aicore-py-sdk @ "+pythonSDKWheelURL)
	assertFileContains(t, filepath.Join(target, ".aiext.json"), `"source": "github"`)
	assertFileContains(t, filepath.Join(target, "process", "SDK_GITHUB.md"), pythonSDKWheelURL)
}

func TestCreatePythonAutoUsesGitHubEvenWithLocalCheckout(t *testing.T) {
	sdkRoot := fakeSDKRoot(t)
	cwd := filepath.Dir(sdkRoot)
	if err := os.Rename(sdkRoot, filepath.Join(cwd, "sdks")); err != nil {
		t.Fatalf("move sdk checkout: %v", err)
	}
	t.Chdir(cwd)
	stubInteractiveTerminal(t, true)
	stubTemplateSelection(t, "python")
	stubUIScaffold(t, createViteReactTree())
	calls := []string{}
	stubPostCreateRunners(t, &calls)
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--ui", "react-ts", "--install")
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	if !strings.Contains(stderr, "sdk source: github") {
		t.Fatalf("python auto should report github: %q", stderr)
	}
	assertFileContains(t, filepath.Join(target, "requirements.txt"), "aicore-py-sdk @ "+pythonSDKWheelURL)
	assertFileContains(t, filepath.Join(target, ".aiext.json"), `"source": "github"`)
	assertFileMissing(t, filepath.Join(target, "process", "SDK_LOCAL.md"))
}

func TestCreatePythonAutoWithSDKRootUsesLocal(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, true)
	stubTemplateSelection(t, "python")
	stubUIScaffold(t, createViteReactTree())
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--ui", "react-ts", "--sdk-root", root)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	if !strings.Contains(stderr, "sdk source: local") {
		t.Fatalf("explicit sdk root should use local: %q", stderr)
	}
	assertFileContains(t, filepath.Join(target, "requirements.txt"), "local SDK checkout")
	assertFileContains(t, filepath.Join(target, ".aiext.json"), `"source": "local"`)
}

func TestCreateRejectsGitHubForNonPython(t *testing.T) {
	stubInteractiveTerminal(t, false)
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--template", "ui-server", "--ui", "react-ts", "--sdk", "github")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitUsage, stderr)
	}
	if !strings.Contains(stderr, "only supported by the python template") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestCreateGoRewritesReplace(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, true)
	stubTemplateSelection(t, "go")
	stubUIScaffold(t, createViteReactTree())
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--sdk", "local", "--sdk-root", root)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}

	goDir := filepath.ToSlash(filepath.Join(root, "go-sdk"))
	assertFileContains(t, filepath.Join(target, "package.json"), `"@aicore-labs/ui-sdk": "file:`)
	assertFileContains(t, filepath.Join(target, "go.mod"), "=> "+goDir)
	assertFileExists(t, filepath.Join(target, "process", "main.go"))
	assertFileMissing(t, filepath.Join(target, "ui"))
}

func TestCreateRemoteUIKeepsRemoteManifest(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, true)
	stubTemplateSelection(t, "remote-ui")
	stubUIScaffold(t, createViteReactTree())
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--sdk", "local", "--sdk-root", root)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}

	data, err := os.ReadFile(filepath.Join(target, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	item, err := manifest.Parse(data)
	if err != nil {
		t.Fatalf("generated manifest: %v", err)
	}
	if item.UI.Type != manifest.UITypeRemote {
		t.Fatalf("ui.type = %q, want %q", item.UI.Type, manifest.UITypeRemote)
	}
	assertFileContains(t, filepath.Join(target, "README.md"), "Deploy")
	assertFileContains(t, filepath.Join(target, "README.md"), "aiext check")
	assertFileContains(t, filepath.Join(target, ".extensionignore"), "ui/")
	assertFileContains(t, filepath.Join(target, ".extensionignore"), "dist/")
	assertFileExists(t, filepath.Join(target, "src", "main.tsx"))
}

func TestCreateRegistryKeepsPublishedVersion(t *testing.T) {
	stubInteractiveTerminal(t, true)
	stubTemplateSelection(t, "ui-server")
	stubUIScaffold(t, createViteReactTree())
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--sdk", "registry")
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	assertFileContains(t, filepath.Join(target, "package.json"), `"@aicore-labs/ui-sdk": "^0.1.0"`)
}

func TestCreateRejectsNonViteScaffold(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, true)
	stubTemplateSelection(t, "ui-server")
	stubUIScaffold(t, map[string]string{
		"package.json": `{"name":"demo","devDependencies":{"@angular/cli":"^20.0.0"}}`,
		"src/main.ts":  "// angular\n",
	})
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--sdk", "local", "--sdk-root", root)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "does not use Vite") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
	assertFileMissing(t, target)
}

func TestCreateStopsWhenTemplatePromptFails(t *testing.T) {
	stubInteractiveTerminal(t, true)
	stubTemplateSelectionError(t, errors.New("stdin closed"))
	calls := stubUIScaffold(t, createViteReactTree())
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo")
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "stdin closed") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
	if len(*calls) != 0 {
		t.Fatalf("create-vite ran after the template prompt failed")
	}
	assertFileMissing(t, target)
}

func TestCreateViteArgsKeepInteractivePrompts(t *testing.T) {
	args, err := createViteArgs(scaffoldOptions{})
	if err != nil {
		t.Fatalf("createViteArgs: %v", err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{createVitePackage, ".", "--no-immediate"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("interactive args %q missing %q", joined, want)
		}
	}
	for _, unwanted := range []string{"--no-interactive", "--template"} {
		if strings.Contains(joined, unwanted) {
			t.Fatalf("interactive args %q must not contain %q", joined, unwanted)
		}
	}
}

func TestCreateViteArgsDisablePromptsWithTemplate(t *testing.T) {
	args, err := createViteArgs(scaffoldOptions{
		template: "react-ts",
		uiArgs:   []string{"--eslint", "--devtools"},
	})
	if err != nil {
		t.Fatalf("createViteArgs: %v", err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"--no-interactive", "--no-immediate", "--template react-ts", "--eslint", "--devtools"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("non-interactive args %q missing %q", joined, want)
		}
	}
}

func TestValidateUIArg(t *testing.T) {
	for _, arg := range []string{
		"", "react-ts", "--template=vue", "-t", "--immediate", "-i", "--no-immediate",
		"--interactive", "--no-interactive", "--overwrite", "--help", "-h", "--",
	} {
		if err := validateUIArg(arg); err == nil {
			t.Fatalf("validateUIArg(%q) succeeded, want error", arg)
		}
	}
	for _, arg := range []string{"--eslint", "--no-eslint", "--devtools", "--no-devtools"} {
		if err := validateUIArg(arg); err != nil {
			t.Fatalf("validateUIArg(%q): %v", arg, err)
		}
	}
}

func TestCheckCreateViteHelpRequiresManagedFlags(t *testing.T) {
	if err := checkCreateViteHelp("--template x --interactive --no-interactive --immediate --no-immediate"); err != nil {
		t.Fatalf("checkCreateViteHelp: %v", err)
	}
	if err := checkCreateViteHelp("--template x"); err == nil {
		t.Fatal("checkCreateViteHelp accepted help without the managed flags")
	}
}

func TestCreateForwardsUIArgs(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, false)
	calls := stubUIScaffold(t, createViteReactTree())
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--template", "ui-server", "--ui", "react-ts",
		"--ui-arg=--eslint", "--ui-arg=--devtools",
		"--sdk", "local", "--sdk-root", root)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	if len(*calls) != 1 {
		t.Fatalf("scaffold calls = %d, want 1", len(*calls))
	}
	if got := strings.Join((*calls)[0].uiArgs, " "); got != "--eslint --devtools" {
		t.Fatalf("forwarded ui args = %q", got)
	}
}

func TestCreateRejectsManagedUIArg(t *testing.T) {
	target := filepath.Join(t.TempDir(), "app")
	code, _, stderr := runCLI("create", target,
		"--template", "ui-server", "--ui", "react-ts", "--ui-arg=--immediate")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "managed by aiext") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
	assertFileMissing(t, target)
}

func TestCreateInstallFlagRunsNPMInstall(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, false)
	stubUIScaffold(t, createViteReactTree())
	calls := []string{}
	stubPostCreateRunners(t, &calls)
	target := filepath.Join(t.TempDir(), "app")

	code, stdout, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--template", "ui-server", "--ui", "react-ts",
		"--install", "--sdk", "local", "--sdk-root", root)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	if got := strings.Join(calls, ","); got != "install:"+target {
		t.Fatalf("post-create calls = %q", got)
	}
	if strings.Contains(stdout, "npm install") {
		t.Fatalf("next steps should not repeat npm install after --install: %q", stdout)
	}
}

func TestCreateStartFlagInstallsAndStarts(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, false)
	stubUIScaffold(t, createViteReactTree())
	calls := []string{}
	stubPostCreateRunners(t, &calls)
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--template", "ui-server", "--ui", "react-ts",
		"--start", "--sdk", "local", "--sdk-root", root)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	if got := strings.Join(calls, ","); got != "install:"+target+",start:"+target {
		t.Fatalf("post-create calls = %q", got)
	}
}

func TestPromptPostCreate(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		input string
		want  postCreateAction
	}{
		{name: "eof", input: "", want: postCreateNone},
		{name: "default", input: "\n", want: postCreateNone},
		{name: "install", input: "2\n", want: postCreateInstall},
		{name: "start", input: "3\n", want: postCreateStart},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			read, write, err := os.Pipe()
			if err != nil {
				t.Fatalf("pipe: %v", err)
			}
			if _, err := write.WriteString(testCase.input); err != nil {
				t.Fatalf("write stdin: %v", err)
			}
			_ = write.Close()
			previous := os.Stdin
			os.Stdin = read
			defer func() {
				os.Stdin = previous
				_ = read.Close()
			}()

			got, err := promptPostCreate(io.Discard, "ui-server")
			if err != nil {
				t.Fatalf("promptPostCreate: %v", err)
			}
			if got != testCase.want {
				t.Fatalf("action = %d, want %d", got, testCase.want)
			}
		})
	}
}

func TestCreatePostCreateFailureKeepsProject(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, false)
	stubUIScaffold(t, createViteReactTree())
	previous := uiInstallFunc
	uiInstallFunc = func(string) error { return errors.New("npm failed") }
	t.Cleanup(func() { uiInstallFunc = previous })
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--template", "ui-server", "--ui", "react-ts",
		"--install", "--sdk", "local", "--sdk-root", root)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "npm failed") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
	assertFileExists(t, filepath.Join(target, "manifest.json"))
}

func TestCreatePostCreatePromptCanStart(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, true)
	stubTemplateSelection(t, "ui-server")
	stubPostCreate(t, postCreateStart)
	stubUIScaffold(t, createViteReactTree())
	calls := []string{}
	stubPostCreateRunners(t, &calls)
	target := filepath.Join(t.TempDir(), "app")

	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--sdk", "local", "--sdk-root", root)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	if got := strings.Join(calls, ","); got != "install:"+target+",start:"+target {
		t.Fatalf("post-create calls = %q", got)
	}
}

package cli

import (
	"errors"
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
}

// stubUIScaffold replaces create-vite with a fixture tree and records the call.
func stubUIScaffold(t *testing.T, files map[string]string) *[]scaffoldCall {
	t.Helper()
	calls := &[]scaffoldCall{}
	previous := uiScaffoldFunc
	uiScaffoldFunc = func(target, template string) error {
		*calls = append(*calls, scaffoldCall{target: target, template: template})
		return writeTree(target, files)
	}
	t.Cleanup(func() { uiScaffoldFunc = previous })
	return calls
}

func stubInteractiveTerminal(t *testing.T, interactive bool) {
	t.Helper()
	previous := uiTerminalFunc
	uiTerminalFunc = func() bool { return interactive }
	t.Cleanup(func() { uiTerminalFunc = previous })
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
	if !strings.Contains(stdout, "npm run build") {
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

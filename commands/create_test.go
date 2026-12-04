package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aicore-labs/cli/templates"
	"github.com/aicore-labs/ext/manifest"
)

// fakeSDKRoot 在临时目录里搭一个最小 SDK 检出，避免测试依赖外部仓库。
func fakeSDKRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"ui-sdk/dist/index.js":     "export {}",
		"ui-sdk/dist/client.js":    "export {}",
		"ui-sdk/dist/errors.js":    "export {}",
		"ui-sdk/dist/handshake.js": "export {}",
		"node-sdk/package.json":    `{"name":"@aicore-labs/node-sdk"}`,
		"py-sdk/pyproject.toml":    "name = \"py-sdk\"",
		"go-sdk/go.mod":            "module github.com/aicore-labs/go-sdk",
	})
	return root
}

func TestCreateEveryTemplate(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, true)
	for _, name := range templates.Names() {
		t.Run(name, func(t *testing.T) {
			stubTemplateSelection(t, name)
			stubUIScaffold(t, createViteReactTree())
			target := filepath.Join(t.TempDir(), "extension")
			code, stdout, stderr := runCLI("create", target,
				"--id", "com.example.demo", "--name", "Demo", "--sdk-source", "local", "--sdk-root", root)
			if code != ExitOK {
				t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
			}
			if !strings.Contains(stdout, "next steps") {
				t.Fatalf("stdout has no next steps: %q", stdout)
			}

			data, err := os.ReadFile(filepath.Join(target, "manifest.json"))
			if err != nil {
				t.Fatalf("read manifest: %v", err)
			}
			item, err := manifest.Parse(data)
			if err != nil {
				t.Fatalf("generated manifest: %v", err)
			}
			if item.ID != "com.example.demo" || item.Name != "Demo" || item.Version != "0.1.0" {
				t.Fatalf("manifest = %s/%s/%s", item.ID, item.Name, item.Version)
			}
			for _, file := range []string{".extensionignore", "README.md"} {
				if _, err := os.Stat(filepath.Join(target, file)); err != nil {
					t.Fatalf("%s missing: %v", file, err)
				}
			}

			assertTemplateSpecifics(t, name, root, target)
		})
	}
}

// assertTemplateSpecifics 校验每个模板的依赖改写与运行时文件。
func assertTemplateSpecifics(t *testing.T, name, root, target string) {
	t.Helper()
	uiDir := filepath.ToSlash(filepath.Join(root, "ui-sdk"))
	processDir := filepath.ToSlash(filepath.Join(root, "node-sdk"))
	goDir := filepath.ToSlash(filepath.Join(root, "go-sdk"))
	packagePath := filepath.Join(target, "package.json")

	switch name {
	case "ui-server":
		assertFileContains(t, packagePath, "file:"+uiDir)
		assertFileExists(t, filepath.Join(target, "src", "extension.ts"))
	case "node":
		assertFileContains(t, packagePath, "file:"+processDir)
		assertFileContains(t, packagePath, "file:"+uiDir)
		assertFileContains(t, packagePath, "build:process")
		assertFileExists(t, filepath.Join(target, "process", "main.ts"))
	case "python":
		assertFileContains(t, packagePath, "file:"+uiDir)
		assertFileContains(t, filepath.Join(target, "process", "SDK_LOCAL.md"), "pip install -e")
		assertFileContains(t, filepath.Join(target, "process", "SDK_LOCAL.md"), "import py_sdk")
		assertFileExists(t, filepath.Join(target, "process", "main.py"))
	case "go":
		assertFileContains(t, filepath.Join(target, "go.mod"), "=> "+goDir)
		assertFileContains(t, packagePath, "file:"+uiDir)
		assertFileExists(t, filepath.Join(target, "process", "main.go"))
	case "remote-ui":
		assertFileContains(t, packagePath, "file:"+uiDir)
		assertFileExists(t, filepath.Join(target, "src", "main.tsx"))
	}
}

func assertFileContains(t *testing.T, path, fragment string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if !strings.Contains(string(data), fragment) {
		t.Fatalf("%s does not contain %q", path, fragment)
	}
}

func assertFileExists(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("%s missing: %v", path, err)
	}
	if info.Size() == 0 {
		t.Fatalf("%s is empty", path)
	}
}

func TestCreateRejectsInvalidDirectoryCount(t *testing.T) {
	target := filepath.Join(t.TempDir(), "extension")
	code, _, stderr := runCLI("create", target, "extra", "--id", "com.example.demo")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "exactly one argument") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestCreateRequiresID(t *testing.T) {
	target := filepath.Join(t.TempDir(), "extension")
	code, _, stderr := runCLI("create", target)
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "--id <id> is required") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestCreateRejectsInvalidID(t *testing.T) {
	root := fakeSDKRoot(t)
	for _, id := range []string{"Bad ID", "ab", "-leading", "com.example.demo!!"} {
		target := filepath.Join(t.TempDir(), "extension")
		code, _, stderr := runCLI("create", target, "--id", id, "--sdk-source", "local", "--sdk-root", root)
		if code != ExitFailure {
			t.Fatalf("id %q: exit=%d, want %d", id, code, ExitFailure)
		}
		if !strings.Contains(stderr, "invalid extension id") {
			t.Fatalf("id %q: unexpected stderr: %q", id, stderr)
		}
	}
}

func TestCreateRejectsNonEmptyTarget(t *testing.T) {
	root := fakeSDKRoot(t)
	stubInteractiveTerminal(t, true)
	stubTemplateSelection(t, "ui-server")
	stubUIScaffold(t, createViteReactTree())
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, "existing.txt"), []byte("keep me"), 0o644); err != nil {
		t.Fatalf("seed target: %v", err)
	}
	code, _, stderr := runCLI("create", target, "--id", "com.example.demo", "--sdk-source", "local", "--sdk-root", root)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "is not empty") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
	assertFileContains(t, filepath.Join(target, "existing.txt"), "keep me")
}

func TestCreateRegistrySourceLeavesPackageNames(t *testing.T) {
	stubInteractiveTerminal(t, true)
	stubTemplateSelection(t, "node")
	stubUIScaffold(t, createViteReactTree())
	target := filepath.Join(t.TempDir(), "extension")
	code, _, stderr := runCLI("create", target, "--id", "com.example.demo", "--sdk-source", "registry")
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	if !strings.Contains(stderr, "node-sdk") || !strings.Contains(stderr, "not published yet") {
		t.Fatalf("registry source should warn about unpublished node-sdk: %q", stderr)
	}
	assertFileContains(t, filepath.Join(target, "package.json"), `"@aicore-labs/node-sdk": "^0.1.0"`)
	assertFileMissing(t, filepath.Join(target, "ui", "vendor"))
}

func TestCreateDefaultsToRegistry(t *testing.T) {
	stubInteractiveTerminal(t, true)
	stubTemplateSelection(t, "go")
	stubUIScaffold(t, createViteReactTree())
	target := filepath.Join(t.TempDir(), "extension")
	code, _, stderr := runCLI("create", target, "--id", "com.example.demo")
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	assertFileContains(t, filepath.Join(target, "package.json"), `"@aicore-labs/ui-sdk": "^0.1.0"`)
	goMod, err := os.ReadFile(filepath.Join(target, "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	if !strings.Contains(string(goMod), "github.com/aicore-labs/go-sdk v0.1.0") {
		t.Fatalf("go.mod does not require the published go-sdk: %s", goMod)
	}
	if strings.Contains(string(goMod), "replace github.com/aicore-labs/go-sdk") {
		t.Fatalf("registry source should not add a replace directive: %s", goMod)
	}
	assertFileContains(t, filepath.Join(target, "go.sum"), "github.com/aicore-labs/go-sdk v0.1.0 h1:")
}

func TestCreateRejectsUnknownSDKRoot(t *testing.T) {
	stubInteractiveTerminal(t, true)
	stubTemplateSelection(t, "ui-server")
	stubUIScaffold(t, createViteReactTree())
	empty := t.TempDir()
	target := filepath.Join(t.TempDir(), "extension")
	code, _, stderr := runCLI("create", target, "--id", "com.example.demo",
		"--sdk-source", "local", "--sdk-root", empty)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "does not contain any of go-sdk, node-sdk, py-sdk or ui-sdk") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestLayoutAcceptsBothPythonDirNames(t *testing.T) {
	for _, name := range []string{"py-sdk", "py_sdk"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
				t.Fatalf("seed %s: %v", name, err)
			}
			layout, err := layoutAt(root)
			if err != nil {
				t.Fatalf("layoutAt: %v", err)
			}
			if got := filepath.Base(layout.pythonDir()); got != name {
				t.Fatalf("pythonDir = %q, want %q", got, name)
			}
		})
	}
}

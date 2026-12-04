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
	for _, name := range templates.Names() {
		t.Run(name, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "extension")
			code, stdout, stderr := runCLI("create", name, target,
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

// assertTemplateSpecifics 校验每个模板的依赖改写与 SDK 复制结果。
func assertTemplateSpecifics(t *testing.T, name, root, target string) {
	t.Helper()
	uiDir := filepath.ToSlash(filepath.Join(root, "ui-sdk"))
	processDir := filepath.ToSlash(filepath.Join(root, "node-sdk"))
	goDir := filepath.ToSlash(filepath.Join(root, "go-sdk"))

	switch name {
	case "ui-server":
		assertFileContains(t, filepath.Join(target, "package.json"), "file:"+uiDir)
		assertDirectoryExists(t, uiDir)
	case "process-ts":
		assertFileContains(t, filepath.Join(target, "package.json"), "file:"+processDir)
		assertDirectoryExists(t, processDir)
		assertVendorCopy(t, target)
	case "process-python":
		assertFileContains(t, filepath.Join(target, "process", "SDK_LOCAL.md"), "pip install -e")
		assertFileContains(t, filepath.Join(target, "process", "SDK_LOCAL.md"), "import py_sdk")
		assertVendorCopy(t, target)
	case "process-go":
		assertFileContains(t, filepath.Join(target, "go.mod"), "=> "+goDir)
		assertDirectoryExists(t, goDir)
		assertVendorCopy(t, target)
	case "remote-ui":
		assertFileExists(t, filepath.Join(target, "src", "main.ts"))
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

func assertDirectoryExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(filepath.FromSlash(path)); err != nil {
		t.Fatalf("rewritten SDK path %s does not exist: %v", path, err)
	}
}

func assertVendorCopy(t *testing.T, target string) {
	t.Helper()
	vendor := filepath.Join(target, "ui", "vendor")
	// dist 是多文件 ESM：index.js 必须连同兄弟模块一起复制。
	for _, name := range []string{"index.js", "client.js", "errors.js", "handshake.js"} {
		assertFileExists(t, filepath.Join(vendor, name))
	}
}

func TestCreateRejectsUnknownTemplate(t *testing.T) {
	target := filepath.Join(t.TempDir(), "extension")
	code, _, stderr := runCLI("create", "nope", target, "--id", "com.example.demo")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, `unknown template "nope"`) {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("target directory %s should not be created", target)
	}
}

func TestCreateRequiresID(t *testing.T) {
	target := filepath.Join(t.TempDir(), "extension")
	code, _, stderr := runCLI("create", "ui-server", target)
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
		code, _, stderr := runCLI("create", "ui-server", target, "--id", id, "--sdk-source", "local", "--sdk-root", root)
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
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, "existing.txt"), []byte("keep me"), 0o644); err != nil {
		t.Fatalf("seed target: %v", err)
	}
	code, _, stderr := runCLI("create", "ui-server", target, "--id", "com.example.demo", "--sdk-source", "local", "--sdk-root", root)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "is not empty") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
	assertFileContains(t, filepath.Join(target, "existing.txt"), "keep me")
}

func TestCreateFailsWhenUISDKIsNotBuilt(t *testing.T) {
	sdkRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(sdkRoot, "ui-sdk"), 0o755); err != nil {
		t.Fatalf("seed sdk root: %v", err)
	}
	target := filepath.Join(t.TempDir(), "extension")
	code, _, stderr := runCLI("create", "process-python", target, "--id", "com.example.demo",
		"--sdk-source", "local", "--sdk-root", sdkRoot)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "npm run build") {
		t.Fatalf("stderr should explain how to build the UI SDK: %q", stderr)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("failed create should not leave %s behind", target)
	}
}

func TestCreateRegistrySourceLeavesPackageNames(t *testing.T) {
	target := filepath.Join(t.TempDir(), "extension")
	code, _, stderr := runCLI("create", "process-ts", target, "--id", "com.example.demo", "--sdk-source", "registry")
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	if !strings.Contains(stderr, "not published yet") {
		t.Fatalf("registry source should warn about unpublished packages: %q", stderr)
	}
	assertFileContains(t, filepath.Join(target, "package.json"), `"@aicore-labs/node-sdk": "^0.1.0"`)
	if _, err := os.Stat(filepath.Join(target, "ui", "vendor", "index.js")); !os.IsNotExist(err) {
		t.Fatal("registry source must not copy a vendor SDK")
	}
}

func TestCreateRejectsUnknownSDKRoot(t *testing.T) {
	empty := t.TempDir()
	target := filepath.Join(t.TempDir(), "extension")
	code, _, stderr := runCLI("create", "ui-server", target, "--id", "com.example.demo",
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

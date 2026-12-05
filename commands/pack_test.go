package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackRespectsIgnoreRules(t *testing.T) {
	files := validPackageFiles()
	files[".extensionignore"] = "# 注释行\n\nsecret.txt\nbuild/\n*.tmp\n"
	files["secret.txt"] = "secret"
	files["build/output.js"] = "built"
	files["notes.tmp"] = "temporary"
	files["debug.log"] = "log"
	files[".DS_Store"] = "junk"
	files["node_modules/pkg/index.js"] = "dependency"
	files[".venv/Scripts/python.exe"] = "python"
	files["venv/lib/site.py"] = "python"
	files["requirements.txt"] = "aicore-py-sdk>=0.1.0\n"
	files["keep.js"] = "keep"
	directory := writePackage(t, files)
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, stdout, stderr := runCLI("pack", directory, "-o", out)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "com.example.hello@1.0.0") {
		t.Fatalf("unexpected stdout: %q", stdout)
	}

	entries := zipEntries(t, out)
	for _, name := range []string{
		"secret.txt", "build/output.js", "notes.tmp", "debug.log",
		".DS_Store", "node_modules/pkg/index.js", ".venv/Scripts/python.exe",
		"venv/lib/site.py", ".extensionignore",
	} {
		if _, ok := entries[name]; ok {
			t.Fatalf("entry %q should be excluded", name)
		}
	}
	for _, name := range []string{"manifest.json", "ui/index.html", "requirements.txt", "keep.js"} {
		if _, ok := entries[name]; !ok {
			t.Fatalf("entry %q is missing from %v", name, keysOf(entries))
		}
	}
}

func TestPackWarnsWhenPythonRequirementsLackSDK(t *testing.T) {
	files := validPackageFiles()
	files["manifest.json"] = workerManifest
	files["index.html"] = "<p>worker</p>"
	files["main.py"] = "print()\n"
	files["requirements.txt"] = "aiohttp>=3\n"
	directory := writePackage(t, files)
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, _, stderr := runCLI("pack", directory, "-o", out, "--no-build")
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stderr, "does not declare aicore-py-sdk") {
		t.Fatalf("missing SDK warning: %q", stderr)
	}
}

func TestPackRootAnchoredIgnoreKeepsNestedIndex(t *testing.T) {
	files := validPackageFiles()
	files[".extensionignore"] = "/index.html\n"
	files["index.html"] = "<p>vite source</p>"
	directory := writePackage(t, files)
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, _, stderr := runCLI("pack", directory, "-o", out)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}

	entries := zipEntries(t, out)
	if _, ok := entries["index.html"]; ok {
		t.Fatalf("root index.html should be excluded")
	}
	if _, ok := entries["ui/index.html"]; !ok {
		t.Fatalf("ui/index.html is missing from %v", keysOf(entries))
	}
}

func TestPackMergesExtraIgnoreFile(t *testing.T) {
	files := validPackageFiles()
	files["docs/notes.md"] = "notes"
	directory := writePackage(t, files)
	extra := filepath.Join(t.TempDir(), "extra.ignore")
	if err := os.WriteFile(extra, []byte("docs/\n"), 0o644); err != nil {
		t.Fatalf("write ignore file: %v", err)
	}
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, _, stderr := runCLI("pack", directory, "-o", out, "--ignore", extra)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if _, ok := zipEntries(t, out)["docs/notes.md"]; ok {
		t.Fatalf("docs/notes.md should be excluded by --ignore")
	}
}

func TestPackProducesIdenticalBytesAcrossRuns(t *testing.T) {
	directory := writePackage(t, validPackageFiles())
	first := filepath.Join(t.TempDir(), "first.zip")
	second := filepath.Join(t.TempDir(), "second.zip")

	if code, _, stderr := runCLI("pack", directory, "-o", first); code != ExitOK {
		t.Fatalf("first pack exit=%d stderr=%s", code, stderr)
	}
	if code, _, stderr := runCLI("pack", directory, "-o", second); code != ExitOK {
		t.Fatalf("second pack exit=%d stderr=%s", code, stderr)
	}

	firstBytes, err := os.ReadFile(first)
	if err != nil {
		t.Fatalf("read first zip: %v", err)
	}
	secondBytes, err := os.ReadFile(second)
	if err != nil {
		t.Fatalf("read second zip: %v", err)
	}
	if !bytes.Equal(firstBytes, secondBytes) {
		t.Fatalf("pack output is not deterministic: %d vs %d bytes", len(firstBytes), len(secondBytes))
	}
}

func TestPackStripsDevURLFromZip(t *testing.T) {
	files := validPackageFiles()
	files["manifest.json"] = strings.Replace(minimalManifest,
		`"ui": {"type": "bundled"`,
		`"ui": {"devUrl": "http://127.0.0.1:5173", "type": "bundled"`, 1)
	directory := writePackage(t, files)
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, _, stderr := runCLI("pack", directory, "-o", out)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	entries := zipEntries(t, out)
	if strings.Contains(entries["manifest.json"], "devUrl") {
		t.Fatalf("packed manifest still contains devUrl: %s", entries["manifest.json"])
	}
	assertFileContains(t, filepath.Join(directory, "manifest.json"), "devUrl")
}

func TestPackRejectsInvalidPackageWithoutLeavingOutput(t *testing.T) {
	directory := writePackage(t, map[string]string{"manifest.json": minimalManifest})
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, _, stderr := runCLI("pack", directory, "-o", out)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "ui.entry") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("output zip should not exist, stat err=%v", err)
	}
}

func TestPackDeletesOutputWhenPackagedTreeIsInvalid(t *testing.T) {
	files := validPackageFiles()
	files[".extensionignore"] = "ui/\n"
	directory := writePackage(t, files)
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, _, stderr := runCLI("pack", directory, "-o", out)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "is invalid") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("partial zip should be removed, stat err=%v", err)
	}
}

func TestPackRejectsMalformedIgnorePattern(t *testing.T) {
	files := validPackageFiles()
	files[".extensionignore"] = "[unclosed\n"
	directory := writePackage(t, files)
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, _, stderr := runCLI("pack", directory, "-o", out)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "invalid ignore pattern") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestPackRejectsSymlink(t *testing.T) {
	directory := writePackage(t, validPackageFiles())
	link := filepath.Join(directory, "linked.html")
	if err := os.Symlink(filepath.Join(directory, "ui", "index.html"), link); err != nil {
		t.Skipf("symlink is not available: %v", err)
	}
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, _, stderr := runCLI("pack", directory, "-o", out)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "symlink") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestPackFlattensSingleTopLevelDirectory(t *testing.T) {
	root := writeFiles(t, t.TempDir(), map[string]string{
		"hello/manifest.json": minimalManifest,
		"hello/ui/index.html": "<html>nested</html>",
	})
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, _, stderr := runCLI("pack", root, "-o", out)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	entries := zipEntries(t, out)
	if _, ok := entries["manifest.json"]; !ok {
		t.Fatalf("manifest.json should be packed at the archive root: %v", keysOf(entries))
	}
	if _, ok := entries["ui/index.html"]; !ok {
		t.Fatalf("ui/index.html should be packed at the archive root: %v", keysOf(entries))
	}
}

func keysOf(entries map[string]string) []string {
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	return names
}

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aicore-labs/cli/typegen"
)

// typesPackage 返回一个带桥接 schema 的合法包文件集。
func typesPackage() map[string]string {
	return map[string]string{
		"manifest.json": workerManifest,
		"index.html":    "<html>worker</html>",
		"main.py":       "print('worker')\n",
	}
}

func TestTypesWritesChecksAndDetectsDrift(t *testing.T) {
	directory := writePackage(t, typesPackage())
	out := filepath.Join(t.TempDir(), "gen", "extension-types.ts")

	code, _, stderr := runCLI("types", directory, "--lang", "ts", "--out", out)
	if code != ExitOK {
		t.Fatalf("generate exit=%d stderr=%s", code, stderr)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read generated file: %v", err)
	}
	if !strings.Contains(string(data), typegen.Notice) {
		t.Fatalf("generated file is missing the notice header")
	}
	if !strings.Contains(string(data), "export interface ExtensionSchema") {
		t.Fatalf("generated file is missing ExtensionSchema")
	}

	code, _, stderr = runCLI("types", directory, "--lang", "ts", "--out", out, "--check")
	if code != ExitOK {
		t.Fatalf("check on identical file exit=%d stderr=%s", code, stderr)
	}

	drifted := append([]byte("// local edit\n"), data...)
	if err := os.WriteFile(out, drifted, 0o644); err != nil {
		t.Fatalf("write drifted file: %v", err)
	}
	code, _, stderr = runCLI("types", directory, "--lang", "ts", "--out", out, "--check")
	if code != ExitFailure {
		t.Fatalf("check on drifted file exit=%d, want %d", code, ExitFailure)
	}
	for _, fragment := range []string{"out of date", "line 1", "differing line"} {
		if !strings.Contains(stderr, fragment) {
			t.Fatalf("drift output is missing %q: %s", fragment, stderr)
		}
	}
	if current, err := os.ReadFile(out); err != nil || string(current) != string(drifted) {
		t.Fatalf("--check must not rewrite the file (err=%v)", err)
	}

	if err := os.Remove(out); err != nil {
		t.Fatalf("remove generated file: %v", err)
	}
	code, _, stderr = runCLI("types", directory, "--lang", "ts", "--out", out, "--check")
	if code != ExitFailure {
		t.Fatalf("check on missing file exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "does not exist") {
		t.Fatalf("missing-file output is unclear: %q", stderr)
	}
}

func TestTypesWritesStdoutWhenOutIsOmitted(t *testing.T) {
	directory := writePackage(t, typesPackage())
	code, stdout, stderr := runCLI("types", directory, "--lang", "python")
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	for _, fragment := range []string{"# " + typegen.Notice, "class ExtensionSettings(TypedDict):", "__all__ = ["} {
		if !strings.Contains(stdout, fragment) {
			t.Fatalf("stdout is missing %q", fragment)
		}
	}
	if stderr != "" {
		t.Fatalf("stdout mode should stay quiet on stderr: %q", stderr)
	}
}

func TestTypesWritesIntoDirectoryWithSpecFileName(t *testing.T) {
	directory := writePackage(t, typesPackage())
	outDir := t.TempDir()
	code, _, stderr := runCLI("types", directory, "--lang", "go", "--out", outDir)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	data, err := os.ReadFile(filepath.Join(outDir, "types_gen.go"))
	if err != nil {
		t.Fatalf("types_gen.go was not written: %v", err)
	}
	if !strings.Contains(string(data), "package exttypes") {
		t.Fatalf("Go output uses the wrong default package")
	}
}

func TestTypesGoHonorsPackageFlag(t *testing.T) {
	directory := writePackage(t, typesPackage())
	out := filepath.Join(t.TempDir(), "types_gen.go")
	code, _, stderr := runCLI("types", directory, "--lang", "go", "--package", "my_pkg", "--out", out)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read generated file: %v", err)
	}
	if !strings.Contains(string(data), "package my_pkg") {
		t.Fatalf("--package was ignored")
	}
}

func TestTypesReadsZipPackage(t *testing.T) {
	directory := writePackage(t, typesPackage())
	archive := filepath.Join(t.TempDir(), "worker.zip")
	if code, _, stderr := runCLI("pack", directory, "-o", archive); code != ExitOK {
		t.Fatalf("pack exit=%d stderr=%s", code, stderr)
	}

	zipCode, zipOut, zipErr := runCLI("types", archive, "--lang", "ts")
	dirCode, dirOut, dirErr := runCLI("types", directory, "--lang", "ts")
	if zipCode != ExitOK || dirCode != ExitOK {
		t.Fatalf("zip exit=%d (%s), dir exit=%d (%s)", zipCode, zipErr, dirCode, dirErr)
	}
	if zipOut != dirOut {
		t.Fatalf("zip input generated different types")
	}
}

func TestTypesRejectsUsageErrors(t *testing.T) {
	directory := writePackage(t, typesPackage())
	cases := []struct {
		name string
		args []string
	}{
		{"missing lang", []string{"types", directory}},
		{"unknown lang", []string{"types", directory, "--lang", "rust"}},
		{"too many positionals", []string{"types", directory, directory, "--lang", "ts"}},
		{"unknown flag", []string{"types", directory, "--lang", "ts", "--bogus"}},
		{"check without out", []string{"types", directory, "--lang", "ts", "--check"}},
		{"package with ts", []string{"types", directory, "--lang", "ts", "--package", "custom"}},
		{"invalid package", []string{"types", directory, "--lang", "go", "--package", "Bad"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			code, _, _ := runCLI(testCase.args...)
			if code != ExitUsage {
				t.Fatalf("exit=%d, want %d", code, ExitUsage)
			}
		})
	}
}

func TestTypesInvalidManifestLeavesNoFile(t *testing.T) {
	directory := writePackage(t, map[string]string{
		"manifest.json": `{"schemaVersion":1,"kind":"ui","id":"com.example.bad","name":"Bad",` +
			`"version":"1.0.0","engines":{"agentStudio":">=0.6.0"},` +
			`"ui":{"type":"bundled","load":"server","entry":"index.html","protocol":1},` +
			`"runtime":{"kind":"python","constraint":">=3.12"},` +
			`"process":{"mode":"worker","entry":"main.py","bridge":{"methods":{` +
			`"echo":{"paramsSchema":{"properties":{"value":{"type":"string"}}}}}}}}`,
		"index.html": "<html>bad</html>",
		"main.py":    "print('bad')\n",
	})
	out := filepath.Join(t.TempDir(), "extension-types.ts")

	code, _, stderr := runCLI("types", directory, "--lang", "ts", "--out", out)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d (stderr=%s)", code, ExitFailure, stderr)
	}
	if !strings.Contains(stderr, "paramsSchema") {
		t.Fatalf("stderr should explain the schema problem: %q", stderr)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("failed generation must not create %s", out)
	}
}

func TestTypesDefaultsToCurrentDirectory(t *testing.T) {
	directory := writePackage(t, typesPackage())
	t.Chdir(directory)
	code, stdout, stderr := runCLI("types", "--lang", "ts")
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "export interface ExtensionSchema") {
		t.Fatalf("unexpected stdout: %q", stdout)
	}
}

func TestTypesRejectsMissingTarget(t *testing.T) {
	code, _, stderr := runCLI("types", filepath.Join(t.TempDir(), "absent"), "--lang", "ts")
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "read target") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

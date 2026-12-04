package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateAcceptsValidPackageDirectory(t *testing.T) {
	directory := writePackage(t, validPackageFiles())

	code, stdout, stderr := runCLI("validate", directory)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "com.example.hello@1.0.0") {
		t.Fatalf("unexpected stdout: %q", stdout)
	}
}

func TestValidateFailsWhenManifestIsMissing(t *testing.T) {
	directory := writePackage(t, map[string]string{"readme.txt": "no manifest"})

	code, _, stderr := runCLI("validate", directory)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "manifest.json not found") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestValidateFailsOnUnknownManifestField(t *testing.T) {
	files := validPackageFiles()
	files["manifest.json"] = strings.Replace(minimalManifest,
		`"schemaVersion": 1`, `"schemaVersion": 1, "unexpected": true`, 1)
	directory := writePackage(t, files)

	code, _, stderr := runCLI("validate", directory)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, `unknown field "unexpected"`) {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestValidateJSONReportsSuccessShape(t *testing.T) {
	directory := writePackage(t, validPackageFiles())

	code, stdout, stderr := runCLI("validate", "--json", directory)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	var result struct {
		Target  string   `json:"target"`
		OK      bool     `json:"ok"`
		ID      string   `json:"id"`
		Version string   `json:"version"`
		Kind    string   `json:"kind"`
		Errors  []string `json:"problems"`
	}
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("decode result %q: %v", stdout, err)
	}
	if !result.OK || result.ID != "com.example.hello" || result.Version != "1.0.0" || result.Kind != "ui" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if filepath.Clean(result.Target) != filepath.Clean(directory) {
		t.Fatalf("target=%q, want %q", result.Target, directory)
	}
	if len(result.Errors) != 0 {
		t.Fatalf("unexpected problems: %v", result.Errors)
	}
}

func TestValidateJSONReportsProblemsForInvalidPackage(t *testing.T) {
	files := validPackageFiles()
	files["manifest.json"] = strings.Replace(minimalManifest, `"version": "1.0.0"`, `"version": "1.0"`, 1)
	directory := writePackage(t, files)

	code, stdout, stderr := runCLI("validate", "--json", directory)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if stderr != "" {
		t.Fatalf("json mode should keep stderr empty, got %q", stderr)
	}
	var result struct {
		OK       bool     `json:"ok"`
		Problems []string `json:"problems"`
	}
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("decode result %q: %v", stdout, err)
	}
	if result.OK {
		t.Fatalf("ok should be false")
	}
	if len(result.Problems) == 0 || !strings.Contains(strings.Join(result.Problems, ";"), "SemVer") {
		t.Fatalf("unexpected problems: %v", result.Problems)
	}
}

func TestValidateAcceptsZipTarget(t *testing.T) {
	directory := writePackage(t, validPackageFiles())
	zipPath := filepath.Join(t.TempDir(), "ext.zip")
	if code, _, stderr := runCLI("pack", directory, "-o", zipPath); code != ExitOK {
		t.Fatalf("pack exit=%d stderr=%s", code, stderr)
	}

	code, stdout, stderr := runCLI("validate", zipPath)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "com.example.hello") {
		t.Fatalf("unexpected stdout: %q", stdout)
	}
}

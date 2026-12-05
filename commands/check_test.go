package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckPrintsManifestSummary(t *testing.T) {
	files := map[string]string{"manifest.json": workerManifest, "index.html": "<html></html>"}
	directory := writePackage(t, files)

	code, stdout, stderr := runCLI("check", directory)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	for _, want := range []string{
		"id:          com.example.worker",
		"version:     1.2.0",
		"ui.type:     bundled",
		"runtime:     python >=3.11",
		"process:     worker entry=main.py start=lazy args=1",
		"agent tools: 1",
		"handler=process",
		"agentTools",
		"network=1",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout missing %q:\n%s", want, stdout)
		}
	}
}

func TestCheckDefaultsToCurrentDirectory(t *testing.T) {
	directory := writePackage(t, validPackageFiles())
	t.Chdir(directory)

	code, stdout, stderr := runCLI("check")
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "com.example.hello@1.0.0") && !strings.Contains(stdout, "id:          com.example.hello") {
		t.Fatalf("unexpected stdout: %q", stdout)
	}
}

func TestCheckFailsWhenManifestIsMissing(t *testing.T) {
	directory := writePackage(t, map[string]string{"readme.txt": "no manifest"})

	code, _, stderr := runCLI("check", directory)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "manifest.json not found") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestCheckFailsOnUnknownManifestField(t *testing.T) {
	files := validPackageFiles()
	files["manifest.json"] = strings.Replace(minimalManifest,
		`"schemaVersion": 1`, `"schemaVersion": 1, "unexpected": true`, 1)
	directory := writePackage(t, files)

	code, _, stderr := runCLI("check", directory)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, `unknown field "unexpected"`) {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestCheckJSONIncludesManifest(t *testing.T) {
	directory := writePackage(t, validPackageFiles())

	code, stdout, stderr := runCLI("check", "--json", directory)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	var result struct {
		Target   string `json:"target"`
		OK       bool   `json:"ok"`
		ID       string `json:"id"`
		Version  string `json:"version"`
		Kind     string `json:"kind"`
		Manifest struct {
			ID string `json:"id"`
			UI struct {
				Type string `json:"type"`
			} `json:"ui"`
		} `json:"manifest"`
		Problems []string `json:"problems"`
	}
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("decode result %q: %v", stdout, err)
	}
	if !result.OK || result.ID != "com.example.hello" || result.Version != "1.0.0" || result.Kind != "ui" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.Manifest.ID != "com.example.hello" || result.Manifest.UI.Type != "bundled" {
		t.Fatalf("manifest missing from JSON: %+v", result.Manifest)
	}
	if filepath.Clean(result.Target) != filepath.Clean(directory) {
		t.Fatalf("target=%q, want %q", result.Target, directory)
	}
	if len(result.Problems) != 0 {
		t.Fatalf("unexpected problems: %v", result.Problems)
	}
}

func TestCheckJSONReportsProblemsForInvalidPackage(t *testing.T) {
	files := validPackageFiles()
	files["manifest.json"] = strings.Replace(minimalManifest, `"version": "1.0.0"`, `"version": "1.0"`, 1)
	directory := writePackage(t, files)

	code, stdout, stderr := runCLI("check", "--json", directory)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if stderr != "" {
		t.Fatalf("json mode should keep stderr empty, got %q", stderr)
	}
	var result struct {
		OK       bool     `json:"ok"`
		Problems []string `json:"problems"`
		Manifest any      `json:"manifest"`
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
	if result.Manifest != nil {
		t.Fatalf("invalid packages must not include a manifest")
	}
}

func TestCheckAcceptsZipTarget(t *testing.T) {
	directory := writePackage(t, validPackageFiles())
	zipPath := filepath.Join(t.TempDir(), "ext.zip")
	if code, _, stderr := runCLI("pack", directory, "-o", zipPath); code != ExitOK {
		t.Fatalf("pack exit=%d stderr=%s", code, stderr)
	}

	code, stdout, stderr := runCLI("check", zipPath)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "com.example.hello") {
		t.Fatalf("unexpected stdout: %q", stdout)
	}
}

func TestCheckQuietSuppressesSuccessOutput(t *testing.T) {
	directory := writePackage(t, validPackageFiles())

	code, stdout, stderr := runCLI("check", "--quiet", directory)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("unexpected stdout: %q", stdout)
	}
}

func TestCheckRejectsJSONAndQuietTogether(t *testing.T) {
	code, _, stderr := runCLI("check", "--json", "--quiet")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "mutually exclusive") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestCheckFailsForMissingTarget(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")

	code, stdout, stderr := runCLI("check", missing)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if stdout != "" {
		t.Fatalf("unexpected stdout: %q", stdout)
	}
	if !strings.Contains(stderr, "read target") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

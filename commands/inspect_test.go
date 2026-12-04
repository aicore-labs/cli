package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestInspectPrintsManifestSummary(t *testing.T) {
	files := map[string]string{"manifest.json": workerManifest, "index.html": "<html></html>"}
	directory := writePackage(t, files)

	code, stdout, stderr := runCLI("inspect", directory)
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

func TestInspectJSONReturnsNormalizedManifest(t *testing.T) {
	directory := writePackage(t, validPackageFiles())

	code, stdout, stderr := runCLI("inspect", "--json", directory)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	var item struct {
		ID string `json:"id"`
		UI struct {
			Type string `json:"type"`
		} `json:"ui"`
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal([]byte(stdout), &item); err != nil {
		t.Fatalf("decode manifest %q: %v", stdout, err)
	}
	if item.ID != "com.example.hello" || item.UI.Type != "bundled" || item.Kind != "ui" {
		t.Fatalf("unexpected manifest: %+v", item)
	}
	if !strings.Contains(stdout, `"defaultMode": "embedded"`) {
		t.Fatalf("defaults are not normalized:\n%s", stdout)
	}
}

func TestInspectFailsForMissingTarget(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")

	code, stdout, stderr := runCLI("inspect", missing)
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

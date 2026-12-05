package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aicore-labs/ext/install"
	"github.com/aicore-labs/ext/manifest"
)

const devHostManifest = `{
  "schemaVersion": 1,
  "kind": "ui",
  "id": "com.example.devhst",
  "name": "Dev host",
  "version": "1.0.0",
  "engines": {"agentStudio": ">=0.6.0"},
  "ui": {"type": "bundled", "load": "server", "entry": "ui/index.html", "protocol": 1},
  "permissions": {"storage": "host"}
}`

func TestEnsureDevURLAddsDefaultAndRestores(t *testing.T) {
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{"manifest.json": devHostManifest})

	devURL, cleanup, err := ensureDevURL(directory)
	if err != nil {
		t.Fatalf("ensureDevURL: %v", err)
	}
	if devURL != defaultDevURL {
		t.Fatalf("devURL=%q, want %q", devURL, defaultDevURL)
	}
	document, err := readJSONDocument(filepath.Join(directory, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	ui, _ := document["ui"].(map[string]any)
	if ui["devUrl"] != defaultDevURL {
		t.Fatalf("manifest devUrl=%v, want %q", ui["devUrl"], defaultDevURL)
	}

	cleanup()
	data, err := os.ReadFile(filepath.Join(directory, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	if string(data) != devHostManifest {
		t.Fatalf("manifest was not restored:\n%s", data)
	}
}

func TestEnsureDevURLCleanupKeepsExternalEdits(t *testing.T) {
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{"manifest.json": devHostManifest})
	if _, cleanup, err := ensureDevURL(directory); err != nil {
		t.Fatalf("ensureDevURL: %v", err)
	} else {
		path := filepath.Join(directory, "manifest.json")
		document, err := readJSONDocument(path)
		if err != nil {
			t.Fatalf("read manifest: %v", err)
		}
		document["description"] = "edited while dev was running"
		if err := writeJSONDocument(path, document); err != nil {
			t.Fatalf("write manifest: %v", err)
		}
		cleanup()

		document, err = readJSONDocument(path)
		if err != nil {
			t.Fatalf("read manifest: %v", err)
		}
		if document["description"] != "edited while dev was running" {
			t.Fatalf("external edit was lost: %v", document["description"])
		}
		ui, _ := document["ui"].(map[string]any)
		if _, ok := ui["devUrl"]; ok {
			t.Fatalf("devUrl was not removed after an external edit")
		}
	}
}

func TestEnsureDevURLKeepsExistingValue(t *testing.T) {
	manifest := strings.Replace(devHostManifest,
		`"ui": {"type": "bundled"`,
		`"ui": {"devUrl": "http://localhost:4000", "type": "bundled"`, 1)
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{"manifest.json": manifest})

	devURL, cleanup, err := ensureDevURL(directory)
	if err != nil {
		t.Fatalf("ensureDevURL: %v", err)
	}
	if devURL != "http://localhost:4000" {
		t.Fatalf("devURL=%q, want the manifest value", devURL)
	}
	cleanup()
	data, err := os.ReadFile(filepath.Join(directory, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	if string(data) != manifest {
		t.Fatalf("manifest changed for an existing devUrl:\n%s", data)
	}
}

func TestEnsureDevURLCleansStaleDefault(t *testing.T) {
	manifest := strings.Replace(devHostManifest,
		`"ui": {"type": "bundled"`,
		`"ui": {"devUrl": "`+defaultDevURL+`", "type": "bundled"`, 1)
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{"manifest.json": manifest})

	devURL, cleanup, err := ensureDevURL(directory)
	if err != nil {
		t.Fatalf("ensureDevURL: %v", err)
	}
	if devURL != defaultDevURL {
		t.Fatalf("devURL=%q, want %q", devURL, defaultDevURL)
	}
	cleanup()

	document, err := readJSONDocument(filepath.Join(directory, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	ui, _ := document["ui"].(map[string]any)
	if _, ok := ui["devUrl"]; ok {
		t.Fatalf("stale default devUrl was not removed")
	}
	if document["name"] != "Dev host" {
		t.Fatalf("other manifest fields changed: %v", document["name"])
	}
}

func TestEnsureDevUIRejectsPrebuiltOnlyPackage(t *testing.T) {
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{"manifest.json": devHostManifest})
	item, root, err := loadDevManifestForTest(t, directory)
	if err != nil {
		t.Fatalf("load manifest: %v", err)
	}
	err = ensureDevUI(root, item, os.Stderr)
	if err == nil || !strings.Contains(err.Error(), "no package.json") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDevHostRejectsRemoteUI(t *testing.T) {
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{
		"manifest.json": `{
  "schemaVersion": 1,
  "kind": "ui",
  "id": "com.example.remoteui",
  "name": "Remote UI",
  "version": "1.0.0",
  "engines": {"agentStudio": ">=0.6.0"},
  "ui": {"type": "remote", "url": "https://example.com/app/", "protocol": 1},
  "permissions": {"storage": "host"}
}`,
	})
	code, _, stderr := runCLI("dev", directory)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "bundled UI only") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestEnsureDevUIRejectsMissingDevScript(t *testing.T) {
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{
		"manifest.json":      devHostManifest,
		"package.json":       `{"scripts": {"build": "vite build"}}`,
		"node_modules/.keep": "",
	})
	item, root, err := loadDevManifestForTest(t, directory)
	if err != nil {
		t.Fatalf("load manifest: %v", err)
	}
	err = ensureDevUI(root, item, os.Stderr)
	if err == nil || !strings.Contains(err.Error(), "no dev script") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWaitForPortStopsOnContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	err := waitForPort(ctx, "127.0.0.1", "1", make(chan error), time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v, want context.Canceled", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("waitForPort ignored cancellation for %s", elapsed)
	}
}

func TestDevHostRejectsBridgeOnlyFlags(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"command", []string{"--command", "python main.py"}, "--command requires --once or --bridge"},
		{"pretty", []string{"--pretty"}, "--pretty requires --once or --bridge"},
		{"data-dir", []string{"--data-dir", ".aiext"}, "--data-dir requires --once or --bridge"},
		{"bridge-with-once", []string{"--bridge", "--once"}, "--bridge cannot be combined with --once or --list"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			args := append([]string{"dev", t.TempDir()}, test.args...)
			code, _, stderr := runCLI(args...)
			if code != ExitUsage {
				t.Fatalf("exit=%d, want %d", code, ExitUsage)
			}
			if !strings.Contains(stderr, test.want) {
				t.Fatalf("stderr=%q, want %q", stderr, test.want)
			}
		})
	}
}

func loadDevManifestForTest(t *testing.T, directory string) (manifest.Manifest, string, error) {
	t.Helper()
	return install.LoadManifest(directory)
}

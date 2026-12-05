package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aicore-labs/ext/manifest"
)

func testManifest(entry string) manifest.Manifest {
	return manifest.Manifest{
		Process: &manifest.Process{Entry: entry},
	}
}

func TestDevWatchPathsPrefersProcessDirectory(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"manifest.json":   "{}",
		"ui/index.html":   "<html></html>",
		"process/main.py": "print('x')",
		"other/keep.txt":  "x",
	})

	paths := devWatchPaths(root, testManifest("process/main.py"))
	joined := strings.Join(paths, "\n")
	if !strings.Contains(joined, filepath.Join(root, "manifest.json")) {
		t.Fatalf("manifest.json is not watched: %v", paths)
	}
	if !strings.Contains(joined, filepath.Join(root, "process")) {
		t.Fatalf("process directory is not watched: %v", paths)
	}
	if strings.Contains(joined, filepath.Join(root, "ui")) {
		t.Fatalf("ui directory must not be watched: %v", paths)
	}
}

func TestSnapshotDevSourcesIgnoresBuildOutput(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"process/main.py":              "print('x')",
		"process/dist/main.js":         "compiled",
		"process/tsconfig.tsbuildinfo": "{}",
	})

	states, err := snapshotDevSources([]string{filepath.Join(root, "process")})
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if _, ok := states[filepath.Join(root, "process", "main.py")]; !ok {
		t.Fatalf("source file missing from snapshot: %v", states)
	}
	for path := range states {
		if strings.Contains(path, "dist") || strings.HasSuffix(path, ".tsbuildinfo") {
			t.Fatalf("build output must be ignored: %s", path)
		}
	}
}

func TestWatchDevSourcesNotifiesOnProcessChange(t *testing.T) {
	previousInterval, previousDebounce := devWatchInterval, devWatchDebounce
	devWatchInterval, devWatchDebounce = 10*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() {
		devWatchInterval, devWatchDebounce = previousInterval, previousDebounce
	})

	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"manifest.json":   "{}",
		"process/main.py": "print('x')",
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changes := make(chan struct{}, 1)
	go watchDevSources(ctx, root, testManifest("process/main.py"), changes)
	time.Sleep(30 * time.Millisecond)

	if err := os.WriteFile(filepath.Join(root, "process", "main.py"), []byte("print('y')"), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	select {
	case <-changes:
	case <-time.After(2 * time.Second):
		t.Fatal("process change was not observed")
	}
}

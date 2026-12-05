package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/aicore-labs/ext/manifest"
)

// processBuildSpec is one resolved build command. A nil spec from
// resolveProcessBuild means there is nothing to build.
type processBuildSpec struct {
	name string
	args []string
	dir  string
}

// resolveProcessBuild infers how to build the extension process from
// runtime.kind and the scaffold's conventional layout:
//
//   - binary + go.mod + process/  -> go build
//   - node + package.json.build:process -> npm run build:process
//   - python / system            -> nothing to build
//
// Custom layouts use --build instead of baking a shell script into the project.
func resolveProcessBuild(root string, item manifest.Manifest) (*processBuildSpec, error) {
	if item.Process == nil || item.Runtime == nil {
		return nil, nil
	}
	switch item.Runtime.Kind {
	case manifest.RuntimeBinary:
		if !fileExists(filepath.Join(root, "go.mod")) || !dirExists(filepath.Join(root, "process")) {
			return nil, nil
		}
		entry := filepath.Join(root, filepath.FromSlash(expandPlatformEntry(item.Process.Entry)))
		if err := os.MkdirAll(filepath.Dir(entry), 0o755); err != nil {
			return nil, fmt.Errorf("create process output directory: %w", err)
		}
		return &processBuildSpec{
			name: "go",
			args: []string{"build", "-trimpath", "-o", entry, "./process"},
			dir:  root,
		}, nil
	case manifest.RuntimeNode:
		scripts, err := packageScripts(root)
		if err != nil || strings.TrimSpace(scripts["build:process"]) == "" {
			return nil, nil
		}
		if !dirExists(filepath.Join(root, "node_modules")) {
			return nil, errors.New("node_modules is missing; run npm install before aiext dev/pack")
		}
		return &processBuildSpec{name: "npm", args: []string{"run", "build:process"}, dir: root}, nil
	default:
		return nil, nil
	}
}

// buildProcess runs the inferred build, or the explicit --build override.
func buildProcess(label, root string, item manifest.Manifest, override string, stderr io.Writer) error {
	if override != "" {
		return runBuildCommand(label, override, processWorkingDirectory(item, root), stderr)
	}
	spec, err := resolveProcessBuild(root, item)
	if err != nil {
		return err
	}
	if spec == nil {
		return nil
	}
	return runProcessBuild(label, *spec, stderr)
}

// buildBundledUI rebuilds a bundled UI with the project's npm script.
func buildBundledUI(root string, item manifest.Manifest, stderr io.Writer) error {
	if item.UI.Type != manifest.UITypeBundled {
		return nil
	}
	scripts, err := packageScripts(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// No npm project: let strict package validation report ui.entry.
			return nil
		}
		return fmt.Errorf("read package.json for the UI build: %w", err)
	}
	script := ""
	switch {
	case strings.TrimSpace(scripts["build:ui"]) != "":
		script = "build:ui"
	case strings.TrimSpace(scripts["build"]) != "":
		script = "build"
	default:
		if fileExists(filepath.Join(root, filepath.FromSlash(item.UI.Entry))) {
			return nil
		}
		return errors.New("no UI build script in package.json; run npm run build before packing or use --no-build")
	}
	if !dirExists(filepath.Join(root, "node_modules")) {
		return errors.New("node_modules is missing; run npm install before packing or use --no-build")
	}
	npm, err := exec.LookPath("npm")
	if err != nil {
		return errors.New("npm was not found: building the UI needs Node.js and npm on PATH")
	}
	fmt.Fprintf(stderr, "pack: build UI: npm run %s\n", script)
	command := exec.Command(npm, "run", script)
	command.Dir = root
	command.Stdout = stderr
	command.Stderr = stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("npm run %s failed: %w", script, err)
	}
	return nil
}

func packageScripts(root string) (map[string]string, error) {
	document, err := readJSONDocument(filepath.Join(root, "package.json"))
	if err != nil {
		return nil, err
	}
	raw, _ := document["scripts"].(map[string]any)
	scripts := make(map[string]string, len(raw))
	for name, value := range raw {
		if text, ok := value.(string); ok {
			scripts[name] = text
		}
	}
	return scripts, nil
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// runProcessBuild keeps build output on stderr: dev's stdout is JSONL.
func runProcessBuild(label string, spec processBuildSpec, stderr io.Writer) error {
	path, err := exec.LookPath(spec.name)
	if err != nil {
		return fmt.Errorf("%s was not found: install it or pass --build <command>", spec.name)
	}
	fmt.Fprintf(stderr, "%s: build process: %s %s\n", label, spec.name, strings.Join(spec.args, " "))
	command := exec.Command(path, spec.args...)
	command.Dir = spec.dir
	command.Stdout = stderr
	command.Stderr = stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("build process failed: %w", err)
	}
	return nil
}

// runBuildCommand runs an explicit --build command line. stdout is sent to
// stderr so JSONL output stays clean.
func runBuildCommand(label, raw, directory string, stderr io.Writer) error {
	parts, err := splitCommandLine(raw)
	if err != nil {
		return err
	}
	if len(parts) == 0 {
		return errors.New("--build is empty")
	}
	fmt.Fprintf(stderr, "%s: build: %s\n", label, raw)
	command := exec.Command(parts[0], parts[1:]...)
	command.Dir = directory
	command.Env = os.Environ()
	command.Stdout = stderr
	command.Stderr = stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("build %q: %w", raw, err)
	}
	return nil
}

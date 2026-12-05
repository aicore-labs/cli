package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func fakeVenvInterpreter(t *testing.T, root string) string {
	t.Helper()
	relative := filepath.Join("bin", "python")
	if runtime.GOOS == "windows" {
		relative = filepath.Join("Scripts", "python.exe")
	}
	path := filepath.Join(root, pythonVenvDirName, relative)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create venv dir: %v", err)
	}
	if err := os.WriteFile(path, []byte("fake"), 0o755); err != nil {
		t.Fatalf("write interpreter: %v", err)
	}
	return path
}

func TestPythonVenvInterpreterAndEnvironment(t *testing.T) {
	root := t.TempDir()
	interpreter := fakeVenvInterpreter(t, root)

	got, ok := pythonVenvInterpreter(root)
	if !ok || got != interpreter {
		t.Fatalf("pythonVenvInterpreter = %q, %v; want %q", got, ok, interpreter)
	}
	venvDir, ok := pythonVenvDir(root)
	if !ok || venvDir != filepath.Join(root, pythonVenvDirName) {
		t.Fatalf("pythonVenvDir = %q, %v", venvDir, ok)
	}
	joined := strings.Join(pythonVenvVars(venvDir), "\n")
	if !strings.Contains(joined, "VIRTUAL_ENV="+venvDir) {
		t.Fatalf("missing VIRTUAL_ENV: %v", joined)
	}
	if !strings.Contains(joined, "PATH="+pythonVenvBinDir(venvDir)) {
		t.Fatalf("missing PATH prefix: %v", joined)
	}
}

func TestPythonRequirementsDigestIgnoresComments(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, pythonRequirements)
	if err := os.WriteFile(path, []byte("# comment\n\n"), 0o644); err != nil {
		t.Fatalf("write requirements: %v", err)
	}
	digest, err := pythonRequirementsDigest(path)
	if err != nil || digest != "" {
		t.Fatalf("digest = %q, %v; want empty", digest, err)
	}
	if err := os.WriteFile(path, []byte("# comment\naicore-py-sdk>=0.1.0\n"), 0o644); err != nil {
		t.Fatalf("write requirements: %v", err)
	}
	first, err := pythonRequirementsDigest(path)
	if err != nil || first == "" {
		t.Fatalf("digest = %q, %v; want non-empty", first, err)
	}
	if err := os.WriteFile(path, []byte("# comment\naiohttp>=3\n"), 0o644); err != nil {
		t.Fatalf("write requirements: %v", err)
	}
	second, err := pythonRequirementsDigest(path)
	if err != nil || second == first {
		t.Fatalf("digest did not change: %q -> %q (%v)", first, second, err)
	}
}

func TestEnsurePythonVenvCreatesAndInstalls(t *testing.T) {
	root := t.TempDir()
	sdkRoot := t.TempDir()
	if err := os.Mkdir(filepath.Join(sdkRoot, "py-sdk"), 0o755); err != nil {
		t.Fatalf("create sdk dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, pythonRequirements), []byte("aicore-py-sdk>=0.1.0\n"), 0o644); err != nil {
		t.Fatalf("write requirements: %v", err)
	}

	previousRun := pythonRunCommandFunc
	previousOutput := pythonOutputCommandFunc
	previousBase := pythonBaseFunc
	t.Cleanup(func() {
		pythonRunCommandFunc = previousRun
		pythonOutputCommandFunc = previousOutput
		pythonBaseFunc = previousBase
	})

	var commands []string
	pythonBaseFunc = func(string) (string, error) { return "python-fake", nil }
	pythonRunCommandFunc = func(_ context.Context, path string, args []string, _ string, _ []string, _ io.Writer) error {
		commands = append(commands, path+" "+strings.Join(args, " "))
		if len(args) >= 3 && args[0] == "-m" && args[1] == "venv" {
			fakeVenvInterpreter(t, root)
		}
		return nil
	}
	pythonOutputCommandFunc = func(_ context.Context, _ string, args []string, _ string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "sysconfig") {
			return []byte(filepath.Join(root, "site-packages") + "\n"), nil
		}
		return []byte("3.12.1\n"), nil
	}

	options := pythonEnvOptions{
		root:       root,
		sdkSource:  sdkSourceLocal,
		sdkRoot:    sdkRoot,
		constraint: ">=3.10",
	}
	if err := ensurePythonVenv(context.Background(), options); err != nil {
		t.Fatalf("ensurePythonVenv: %v", err)
	}
	joined := strings.Join(commands, "\n")
	for _, fragment := range []string{"-m venv", "pip install", "-e", filepath.Join(sdkRoot, "py-sdk"), "-r", pythonRequirements} {
		if !strings.Contains(joined, fragment) {
			t.Fatalf("commands missing %q:\n%s", fragment, joined)
		}
	}
	marker, ok := readPythonEnvMarker(filepath.Join(root, pythonVenvDirName, pythonEnvMarkerName))
	if !ok || marker.SDKSource != sdkSourceLocal || marker.Requirements == "" {
		t.Fatalf("unexpected marker: %+v, %v", marker, ok)
	}

	before := len(commands)
	if err := ensurePythonVenv(context.Background(), options); err != nil {
		t.Fatalf("second ensurePythonVenv: %v", err)
	}
	if len(commands) != before {
		t.Fatalf("marker should skip reinstalling, got %d new commands", len(commands)-before)
	}
}

func TestEnsurePythonVenvFallsBackToPth(t *testing.T) {
	root := t.TempDir()
	sdkRoot := t.TempDir()
	if err := os.Mkdir(filepath.Join(sdkRoot, "py-sdk"), 0o755); err != nil {
		t.Fatalf("create sdk dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, pythonRequirements), []byte("# no deps\n"), 0o644); err != nil {
		t.Fatalf("write requirements: %v", err)
	}
	sitePackages := t.TempDir()

	previousRun := pythonRunCommandFunc
	previousOutput := pythonOutputCommandFunc
	previousBase := pythonBaseFunc
	t.Cleanup(func() {
		pythonRunCommandFunc = previousRun
		pythonOutputCommandFunc = previousOutput
		pythonBaseFunc = previousBase
	})
	pythonBaseFunc = func(string) (string, error) { return "python-fake", nil }
	pythonRunCommandFunc = func(_ context.Context, _ string, args []string, _ string, _ []string, _ io.Writer) error {
		if len(args) >= 3 && args[0] == "-m" && args[1] == "venv" {
			fakeVenvInterpreter(t, root)
			return nil
		}
		return io.ErrUnexpectedEOF
	}
	pythonOutputCommandFunc = func(_ context.Context, _ string, args []string, _ string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "sysconfig") {
			return []byte(sitePackages + "\n"), nil
		}
		return []byte("3.12.1\n"), nil
	}

	if err := ensurePythonVenv(context.Background(), pythonEnvOptions{
		root:      root,
		sdkSource: sdkSourceLocal,
		sdkRoot:   sdkRoot,
	}); err != nil {
		t.Fatalf("ensurePythonVenv: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(sitePackages, pythonLocalPthName))
	if err != nil {
		t.Fatalf("read pth: %v", err)
	}
	if !strings.Contains(string(data), filepath.Join(sdkRoot, "py-sdk")) {
		t.Fatalf("pth = %q", data)
	}
}

func TestEnsurePythonVenvSwitchesSource(t *testing.T) {
	root := t.TempDir()
	sdkRoot := t.TempDir()
	if err := os.Mkdir(filepath.Join(sdkRoot, "py-sdk"), 0o755); err != nil {
		t.Fatalf("create sdk dir: %v", err)
	}
	requirementsPath := filepath.Join(root, pythonRequirements)
	if err := os.WriteFile(requirementsPath, []byte("# no deps\n"), 0o644); err != nil {
		t.Fatalf("write requirements: %v", err)
	}

	previousRun := pythonRunCommandFunc
	previousOutput := pythonOutputCommandFunc
	previousBase := pythonBaseFunc
	t.Cleanup(func() {
		pythonRunCommandFunc = previousRun
		pythonOutputCommandFunc = previousOutput
		pythonBaseFunc = previousBase
	})
	pythonBaseFunc = func(string) (string, error) { return "python-fake", nil }
	var commands []string
	pythonRunCommandFunc = func(_ context.Context, _ string, args []string, _ string, _ []string, _ io.Writer) error {
		commands = append(commands, strings.Join(args, " "))
		if len(args) >= 3 && args[0] == "-m" && args[1] == "venv" {
			fakeVenvInterpreter(t, root)
		}
		return nil
	}
	pythonOutputCommandFunc = func(context.Context, string, []string, string) ([]byte, error) {
		return []byte("3.12.1\n"), nil
	}

	if err := ensurePythonVenv(context.Background(), pythonEnvOptions{
		root:      root,
		sdkSource: sdkSourceLocal,
		sdkRoot:   sdkRoot,
	}); err != nil {
		t.Fatalf("local ensure: %v", err)
	}
	if err := os.WriteFile(requirementsPath, []byte("aicore-py-sdk @ https://example.invalid/sdk.whl\n"), 0o644); err != nil {
		t.Fatalf("rewrite requirements: %v", err)
	}
	commands = nil
	if err := ensurePythonVenv(context.Background(), pythonEnvOptions{
		root:      root,
		sdkSource: sdkSourceGitHub,
	}); err != nil {
		t.Fatalf("github ensure: %v", err)
	}
	joined := strings.Join(commands, "\n")
	if !strings.Contains(joined, "pip uninstall --yes aicore-py-sdk") {
		t.Fatalf("source switch did not uninstall the old SDK:\n%s", joined)
	}
	if !strings.Contains(joined, "pip install --disable-pip-version-check --no-input -r") {
		t.Fatalf("source switch did not install requirements:\n%s", joined)
	}
}

func TestEnsurePythonVenvRejectsWrongVersion(t *testing.T) {
	root := t.TempDir()
	previousOutput := pythonOutputCommandFunc
	previousBase := pythonBaseFunc
	t.Cleanup(func() {
		pythonOutputCommandFunc = previousOutput
		pythonBaseFunc = previousBase
	})
	pythonBaseFunc = func(string) (string, error) { return "python-fake", nil }
	pythonOutputCommandFunc = func(context.Context, string, []string, string) ([]byte, error) {
		return []byte("3.9.5\n"), nil
	}

	err := ensurePythonVenv(context.Background(), pythonEnvOptions{
		root:       root,
		sdkSource:  sdkSourceRegistry,
		constraint: ">=3.10",
	})
	if err == nil || !strings.Contains(err.Error(), "does not satisfy") {
		t.Fatalf("err = %v, want version mismatch", err)
	}
}

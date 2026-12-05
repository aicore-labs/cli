package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/aicore-labs/ext/manifest"
)

const pythonProcessManifest = `{
  "schemaVersion": 1,
  "kind": "ui",
  "id": "com.example.echo",
  "name": "Echo",
  "version": "1.0.0",
  "engines": {"agentStudio": ">=0.6.0"},
  "runtime": {"kind": "python", "constraint": ">=3.10"},
  "ui": {"type": "bundled", "load": "server", "entry": "ui/index.html", "protocol": 1},
  "process": {
    "mode": "worker",
    "entry": "main.py",
    "bridge": {"methods": {"echo": {"timeoutMs": 5000}, "hang": {"timeoutMs": 5000}}}
  },
  "permissions": {"storage": "host"}
}`

const pythonProcessMain = `from aicore_py_sdk import serve


@serve.handler("echo")
def echo(ctx, params):
    return params


@serve.handler("hang")
def hang(ctx, params):
    import time
    time.sleep(30)
    return {}


if __name__ == "__main__":
    serve.run()
`

// requirePython 跳过没有可用解释器的环境；首个候选与 dev 的解析顺序一致。
func requirePython(t *testing.T) {
	t.Helper()
	for _, name := range []string{"python", "py"} {
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		if err := exec.Command(path, "-c", "pass").Run(); err != nil {
			t.Skipf("%s at %s is not runnable (%v); skipping process dev tests", name, path, err)
		}
		return
	}
	t.Skip("no python interpreter on PATH; skipping process dev tests")
}

// writePythonProcess 生成一个可直接 dev 的最小编译进程包，并让 SDK 通过 PYTHONPATH 可见。
func writePythonProcess(t *testing.T) string {
	t.Helper()
	requirePython(t)
	layout, err := resolveSDKLayout("")
	if err != nil {
		t.Skipf("SDK checkout not found; clone py-sdk into sdks/ to run dev process tests: %v", err)
	}
	pythonDir := layout.pythonDir()
	path := pythonDir
	if existing := os.Getenv("PYTHONPATH"); existing != "" {
		path = pythonDir + string(os.PathListSeparator) + existing
	}
	t.Setenv("PYTHONPATH", path)

	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{
		"manifest.json": pythonProcessManifest,
		"main.py":       pythonProcessMain,
	})
	return directory
}

func TestDevEchoPrintsResult(t *testing.T) {
	directory := writePythonProcess(t)
	code, stdout, stderr := runCLI("dev", directory, "--once", "--method", "echo", "--params", `{"value":"hi"}`)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	if !strings.Contains(stdout, `"result"`) || !strings.Contains(stdout, `"value":"hi"`) {
		t.Fatalf("stdout should contain the echo result: %q", stdout)
	}
}

func TestResolveProcessCommandPrefersProjectVenv(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.py"), []byte("print()"), 0o644); err != nil {
		t.Fatalf("write entry: %v", err)
	}
	interpreter := fakeVenvInterpreter(t, root)
	item := manifest.Manifest{
		Runtime: &manifest.Runtime{Kind: manifest.RuntimePython, Constraint: ">=3.10"},
		Process: &manifest.Process{Entry: "main.py"},
	}

	spec, err := resolveProcessCommand(item, root, "")
	if err != nil {
		t.Fatalf("resolveProcessCommand: %v", err)
	}
	if spec.path != interpreter {
		t.Fatalf("path = %q, want %q", spec.path, interpreter)
	}

	environment := strings.Join(processEnvironment(item, root, t.TempDir()), "\n")
	if !strings.Contains(environment, "VIRTUAL_ENV="+filepath.Join(root, pythonVenvDirName)) {
		t.Fatalf("missing VIRTUAL_ENV in %s", environment)
	}
}

func TestDevPrettyPrintsIndentedFrames(t *testing.T) {
	directory := writePythonProcess(t)
	code, stdout, stderr := runCLI("dev", directory, "--once", "--method", "echo", "--pretty")
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	if !strings.Contains(stdout, "\n  \"id\"") && !strings.Contains(stdout, "\n  \"jsonrpc\"") {
		t.Fatalf("--pretty should indent frames: %q", stdout)
	}
}

func TestDevListPrintsBridgeMethods(t *testing.T) {
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{
		"manifest.json": pythonProcessManifest,
		"ui/index.html": "<html></html>",
		"main.py":       "print('x')\n",
	})

	code, stdout, stderr := runCLI("dev", directory, "--list")
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	for _, want := range []string{"bridge methods:", "echo (timeout 5000ms)", "hang (timeout 5000ms)"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout missing %q: %q", want, stdout)
		}
	}
}

func TestDevListDefaultsToCurrentDirectory(t *testing.T) {
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{
		"manifest.json": pythonProcessManifest,
		"ui/index.html": "<html></html>",
		"main.py":       "print('x')\n",
	})
	t.Chdir(directory)

	code, stdout, stderr := runCLI("dev", "--list")
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "echo") {
		t.Fatalf("unexpected stdout: %q", stdout)
	}
}

func TestDevParamsFile(t *testing.T) {
	directory := writePythonProcess(t)
	params := filepath.Join(t.TempDir(), "params.json")
	if err := os.WriteFile(params, []byte(`{"value":"from-file"}`), 0o644); err != nil {
		t.Fatalf("write params: %v", err)
	}
	code, stdout, stderr := runCLI("dev", directory, "--once", "--method", "echo", "--params-file", params)
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d (stderr: %s)", code, ExitOK, stderr)
	}
	if !strings.Contains(stdout, `"value":"from-file"`) {
		t.Fatalf("stdout should contain the params result: %q", stdout)
	}
}

func TestDevRejectsConflictingParamsFlags(t *testing.T) {
	directory := t.TempDir()
	code, _, stderr := runCLI("dev", directory, "--once", "--method", "echo",
		"--params", `{"a":1}`, "--params-file", "params.json")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "mutually exclusive") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestDevRejectsListWithMethod(t *testing.T) {
	directory := t.TempDir()
	code, _, stderr := runCLI("dev", directory, "--list", "--method", "echo")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "cannot be combined") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestDevRejectsMethodWithoutOnce(t *testing.T) {
	code, _, stderr := runCLI("dev", t.TempDir(), "--method", "echo")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "--method requires --once") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestDevUnknownMethodExitsOne(t *testing.T) {
	directory := writePythonProcess(t)
	code, stdout, stderr := runCLI("dev", directory, "--once", "--method", "missing")
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stdout, "-32601") {
		t.Fatalf("stdout should carry the -32601 frame: %q", stdout)
	}
	if !strings.Contains(stderr, "missing failed with -32601") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestDevTimeoutExitsOne(t *testing.T) {
	directory := writePythonProcess(t)
	start := time.Now()
	code, _, stderr := runCLI("dev", directory, "--once", "--method", "hang", "--timeout", "400ms")
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "timed out") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
	if elapsed := time.Since(start); elapsed > 20*time.Second {
		t.Fatalf("timeout took %s, process tree was probably not killed", elapsed)
	}
}

func TestDevRequiresProcessSection(t *testing.T) {
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{
		"manifest.json": `{
  "schemaVersion": 1,
  "kind": "ui",
  "id": "com.example.noprocess",
  "name": "No process",
  "version": "1.0.0",
  "engines": {"agentStudio": ">=0.6.0"},
  "ui": {"type": "remote", "url": "https://example.com/app/", "protocol": 1},
  "permissions": {"storage": "host"}
}`,
	})
	code, _, stderr := runCLI("dev", directory, "--once", "--method", "echo")
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "no process section") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestDevRejectsInvalidParamsJSON(t *testing.T) {
	code, _, stderr := runCLI("dev", t.TempDir(), "--once", "--method", "echo", "--params", "{not json}")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "--params must be valid JSON") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestDevRejectsMissingBinary(t *testing.T) {
	directory := t.TempDir()
	writeFiles(t, directory, map[string]string{
		"manifest.json": `{
  "schemaVersion": 1,
  "kind": "ui",
  "id": "com.example.binary",
  "name": "Binary",
  "version": "1.0.0",
  "engines": {"agentStudio": ">=0.6.0"},
  "platforms": ["windows/amd64"],
  "runtime": {"kind": "binary"},
  "ui": {"type": "bundled", "load": "server", "entry": "ui/index.html", "protocol": 1},
  "process": {"mode": "worker", "entry": "bin/${os}/${arch}/extension${exe}"},
  "permissions": {"storage": "host"}
}`,
		"ui/index.html": "<html></html>",
	})
	code, _, stderr := runCLI("dev", directory, "--once", "--method", "echo")
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "build it first") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestExpandPlatformEntryTreatsExeAsSuffix(t *testing.T) {
	got := expandPlatformEntry("bin/${os}/${arch}/extension${exe}")
	want := "bin/" + runtime.GOOS + "/" + runtime.GOARCH + "/extension"
	if runtime.GOOS == "windows" {
		want += ".exe"
	}
	if got != want {
		t.Fatalf("expandPlatformEntry = %q, want %q", got, want)
	}
	if strings.Contains(got, "${") {
		t.Fatalf("placeholder left in %q", got)
	}
}

func TestSplitCommandLineHandlesQuotes(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		want    []string
		wantErr bool
	}{
		{"plain", "python main.py", []string{"python", "main.py"}, false},
		{"quoted path", `"C:\Program Files\python.exe" main.py`, []string{`C:\Program Files\python.exe`, "main.py"}, false},
		{"empty quoted", `"" trailing`, []string{"", "trailing"}, false},
		{"unterminated", `python "main.py`, nil, true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := splitCommandLine(testCase.input)
			if testCase.wantErr {
				if err == nil {
					t.Fatalf("splitCommandLine(%q) = %v, want error", testCase.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("splitCommandLine(%q): %v", testCase.input, err)
			}
			if len(got) != len(testCase.want) {
				t.Fatalf("splitCommandLine(%q) = %v, want %v", testCase.input, got, testCase.want)
			}
			for index := range got {
				if got[index] != testCase.want[index] {
					t.Fatalf("splitCommandLine(%q) = %v, want %v", testCase.input, got, testCase.want)
				}
			}
		})
	}
}

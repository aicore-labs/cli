package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunRejectsUnknownCommand(t *testing.T) {
	code, stdout, stderr := runCLI("publish")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if stdout != "" {
		t.Fatalf("unexpected stdout: %q", stdout)
	}
	if !strings.Contains(stderr, `unknown command "publish"`) {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestRunWithoutArgumentsPrintsUsage(t *testing.T) {
	code, _, stderr := runCLI()
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "aiext") || !strings.Contains(stderr, "check") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestRunHelpWritesUsageToStdout(t *testing.T) {
	code, stdout, stderr := runCLI("--help")
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d, stderr=%s", code, ExitOK, stderr)
	}
	if !strings.Contains(stdout, "check") || !strings.Contains(stdout, "退出码") {
		t.Fatalf("unexpected stdout: %q", stdout)
	}
}

func TestHelpCommandWritesCommandFlags(t *testing.T) {
	code, stdout, stderr := runCLI("help", "pack")
	if code != ExitOK {
		t.Fatalf("exit=%d, want %d, stderr=%s", code, ExitOK, stderr)
	}
	for _, want := range []string{"usage: aiext pack", "options:", "--sign"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout missing %q: %s", want, stdout)
		}
	}
}

func TestHelpCommandRejectsUnknownCommand(t *testing.T) {
	code, _, stderr := runCLI("help", "publish")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, `unknown command "publish"`) {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestPackUsesDefaultOutput(t *testing.T) {
	directory := writePackage(t, validPackageFiles())

	code, stdout, stderr := runCLI("pack", directory)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	out := filepath.Join(directory, "dist", "com.example.hello-1.0.0.zip")
	if !strings.Contains(stdout, out) {
		t.Fatalf("stdout does not mention %s: %q", out, stdout)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("default output was not written: %v", err)
	}
	if _, ok := zipEntries(t, out)["dist/"+filepath.Base(out)]; ok {
		t.Fatalf("the default output must not pack itself")
	}
}

func TestPackDefaultsToCurrentDirectory(t *testing.T) {
	directory := writePackage(t, validPackageFiles())
	t.Chdir(directory)

	code, _, stderr := runCLI("pack")
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	out := filepath.Join(directory, "dist", "com.example.hello-1.0.0.zip")
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("default output was not written: %v", err)
	}
}

func TestPackSignRequiresKeyAndPublisher(t *testing.T) {
	t.Setenv("AIEXT_KEY", "")
	t.Setenv("AIEXT_PUBLISHER", "")
	directory := writePackage(t, validPackageFiles())
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, _, stderr := runCLI("pack", directory, "-o", out, "--sign")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "signing credentials are missing") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestPackRejectsUnknownFlag(t *testing.T) {
	directory := writePackage(t, validPackageFiles())

	code, _, stderr := runCLI("pack", directory, "-o", filepath.Join(t.TempDir(), "e.zip"), "--compress")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "flag provided but not defined") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestCheckAcceptsAtMostOneTarget(t *testing.T) {
	code, _, stderr := runCLI("check", "a", "b")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "at most one") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestSignRequiresCredentials(t *testing.T) {
	t.Setenv("AIEXT_KEY", "")
	t.Setenv("AIEXT_PUBLISHER", "")
	directory := writePackage(t, validPackageFiles())

	code, _, stderr := runCLI("sign", directory)
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "signing credentials are missing") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestKeygenUsesDefaultOutput(t *testing.T) {
	t.Chdir(t.TempDir())
	code, stdout, stderr := runCLI("keygen")
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	keyPath := filepath.Join("keys", "ed25519.pem")
	if _, err := os.Stat(keyPath); err != nil {
		t.Fatalf("default key was not written: %v", err)
	}
	if !strings.Contains(stdout, keyPath) {
		t.Fatalf("stdout does not mention %s: %q", keyPath, stdout)
	}
}

func TestVersionCommand(t *testing.T) {
	code, stdout, stderr := runCLI("version")
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "aiext ") || !strings.Contains(stdout, "go ") {
		t.Fatalf("unexpected stdout: %q", stdout)
	}

	code, stdout, stderr = runCLI("version", "--json")
	if code != ExitOK {
		t.Fatalf("version --json exit=%d stderr=%s", code, stderr)
	}
	var info struct {
		Version string `json:"version"`
		OS      string `json:"os"`
		Arch    string `json:"arch"`
	}
	if err := json.Unmarshal([]byte(stdout), &info); err != nil {
		t.Fatalf("decode version %q: %v", stdout, err)
	}
	if info.Version == "" || info.OS == "" || info.Arch == "" {
		t.Fatalf("unexpected version info: %+v", info)
	}
}

func TestRootVersionFlag(t *testing.T) {
	code, stdout, stderr := runCLI("--version")
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "aiext ") {
		t.Fatalf("unexpected stdout: %q", stdout)
	}
}

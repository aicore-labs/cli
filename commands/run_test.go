package cli

import (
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
	if !strings.Contains(stderr, "agentstudio-ext") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestRunHelpWritesUsageToStdout(t *testing.T) {
	code, stdout, stderr := runCLI("--help")
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "validate") || !strings.Contains(stdout, "退出码") {
		t.Fatalf("unexpected stdout: %q", stdout)
	}
}

func TestPackRequiresOutputFlag(t *testing.T) {
	directory := writePackage(t, validPackageFiles())

	code, _, stderr := runCLI("pack", directory)
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "-o <zip> is required") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestPackSignRequiresKeyAndPublisher(t *testing.T) {
	directory := writePackage(t, validPackageFiles())
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, _, stderr := runCLI("pack", directory, "-o", out, "--sign")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "--sign requires") {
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

func TestValidateRequiresExactlyOneTarget(t *testing.T) {
	code, _, stderr := runCLI("validate")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "requires exactly one") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}

	directory := writePackage(t, validPackageFiles())
	code, _, stderr = runCLI("validate", directory, directory)
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "requires exactly one") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestSignRequiresCredentials(t *testing.T) {
	directory := writePackage(t, validPackageFiles())

	code, _, stderr := runCLI("sign", directory)
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "--key <pem> is required") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestKeygenRequiresOutputFlag(t *testing.T) {
	code, _, stderr := runCLI("keygen")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "--out <file> is required") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

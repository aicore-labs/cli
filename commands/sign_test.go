package cli

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/aicore-labs/ext/bundle"
	"github.com/aicore-labs/ext/install"
	"github.com/aicore-labs/ext/signature"
)

func TestSignInitKeyWritesParseablePKCS8Key(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "signing.pem")

	code, stdout, stderr := runCLI("sign", "--init-key", "--out", keyPath)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}

	data, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("read key: %v", err)
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "PRIVATE KEY" {
		t.Fatalf("unexpected PEM block: %+v", block)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		t.Fatalf("parse PKCS8: %v", err)
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		t.Fatalf("unexpected key type %T", parsed)
	}
	publicKey := key.Public().(ed25519.PublicKey)
	if !strings.Contains(stdout, base64.StdEncoding.EncodeToString(publicKey)) {
		t.Fatalf("public key missing from stdout: %q", stdout)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(keyPath)
		if err != nil {
			t.Fatalf("stat key: %v", err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("mode=%o, want 600", mode)
		}
	}
}

func TestSignInitKeyRefusesToOverwriteExistingKey(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "signing.pem")
	if err := os.WriteFile(keyPath, []byte("existing"), 0o600); err != nil {
		t.Fatalf("seed key file: %v", err)
	}

	code, _, stderr := runCLI("sign", "--init-key", "--out", keyPath)
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "already exists") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
	content, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("read key: %v", err)
	}
	if string(content) != "existing" {
		t.Fatalf("existing key was modified: %q", string(content))
	}
}

func TestSignInitKeyRejectsTargetAndSigningFlags(t *testing.T) {
	code, _, stderr := runCLI("sign", "--init-key", t.TempDir())
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "--init-key accepts no target") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}

	code, _, stderr = runCLI("sign", "--init-key", "--publisher", "acme")
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "cannot be combined") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestSignOutRequiresInitKey(t *testing.T) {
	code, _, stderr := runCLI("sign", t.TempDir(), "--out", filepath.Join(t.TempDir(), "key.pem"))
	if code != ExitUsage {
		t.Fatalf("exit=%d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "--out requires --init-key") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

func TestSignWritesVerifiableSignature(t *testing.T) {
	directory := writePackage(t, validPackageFiles())
	keyPath, publicKey := writePrivateKeyFile(t)

	code, stdout, stderr := runCLI("sign", directory, "--key", keyPath, "--publisher", "acme", "--key-id", "k1")
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if !strings.Contains(stdout, "com.example.hello@1.0.0") {
		t.Fatalf("unexpected stdout: %q", stdout)
	}

	keys := map[string]string{"acme/k1": base64.StdEncoding.EncodeToString(publicKey)}
	if err := signature.Verify(directory, keys); err != nil {
		t.Fatalf("verify signed package: %v", err)
	}
}

func TestVerifyFailsWhenPackageIsTampered(t *testing.T) {
	directory := writePackage(t, validPackageFiles())
	keyPath, publicKey := writePrivateKeyFile(t)
	if code, _, stderr := runCLI("sign", directory, "--key", keyPath, "--publisher", "acme"); code != ExitOK {
		t.Fatalf("sign exit=%d stderr=%s", code, stderr)
	}

	if err := os.WriteFile(filepath.Join(directory, "ui", "index.html"), []byte("<html>changed</html>"), 0o644); err != nil {
		t.Fatalf("tamper entry: %v", err)
	}
	keys := map[string]string{"acme": base64.StdEncoding.EncodeToString(publicKey)}
	if err := signature.Verify(directory, keys); !errors.Is(err, signature.ErrDigest) {
		t.Fatalf("want ErrDigest, got %v", err)
	}
}

func TestVerifyRejectsUntrustedPublisher(t *testing.T) {
	directory := writePackage(t, validPackageFiles())
	keyPath, publicKey := writePrivateKeyFile(t)
	if code, _, stderr := runCLI("sign", directory, "--key", keyPath, "--publisher", "acme"); code != ExitOK {
		t.Fatalf("sign exit=%d stderr=%s", code, stderr)
	}

	keys := map[string]string{"other-publisher": base64.StdEncoding.EncodeToString(publicKey)}
	if err := signature.Verify(directory, keys); !errors.Is(err, signature.ErrUntrusted) {
		t.Fatalf("want ErrUntrusted, got %v", err)
	}
}

func TestSignRebuildsZipWithVerifiableSignature(t *testing.T) {
	source := writePackage(t, validPackageFiles())
	zipPath := filepath.Join(t.TempDir(), "ext.zip")
	if code, _, stderr := runCLI("pack", source, "-o", zipPath); code != ExitOK {
		t.Fatalf("pack exit=%d stderr=%s", code, stderr)
	}
	keyPath, publicKey := writePrivateKeyFile(t)

	code, _, stderr := runCLI("sign", zipPath, "--key", keyPath, "--publisher", "acme", "--key-id", "k1")
	if code != ExitOK {
		t.Fatalf("sign exit=%d stderr=%s", code, stderr)
	}
	if _, err := install.Inspect(zipPath); err != nil {
		t.Fatalf("signed zip is not installable: %v", err)
	}

	staging := t.TempDir()
	if err := bundle.ExtractZip(zipPath, staging); err != nil {
		t.Fatalf("extract signed zip: %v", err)
	}
	_, root, err := install.LoadManifest(staging)
	if err != nil {
		t.Fatalf("load manifest: %v", err)
	}
	keys := map[string]string{"acme/k1": base64.StdEncoding.EncodeToString(publicKey)}
	if err := signature.Verify(root, keys); err != nil {
		t.Fatalf("verify rebuilt zip: %v", err)
	}
}

func TestPackSignsPackageInsideArchive(t *testing.T) {
	source := writePackage(t, validPackageFiles())
	keyPath, publicKey := writePrivateKeyFile(t)
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, _, stderr := runCLI("pack", source, "-o", out,
		"--sign", "--key", keyPath, "--publisher", "acme", "--key-id", "k1")
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if _, ok := zipEntries(t, out)[signature.FileName]; !ok {
		t.Fatalf("signature file missing from archive")
	}
	if _, err := os.Stat(filepath.Join(source, signature.FileName)); !os.IsNotExist(err) {
		t.Fatalf("source directory must stay unsigned, stat err=%v", err)
	}

	staging := t.TempDir()
	if err := bundle.ExtractZip(out, staging); err != nil {
		t.Fatalf("extract signed zip: %v", err)
	}
	_, root, err := install.LoadManifest(staging)
	if err != nil {
		t.Fatalf("load manifest: %v", err)
	}
	keys := map[string]string{"acme": base64.StdEncoding.EncodeToString(publicKey)}
	if err := signature.Verify(root, keys); err != nil {
		t.Fatalf("verify packed signature: %v", err)
	}
}

func TestSignDefaultsToCurrentDirectory(t *testing.T) {
	directory := writePackage(t, validPackageFiles())
	keyPath, publicKey := writePrivateKeyFile(t)
	t.Chdir(directory)

	code, _, stderr := runCLI("sign", "--key", keyPath, "--publisher", "acme", "--key-id", "k1")
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	keys := map[string]string{"acme/k1": base64.StdEncoding.EncodeToString(publicKey)}
	if err := signature.Verify(directory, keys); err != nil {
		t.Fatalf("verify signature: %v", err)
	}
}

func TestSignRejectsUnreadablePrivateKey(t *testing.T) {
	directory := writePackage(t, validPackageFiles())
	keyPath := filepath.Join(t.TempDir(), "broken.pem")
	if err := os.WriteFile(keyPath, []byte("not a pem file"), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}

	code, _, stderr := runCLI("sign", directory, "--key", keyPath, "--publisher", "acme")
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "no PEM block") {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
}

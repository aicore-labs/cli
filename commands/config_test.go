package cli

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aicore-labs/ext/bundle"
	"github.com/aicore-labs/ext/install"
	"github.com/aicore-labs/ext/signature"
)

func writeConfigFile(t *testing.T, root, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, configFileName), []byte(content), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func TestLoadConfigRejectsUnknownFields(t *testing.T) {
	root := t.TempDir()
	writeConfigFile(t, root, `{"sign":{"key":"k.pem"},"bogus":true}`)

	_, _, err := loadConfig(root)
	if err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLoadConfigAcceptsUTF8BOM(t *testing.T) {
	root := t.TempDir()
	content := append([]byte{0xEF, 0xBB, 0xBF}, []byte(`{"sign":{"publisher":"acme"}}`)...)
	if err := os.WriteFile(filepath.Join(root, configFileName), content, 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	parsed, _, err := loadConfig(root)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if parsed.Sign.Publisher != "acme" {
		t.Fatalf("publisher=%q, want acme", parsed.Sign.Publisher)
	}
}

func TestResolveSignSettingsPrecedence(t *testing.T) {
	root := t.TempDir()
	writeConfigFile(t, root, `{"sign":{"key":"config.pem","publisher":"config-pub","keyId":"config-key"}}`)
	t.Setenv("AIEXT_KEY", "env.pem")
	t.Setenv("AIEXT_PUBLISHER", "env-pub")
	t.Setenv("AIEXT_KEY_ID", "env-key")

	settings, path, err := resolveSignSettings(root, signConfig{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if settings.Key != "env.pem" || settings.Publisher != "env-pub" || settings.KeyID != "env-key" {
		t.Fatalf("env should override config: %+v", settings)
	}
	if path == "" {
		t.Fatalf("config path should be reported")
	}

	settings, _, err = resolveSignSettings(root, signConfig{Key: "flag.pem", Publisher: "flag-pub"})
	if err != nil {
		t.Fatalf("resolve flags: %v", err)
	}
	if settings.Key != "flag.pem" || settings.Publisher != "flag-pub" || settings.KeyID != "env-key" {
		t.Fatalf("flags should override env: %+v", settings)
	}
}

func TestResolveSignSettingsUsesConfigPathsRelativeToConfig(t *testing.T) {
	root := t.TempDir()
	writeConfigFile(t, root, `{"sign":{"key":"keys/config.pem","publisher":"acme"}}`)
	t.Setenv("AIEXT_KEY", "")
	t.Setenv("AIEXT_PUBLISHER", "")
	t.Setenv("AIEXT_KEY_ID", "")

	settings, _, err := resolveSignSettings(root, signConfig{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	want := filepath.Join(root, "keys", "config.pem")
	if settings.Key != want {
		t.Fatalf("key=%q, want %q", settings.Key, want)
	}
}

func TestPackUsesConfigForSigning(t *testing.T) {
	directory := writePackage(t, validPackageFiles())
	keyPath, publicKey := writePrivateKeyFile(t)
	if err := os.Rename(keyPath, filepath.Join(directory, "signing.pem")); err != nil {
		t.Fatalf("move key: %v", err)
	}
	writeConfigFile(t, directory, `{"sign":{"key":"signing.pem","publisher":"acme","keyId":"k1"}}`)
	t.Setenv("AIEXT_KEY", "")
	t.Setenv("AIEXT_PUBLISHER", "")
	t.Setenv("AIEXT_KEY_ID", "")
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, _, stderr := runCLI("pack", directory, "-o", out, "--sign")
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	entries := zipEntries(t, out)
	for _, name := range []string{configFileName, "signing.pem"} {
		if _, ok := entries[name]; ok {
			t.Fatalf("%s must never be packed", name)
		}
	}
	if _, ok := entries[signature.FileName]; !ok {
		t.Fatalf("signature file missing")
	}

	staging := t.TempDir()
	if err := bundle.ExtractZip(out, staging); err != nil {
		t.Fatalf("extract zip: %v", err)
	}
	_, root, err := install.LoadManifest(staging)
	if err != nil {
		t.Fatalf("load manifest: %v", err)
	}
	keys := map[string]string{"acme/k1": base64.StdEncoding.EncodeToString(publicKey)}
	if err := signature.Verify(root, keys); err != nil {
		t.Fatalf("verify signature: %v", err)
	}
}

func TestSignUsesConfig(t *testing.T) {
	directory := writePackage(t, validPackageFiles())
	keyPath, publicKey := writePrivateKeyFile(t)
	if err := os.Rename(keyPath, filepath.Join(directory, "signing.pem")); err != nil {
		t.Fatalf("move key: %v", err)
	}
	writeConfigFile(t, directory, `{"sign":{"key":"signing.pem","publisher":"acme"}}`)
	t.Setenv("AIEXT_KEY", "")
	t.Setenv("AIEXT_PUBLISHER", "")

	code, _, stderr := runCLI("sign", directory)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	keys := map[string]string{"acme": base64.StdEncoding.EncodeToString(publicKey)}
	if err := signature.Verify(directory, keys); err != nil {
		t.Fatalf("verify signature: %v", err)
	}
}

func TestPackSkipsConfiguredKeyWithoutSigning(t *testing.T) {
	directory := writePackage(t, validPackageFiles())
	keyPath, _ := writePrivateKeyFile(t)
	if err := os.Rename(keyPath, filepath.Join(directory, "signing.pem")); err != nil {
		t.Fatalf("move key: %v", err)
	}
	writeConfigFile(t, directory, `{"sign":{"key":"signing.pem","publisher":"acme"}}`)
	t.Setenv("AIEXT_KEY", "")
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, _, stderr := runCLI("pack", directory, "-o", out)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if _, ok := zipEntries(t, out)["signing.pem"]; ok {
		t.Fatalf("configured private key must not be packed even without --sign")
	}
}

func TestSignZipUsesConfigFromZipDirectory(t *testing.T) {
	directory := writePackage(t, validPackageFiles())
	keyPath, publicKey := writePrivateKeyFile(t)
	if err := os.Rename(keyPath, filepath.Join(directory, "signing.pem")); err != nil {
		t.Fatalf("move key: %v", err)
	}
	writeConfigFile(t, directory, `{"sign":{"key":"signing.pem","publisher":"acme","keyId":"k1"}}`)
	t.Setenv("AIEXT_KEY", "")
	t.Setenv("AIEXT_PUBLISHER", "")
	t.Setenv("AIEXT_KEY_ID", "")

	zipPath := filepath.Join(directory, "dist", "ext.zip")
	if err := os.MkdirAll(filepath.Dir(zipPath), 0o755); err != nil {
		t.Fatalf("create dist: %v", err)
	}
	if code, _, stderr := runCLI("pack", directory, "-o", zipPath); code != ExitOK {
		t.Fatalf("pack exit=%d stderr=%s", code, stderr)
	}
	t.Chdir(t.TempDir())

	code, _, stderr := runCLI("sign", zipPath)
	if code != ExitOK {
		t.Fatalf("sign exit=%d stderr=%s", code, stderr)
	}
	staging := t.TempDir()
	if err := bundle.ExtractZip(zipPath, staging); err != nil {
		t.Fatalf("extract zip: %v", err)
	}
	_, root, err := install.LoadManifest(staging)
	if err != nil {
		t.Fatalf("load manifest: %v", err)
	}
	keys := map[string]string{"acme/k1": base64.StdEncoding.EncodeToString(publicKey)}
	if err := signature.Verify(root, keys); err != nil {
		t.Fatalf("verify signature: %v", err)
	}
}

func TestPackJSONOutput(t *testing.T) {
	directory := writePackage(t, validPackageFiles())
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, stdout, stderr := runCLI("pack", directory, "-o", out, "--json")
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	var result struct {
		Target  string `json:"target"`
		OK      bool   `json:"ok"`
		ID      string `json:"id"`
		Version string `json:"version"`
		Out     string `json:"out"`
		Files   int    `json:"files"`
		Signed  bool   `json:"signed"`
	}
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("decode output %q: %v", stdout, err)
	}
	if !result.OK || result.ID != "com.example.hello" || result.Version != "1.0.0" || result.Files == 0 || result.Signed {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.Out != out {
		t.Fatalf("out=%q, want %q", result.Out, out)
	}
}

func TestPackJSONReportsProblems(t *testing.T) {
	directory := writePackage(t, map[string]string{"manifest.json": minimalManifest})

	code, stdout, stderr := runCLI("pack", directory, "--json")
	if code != ExitFailure {
		t.Fatalf("exit=%d, want %d", code, ExitFailure)
	}
	if stderr != "" {
		t.Fatalf("json mode should keep stderr empty, got %q", stderr)
	}
	var result struct {
		OK       bool     `json:"ok"`
		Problems []string `json:"problems"`
	}
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("decode output %q: %v", stdout, err)
	}
	if result.OK || len(result.Problems) == 0 {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestPackSkipsRootDistConfigAndKeys(t *testing.T) {
	files := validPackageFiles()
	files[configFileName] = `{}`
	files["dist/old.zip"] = "old"
	files["keys/private.pem"] = "secret"
	directory := writePackage(t, files)
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, _, stderr := runCLI("pack", directory, "-o", out)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	entries := zipEntries(t, out)
	for _, name := range []string{configFileName, "dist/old.zip", "keys/private.pem"} {
		if _, ok := entries[name]; ok {
			t.Fatalf("%s must not be packed", name)
		}
	}
}

func TestPackKeepsNestedProcessDist(t *testing.T) {
	files := validPackageFiles()
	files["process/dist/main.js"] = "compiled"
	directory := writePackage(t, files)
	out := filepath.Join(t.TempDir(), "ext.zip")

	code, _, stderr := runCLI("pack", directory, "-o", out)
	if code != ExitOK {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	if _, ok := zipEntries(t, out)["process/dist/main.js"]; !ok {
		t.Fatalf("process/dist/main.js should be packed")
	}
}

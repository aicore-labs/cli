package cli

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"io"
	"os"
	"path/filepath"
	"testing"
)

const minimalManifest = `{
  "schemaVersion": 1,
  "kind": "ui",
  "id": "com.example.hello",
  "name": "Hello 扩展",
  "version": "1.0.0",
  "engines": {"agentStudio": ">=0.6.0"},
  "ui": {"type": "bundled", "load": "server", "entry": "ui/index.html", "protocol": 1},
  "permissions": {"storage": "host"}
}`

const workerManifest = `{
  "schemaVersion": 1,
  "kind": "ui",
  "id": "com.example.worker",
  "name": "Worker 扩展",
  "version": "1.2.0",
  "engines": {"agentStudio": ">=0.6.0"},
  "runtime": {"kind": "python", "constraint": ">=3.11"},
  "ui": {"type": "bundled", "load": "inline", "entry": "index.html", "protocol": 1},
  "process": {"mode": "worker", "entry": "main.py", "args": ["--serve"]},
  "agent": {"tools": [{
    "name": "greet",
    "displayName": "Greet",
    "description": "Greets someone",
    "inputSchema": {"type": "object"},
    "handler": {"kind": "process", "method": "greet"}
  }]},
  "permissions": {"agentTools": true, "storage": "process", "network": ["https://api.example.com", "ws://127.0.0.1:8765", "wss://stream.example.com"]}
}`

// runCLI 以标准流捕获的方式执行一次命令。
func runCLI(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = Run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// validPackageFiles 返回一个最小可安装包的根目录文件集。
func validPackageFiles() map[string]string {
	return map[string]string{
		"manifest.json": minimalManifest,
		"ui/index.html": "<html>hello</html>",
	}
}

// writeFiles 把文件集写入指定目录，路径使用 slash 分隔。
func writeFiles(t *testing.T, root string, files map[string]string) string {
	t.Helper()
	for name, content := range files {
		target := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatalf("create directory for %s: %v", name, err)
		}
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return root
}

// writePackage 在临时目录中生成一个包目录。
func writePackage(t *testing.T, files map[string]string) string {
	t.Helper()
	return writeFiles(t, t.TempDir(), files)
}

// zipEntries 读取 zip 内的全部条目。
func zipEntries(t *testing.T, path string) map[string]string {
	t.Helper()
	reader, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("open zip %s: %v", path, err)
	}
	defer func() { _ = reader.Close() }()

	entries := make(map[string]string, len(reader.File))
	for _, file := range reader.File {
		source, err := file.Open()
		if err != nil {
			t.Fatalf("open entry %s: %v", file.Name, err)
		}
		data, err := io.ReadAll(source)
		_ = source.Close()
		if err != nil {
			t.Fatalf("read entry %s: %v", file.Name, err)
		}
		entries[file.Name] = string(data)
	}
	return entries
}

// writePrivateKeyFile 生成一对密钥并把 PKCS8 PEM 私钥写入临时文件。
func writePrivateKeyFile(t *testing.T) (string, ed25519.PublicKey) {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	encoded, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		t.Fatalf("encode key: %v", err)
	}
	path := filepath.Join(t.TempDir(), "signing.pem")
	block := &pem.Block{Type: "PRIVATE KEY", Bytes: encoded}
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	return path, publicKey
}

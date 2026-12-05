package cli

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// defaultKeyPath 是 sign --init-key 不给 --out 时的输出位置。
var defaultKeyPath = filepath.Join("keys", "ed25519.pem")

// writeKeyPair 生成 Ed25519 私钥并以 0600 写入 out；已存在时拒绝覆盖。
func writeKeyPair(out string) (ed25519.PublicKey, error) {
	if _, err := os.Stat(out); err == nil {
		return nil, fmt.Errorf("%q already exists; refusing to overwrite", out)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("stat %q: %w", out, err)
	}

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate key: %w", err)
	}
	encoded, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		return nil, fmt.Errorf("encode private key: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return nil, fmt.Errorf("create directory for %q: %w", out, err)
	}

	// O_EXCL 同时兜住并发创建，避免两次生成互相覆盖。
	file, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create %q: %w", out, err)
	}
	if err := pem.Encode(file, &pem.Block{Type: "PRIVATE KEY", Bytes: encoded}); err != nil {
		_ = file.Close()
		_ = os.Remove(out)
		return nil, fmt.Errorf("write private key: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(out)
		return nil, fmt.Errorf("close private key: %w", err)
	}
	return publicKey, nil
}

// loadPrivateKey 读取未加密的 Ed25519 PKCS8 PEM 私钥。
func loadPrivateKey(path string) (ed25519.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read private key: %w", err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("private key %q has no PEM block", path)
	}
	if block.Type != "PRIVATE KEY" {
		return nil, fmt.Errorf("private key %q must be an unencrypted PKCS8 %q block, got %q",
			path, "PRIVATE KEY", block.Type)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse private key %q: %w", path, err)
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("private key %q is not Ed25519", path)
	}
	return key, nil
}

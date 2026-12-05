package cli

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

const usageKeygen = "usage: aiext keygen [--out <file>]"

// defaultKeyPath 是 keygen 不给 --out 时的输出位置。
var defaultKeyPath = filepath.Join("keys", "ed25519.pem")

func runKeygen(args []string, stdout, stderr io.Writer) int {
	set := newFlagSet("keygen", usageKeygen, stderr)
	out := set.String("out", "", "path of the generated private key (default keys/ed25519.pem)")

	positionals, code, ok := parseFlagsWithPositional(set, args)
	if !ok {
		return code
	}
	if len(positionals) != 0 {
		return usageErrorf(set, stderr, "keygen accepts no positional arguments")
	}
	if *out == "" {
		*out = defaultKeyPath
	}

	publicKey, err := writeKeyPair(*out)
	if err != nil {
		return failf(stderr, "%v", err)
	}
	encoded := base64.StdEncoding.EncodeToString(publicKey)
	fmt.Fprintf(stdout, "wrote %s (Ed25519 PKCS8 PEM, mode 0600)\n", *out)
	fmt.Fprintf(stdout, "public key (base64): %s\n", encoded)
	fmt.Fprintf(stdout, "trust list entry: SignatureKeys[\"<publisher>\"] = %q\n", encoded)
	return ExitOK
}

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

	// O_EXCL 同时兜住并发创建，避免两次 keygen 互相覆盖。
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

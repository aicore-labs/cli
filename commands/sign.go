package cli

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/aicore-labs/ext/bundle"
	"github.com/aicore-labs/ext/install"
	"github.com/aicore-labs/ext/manifest"
	"github.com/aicore-labs/ext/signature"
)

const usageSign = "usage: aiext sign [<dir|zip>] [--key <pem>] [--publisher <id>] [--key-id <id>]"

func runSign(args []string, stdout, stderr io.Writer) int {
	set := newFlagSet("sign", usageSign, stderr)
	keyPath := set.String("key", "", "Ed25519 private key PEM (overrides config)")
	publisher := set.String("publisher", "", "publisher id (overrides config)")
	keyID := set.String("key-id", "", "publisher key id (overrides config)")

	positionals, code, ok := parseFlagsWithPositional(set, args)
	if !ok {
		return code
	}
	if len(positionals) > 1 {
		return usageErrorf(set, stderr, "sign accepts at most one <dir|zip> argument")
	}
	target := targetOrDefault(firstPositional(positionals))

	info, err := os.Stat(target)
	if err != nil {
		return failf(stderr, "read target: %v", err)
	}

	configStart := filepath.Dir(target)
	var root string
	var item manifest.Manifest
	if info.IsDir() {
		root, item, err = packageDir(target)
		if err != nil {
			return reportError(stderr, target, err)
		}
		configStart = root
	}
	settings, _, err := resolveSignSettings(configStart, signConfig{
		Key:       *keyPath,
		Publisher: *publisher,
		KeyID:     *keyID,
	})
	if errors.Is(err, errMissingSigning) {
		return usageErrorf(set, stderr, "%v", err)
	}
	if err != nil {
		return failf(stderr, "%v", err)
	}

	key, err := loadPrivateKey(settings.Key)
	if err != nil {
		return failf(stderr, "%v", err)
	}

	if info.IsDir() {
		if err := signature.Sign(root, settings.Publisher, settings.KeyID, key); err != nil {
			return failf(stderr, "%v", err)
		}
		fmt.Fprintf(stdout, "signed %s@%s (publisher=%s keyId=%q) -> %s\n",
			item.ID, item.Version, settings.Publisher, settings.KeyID, signature.FileName)
		return ExitOK
	}

	if err := signZip(target, settings.Publisher, settings.KeyID, key); err != nil {
		return reportError(stderr, target, err)
	}
	fmt.Fprintf(stdout, "re-signed %s: zip rebuilt with sorted paths and fixed timestamps\n", target)
	return ExitOK
}

// signZip 解包、签名并重建 zip。
//
// 签名的对象是包内文件树摘要而非 zip 字节，但重建会改变 zip 字节
// （排序、固定时间戳），字节级校验工具需要重新计算期望值。
func signZip(zipPath, publisher, keyID string, key ed25519.PrivateKey) error {
	staging, err := os.MkdirTemp("", "aiext-sign-")
	if err != nil {
		return fmt.Errorf("create staging directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(staging) }()

	if err := bundle.ExtractZip(zipPath, staging); err != nil {
		return err
	}
	root, _, err := packageDir(staging)
	if err != nil {
		return err
	}
	if err := signature.Sign(root, publisher, keyID, key); err != nil {
		return err
	}
	relatives, err := collectAllFiles(root)
	if err != nil {
		return err
	}

	tempPath := zipPath + ".signed.tmp"
	if err := writeZipFile(tempPath, root, relatives); err != nil {
		_ = os.Remove(tempPath)
		return err
	}
	if _, err := install.Inspect(tempPath); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("rebuilt zip is invalid: %v", err)
	}
	if err := os.Rename(tempPath, zipPath); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("replace %s: %w", zipPath, err)
	}
	return nil
}

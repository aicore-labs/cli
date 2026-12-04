package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/aicore-labs/ext/install"
	"github.com/aicore-labs/ext/signature"
)

const usagePack = "usage: agentstudio-ext pack <dir> -o <zip> [--ignore <file>] " +
	"[--sign --key <pem> --publisher <id> [--key-id <id>]]"

// packOptions 是 pack 子命令的输入。
type packOptions struct {
	out       string
	ignore    string
	sign      bool
	key       string
	publisher string
	keyID     string
}

func runPack(args []string, stdout, stderr io.Writer) int {
	set := newFlagSet("pack", usagePack, stderr)
	out := set.String("o", "", "output zip path")
	ignoreFile := set.String("ignore", "", "additional ignore file merged with <dir>/.extensionignore")
	signPackage := set.Bool("sign", false, "sign the package before writing the zip")
	keyPath := set.String("key", "", "Ed25519 private key PEM")
	publisher := set.String("publisher", "", "publisher id")
	keyID := set.String("key-id", "", "publisher key id")

	positionals, code, ok := parseFlagsWithPositional(set, args)
	if !ok {
		return code
	}
	if len(positionals) != 1 {
		return usageErrorf(set, stderr, "pack requires exactly one <dir> argument")
	}
	if *out == "" {
		return usageErrorf(set, stderr, "-o <zip> is required")
	}
	if *signPackage {
		if *keyPath == "" || *publisher == "" {
			return usageErrorf(set, stderr, "--sign requires --key <pem> and --publisher <id>")
		}
	} else if *keyPath != "" || *publisher != "" || *keyID != "" {
		return usageErrorf(set, stderr, "--key, --publisher and --key-id require --sign")
	}

	options := packOptions{
		out:       *out,
		ignore:    *ignoreFile,
		sign:      *signPackage,
		key:       *keyPath,
		publisher: *publisher,
		keyID:     *keyID,
	}
	if err := packPackage(positionals[0], options, stdout, stderr); err != nil {
		return reportError(stderr, positionals[0], err)
	}
	return ExitOK
}

// packPackage 校验目录、按忽略规则收集文件、写出确定性 zip 并回读校验。
func packPackage(source string, options packOptions, stdout, stderr io.Writer) error {
	root, item, err := packageDir(source)
	if err != nil {
		return err
	}
	if !options.sign {
		if _, statErr := os.Stat(filepath.Join(root, signature.FileName)); statErr == nil {
			fmt.Fprintf(stderr, "warning: %s exists but --sign was not used; the shipped signature may be stale\n",
				signature.FileName)
		}
	}

	relatives, err := collectPackageFiles(root, options.ignore, options.out)
	if err != nil {
		return err
	}

	entriesRoot := root
	if options.sign {
		staging, err := os.MkdirTemp("", "agentstudio-ext-pack-")
		if err != nil {
			return fmt.Errorf("create staging directory: %w", err)
		}
		defer func() { _ = os.RemoveAll(staging) }()

		// 先复制再签名：签名对象是即将入包的整棵树，源目录保持原样。
		if err := copyTree(root, staging, relatives); err != nil {
			return err
		}
		key, err := loadPrivateKey(options.key)
		if err != nil {
			return err
		}
		if err := signature.Sign(staging, options.publisher, options.keyID, key); err != nil {
			return err
		}
		relatives = append(relatives, signature.FileName)
		entriesRoot = staging
	}

	sort.Strings(relatives)
	if err := writeZipFile(options.out, entriesRoot, relatives); err != nil {
		_ = os.Remove(options.out)
		return err
	}
	if _, err := install.Inspect(options.out); err != nil {
		_ = os.Remove(options.out)
		return fmt.Errorf("produced zip %s is invalid: %v", options.out, err)
	}

	fmt.Fprintf(stdout, "packed %s@%s -> %s (%d files)\n", item.ID, item.Version, options.out, len(relatives))
	return nil
}

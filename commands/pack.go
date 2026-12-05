package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aicore-labs/ext/install"
	"github.com/aicore-labs/ext/manifest"
	"github.com/aicore-labs/ext/signature"
)

const usagePack = "usage: aiext pack [<dir>] [-o <zip|dir>] [--ignore <file>] " +
	"[--build <command>|--no-build] [--sign] [--json]"

// errMissingSigning 表示启用了签名但没有解析到 key/publisher，属于用法错误。
var errMissingSigning = errors.New("signing credentials are missing")

// packOptions 是 pack 子命令的输入。
type packOptions struct {
	out        string
	ignore     string
	sign       bool
	key        string
	publisher  string
	keyID      string
	excludeKey string
}

// packResult 是 pack 的成功输出；--json 时写入 stdout。
type packResult struct {
	Target   string   `json:"target"`
	OK       bool     `json:"ok"`
	ID       string   `json:"id,omitempty"`
	Version  string   `json:"version,omitempty"`
	Out      string   `json:"out,omitempty"`
	Files    int      `json:"files,omitempty"`
	Signed   bool     `json:"signed,omitempty"`
	Problems []string `json:"problems,omitempty"`
}

func runPack(args []string, stdout, stderr io.Writer) int {
	set := newFlagSet("pack", usagePack, stderr)
	out := set.String("o", "", "output zip or directory (default <package>/dist/<id>-<version>.zip)")
	ignoreFile := set.String("ignore", "", "additional ignore file merged with <dir>/.extensionignore")
	build := set.String("build", "", "command to build the process before packing")
	noBuild := set.Bool("no-build", false, "skip building the process and UI before packing")
	signPackage := set.Bool("sign", false, "sign the package before writing the zip")
	keyPath := set.String("key", "", "Ed25519 private key PEM (overrides config)")
	publisher := set.String("publisher", "", "publisher id (overrides config)")
	keyID := set.String("key-id", "", "publisher key id (overrides config)")
	jsonOut := set.Bool("json", false, "emit a structured JSON result")

	positionals, code, ok := parseFlagsWithPositional(set, args)
	if !ok {
		return code
	}
	if len(positionals) > 1 {
		return usageErrorf(set, stderr, "pack accepts at most one <dir> argument")
	}
	target := targetOrDefault(firstPositional(positionals))
	if !*signPackage && (*keyPath != "" || *publisher != "" || *keyID != "") {
		return usageErrorf(set, stderr, "--key, --publisher and --key-id require --sign")
	}
	if *build != "" && *noBuild {
		return usageErrorf(set, stderr, "--build and --no-build are mutually exclusive")
	}

	if err := preparePackBuild(target, *build, *noBuild, stderr); err != nil {
		return reportPackError(stdout, stderr, target, *jsonOut, err)
	}
	root, item, err := packageDir(target)
	if err != nil {
		return reportPackError(stdout, stderr, target, *jsonOut, err)
	}
	if item.Runtime != nil && item.Runtime.Kind == manifest.RuntimePython {
		warnPythonRequirements(root, stderr)
	}
	parsed, _, err := loadConfig(root)
	if err != nil {
		return reportPackError(stdout, stderr, target, *jsonOut, err)
	}

	options := packOptions{
		out:       *out,
		ignore:    *ignoreFile,
		sign:      *signPackage,
		key:       *keyPath,
		publisher: *publisher,
		keyID:     *keyID,
	}
	if options.sign {
		settings, err := resolveSignSettingsFrom(parsed, signConfig{
			Key:       options.key,
			Publisher: options.publisher,
			KeyID:     options.keyID,
		})
		if errors.Is(err, errMissingSigning) {
			return usageErrorf(set, stderr, "%v", err)
		}
		if err != nil {
			return reportPackError(stdout, stderr, target, *jsonOut, err)
		}
		options.key, options.publisher, options.keyID = settings.Key, settings.Publisher, settings.KeyID
		options.excludeKey = settings.Key
	} else {
		// 即使本次不签名，也不要让配置文件/环境变量指向的私钥进入包。
		options.excludeKey = firstNonEmpty(os.Getenv("AIEXT_KEY"), parsed.Sign.Key)
	}
	options.out = resolvePackOutput(options.out, root, item)

	result, err := packPackage(root, item, options, stderr)
	if err != nil {
		return reportPackError(stdout, stderr, target, *jsonOut, err)
	}
	result.Target = target
	result.OK = true

	if *jsonOut {
		if err := writeJSON(stdout, result); err != nil {
			return failf(stderr, "encode result: %v", err)
		}
		return ExitOK
	}
	fmt.Fprintf(stdout, "packed %s@%s -> %s (%d files)\n", item.ID, item.Version, options.out, result.Files)
	return ExitOK
}

func reportPackError(stdout, stderr io.Writer, target string, jsonOut bool, err error) int {
	if !jsonOut {
		return reportError(stderr, target, err)
	}
	if encodeErr := writeJSON(stdout, packResult{Target: target, Problems: problemsOf(err)}); encodeErr != nil {
		return failf(stderr, "encode result: %v", encodeErr)
	}
	return ExitFailure
}

// resolvePackOutput 在 -o 指向目录时补上规范文件名。
//
// 缺省输出放在包根的 dist/ 下；显式 -o 的相对路径仍按当前目录解析。
func resolvePackOutput(out, root string, item manifest.Manifest) string {
	name := item.ID + "-" + item.Version + ".zip"
	if out == "" {
		return filepath.Join(root, "dist", name)
	}
	if strings.HasSuffix(out, "/") || strings.HasSuffix(out, string(filepath.Separator)) {
		return filepath.Join(out, name)
	}
	if info, err := os.Stat(out); err == nil && info.IsDir() {
		return filepath.Join(out, name)
	}
	return out
}

// preparePackBuild builds the process and bundled UI before strict package
// validation, so `aiext pack` works on a freshly created project.
func preparePackBuild(target, build string, noBuild bool, stderr io.Writer) error {
	if noBuild {
		return nil
	}
	info, err := os.Stat(target)
	if err != nil {
		// packageDir reports missing targets with more context.
		return nil
	}
	if !info.IsDir() {
		return nil
	}
	item, root, err := install.LoadManifest(target)
	if err != nil {
		return err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolve package root: %w", err)
	}
	if item.Process != nil {
		if err := buildProcess("pack", root, item, build, stderr); err != nil {
			return err
		}
	} else if build != "" {
		return errors.New("--build requires a process section")
	}
	return buildBundledUI("pack", root, item, stderr)
}

// stripManifestDevURL removes the dev-only ui.devUrl from a staged manifest.
func stripManifestDevURL(path string) error {
	document, err := readJSONDocument(path)
	if err != nil {
		return err
	}
	if ui, ok := document["ui"].(map[string]any); ok {
		delete(ui, "devUrl")
	}
	return writeJSONDocument(path, document)
}

// packPackage 按忽略规则收集文件、写出确定性 zip 并回读校验。
func packPackage(root string, item manifest.Manifest, options packOptions, stderr io.Writer) (packResult, error) {
	result := packResult{ID: item.ID, Version: item.Version, Out: options.out, Signed: options.sign}
	if !options.sign {
		if _, statErr := os.Stat(filepath.Join(root, signature.FileName)); statErr == nil {
			fmt.Fprintf(stderr, "warning: %s exists but --sign was not used; the shipped signature may be stale\n",
				signature.FileName)
		}
	}

	excludes := []string{options.out, options.excludeKey}
	relatives, err := collectPackageFiles(root, options.ignore, excludes...)
	if err != nil {
		return packResult{}, err
	}

	entriesRoot := root
	needsStaging := options.sign || item.UI.DevURL != ""
	if needsStaging {
		staging, err := os.MkdirTemp("", "aiext-pack-")
		if err != nil {
			return packResult{}, fmt.Errorf("create staging directory: %w", err)
		}
		defer func() { _ = os.RemoveAll(staging) }()

		// 先复制再改写/签名：即将入包的整棵树与源目录隔离。
		if err := copyTree(root, staging, relatives); err != nil {
			return packResult{}, err
		}
		if item.UI.DevURL != "" {
			if err := stripManifestDevURL(filepath.Join(staging, "manifest.json")); err != nil {
				return packResult{}, err
			}
		}
		if options.sign {
			key, err := loadPrivateKey(options.key)
			if err != nil {
				return packResult{}, err
			}
			if err := signature.Sign(staging, options.publisher, options.keyID, key); err != nil {
				return packResult{}, err
			}
			relatives = append(relatives, signature.FileName)
		}
		entriesRoot = staging
	}

	sort.Strings(relatives)
	if err := writeZipFile(options.out, entriesRoot, relatives); err != nil {
		_ = os.Remove(options.out)
		return packResult{}, err
	}
	if _, err := install.Inspect(options.out); err != nil {
		_ = os.Remove(options.out)
		return packResult{}, fmt.Errorf("produced zip %s is invalid: %v", options.out, err)
	}
	result.Files = len(relatives)
	return result, nil
}

package cli

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/aicore-labs/cli/typegen"
)

const usageTypes = "usage: aiext types [<dir|zip>] --lang ts|go|python [--out <path>] [--package <name>] [--check]"

func runTypes(args []string, stdout, stderr io.Writer) int {
	set := newFlagSet("types", usageTypes, stderr)
	lang := set.String("lang", "", "target language: ts, go or python")
	out := set.String("out", "", "output file or directory; stdout when omitted")
	packageName := set.String("package", typegen.DefaultPackage, "Go package name")
	check := set.Bool("check", false, "compare with the --out file instead of writing")

	positionals, code, ok := parseFlagsWithPositional(set, args)
	if !ok {
		return code
	}
	if len(positionals) > 1 {
		return usageErrorf(set, stderr, "types accepts at most one <dir|zip> argument")
	}
	if !typegen.SupportedLang(*lang) {
		return usageErrorf(set, stderr, "--lang must be one of ts, go or python, got %q", *lang)
	}
	packageSet := false
	set.Visit(func(current *flag.Flag) {
		if current.Name == "package" {
			packageSet = true
		}
	})
	if packageSet && *lang != typegen.LangGo {
		return usageErrorf(set, stderr, "--package is only valid with --lang go")
	}
	if *lang == typegen.LangGo && !typegen.ValidGoPackageName(*packageName) {
		return usageErrorf(set, stderr, "--package must be a lowercase Go identifier, got %q", *packageName)
	}
	if *check && *out == "" {
		return usageErrorf(set, stderr, "--check requires --out <path>")
	}

	target := targetOrDefault(firstPositional(positionals))
	item, err := loadTarget(target)
	if err != nil {
		return reportError(stderr, target, err)
	}
	generated, err := typegen.Generate(item, *lang, *packageName)
	if err != nil {
		return failf(stderr, "generate %s types: %v", *lang, err)
	}

	if *check {
		path, err := resolveOutPath(*out, *lang)
		if err != nil {
			return failf(stderr, "%v", err)
		}
		return checkTypes(path, generated, stderr)
	}
	if *out == "" {
		if _, err := stdout.Write(generated); err != nil {
			return failf(stderr, "write stdout: %v", err)
		}
		return ExitOK
	}

	path, err := resolveOutPath(*out, *lang)
	if err != nil {
		return failf(stderr, "%v", err)
	}
	if err := writeFileAtomic(path, generated); err != nil {
		return failf(stderr, "%v", err)
	}
	fmt.Fprintf(stderr, "wrote %s (%d bytes)\n", path, len(generated))
	return ExitOK
}

// resolveOutPath 在 --out 指向目录时补上该语言的规范文件名。
func resolveOutPath(out, lang string) (string, error) {
	if info, err := os.Stat(out); err == nil {
		if info.IsDir() {
			return filepath.Join(out, typegen.FileName(lang)), nil
		}
		return out, nil
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("inspect --out path: %w", err)
	}
	if strings.HasSuffix(out, "/") || strings.HasSuffix(out, string(os.PathSeparator)) {
		return filepath.Join(out, typegen.FileName(lang)), nil
	}
	return out, nil
}

// checkTypes 只比较不写盘：相同退出 0，漂移或缺失退出 1。
func checkTypes(path string, generated []byte, stderr io.Writer) int {
	existing, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return failf(stderr, "types --check: %s does not exist; run without --check to generate it", path)
		}
		return failf(stderr, "types --check: read %s: %v", path, err)
	}
	if bytes.Equal(existing, generated) {
		return ExitOK
	}
	fmt.Fprintf(stderr, "types --check: %s is out of date\n%s\n", path, typegen.Diff(generated, existing))
	return ExitFailure
}

// writeFileAtomic 先写同目录临时文件再改名，避免留下半个文件。
func writeFileAtomic(path string, data []byte) error {
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	temp, err := os.CreateTemp(directory, ".types-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	tempName := temp.Name()
	defer func() { _ = os.Remove(tempName) }()
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write temporary file: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temporary file: %w", err)
	}
	if err := os.Chmod(tempName, 0o644); err != nil {
		return fmt.Errorf("chmod temporary file: %w", err)
	}
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

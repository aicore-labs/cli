package typegen

import (
	"bytes"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aicore-labs/ext/manifest"
)

// loadRich 解析富类型 fixture：覆盖方法/事件/工具/设置与各类 Schema 构造。
func loadRich(t *testing.T) manifest.Manifest {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "rich.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	item, err := manifest.Parse(data)
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	return item
}

func TestGenerateMatchesGoldenOutput(t *testing.T) {
	item := loadRich(t)
	cases := []struct {
		lang   string
		golden string
	}{
		{LangTS, "rich.ts"},
		{LangGo, "rich.go"},
		{LangPython, "rich.py"},
	}
	for _, testCase := range cases {
		t.Run(testCase.lang, func(t *testing.T) {
			got, err := Generate(item, testCase.lang, DefaultPackage)
			if err != nil {
				t.Fatalf("generate: %v", err)
			}
			want, err := os.ReadFile(filepath.Join("testdata", "golden", testCase.golden))
			if err != nil {
				t.Fatalf("read golden: %v", err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("output drifted from %s:\n%s", testCase.golden, Diff(want, got))
			}
			if !bytes.Contains(got[:min(4096, len(got))], []byte(Notice)) {
				t.Fatalf("generated header is missing %q", Notice)
			}
		})
	}
}

func TestGenerateIsDeterministic(t *testing.T) {
	item := loadRich(t)
	for _, lang := range []string{LangTS, LangGo, LangPython} {
		first, err := Generate(item, lang, DefaultPackage)
		if err != nil {
			t.Fatalf("%s: %v", lang, err)
		}
		second, err := Generate(item, lang, DefaultPackage)
		if err != nil {
			t.Fatalf("%s: %v", lang, err)
		}
		if !bytes.Equal(first, second) {
			t.Fatalf("%s output is not deterministic", lang)
		}
	}
}

func TestGenerateRejectsUnsupportedLanguage(t *testing.T) {
	item := loadRich(t)
	for _, lang := range []string{"", "rust", "TS"} {
		if _, err := Generate(item, lang, DefaultPackage); err == nil {
			t.Fatalf("language %q was accepted", lang)
		}
	}
}

func TestGenerateRejectsInvalidGoPackage(t *testing.T) {
	item := loadRich(t)
	for _, name := range []string{"Bad", "1abc", "a-b", "type", "_"} {
		if _, err := Generate(item, LangGo, name); err == nil {
			t.Fatalf("package %q was accepted", name)
		}
	}
	if got, err := Generate(item, LangGo, ""); err != nil || !bytes.Contains(got, []byte("package exttypes")) {
		t.Fatalf("empty package should default to exttypes (err=%v)", err)
	}
}

func TestGeneratedGoParses(t *testing.T) {
	item := loadRich(t)
	got, err := Generate(item, LangGo, "custom_types")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	file, err := parser.ParseFile(token.NewFileSet(), "types_gen.go", got, parser.ParseComments)
	if err != nil {
		t.Fatalf("generated Go does not parse: %v\n%s", err, got)
	}
	if file.Name.Name != "custom_types" {
		t.Fatalf("package = %q, want custom_types", file.Name.Name)
	}
}

func TestGeneratedSourcesContainExpectedIdentifiers(t *testing.T) {
	item := loadRich(t)
	cases := []struct {
		lang  string
		want  []string
		avoid []string
	}{
		{
			lang: LangTS,
			want: []string{
				"export interface WatchAddParams",
				"'user-name': unknown",
				"mode: 'live' | 'delayed'",
				"export type WatchAdd_2Params = string[]",
				"items?: { id: string }[]",
				"export interface X2faArgs",
				"export const SCHEMA_VERSION = 1",
			},
			avoid: []string{"HelloDoneEventTuple"},
		},
		{
			lang: LangGo,
			want: []string{
				"package exttypes",
				"type WatchAdd_2Params = []string",
				"`json:\"user-name\"`",
				"type HelloResultItemsItem struct",
				"MethodWatchAdd_2",
				`"watch_add"`,
			},
			avoid: []string{"func "},
		},
		{
			lang: LangPython,
			want: []string{
				"class WatchAddParams(TypedDict):",
				"# JSON key: \"user-name\"",
				"METHOD_WATCH_ADD_2 = \"watch_add\"",
				"class ExtensionSettings(TypedDict):",
				"__all__ = [",
			},
			avoid: []string{"import os"},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.lang, func(t *testing.T) {
			got, err := Generate(item, testCase.lang, DefaultPackage)
			if err != nil {
				t.Fatalf("generate: %v", err)
			}
			text := string(got)
			for _, fragment := range testCase.want {
				if !strings.Contains(text, fragment) {
					t.Fatalf("output is missing %q", fragment)
				}
			}
			for _, fragment := range testCase.avoid {
				if strings.Contains(text, fragment) {
					t.Fatalf("output should not contain %q", fragment)
				}
			}
		})
	}
}

func TestDiff(t *testing.T) {
	const want = "line one\nline two\nline three\n"
	cases := []struct {
		name     string
		onDisk   string
		contains []string
		empty    bool
	}{
		{name: "identical", onDisk: want, empty: true},
		{name: "crlf is normalized", onDisk: strings.ReplaceAll(want, "\n", "\r\n"), empty: true},
		{
			name:     "middle line differs",
			onDisk:   "line one\nLINE TWO\nline three\n",
			contains: []string{"line 2", "generated: \"line two\"", "on disk:   \"LINE TWO\"", "1 differing line(s)"},
		},
		{
			name:     "truncated file",
			onDisk:   "line one\n",
			contains: []string{"line 2", "2 differing line(s)"},
		},
		{name: "extra line", onDisk: want + "line four\n", contains: []string{"line 4"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := Diff([]byte(want), []byte(testCase.onDisk))
			if testCase.empty {
				if got != "" {
					t.Fatalf("diff = %q, want empty", got)
				}
				return
			}
			for _, fragment := range testCase.contains {
				if !strings.Contains(got, fragment) {
					t.Fatalf("diff = %q, want it to contain %q", got, fragment)
				}
			}
		})
	}
}

func TestExportIdent(t *testing.T) {
	cases := []struct {
		source string
		want   string
	}{
		{"watch.add", "WatchAdd"},
		{"watch_add", "WatchAdd"},
		{"EXT_GREETING", "ExtGreeting"},
		{"GREETING", "Greeting"},
		{"2fa", "X2fa"},
		{"helloWorld", "HelloWorld"},
		{"", "X"},
		{"!!!", "X"},
	}
	for _, testCase := range cases {
		if got := ExportIdent(testCase.source); got != testCase.want {
			t.Fatalf("ExportIdent(%q) = %q, want %q", testCase.source, got, testCase.want)
		}
	}
}

func TestSnakeUpper(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"WatchAdd", "WATCH_ADD"},
		{"X2fa", "X2FA"},
		{"WatchAdd_2", "WATCH_ADD_2"},
		{"A", "A"},
	}
	for _, testCase := range cases {
		if got := SnakeUpper(testCase.input); got != testCase.want {
			t.Fatalf("SnakeUpper(%q) = %q, want %q", testCase.input, got, testCase.want)
		}
	}
}

func TestIsPlainIdentifier(t *testing.T) {
	cases := []struct {
		key  string
		want bool
	}{
		{"value", true},
		{"_private", true},
		{"a1", true},
		{"", false},
		{"1value", false},
		{"user-name", false},
		{"a.b", false},
		{"name ", false},
	}
	for _, testCase := range cases {
		if got := IsPlainIdentifier(testCase.key); got != testCase.want {
			t.Fatalf("IsPlainIdentifier(%q) = %v, want %v", testCase.key, got, testCase.want)
		}
	}
}

func TestFileName(t *testing.T) {
	cases := map[string]string{
		LangTS:     "extension-types.ts",
		LangGo:     "types_gen.go",
		LangPython: "_types.py",
	}
	for lang, want := range cases {
		if got := FileName(lang); got != want {
			t.Fatalf("FileName(%q) = %q, want %q", lang, got, want)
		}
	}
	if got := FileName("rust"); got != "extension-types.ts" {
		t.Fatalf("FileName(rust) = %q, want the TS fallback", got)
	}
}

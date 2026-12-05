package templates_test

import (
	"io/fs"
	"path"
	"strings"
	"testing"

	"github.com/aicore-labs/cli/templates"
	"github.com/aicore-labs/ext/manifest"
)

// expectedTemplates 是 create 支持的模板集合，改动模板目录时必须同步。
var expectedTemplates = []string{"go", "node", "python", "remote-ui", "ui-server"}

// substitute 用一组固定值替换模板占位符，模拟 create 的替换步骤。
func substitute(data []byte) []byte {
	replacer := strings.NewReplacer("{{ID}}", "com.example.demo", "{{NAME}}", "Demo 扩展", "{{VERSION}}", "0.1.0")
	return []byte(replacer.Replace(string(data)))
}

func TestNamesListsEveryTemplate(t *testing.T) {
	got := templates.Names()
	if len(got) != len(expectedTemplates) {
		t.Fatalf("Names() = %v, want %v", got, expectedTemplates)
	}
	for index, name := range expectedTemplates {
		if got[index] != name {
			t.Fatalf("Names()[%d] = %q, want %q (full: %v)", index, got[index], name, got)
		}
		if !templates.Exists(name) {
			t.Fatalf("Exists(%q) = false", name)
		}
	}
}

func TestEveryTemplateShipsManifestAndIgnore(t *testing.T) {
	for _, name := range templates.Names() {
		for _, file := range []string{"manifest.json", ".extensionignore"} {
			data, err := templates.Read(name, file)
			if err != nil {
				t.Fatalf("%s/%s: %v", name, file, err)
			}
			if len(data) == 0 {
				t.Fatalf("%s/%s is empty", name, file)
			}
		}
	}
}

func TestEveryTemplateManifestParses(t *testing.T) {
	for _, name := range templates.Names() {
		raw, err := templates.Read(name, "manifest.json")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		item, err := manifest.Parse(substitute(raw))
		if err != nil {
			t.Fatalf("%s/manifest.json: %v", name, err)
		}
		if item.ID != "com.example.demo" {
			t.Fatalf("%s: id = %q, want com.example.demo", name, item.ID)
		}
		if item.Version != "0.1.0" {
			t.Fatalf("%s: version = %q, want 0.1.0", name, item.Version)
		}
	}
}

func TestProcessTemplatesDeclarePermissions(t *testing.T) {
	for _, name := range []string{"node", "python", "go"} {
		raw, err := templates.Read(name, "manifest.json")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		item, err := manifest.Parse(substitute(raw))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !item.Permissions.AgentTools {
			t.Fatalf("%s: permissions.agentTools must be true", name)
		}
		if item.Permissions.Storage != manifest.StorageHost {
			t.Fatalf("%s: permissions.storage = %q, want %q", name, item.Permissions.Storage, manifest.StorageHost)
		}
	}
}

func TestTemplatesShipNoShellScripts(t *testing.T) {
	err := fs.WalkDir(templates.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		switch strings.ToLower(path.Ext(name)) {
		case ".sh", ".ps1":
			t.Errorf("template %s ships a shell script; build logic belongs in aiext", name)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk templates: %v", err)
	}
}

func TestSampleCoversReactAndVue(t *testing.T) {
	cases := []struct {
		framework string
		language  string
		page      string
	}{
		{"react", "ts", "src/App.tsx"},
		{"react", "js", "src/App.jsx"},
		{"vue", "ts", "src/App.vue"},
		{"vue", "js", "src/App.vue"},
	}
	for _, testCase := range cases {
		files, err := templates.Sample(testCase.framework, testCase.language)
		if err != nil {
			t.Fatalf("Sample(%q, %q): %v", testCase.framework, testCase.language, err)
		}
		page := files[testCase.page]
		if strings.TrimSpace(page) == "" {
			t.Fatalf("Sample(%q, %q) has no %s", testCase.framework, testCase.language, testCase.page)
		}
		if !strings.Contains(page, "extension()") {
			t.Fatalf("Sample(%q, %q) page does not use extension()", testCase.framework, testCase.language)
		}
	}
}

func TestSampleRejectsUnknownFrameworkOrLanguage(t *testing.T) {
	for _, testCase := range []struct{ framework, language string }{
		{"svelte", "ts"},
		{"react", "tsx"},
		{"", ""},
	} {
		if _, err := templates.Sample(testCase.framework, testCase.language); err == nil {
			t.Fatalf("Sample(%q, %q) succeeded, want error", testCase.framework, testCase.language)
		}
	}
}

func TestEveryTemplateAllowsNotifications(t *testing.T) {
	for _, name := range templates.Names() {
		raw, err := templates.Read(name, "manifest.json")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		item, err := manifest.Parse(substitute(raw))
		if err != nil {
			t.Fatalf("%s/manifest.json: %v", name, err)
		}
		if !item.Permissions.Notifications {
			t.Fatalf("%s: permissions.notifications must be true for the page sample", name)
		}
	}
}

func TestReadRejectsPathTraversal(t *testing.T) {
	cases := []struct {
		name string
		file string
	}{
		{"parent directory", "../manifest.json"},
		{"nested escape", "ui/../../manifest.json"},
		{"absolute path", "/manifest.json"},
		{"drive prefix", "C:/manifest.json"},
		{"windows separator", `..\manifest.json`},
		{"current directory", "."},
		{"empty", ""},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := templates.Read("node", testCase.file); err == nil {
				t.Fatalf("Read(node, %q) succeeded, want error", testCase.file)
			}
		})
	}
}

func TestReadRejectsUnknownTemplate(t *testing.T) {
	for _, name := range []string{"", "missing", "../node", "node/../ui-server", "ts", "process-ts", "process-python", "process-go"} {
		if _, err := templates.Read(name, "manifest.json"); err == nil {
			t.Fatalf("Read(%q, manifest.json) succeeded, want error", name)
		}
		if templates.Exists(name) {
			t.Fatalf("Exists(%q) = true, want false", name)
		}
	}
}

func TestReadRejectsMissingFile(t *testing.T) {
	if _, err := templates.Read("python", "does-not-exist.txt"); err == nil {
		t.Fatal("Read of a missing file succeeded, want error")
	}
}

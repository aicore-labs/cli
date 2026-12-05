package cli

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aicore-labs/ext/manifest"
)

func processBuildManifest(kind string) manifest.Manifest {
	return manifest.Manifest{
		Runtime: &manifest.Runtime{Kind: kind},
		Process: &manifest.Process{Entry: "bin/${os}/${arch}/extension${exe}"},
	}
}

func TestResolveProcessBuildGo(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"go.mod":          "module example\n\ngo 1.26.0\n",
		"process/main.go": "package main\n\nfunc main() {}\n",
	})

	spec, err := resolveProcessBuild(root, processBuildManifest(manifest.RuntimeBinary))
	if err != nil {
		t.Fatalf("resolveProcessBuild: %v", err)
	}
	if spec == nil {
		t.Fatal("resolveProcessBuild returned no spec for a Go process")
	}
	if spec.name != "go" || spec.dir != root {
		t.Fatalf("spec = %+v", spec)
	}
	entry := filepath.Join(root, filepath.FromSlash(expandPlatformEntry("bin/${os}/${arch}/extension${exe}")))
	if !strings.Contains(strings.Join(spec.args, " "), entry) {
		t.Fatalf("args = %v, want output %s", spec.args, entry)
	}
	if spec.args[len(spec.args)-1] != "./process" {
		t.Fatalf("args = %v, want ./process as the package", spec.args)
	}
}

func TestResolveProcessBuildNode(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"package.json":       `{"scripts":{"build:process":"tsc -p process/tsconfig.json"}}`,
		"node_modules/.keep": "",
	})

	spec, err := resolveProcessBuild(root, processBuildManifest(manifest.RuntimeNode))
	if err != nil {
		t.Fatalf("resolveProcessBuild: %v", err)
	}
	if spec == nil || spec.name != "npm" {
		t.Fatalf("spec = %+v", spec)
	}
	if strings.Join(spec.args, " ") != "run build:process" {
		t.Fatalf("args = %v", spec.args)
	}
}

func TestResolveProcessBuildSkipsUnknownLayouts(t *testing.T) {
	cases := []struct {
		name  string
		kind  string
		files map[string]string
	}{
		{name: "python", kind: manifest.RuntimePython},
		{name: "system", kind: manifest.RuntimeSystem},
		{name: "binary without go sources", kind: manifest.RuntimeBinary},
		{name: "node without build:process", kind: manifest.RuntimeNode, files: map[string]string{
			"package.json": `{"scripts":{"dev":"vite"}}`,
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := t.TempDir()
			if testCase.files != nil {
				writeFiles(t, root, testCase.files)
			}
			spec, err := resolveProcessBuild(root, processBuildManifest(testCase.kind))
			if err != nil {
				t.Fatalf("resolveProcessBuild: %v", err)
			}
			if spec != nil {
				t.Fatalf("spec = %+v, want nil", spec)
			}
		})
	}
}

func TestBuildBundledUISkipsWithoutPackageJSON(t *testing.T) {
	root := t.TempDir()
	item := manifest.Manifest{UI: manifest.UI{Type: manifest.UITypeBundled, Entry: "ui/index.html"}}
	if err := buildBundledUI("test", root, item, io.Discard); err != nil {
		t.Fatalf("buildBundledUI: %v", err)
	}
}

func TestBuildBundledUIRequiresNodeModules(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"package.json": `{"scripts":{"build":"vite build"}}`,
	})
	item := manifest.Manifest{UI: manifest.UI{Type: manifest.UITypeBundled, Entry: "ui/index.html"}}
	err := buildBundledUI("test", root, item, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "npm install") {
		t.Fatalf("buildBundledUI error = %v, want npm install hint", err)
	}
}

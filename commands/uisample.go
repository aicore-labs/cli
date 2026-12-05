package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/aicore-labs/cli/templates"
)

// writeFrameworkSample replaces the create-vite demo page with a page that
// connects to the host. Only React and Vue have maintained samples; other
// frameworks keep the stock page.
func writeFrameworkSample(target string, document map[string]any) error {
	framework := detectUIFramework(document)
	if framework == "" {
		return nil
	}
	language, ok := detectPageLanguage(target, framework, document)
	if !ok {
		return nil
	}
	files, err := templates.Sample(framework, language)
	if err != nil {
		return err
	}
	for name, content := range files {
		path := filepath.Join(target, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fmt.Errorf("create sample directory: %w", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return fmt.Errorf("write %s: %w", path, err)
		}
	}
	return nil
}

// detectUIFramework reads the dependencies instead of the --ui value so
// variants such as react-swc-ts and vue-ts are all covered.
func detectUIFramework(document map[string]any) string {
	dependencies, _ := document["dependencies"].(map[string]any)
	if _, ok := dependencies["react"]; ok {
		return "react"
	}
	if _, ok := dependencies["vue"]; ok {
		return "vue"
	}
	return ""
}

// detectPageLanguage follows the page create-vite generated: the extension of
// the React entry, or the presence of TypeScript for Vue's single-file
// component. A missing page means an unknown layout, so the sample is skipped.
func detectPageLanguage(target, framework string, document map[string]any) (string, bool) {
	switch framework {
	case "react":
		if fileExists(filepath.Join(target, "src", "App.tsx")) {
			return "ts", true
		}
		if fileExists(filepath.Join(target, "src", "App.jsx")) {
			return "js", true
		}
	case "vue":
		if !fileExists(filepath.Join(target, "src", "App.vue")) {
			return "", false
		}
		devDependencies, _ := document["devDependencies"].(map[string]any)
		if _, ok := devDependencies["typescript"]; ok {
			return "ts", true
		}
		return "js", true
	}
	return "", false
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

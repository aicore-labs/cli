package templates

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
)

// samples 是 React/Vue 工程的页面示例；与 files/ 分开存放，避免被
// Names() 当成扩展模板。
//
//go:embed all:samples
var samples embed.FS

// Sample 返回某个框架/语言组合要写入 UI 工程的文件。
//
// 键是相对工程根的 slash 路径，值是要覆盖的内容。只有 React 与 Vue 有示例；
// 调用方应让其它框架保持 create-vite 的默认页面。
func Sample(framework, language string) (map[string]string, error) {
	if framework != "react" && framework != "vue" {
		return nil, fmt.Errorf("templates: no page sample for framework %q", framework)
	}
	if language != "ts" && language != "js" {
		return nil, fmt.Errorf("templates: no page sample for language %q", language)
	}
	root := path.Join("samples", framework+"-"+language)
	entries, err := fs.ReadDir(samples, root)
	if err != nil {
		return nil, fmt.Errorf("templates: read page sample %s: %w", root, err)
	}
	files := make(map[string]string, len(entries)+1)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := path.Join(root, entry.Name())
		data, err := samples.ReadFile(name)
		if err != nil {
			return nil, fmt.Errorf("templates: read %s: %w", name, err)
		}
		files[path.Join("src", entry.Name())] = string(data)
	}
	if framework == "react" {
		css, err := samples.ReadFile("samples/react.css")
		if err != nil {
			return nil, fmt.Errorf("templates: read react page stylesheet: %w", err)
		}
		files[path.Join("src", "App.css")] = string(css)
	}
	return files, nil
}

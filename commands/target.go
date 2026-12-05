package cli

import (
	"fmt"
	"os"

	"github.com/aicore-labs/ext/install"
	"github.com/aicore-labs/ext/manifest"
)

// targetOrDefault 让 <dir|zip> 可省略：缺省表示当前目录。
func targetOrDefault(target string) string {
	if target == "" {
		return "."
	}
	return target
}

// loadTarget 按目标形态选择 zip 或目录校验，二者共用 install 包的同一套规则。
func loadTarget(target string) (manifest.Manifest, error) {
	target = targetOrDefault(target)
	info, err := os.Stat(target)
	if err != nil {
		return manifest.Manifest{}, fmt.Errorf("read target: %w", err)
	}
	if info.IsDir() {
		return install.InspectDir(target)
	}
	return install.Inspect(target)
}

// packageDir 解析包根目录并执行与宿主一致的校验。
//
// manifest 在目录根或唯一顶层目录均可；返回的 root 是 manifest 所在目录。
func packageDir(source string) (string, manifest.Manifest, error) {
	if _, err := install.InspectDir(source); err != nil {
		return "", manifest.Manifest{}, err
	}
	item, root, err := install.LoadManifest(source)
	if err != nil {
		return "", manifest.Manifest{}, err
	}
	return root, item, nil
}

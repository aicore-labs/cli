package cli

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aicore-labs/ext/manifest"
)

// devWatchInterval / devWatchDebounce 可在测试中缩短。
var (
	devWatchInterval = 500 * time.Millisecond
	devWatchDebounce = 400 * time.Millisecond
)

// watchDevSources 轮询进程源码与清单，变化经过防抖后通知重启。
func watchDevSources(ctx context.Context, root string, item manifest.Manifest, notify chan<- struct{}) {
	paths := devWatchPaths(root, item)
	previous, err := snapshotDevSources(paths)
	if err != nil {
		return
	}

	ticker := time.NewTicker(devWatchInterval)
	defer ticker.Stop()
	timer := time.NewTimer(devWatchDebounce)
	if !timer.Stop() {
		<-timer.C
	}
	defer timer.Stop()
	var pending <-chan time.Time

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			current, err := snapshotDevSources(paths)
			if err != nil {
				continue
			}
			if sameDevSources(previous, current) {
				continue
			}
			previous = current
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(devWatchDebounce)
			pending = timer.C
		case <-pending:
			pending = nil
			select {
			case notify <- struct{}{}:
			default:
			}
		}
	}
}

// devWatchPaths 只监听清单与进程源码，避免 UI 文件变化触发进程重启。
func devWatchPaths(root string, item manifest.Manifest) []string {
	paths := []string{filepath.Join(root, "manifest.json")}
	for _, name := range []string{
		"package.json", "package-lock.json", "pnpm-lock.yaml", "yarn.lock",
		"go.mod", "go.sum", "requirements.txt", "pyproject.toml",
	} {
		path := filepath.Join(root, name)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			paths = append(paths, path)
		}
	}

	processDir := filepath.Join(root, "process")
	if info, err := os.Stat(processDir); err == nil && info.IsDir() {
		return append(paths, processDir)
	}
	if item.Process != nil {
		if item.Process.Cwd != "" {
			directory := filepath.Join(root, filepath.FromSlash(item.Process.Cwd))
			if info, err := os.Stat(directory); err == nil && info.IsDir() {
				return append(paths, directory)
			}
		}
		entry := filepath.Join(root, filepath.FromSlash(item.Process.Entry))
		if isDevSourceFile(entry) {
			return append(paths, filepath.Dir(entry))
		}
	}
	return append(paths, root)
}

func isDevSourceFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".py", ".js", ".mjs", ".cjs", ".ts", ".tsx", ".go":
		return true
	default:
		return false
	}
}

type devFileState struct {
	size    int64
	modNano int64
}

func snapshotDevSources(paths []string) (map[string]devFileState, error) {
	states := make(map[string]devFileState)
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, err
		}
		if !info.IsDir() {
			states[path] = devFileState{size: info.Size(), modNano: info.ModTime().UnixNano()}
			continue
		}
		err = filepath.WalkDir(path, func(current string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if current != path && devIgnoredDir(entry.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(entry.Name(), ".tsbuildinfo") || strings.HasSuffix(entry.Name(), ".log") {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			states[current] = devFileState{size: info.Size(), modNano: info.ModTime().UnixNano()}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return states, nil
}

var devIgnoredDirs = map[string]bool{
	".git":         true,
	".aiext":       true,
	".idea":        true,
	".vscode":      true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	"bin":          true,
	"__pycache__":  true,
	".venv":        true,
	"venv":         true,
}

func devIgnoredDir(name string) bool {
	return devIgnoredDirs[name] || strings.HasPrefix(name, ".")
}

func sameDevSources(left, right map[string]devFileState) bool {
	if len(left) != len(right) {
		return false
	}
	for path, state := range left {
		other, ok := right[path]
		if !ok || other != state {
			return false
		}
	}
	return true
}

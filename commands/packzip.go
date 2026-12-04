package cli

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// zipModTime 是固定时间戳：同一个包多次打包必须得到完全相同的字节。
var zipModTime = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

// writeZipFile 按排序后的路径与固定时间戳写入 deflate zip。
func writeZipFile(dest, root string, relatives []string) error {
	if dest == "" {
		return fmt.Errorf("output zip path is required")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("create output directory for %q: %w", dest, err)
	}
	file, err := os.Create(dest)
	if err != nil {
		return fmt.Errorf("create %q: %w", dest, err)
	}

	writer := zip.NewWriter(file)
	paths := append([]string(nil), relatives...)
	sort.Strings(paths)
	for _, relative := range paths {
		if err := writeZipEntry(writer, root, relative); err != nil {
			_ = writer.Close()
			_ = file.Close()
			_ = os.Remove(dest)
			return err
		}
	}
	if err := writer.Close(); err != nil {
		_ = file.Close()
		_ = os.Remove(dest)
		return fmt.Errorf("finalize %q: %w", dest, err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(dest)
		return fmt.Errorf("close %q: %w", dest, err)
	}
	return nil
}

func writeZipEntry(writer *zip.Writer, root, relative string) error {
	source, err := os.Open(filepath.Join(root, filepath.FromSlash(relative)))
	if err != nil {
		return fmt.Errorf("open %s: %w", relative, err)
	}
	defer func() { _ = source.Close() }()

	header := &zip.FileHeader{Name: relative, Method: zip.Deflate, Modified: zipModTime}
	header.SetMode(0o644)
	entry, err := writer.CreateHeader(header)
	if err != nil {
		return fmt.Errorf("add %s: %w", relative, err)
	}
	if _, err := io.Copy(entry, source); err != nil {
		return fmt.Errorf("write %s: %w", relative, err)
	}
	return nil
}

package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// configFileName 是项目级配置文件，放在包根或任意祖先目录。
const configFileName = ".aiext.json"

// config 是 .aiext.json 的结构；未知字段会被拒绝，避免拼写错误静默生效。
type config struct {
	SDK  sdkConfig  `json:"sdk"`
	Sign signConfig `json:"sign"`
}

type sdkConfig struct {
	Source string `json:"source,omitempty"`
	Root   string `json:"root,omitempty"`
}

type signConfig struct {
	Key       string `json:"key,omitempty"`
	Publisher string `json:"publisher,omitempty"`
	KeyID     string `json:"keyId,omitempty"`
}

// loadConfig 从 start 向上查找最近的 .aiext.json。
//
// start 可以是文件或目录；不存在时按目录处理。找不到配置时返回零值与空路径。
func loadConfig(start string) (config, string, error) {
	path, err := findConfig(start)
	if err != nil || path == "" {
		return config{}, path, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return config{}, "", fmt.Errorf("read config %s: %w", path, err)
	}
	// Windows PowerShell 的 UTF-8 输出常带 BOM；JSON 解析前去掉。
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var parsed config
	if err := decoder.Decode(&parsed); err != nil {
		return config{}, "", fmt.Errorf("parse config %s: %w", path, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return config{}, "", fmt.Errorf("parse config %s: trailing content after the JSON object", path)
	}

	base := filepath.Dir(path)
	parsed.SDK.Root = configPath(base, parsed.SDK.Root)
	parsed.Sign.Key = configPath(base, parsed.Sign.Key)
	return parsed, path, nil
}

func findConfig(start string) (string, error) {
	if start == "" {
		start = "."
	}
	absolute, err := filepath.Abs(start)
	if err != nil {
		return "", fmt.Errorf("resolve config start %q: %w", start, err)
	}
	if info, err := os.Stat(absolute); err == nil && !info.IsDir() {
		absolute = filepath.Dir(absolute)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("inspect config start %q: %w", start, err)
	}

	for directory := absolute; ; directory = filepath.Dir(directory) {
		candidate := filepath.Join(directory, configFileName)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", nil
		}
	}
}

// configPath 把配置内的相对路径按配置文件所在目录展开。
func configPath(base, value string) string {
	if value == "" || filepath.IsAbs(value) {
		return value
	}
	return filepath.Clean(filepath.Join(base, value))
}

// firstNonEmpty 按优先级返回第一个非空值。
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// configDirForTarget 返回目标所在目录，供 create 这类目标尚不存在的命令查找配置。
func configDirForTarget(target string) string {
	absolute, err := filepath.Abs(target)
	if err != nil {
		return "."
	}
	if info, err := os.Stat(absolute); err == nil && info.IsDir() {
		return absolute
	}
	return filepath.Dir(absolute)
}

// resolveSignSettings 按 flag > 环境变量 > .aiext.json 解析签名参数。
func resolveSignSettings(start string, flags signConfig) (signConfig, string, error) {
	parsed, path, err := loadConfig(start)
	if err != nil {
		return signConfig{}, "", err
	}
	settings, err := resolveSignSettingsFrom(parsed, flags)
	return settings, path, err
}

func resolveSignSettingsFrom(parsed config, flags signConfig) (signConfig, error) {
	settings := signConfig{
		Key:       firstNonEmpty(flags.Key, os.Getenv("AIEXT_KEY"), parsed.Sign.Key),
		Publisher: firstNonEmpty(flags.Publisher, os.Getenv("AIEXT_PUBLISHER"), parsed.Sign.Publisher),
		KeyID:     firstNonEmpty(flags.KeyID, os.Getenv("AIEXT_KEY_ID"), parsed.Sign.KeyID),
	}
	if settings.Key == "" || settings.Publisher == "" {
		return settings, fmt.Errorf("%w: set --key/--publisher, AIEXT_KEY/AIEXT_PUBLISHER, "+
			"or sign.key/sign.publisher in %s", errMissingSigning, configFileName)
	}
	return settings, nil
}

// normalizeSDKSource 把空值归一为 auto，并拒绝未知取值。
func normalizeSDKSource(value string) (string, error) {
	source := strings.ToLower(strings.TrimSpace(value))
	if source == "" {
		return sdkSourceAuto, nil
	}
	switch source {
	case sdkSourceAuto, sdkSourceLocal, sdkSourceRegistry, sdkSourceGitHub:
		return source, nil
	default:
		return "", fmt.Errorf("sdk source must be auto, local, registry or github, got %q", value)
	}
}

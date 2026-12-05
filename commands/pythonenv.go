package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/aicore-labs/ext/manifest"
)

const (
	pythonVenvDirName   = ".venv"
	pythonEnvMarkerName = ".aiext-python-env.json"
	pythonLocalPthName  = "aicore-sdk-local.pth"
	pythonRequirements  = "requirements.txt"
	pythonEnvHint       = "pass --python <exe> or set AIEXT_PYTHON"
)

// pythonEnvOptions 是创建或复用项目 .venv 所需的输入。
type pythonEnvOptions struct {
	root       string
	python     string
	sdkSource  string
	sdkRoot    string
	constraint string
	stderr     io.Writer
}

// pythonEnvMarker 记录上一次成功安装的状态，避免每次 dev 都跑 pip。
type pythonEnvMarker struct {
	Python       string `json:"python"`
	SDKSource    string `json:"sdkSource,omitempty"`
	SDKPath      string `json:"sdkPath,omitempty"`
	Requirements string `json:"requirements,omitempty"`
}

// Test seams: tests replace the high-level ensure and the command runners.
var (
	pythonEnvFunc           = ensurePythonVenv
	pythonBaseFunc          = resolveBasePython
	pythonRunCommandFunc    = runPythonCommand
	pythonOutputCommandFunc = outputPythonCommand
)

// pythonVenvDir 返回项目 venv 目录；解释器不存在时返回空串。
func pythonVenvDir(root string) (string, bool) {
	if _, ok := pythonVenvInterpreter(root); !ok {
		return "", false
	}
	return filepath.Join(root, pythonVenvDirName), true
}

// pythonVenvInterpreter 返回项目 venv 内的 Python 解释器。
func pythonVenvInterpreter(root string) (string, bool) {
	venvDir := filepath.Join(root, pythonVenvDirName)
	candidates := []string{"bin/python3", "bin/python"}
	if runtime.GOOS == "windows" {
		candidates = []string{filepath.Join("Scripts", "python.exe")}
	}
	for _, relative := range candidates {
		path := filepath.Join(venvDir, relative)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, true
		}
	}
	return "", false
}

// pythonVenvBinDir 返回激活 venv 时需要前置到 PATH 的目录。
func pythonVenvBinDir(venvDir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(venvDir, "Scripts")
	}
	return filepath.Join(venvDir, "bin")
}

// pythonVenvVars 返回运行 venv 解释器所需的环境变量增量。
func pythonVenvVars(venvDir string) []string {
	return []string{
		"VIRTUAL_ENV=" + venvDir,
		"PATH=" + pythonVenvBinDir(venvDir) + string(os.PathListSeparator) + os.Getenv("PATH"),
		"PYTHONNOUSERSITE=1",
	}
}

// resolveBasePython 按 --python、AIEXT_PYTHON、PATH 的顺序选择基础解释器。
func resolveBasePython(explicit string) (string, error) {
	explicit = strings.TrimSpace(explicit)
	if explicit == "" {
		explicit = strings.TrimSpace(os.Getenv("AIEXT_PYTHON"))
	}
	if explicit != "" {
		path, err := exec.LookPath(explicit)
		if err != nil {
			return "", fmt.Errorf("python interpreter %q not found: %w", explicit, err)
		}
		return path, nil
	}
	return lookPathWithFallback("python", "py")
}

// ensurePythonVenv 创建或复用 <root>/.venv，并安装 SDK 与 requirements。
func ensurePythonVenv(ctx context.Context, options pythonEnvOptions) error {
	root := strings.TrimSpace(options.root)
	if root == "" {
		return errors.New("python env: project root is empty")
	}
	stderr := options.stderr
	if stderr == nil {
		stderr = io.Discard
	}

	venvDir := filepath.Join(root, pythonVenvDirName)
	interpreter, exists := pythonVenvInterpreter(root)
	if !exists {
		// 目录存在但没有解释器时通常是上次中断；删掉重建，避免 pip 写到半成品。
		if info, err := os.Stat(venvDir); err == nil && info.IsDir() {
			fmt.Fprintf(stderr, "python: %s has no interpreter; recreating\n", venvDir)
			if err := os.RemoveAll(venvDir); err != nil {
				return fmt.Errorf("remove incomplete venv %s: %w", venvDir, err)
			}
		}
		base, err := pythonBaseFunc(options.python)
		if err != nil {
			return err
		}
		version, err := pythonInterpreterVersion(ctx, base, root)
		if err != nil {
			return err
		}
		if !pythonConstraintSatisfied(version, options.constraint) {
			return fmt.Errorf("python %s does not satisfy %s; %s", version, options.constraint, pythonEnvHint)
		}
		fmt.Fprintf(stderr, "python: creating %s with %s\n", venvDir, version)
		if err := pythonRunCommandFunc(ctx, base, []string{"-m", "venv", venvDir}, root, nil, stderr); err != nil {
			return fmt.Errorf("create Python venv: %w", err)
		}
		interpreter, exists = pythonVenvInterpreter(root)
		if !exists {
			return fmt.Errorf("venv was created but has no Python interpreter under %s", venvDir)
		}
	} else {
		version, err := pythonInterpreterVersion(ctx, interpreter, root)
		if err != nil {
			return err
		}
		if !pythonConstraintSatisfied(version, options.constraint) {
			return fmt.Errorf(".venv uses Python %s but the manifest requires %s; remove %s or %s",
				version, options.constraint, venvDir, pythonEnvHint)
		}
	}

	sdkPath := ""
	if options.sdkSource == sdkSourceLocal {
		layout, err := resolveSDKLayout(options.sdkRoot)
		if err != nil {
			return err
		}
		sdkPath = layout.pythonDir()
	}
	requirementsPath := filepath.Join(root, pythonRequirements)
	requirementsDigest, err := pythonRequirementsDigest(requirementsPath)
	if err != nil {
		return err
	}
	if requirementsDigest == "" {
		switch options.sdkSource {
		case sdkSourceRegistry:
			fmt.Fprintln(stderr, "warning: requirements.txt does not declare aicore-py-sdk;")
			fmt.Fprintln(stderr, "         pip install aicore-py-sdk or re-run create with --sdk github.")
		case sdkSourceGitHub:
			fmt.Fprintln(stderr, "warning: requirements.txt does not declare aicore-py-sdk;")
			fmt.Fprintln(stderr, "         add the GitHub Release wheel or re-run create with --sdk github.")
		}
	}

	markerPath := filepath.Join(venvDir, pythonEnvMarkerName)
	marker := pythonEnvMarker{
		Python:       interpreter,
		SDKSource:    options.sdkSource,
		SDKPath:      sdkPath,
		Requirements: requirementsDigest,
	}
	existing, hasMarker := readPythonEnvMarker(markerPath)
	if hasMarker && existing == marker {
		return nil
	}

	pipEnv := []string{
		"PYTHONNOUSERSITE=1",
		"PIP_DISABLE_PIP_VERSION_CHECK=1",
		"PIP_NO_INPUT=1",
	}
	if hasMarker && existing.SDKSource != options.sdkSource {
		// local editable 与 GitHub/PyPI wheel 同名同版本时，pip 可能判定已满足；
		// 切换来源前先卸载旧发行包，确保实际安装的是新来源。
		args := []string{"-m", "pip", "uninstall", "--yes", "aicore-py-sdk"}
		if err := pythonRunCommandFunc(ctx, interpreter, args, root, pipEnv, stderr); err != nil {
			fmt.Fprintf(stderr, "python: remove previous SDK install failed: %v\n", err)
		}
	}
	if sdkPath != "" {
		args := []string{"-m", "pip", "install", "--disable-pip-version-check", "--no-input", "-e", sdkPath}
		if err := pythonRunCommandFunc(ctx, interpreter, args, root, pipEnv, stderr); err != nil {
			fmt.Fprintf(stderr, "python: editable SDK install failed; falling back to a .pth entry: %v\n", err)
			if fallbackErr := writePythonPathFallback(ctx, interpreter, venvDir, sdkPath, root); fallbackErr != nil {
				return fmt.Errorf("install local SDK: %v (fallback failed: %v)", err, fallbackErr)
			}
		}
	}
	if requirementsDigest != "" {
		args := []string{"-m", "pip", "install", "--disable-pip-version-check", "--no-input", "-r", requirementsPath}
		if err := pythonRunCommandFunc(ctx, interpreter, args, root, pipEnv, stderr); err != nil {
			return fmt.Errorf("install Python requirements: %w", err)
		}
	}
	if err := writePythonEnvMarker(markerPath, marker); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "python: ready at %s\n", venvDir)
	return nil
}

// pythonInterpreterVersion 返回解释器的 major.minor.patch。
func pythonInterpreterVersion(ctx context.Context, interpreter, dir string) (string, error) {
	const script = "import sys; print('.'.join(str(part) for part in sys.version_info[:3]))"
	output, err := pythonOutputCommandFunc(ctx, interpreter, []string{"-c", script}, dir)
	if err != nil {
		return "", fmt.Errorf("run %s: %w", interpreter, err)
	}
	version := strings.TrimSpace(string(output))
	if version == "" {
		return "", fmt.Errorf("run %s: empty version output", interpreter)
	}
	return version, nil
}

func pythonConstraintSatisfied(version, constraint string) bool {
	constraint = strings.TrimSpace(constraint)
	if constraint == "" {
		return true
	}
	return manifest.SatisfiesRange(version, constraint)
}

// pythonRequirementsDigest 返回 requirements.txt 的摘要；文件不存在或只有注释时返回空串。
func pythonRequirementsDigest(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	hasEntries := false
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			hasEntries = true
			break
		}
	}
	if !hasEntries {
		return "", nil
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// writePythonPathFallback 把 SDK 检出目录写进 venv 的 site-packages。
func writePythonPathFallback(ctx context.Context, interpreter, venvDir, sdkPath, dir string) error {
	const script = "import sysconfig; print(sysconfig.get_paths()['purelib'])"
	output, err := pythonOutputCommandFunc(ctx, interpreter, []string{"-c", script}, dir)
	if err != nil {
		return fmt.Errorf("locate site-packages: %w", err)
	}
	sitePackages := strings.TrimSpace(string(output))
	if sitePackages == "" {
		return errors.New("locate site-packages: empty output")
	}
	if err := os.MkdirAll(sitePackages, 0o755); err != nil {
		return fmt.Errorf("create site-packages: %w", err)
	}
	path := filepath.Join(sitePackages, pythonLocalPthName)
	if err := os.WriteFile(path, []byte(sdkPath+"\n"), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func readPythonEnvMarker(path string) (pythonEnvMarker, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return pythonEnvMarker{}, false
	}
	var marker pythonEnvMarker
	if err := json.Unmarshal(data, &marker); err != nil {
		return pythonEnvMarker{}, false
	}
	return marker, true
}

func writePythonEnvMarker(path string, marker pythonEnvMarker) error {
	encoded, err := json.MarshalIndent(marker, "", "  ")
	if err != nil {
		return fmt.Errorf("encode python env marker: %w", err)
	}
	encoded = append(encoded, '\n')
	if err := os.WriteFile(path, encoded, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// warnPythonRequirements 提醒本地 SDK 构建的包缺少可发布依赖。
func warnPythonRequirements(root string, stderr io.Writer) {
	data, err := os.ReadFile(filepath.Join(root, pythonRequirements))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintln(stderr, "warning: python extension has no requirements.txt;")
			fmt.Fprintln(stderr, "         the host cannot install aicore-py-sdk automatically.")
		}
		return
	}
	hasSDK := false
	hasLocal := false
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.Contains(trimmed, "aicore-py-sdk") {
			hasSDK = true
		}
		if strings.HasPrefix(trimmed, "-e ") || strings.Contains(trimmed, "file:") {
			hasLocal = true
		}
	}
	if !hasSDK {
		fmt.Fprintln(stderr, "warning: requirements.txt does not declare aicore-py-sdk;")
		fmt.Fprintln(stderr, "         an installed extension may fail to import aicore_py_sdk (local SDK builds are dev-only).")
	}
	if hasLocal {
		fmt.Fprintln(stderr, "warning: requirements.txt contains a local/editable path;")
		fmt.Fprintln(stderr, "         the installed extension may fail on another machine.")
	}
}

// ensureDevPython 在 python 进程启动前准备好项目 venv。
func ensureDevPython(ctx context.Context, root string, item manifest.Manifest, options devOptions, stderr io.Writer) error {
	if item.Process == nil || item.Runtime == nil || item.Runtime.Kind != manifest.RuntimePython || options.command != "" {
		return nil
	}
	source, sdkRoot, err := resolveCreateSDKSource(root, "python", "", "")
	if err != nil {
		return err
	}
	return pythonEnvFunc(ctx, pythonEnvOptions{
		root:       root,
		python:     options.python,
		sdkSource:  source,
		sdkRoot:    sdkRoot,
		constraint: item.Runtime.Constraint,
		stderr:     stderr,
	})
}

// runPythonCommand 执行命令并把输出写到 stderr。
func runPythonCommand(ctx context.Context, path string, args []string, dir string, additions []string, stderr io.Writer) error {
	if stderr == nil {
		stderr = io.Discard
	}
	command := exec.CommandContext(ctx, path, args...)
	command.Dir = dir
	command.Env = replaceEnv(os.Environ(), additions)
	command.Stdout = stderr
	command.Stderr = stderr
	return command.Run()
}

// outputPythonCommand 执行命令并返回 stdout。
func outputPythonCommand(ctx context.Context, path string, args []string, dir string) ([]byte, error) {
	command := exec.CommandContext(ctx, path, args...)
	command.Dir = dir
	command.Env = os.Environ()
	return command.Output()
}

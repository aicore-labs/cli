package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"time"

	"github.com/aicore-labs/ext/install"
	"github.com/aicore-labs/ext/manifest"
)

const usageDev = "usage: aiext dev [<dir>] [--bridge] [--once] [--list] [--method <name>] " +
	"[--params <json>|--params-file <path|->] [--timeout 10s] [--command <override>] " +
	"[--pretty] [--watch] [--build <command>|--no-build] [--data-dir <path>] [--python <exe>]\n\n" +
	"default: build the process, start the UI dev server and write ui.devUrl; " +
	"--bridge keeps the standalone process loop"

const (
	devRequestID       = 1
	devShutdownTimeout = 5 * time.Second
	devMaxFrameBytes   = 4 * 1024 * 1024
)

// errDevTimeout 表示进程在超时前没有给出应答。
var errDevTimeout = errors.New("timed out waiting for the process reply")

// rpcReply 只保留判断应答所需的字段。
type rpcReply struct {
	ID    *int      `json:"id"`
	Error *rpcError `json:"error"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// devOptions 是 dev 子命令的输入。
type devOptions struct {
	dir     string
	list    bool
	once    bool
	bridge  bool
	method  string
	params  string
	timeout time.Duration
	command string
	pretty  bool
	watch   bool
	build   string
	noBuild bool
	dataDir string
	python  string
}

func runDev(args []string, stdout, stderr io.Writer) int {
	set := newFlagSet("dev", usageDev, stderr)
	list := set.Bool("list", false, "list bridge methods without starting the process")
	once := set.Bool("once", false, "initialize, run an optional method, then shut down")
	bridge := set.Bool("bridge", false, "run the standalone process bridge loop instead of host dev mode")
	method := set.String("method", "", "bridge method to call after initialize (requires --once)")
	params := set.String("params", "", "JSON params for --method (defaults to {})")
	paramsFile := set.String("params-file", "", "read JSON params from a file, or - for stdin")
	timeout := set.Duration("timeout", 10*time.Second, "how long to wait for the reply in --once mode")
	command := set.String("command", "", "override the resolved process command")
	pretty := set.Bool("pretty", false, "indent JSON frames for humans")
	watch := set.Bool("watch", true, "watch process sources and rebuild (--bridge restarts)")
	build := set.String("build", "", "command to run before each process build")
	noBuild := set.Bool("no-build", false, "skip the process build; the UI dev server still starts")
	dataDir := set.String("data-dir", "", "persistent data directory for --bridge / --once (default temporary)")
	pythonFlag := set.String("python", "", "base Python interpreter for creating .venv (default: python or py)")

	positionals, code, ok := parseFlagsWithPositional(set, args)
	if !ok {
		return code
	}
	if len(positionals) > 1 {
		return usageErrorf(set, stderr, "dev accepts at most one <dir> argument")
	}
	if *list && (*once || *bridge || *method != "" || *params != "" || *paramsFile != "" || *build != "" || *noBuild || *dataDir != "") {
		return usageErrorf(set, stderr,
			"--list cannot be combined with --once, --bridge, --method, --params, --build, --no-build or --data-dir")
	}
	if *bridge && (*once || *list) {
		return usageErrorf(set, stderr, "--bridge cannot be combined with --once or --list")
	}
	if *build != "" && *noBuild {
		return usageErrorf(set, stderr, "--build and --no-build are mutually exclusive")
	}
	if *method != "" && !*once {
		return usageErrorf(set, stderr, "--method requires --once")
	}
	if !*once && !*list && !*bridge {
		if *command != "" {
			return usageErrorf(set, stderr, "--command requires --once or --bridge")
		}
		if *pretty {
			return usageErrorf(set, stderr, "--pretty requires --once or --bridge")
		}
		if *dataDir != "" {
			return usageErrorf(set, stderr, "--data-dir requires --once or --bridge")
		}
	}
	if *params != "" && *paramsFile != "" {
		return usageErrorf(set, stderr, "--params and --params-file are mutually exclusive")
	}
	if (*params != "" || *paramsFile != "") && *method == "" {
		return usageErrorf(set, stderr, "--params requires --method")
	}
	paramsJSON := ""
	if !*list {
		var err error
		paramsJSON, err = readDevParams(*params, *paramsFile)
		if errors.Is(err, errInvalidDevParams) {
			return usageErrorf(set, stderr, "%v", err)
		}
		if err != nil {
			return failf(stderr, "%v", err)
		}
	}
	if *timeout <= 0 {
		return usageErrorf(set, stderr, "--timeout must be positive")
	}

	options := devOptions{
		dir:     targetOrDefault(firstPositional(positionals)),
		list:    *list,
		once:    *once,
		bridge:  *bridge,
		method:  *method,
		params:  paramsJSON,
		timeout: *timeout,
		command: *command,
		pretty:  *pretty,
		watch:   *watch,
		build:   *build,
		noBuild: *noBuild,
		dataDir: *dataDir,
		python:  *pythonFlag,
	}

	var err error
	switch {
	case options.list:
		err = listDevMethods(options, stdout)
	case options.once:
		err = runDevOnce(options, stdout, stderr)
	case options.bridge:
		err = runDevLoop(options, stdout, stderr)
	default:
		err = runDevHost(options, stdout, stderr)
	}
	if err != nil {
		return failf(stderr, "%v", err)
	}
	return ExitOK
}

// errInvalidDevParams 表示参数 JSON 非法，属于用法错误。
var errInvalidDevParams = errors.New("invalid params")

// readDevParams 合并 --params / --params-file 并校验 JSON。
func readDevParams(inline, file string) (string, error) {
	if file == "" {
		if inline != "" && !json.Valid([]byte(inline)) {
			return "", fmt.Errorf("%w: --params must be valid JSON", errInvalidDevParams)
		}
		return inline, nil
	}
	var data []byte
	var err error
	if file == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = os.ReadFile(file)
	}
	if err != nil {
		return "", fmt.Errorf("read params file %q: %v", file, err)
	}
	if !json.Valid(data) {
		return "", fmt.Errorf("%w: params file %q must contain valid JSON", errInvalidDevParams, file)
	}
	return string(data), nil
}

// listDevMethods 列出清单里声明的桥接方法，不启动进程。
func listDevMethods(options devOptions, stdout io.Writer) error {
	item, _, err := install.LoadManifest(options.dir)
	if err != nil {
		return err
	}
	if item.Process == nil {
		return fmt.Errorf("%s has no process section; dev needs a manifest with process", options.dir)
	}
	printBridgeMethods(stdout, item)
	return nil
}

// runDevOnce 启动扩展进程，走一遍 initialize → 可选调用 → $/shutdown。
func runDevOnce(options devOptions, stdout, stderr io.Writer) error {
	item, root, err := install.LoadManifest(options.dir)
	if err != nil {
		return err
	}
	if item.Process == nil {
		return fmt.Errorf("%s has no process section; dev needs a manifest with process", options.dir)
	}
	if root, err = filepath.Abs(root); err != nil {
		return fmt.Errorf("resolve package root: %w", err)
	}
	if err := ensureDevPython(context.Background(), root, item, options, stderr); err != nil {
		return err
	}

	if !options.noBuild {
		if err := buildProcess("dev", root, item, options.build, stderr); err != nil {
			return err
		}
	}
	spec, err := resolveProcessCommand(item, root, options.command)
	if err != nil {
		return err
	}
	dataDirectory, cleanup, err := devDataDirectory(options.dataDir)
	if err != nil {
		return err
	}
	defer cleanup()

	process, err := startDevProcess(item, root, spec, dataDirectory, stdout, stderr, options.pretty, false)
	if err != nil {
		return err
	}
	defer process.stop()

	shutdownSent := false
	sendShutdown := func() error {
		if shutdownSent {
			return nil
		}
		shutdownSent = true
		if err := process.send(shutdownFrame()); err != nil {
			return err
		}
		return process.stdin.Close()
	}

	var callErr error
	if options.method != "" {
		callErr = process.call(options.method, options.params, options.timeout)
	}
	if errors.Is(callErr, errDevTimeout) {
		// A stuck process never reads $/shutdown; kill the tree right away.
		process.stop()
		return callErr
	}

	if err := sendShutdown(); err != nil && callErr == nil {
		callErr = fmt.Errorf("send $/shutdown: %w", err)
	}
	process.drain(devShutdownTimeout)
	if !process.waitExit(0) {
		process.stop()
	}
	return callErr
}

// runDevLoop 常驻运行扩展进程，在源码或清单变化后重启。
func runDevLoop(options devOptions, stdout, stderr io.Writer) error {
	load := func() (manifest.Manifest, string, error) {
		item, root, err := install.LoadManifest(options.dir)
		if err != nil {
			return manifest.Manifest{}, "", err
		}
		if item.Process == nil {
			return manifest.Manifest{}, "",
				fmt.Errorf("%s has no process section; dev needs a manifest with process", options.dir)
		}
		root, err = filepath.Abs(root)
		if err != nil {
			return manifest.Manifest{}, "", fmt.Errorf("resolve package root: %w", err)
		}
		return item, root, nil
	}
	build := func(item manifest.Manifest, root string) error {
		if options.noBuild {
			return nil
		}
		return buildProcess("dev", root, item, options.build, stderr)
	}
	item, root, err := load()
	if err != nil {
		return err
	}
	if err := ensureDevPython(context.Background(), root, item, options, stderr); err != nil {
		return err
	}
	dataDirectory, cleanup, err := devDataDirectory(options.dataDir)
	if err != nil {
		return err
	}
	defer cleanup()
	start := func(item manifest.Manifest, root string, spec commandSpec) (*extensionProcess, error) {
		process, err := startDevProcess(item, root, spec, dataDirectory, stdout, stderr, options.pretty, true)
		if err == nil {
			fmt.Fprintln(stderr, "dev: bridge running; press Ctrl+C to stop")
		}
		return process, err
	}

	if err := build(item, root); err != nil {
		return err
	}
	spec, err := resolveProcessCommand(item, root, options.command)
	if err != nil {
		return err
	}
	process, err := start(item, root, spec)
	if err != nil {
		return err
	}
	defer func() {
		if process != nil {
			process.stop()
		}
	}()

	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stopSignals()

	changes := make(chan struct{}, 1)
	var watchCancel context.CancelFunc
	startWatch := func(root string, item manifest.Manifest) {
		if watchCancel != nil {
			watchCancel()
			watchCancel = nil
		}
		if !options.watch {
			return
		}
		watchCtx, cancel := context.WithCancel(ctx)
		watchCancel = cancel
		go watchDevSources(watchCtx, root, item, changes)
	}
	startWatch(root, item)
	defer func() {
		if watchCancel != nil {
			watchCancel()
		}
	}()

	for {
		var exit <-chan struct{}
		if process != nil {
			exit = process.exit
		}
		select {
		case <-ctx.Done():
			stopDevProcess(process)
			return nil
		case <-exit:
			process.waitStream()
			if process.exitErr != nil {
				return fmt.Errorf("process exited: %w", process.exitErr)
			}
			return nil
		case <-changes:
			nextItem, nextRoot, err := load()
			if err != nil {
				fmt.Fprintf(stderr, "dev: reload manifest failed; keeping the running process: %v\n", err)
				continue
			}
			if err := ensureDevPython(ctx, nextRoot, nextItem, options, stderr); err != nil {
				fmt.Fprintf(stderr, "dev: python env failed; keeping the running process: %v\n", err)
				continue
			}
			// Windows 下运行中的 binary 会锁住可执行文件，先停再构建。
			binary := nextItem.Runtime != nil && nextItem.Runtime.Kind == manifest.RuntimeBinary
			if !binary {
				if err := build(nextItem, nextRoot); err != nil {
					fmt.Fprintf(stderr, "dev: build failed; keeping the running process: %v\n", err)
					continue
				}
			}
			fmt.Fprintln(stderr, "dev: restarting process")
			stopDevProcess(process)
			process = nil
			if binary {
				if err := build(nextItem, nextRoot); err != nil {
					fmt.Fprintf(stderr, "dev: build failed; process stopped until the next change: %v\n", err)
					continue
				}
			}
			nextSpec, err := resolveProcessCommand(nextItem, nextRoot, options.command)
			if err != nil {
				fmt.Fprintf(stderr, "dev: resolve process failed; process stopped until the next change: %v\n", err)
				continue
			}
			process, err = start(nextItem, nextRoot, nextSpec)
			if err != nil {
				return err
			}
			item, root = nextItem, nextRoot
			startWatch(root, item)
		}
	}
}

func startDevProcess(
	item manifest.Manifest,
	root string,
	spec commandSpec,
	dataDirectory string,
	stdout, stderr io.Writer,
	pretty, stream bool,
) (*extensionProcess, error) {
	command := exec.Command(spec.path, spec.args...)
	command.Dir = processWorkingDirectory(item, root)
	command.Env = processEnvironment(item, root, dataDirectory)
	command.Stderr = stderr

	stdin, err := command.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("open stdin: %w", err)
	}
	stdoutPipe, err := command.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("open stdout: %w", err)
	}
	if err := command.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", spec.path, err)
	}

	process := newExtensionProcess(command, stdin, stdoutPipe, stdout, pretty)
	if stream {
		process.startStreaming(stdout, pretty)
	}
	if err := process.send(initializeFrame(item, root)); err != nil {
		process.stop()
		process.waitStream()
		return nil, fmt.Errorf("send initialize: %w", err)
	}
	return process, nil
}

func stopDevProcess(process *extensionProcess) {
	if process == nil {
		return
	}
	_ = process.send(shutdownFrame())
	_ = process.stdin.Close()
	process.waitExit(devShutdownTimeout)
	process.stop()
	process.waitStream()
}

func devDataDirectory(path string) (string, func(), error) {
	if path == "" {
		directory, err := os.MkdirTemp("", "aiext-dev-")
		if err != nil {
			return "", nil, fmt.Errorf("create data directory: %w", err)
		}
		return directory, func() { _ = os.RemoveAll(directory) }, nil
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", nil, fmt.Errorf("resolve data directory: %w", err)
	}
	if err := os.MkdirAll(absolute, 0o755); err != nil {
		return "", nil, fmt.Errorf("create data directory: %w", err)
	}
	return absolute, func() {}, nil
}

// printBridgeMethods 列出清单里声明的桥接方法，不启动进程。
func printBridgeMethods(out io.Writer, item manifest.Manifest) {
	methods := item.Process.Bridge.Methods
	if len(methods) == 0 {
		fmt.Fprintln(out, "no bridge methods declared")
		return
	}
	names := make([]string, 0, len(methods))
	for name := range methods {
		names = append(names, name)
	}
	sort.Strings(names)
	fmt.Fprintln(out, "bridge methods:")
	for _, name := range names {
		if timeout := methods[name].TimeoutMs; timeout > 0 {
			fmt.Fprintf(out, "  %s (timeout %dms)\n", name, timeout)
		} else {
			fmt.Fprintf(out, "  %s\n", name)
		}
	}
}

// extensionProcess 封装子进程的写帧、读帧与退出等待。
type extensionProcess struct {
	command    *exec.Cmd
	stdin      io.WriteCloser
	writer     *bufio.Writer
	frames     <-chan string
	exit       chan struct{}
	exitErr    error
	stdout     io.Writer
	pretty     bool
	stopped    bool
	streaming  bool
	streamDone chan struct{}
}

func newExtensionProcess(command *exec.Cmd, stdin io.WriteCloser, output io.Reader, stdout io.Writer, pretty bool) *extensionProcess {
	frames := make(chan string, 64)
	exit := make(chan struct{})
	process := &extensionProcess{
		command:    command,
		stdin:      stdin,
		writer:     bufio.NewWriter(stdin),
		frames:     frames,
		exit:       exit,
		stdout:     stdout,
		pretty:     pretty,
		streamDone: make(chan struct{}),
	}
	go func() {
		scanner := bufio.NewScanner(output)
		scanner.Buffer(make([]byte, 0, 64*1024), devMaxFrameBytes)
		for scanner.Scan() {
			frames <- scanner.Text()
		}
		close(frames)
	}()
	go func() {
		process.exitErr = command.Wait()
		close(exit)
	}()
	return process
}

// startStreaming 持续把进程帧写到 stdout；常驻模式只能有一个消费者。
func (p *extensionProcess) startStreaming(out io.Writer, pretty bool) {
	if p.streaming {
		return
	}
	p.streaming = true
	go func() {
		for line := range p.frames {
			writeFrame(out, line, pretty)
		}
		close(p.streamDone)
	}()
}

func (p *extensionProcess) waitStream() {
	if !p.streaming {
		return
	}
	timer := time.NewTimer(devShutdownTimeout)
	defer timer.Stop()
	select {
	case <-p.streamDone:
	case <-timer.C:
	}
}

func (p *extensionProcess) send(frame any) error {
	payload, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	if _, err := p.writer.Write(append(payload, '\n')); err != nil {
		return err
	}
	return p.writer.Flush()
}

// call 发送一次请求并打印帧，直到匹配 id 的应答、进程退出或超时。
func (p *extensionProcess) call(method, params string, timeout time.Duration) error {
	request := map[string]any{
		"jsonrpc": "2.0",
		"id":      devRequestID,
		"method":  method,
	}
	request["params"] = json.RawMessage("{}")
	if params != "" {
		request["params"] = json.RawMessage(params)
	}
	if err := p.send(request); err != nil {
		return fmt.Errorf("send %s: %w", method, err)
	}

	deadline := time.NewTimer(timeout)
	defer deadline.Stop()

	for {
		select {
		case line, ok := <-p.frames:
			if !ok {
				return p.exitedBeforeAnswer(method)
			}
			writeFrame(p.stdout, line, p.pretty)
			reply, matched := decodeReply(line)
			if !matched {
				continue
			}
			if reply.Error != nil {
				return fmt.Errorf("%s failed with %d (%s)", method, reply.Error.Code, reply.Error.Message)
			}
			return nil
		case <-p.exit:
			return p.exitedBeforeAnswer(method)
		case <-deadline.C:
			return fmt.Errorf("%w: %s after %s", errDevTimeout, method, timeout)
		}
	}
}

func (p *extensionProcess) exitedBeforeAnswer(method string) error {
	if p.waitExit(time.Second) {
		if p.exitErr != nil {
			return fmt.Errorf("process exited before answering %s: %w", method, p.exitErr)
		}
		return fmt.Errorf("process exited before answering %s", method)
	}
	return fmt.Errorf("process closed stdout before answering %s", method)
}

// drain 打印退出前剩余的帧，直到 stdout 关闭或超时。
func (p *extensionProcess) drain(timeout time.Duration) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case line, ok := <-p.frames:
			if !ok {
				return
			}
			writeFrame(p.stdout, line, p.pretty)
		case <-timer.C:
			return
		}
	}
}

// waitExit 在超时内等待进程退出；timeout<=0 表示只做一次非阻塞检查。
func (p *extensionProcess) waitExit(timeout time.Duration) bool {
	select {
	case <-p.exit:
		return true
	default:
	}
	if timeout <= 0 {
		return false
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-p.exit:
		return true
	case <-timer.C:
		return false
	}
}

// stop 结束进程树，可重复调用。
func (p *extensionProcess) stop() {
	if p.stopped || p.command == nil || p.command.Process == nil {
		return
	}
	p.stopped = true
	_ = p.stdin.Close()
	stopCommandTree(p.command)
}

// stopCommandTree ends a child process and its descendants.
func stopCommandTree(command *exec.Cmd) {
	if command == nil || command.Process == nil {
		return
	}
	if runtime.GOOS == "windows" {
		_ = exec.Command("taskkill", "/PID", strconv.Itoa(command.Process.Pid), "/T", "/F").Run()
	}
	_ = command.Process.Kill()
}

// decodeReply 判断一帧是否是我们发出的请求的应答。
func decodeReply(line string) (rpcReply, bool) {
	var reply rpcReply
	if err := json.Unmarshal([]byte(line), &reply); err != nil {
		return rpcReply{}, false
	}
	if reply.ID == nil || *reply.ID != devRequestID {
		return rpcReply{}, false
	}
	return reply, true
}

// writeFrame 原样或格式化打印一个协议帧。
func writeFrame(out io.Writer, line string, pretty bool) {
	var formatted bytes.Buffer
	var err error
	if pretty {
		err = json.Indent(&formatted, []byte(line), "", "  ")
	} else {
		err = json.Compact(&formatted, []byte(line))
	}
	if err != nil {
		fmt.Fprintln(out, line)
		return
	}
	fmt.Fprintln(out, formatted.String())
}

func initializeFrame(item manifest.Manifest, root string) map[string]any {
	return map[string]any{
		"jsonrpc": "2.0",
		"method":  "initialize",
		"params": map[string]any{
			"protocol":  1,
			"extension": map[string]any{"id": item.ID, "version": item.Version},
			"host":      map[string]any{"name": "aiext", "root": root},
		},
	}
}

func shutdownFrame() map[string]any {
	return map[string]any{"jsonrpc": "2.0", "method": "$/shutdown"}
}

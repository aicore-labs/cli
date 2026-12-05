package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"time"

	"github.com/aicore-labs/ext/install"
	"github.com/aicore-labs/ext/manifest"
)

const usageRunCommand = "usage: aiext run [<dir>] [--list] [--method <name>] " +
	"[--params <json>|--params-file <path|->] [--timeout 10s] [--command <override>] [--pretty]"

const (
	runRequestID       = 1
	runShutdownTimeout = 5 * time.Second
	runMaxFrameBytes   = 4 * 1024 * 1024
	// runStallDelay 是“先观察再冲刷”的窗口。
	//
	// Node/Go 进程收到请求后立刻应答；Python SDK 的读取端是
	// BufferedReader.read(chunk)，会等到 64 KiB 或 EOF 才返回，因此在这个窗口
	// 内没有应答时先发送 $/shutdown 并关闭 stdin，让进程先处理已写入的帧。
	// 三个 SDK 在 $/shutdown 时都会先等正在执行的调用结束，所以应答仍会到达。
	runStallDelay = 500 * time.Millisecond
)

// errRunTimeout 表示进程在超时前没有给出应答。
var errRunTimeout = errors.New("timed out waiting for the process reply")

// runOptions 是 run 子命令的输入。
type runOptions struct {
	dir     string
	list    bool
	method  string
	params  string
	timeout time.Duration
	command string
	pretty  bool
}

// rpcReply 只保留判断应答所需的字段。
type rpcReply struct {
	ID    *int      `json:"id"`
	Error *rpcError `json:"error"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func runExtension(args []string, stdout, stderr io.Writer) int {
	set := newFlagSet("run", usageRunCommand, stderr)
	list := set.Bool("list", false, "list bridge methods without starting the process")
	method := set.String("method", "", "bridge method to call after initialize")
	params := set.String("params", "", "JSON params for --method (defaults to {})")
	paramsFile := set.String("params-file", "", "read JSON params from a file, or - for stdin")
	timeout := set.Duration("timeout", 10*time.Second, "how long to wait for the reply")
	command := set.String("command", "", "override the resolved process command")
	pretty := set.Bool("pretty", false, "indent JSON frames for humans")

	positionals, code, ok := parseFlagsWithPositional(set, args)
	if !ok {
		return code
	}
	if len(positionals) > 1 {
		return usageErrorf(set, stderr, "run accepts at most one <dir> argument")
	}
	if *list && *method != "" {
		return usageErrorf(set, stderr, "--list and --method are mutually exclusive")
	}
	if *params != "" && *paramsFile != "" {
		return usageErrorf(set, stderr, "--params and --params-file are mutually exclusive")
	}
	paramsJSON := ""
	if !*list {
		var err error
		paramsJSON, err = readRunParams(*params, *paramsFile)
		if errors.Is(err, errInvalidRunParams) {
			return usageErrorf(set, stderr, "%v", err)
		}
		if err != nil {
			return failf(stderr, "%v", err)
		}
	}
	if *timeout <= 0 {
		return usageErrorf(set, stderr, "--timeout must be positive")
	}

	options := runOptions{
		dir:     targetOrDefault(firstPositional(positionals)),
		list:    *list,
		method:  *method,
		params:  paramsJSON,
		timeout: *timeout,
		command: *command,
		pretty:  *pretty,
	}
	if err := runExtensionProcess(options, stdout, stderr); err != nil {
		return failf(stderr, "%v", err)
	}
	return ExitOK
}

// errInvalidRunParams 表示参数 JSON 非法，属于用法错误。
var errInvalidRunParams = errors.New("invalid params")

// readRunParams 合并 --params / --params-file 并校验 JSON。
func readRunParams(inline, file string) (string, error) {
	if file == "" {
		if inline != "" && !json.Valid([]byte(inline)) {
			return "", fmt.Errorf("%w: --params must be valid JSON", errInvalidRunParams)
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
		return "", fmt.Errorf("%w: params file %q must contain valid JSON", errInvalidRunParams, file)
	}
	return string(data), nil
}

// runExtensionProcess 启动扩展进程，走一遍 initialize → 可选调用 → $/shutdown。
func runExtensionProcess(options runOptions, stdout, stderr io.Writer) error {
	item, root, err := install.LoadManifest(options.dir)
	if err != nil {
		return err
	}
	if item.Process == nil {
		return fmt.Errorf("%s has no process section; run needs a manifest with process", options.dir)
	}
	if options.list {
		printBridgeMethods(stdout, item)
		return nil
	}
	if root, err = filepath.Abs(root); err != nil {
		return fmt.Errorf("resolve package root: %w", err)
	}

	spec, err := resolveProcessCommand(item, root, options.command)
	if err != nil {
		return err
	}
	dataDirectory, err := os.MkdirTemp("", "aiext-run-")
	if err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(dataDirectory) }()

	command := exec.Command(spec.path, spec.args...)
	command.Dir = processWorkingDirectory(item, root)
	command.Env = processEnvironment(item, root, dataDirectory)
	command.Stderr = stderr

	stdin, err := command.StdinPipe()
	if err != nil {
		return fmt.Errorf("open stdin: %w", err)
	}
	stdoutPipe, err := command.StdoutPipe()
	if err != nil {
		return fmt.Errorf("open stdout: %w", err)
	}
	if err := command.Start(); err != nil {
		return fmt.Errorf("start %s: %w", spec.path, err)
	}

	process := newExtensionProcess(command, stdin, stdoutPipe, stdout, options.pretty)
	defer process.stop()

	if err := process.send(initializeFrame(item, root)); err != nil {
		return fmt.Errorf("send initialize: %w", err)
	}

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
		callErr = process.call(options.method, options.params, options.timeout, func() {
			_ = sendShutdown()
		})
	}
	if errors.Is(callErr, errRunTimeout) {
		// A stuck process never reads $/shutdown; kill the tree right away.
		process.stop()
		return callErr
	}

	if err := sendShutdown(); err != nil && callErr == nil {
		callErr = fmt.Errorf("send $/shutdown: %w", err)
	}
	process.drain(runShutdownTimeout)
	if !process.waitExit(0) {
		process.stop()
	}
	return callErr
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
	command *exec.Cmd
	stdin   io.WriteCloser
	writer  *bufio.Writer
	frames  <-chan string
	exit    chan struct{}
	exitErr error
	stdout  io.Writer
	pretty  bool
	stopped bool
}

func newExtensionProcess(command *exec.Cmd, stdin io.WriteCloser, output io.Reader, stdout io.Writer, pretty bool) *extensionProcess {
	frames := make(chan string, 64)
	exit := make(chan struct{})
	process := &extensionProcess{
		command: command,
		stdin:   stdin,
		writer:  bufio.NewWriter(stdin),
		frames:  frames,
		exit:    exit,
		stdout:  stdout,
		pretty:  pretty,
	}
	go func() {
		scanner := bufio.NewScanner(output)
		scanner.Buffer(make([]byte, 0, 64*1024), runMaxFrameBytes)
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
//
// onStall 在 runStallDelay 内没有任何应答时触发一次，用于冲刷只在大块读取后
// 才处理输入的运行时（见 runStallDelay 的说明）。
func (p *extensionProcess) call(method, params string, timeout time.Duration, onStall func()) error {
	request := map[string]any{
		"jsonrpc": "2.0",
		"id":      runRequestID,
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
	stall := time.NewTimer(runStallDelay)
	defer stall.Stop()
	stallChannel := stall.C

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
		case <-stallChannel:
			stallChannel = nil
			onStall()
		case <-deadline.C:
			return fmt.Errorf("%w: %s after %s", errRunTimeout, method, timeout)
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
	if runtime.GOOS == "windows" {
		_ = exec.Command("taskkill", "/PID", strconv.Itoa(p.command.Process.Pid), "/T", "/F").Run()
	}
	_ = p.command.Process.Kill()
}

// decodeReply 判断一帧是否是我们发出的请求的应答。
func decodeReply(line string) (rpcReply, bool) {
	var reply rpcReply
	if err := json.Unmarshal([]byte(line), &reply); err != nil {
		return rpcReply{}, false
	}
	if reply.ID == nil || *reply.ID != runRequestID {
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

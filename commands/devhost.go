package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/aicore-labs/ext/install"
	"github.com/aicore-labs/ext/manifest"
)

const defaultDevURL = "http://127.0.0.1:5173"

// runDevHost prepares everything Agent Studio needs for development:
// builds the process, makes sure the UI entry exists, starts Vite and points
// ui.devUrl at it. The host owns the extension process, so dev does not start
// a second one.
func runDevHost(options devOptions, stdout, stderr io.Writer) error {
	item, root, err := install.LoadManifest(options.dir)
	if err != nil {
		return err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolve package root: %w", err)
	}
	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stopSignals()

	if err := ensureDevPython(ctx, root, item, options, stderr); err != nil {
		return err
	}
	// Install UI dependencies first: the Node process build needs node_modules.
	if err := ensureDevUI(root, item, stderr); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	if ctx.Err() != nil {
		return nil
	}
	if item.Process != nil && !options.noBuild {
		if err := buildProcessForDev(root, item, options.build, stderr); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			entry := filepath.Join(root, filepath.FromSlash(expandPlatformEntry(item.Process.Entry)))
			if !isWindowsBinaryLock(err) || !fileExists(entry) {
				return err
			}
			fmt.Fprintf(stderr, "dev: process is locked by Agent Studio; continuing with the existing binary: %v\n", err)
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	devURL, cleanupURL, err := ensureDevURL(root)
	if err != nil {
		return err
	}
	defer cleanupURL()

	server, err := startDevUIServer(ctx, root, devURL, stderr)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	defer server.stop()

	fmt.Fprintf(stdout, "dev: UI ready at %s\n", devURL)
	if item.Process != nil {
		entry := filepath.Join(root, filepath.FromSlash(expandPlatformEntry(item.Process.Entry)))
		fmt.Fprintf(stdout, "dev: process entry %s\n", entry)
	}
	fmt.Fprintf(stdout, "dev: Agent Studio -> 扩展 -> 开发目录 -> %s\n", root)
	fmt.Fprintln(stdout, "dev: Ctrl+C stops the UI server and restores manifest.json")

	changes := make(chan struct{}, 1)
	var watchCancel context.CancelFunc
	startWatch := func(root string, item manifest.Manifest) {
		if watchCancel != nil {
			watchCancel()
			watchCancel = nil
		}
		if !options.watch || options.noBuild || item.Process == nil {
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
		select {
		case <-ctx.Done():
			return nil
		case err := <-server.exit:
			if err != nil && ctx.Err() == nil {
				fmt.Fprintf(stderr, "dev: UI dev server exited: %v\n", err)
			}
			return nil
		case <-changes:
			nextItem, nextRoot, err := install.LoadManifest(options.dir)
			if err != nil {
				fmt.Fprintf(stderr, "dev: reload manifest failed; keeping the current state: %v\n", err)
				continue
			}
			nextRoot, err = filepath.Abs(nextRoot)
			if err != nil {
				fmt.Fprintf(stderr, "dev: resolve package root failed; keeping the current state: %v\n", err)
				continue
			}
			if nextItem.Process == nil {
				item, root = nextItem, nextRoot
				continue
			}
			if err := buildProcessForDev(nextRoot, nextItem, options.build, stderr); err != nil {
				fmt.Fprintf(stderr, "dev: build failed; keeping the previous binary: %v\n", err)
				continue
			}
			fmt.Fprintln(stderr, "dev: process rebuilt; Agent Studio will restart the extension")
			item, root = nextItem, nextRoot
			startWatch(root, item)
		}
	}
}

func buildProcessForDev(root string, item manifest.Manifest, override string, stderr io.Writer) error {
	err := buildProcess("dev", root, item, override, stderr)
	if !isWindowsBinaryLock(err) {
		return err
	}
	return fmt.Errorf("%w\nhint: stop the extension in Agent Studio before rebuilding; Windows locks the running binary", err)
}

func isWindowsBinaryLock(err error) bool {
	if err == nil || runtime.GOOS != "windows" {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "access is denied") ||
		strings.Contains(message, "being used by another process")
}

// ensureDevUI installs dependencies and creates the first packaged UI when it
// is missing. That keeps a fresh project installable in the current host, which
// still validates ui.entry before it honors ui.devUrl.
func ensureDevUI(root string, item manifest.Manifest, stderr io.Writer) error {
	if item.UI.Type != manifest.UITypeBundled {
		return fmt.Errorf("aiext dev manages bundled UI only; %s uses ui.type %q", item.ID, item.UI.Type)
	}
	if strings.TrimSpace(item.UI.Entry) == "" {
		return errors.New("bundled UI has no ui.entry")
	}
	scripts, err := packageScripts(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errors.New("no package.json: aiext dev needs a UI source project; use aiext pack for a prebuilt UI")
		}
		return fmt.Errorf("read package.json: %w", err)
	}
	if strings.TrimSpace(scripts["dev"]) == "" {
		return errors.New("package.json has no dev script; cannot start the UI dev server")
	}
	if !dirExists(filepath.Join(root, "node_modules")) {
		if err := installUIDependencies(root, stderr); err != nil {
			return err
		}
	}
	entry := filepath.Join(root, filepath.FromSlash(item.UI.Entry))
	if !fileExists(entry) {
		if err := buildBundledUI("dev", root, item, stderr); err != nil {
			return err
		}
		if !fileExists(entry) {
			return fmt.Errorf("UI build did not create %s; check the build script", item.UI.Entry)
		}
	}
	return nil
}

func installUIDependencies(root string, stderr io.Writer) error {
	npm, err := exec.LookPath("npm")
	if err != nil {
		return errors.New("npm was not found: install Node.js and npm on PATH")
	}
	fmt.Fprintln(stderr, "dev: installing UI dependencies")
	command := exec.Command(npm, "install")
	command.Dir = root
	command.Stdout = stderr
	command.Stderr = stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("npm install failed: %w", err)
	}
	return nil
}

// ensureDevURL returns the configured dev URL, adding the default one when the
// manifest has no ui.devUrl. The cleanup restores the original manifest (or
// removes only the field when the user edited it meanwhile).
func ensureDevURL(root string) (string, func(), error) {
	path := filepath.Join(root, "manifest.json")
	original, err := os.ReadFile(path)
	if err != nil {
		return "", nil, fmt.Errorf("read manifest.json: %w", err)
	}
	document, err := readJSONDocument(path)
	if err != nil {
		return "", nil, err
	}
	ui, _ := document["ui"].(map[string]any)
	if ui == nil {
		return "", nil, errors.New("manifest has no ui section")
	}
	if existing, ok := ui["devUrl"].(string); ok && strings.TrimSpace(existing) != "" {
		if existing != defaultDevURL {
			return existing, func() {}, nil
		}
		// Clean up a stale default left by an interrupted earlier run.
		return existing, func() { removeManifestDevURL(path) }, nil
	}
	ui["devUrl"] = defaultDevURL
	if err := writeJSONDocument(path, document); err != nil {
		return "", nil, err
	}
	written, err := os.ReadFile(path)
	if err != nil {
		_ = os.WriteFile(path, original, 0o644)
		return "", nil, err
	}
	cleanup := func() {
		current, err := os.ReadFile(path)
		if err != nil {
			return
		}
		if bytes.Equal(current, written) {
			_ = os.WriteFile(path, original, 0o644)
			return
		}
		removeManifestDevURL(path)
	}
	return defaultDevURL, cleanup, nil
}

func removeManifestDevURL(path string) {
	document, err := readJSONDocument(path)
	if err != nil {
		return
	}
	ui, _ := document["ui"].(map[string]any)
	if ui == nil {
		return
	}
	if _, ok := ui["devUrl"]; !ok {
		return
	}
	delete(ui, "devUrl")
	_ = writeJSONDocument(path, document)
}

type devUIServer struct {
	command *exec.Cmd
	exit    chan error
}

func (s *devUIServer) stop() {
	if s == nil || s.command == nil {
		return
	}
	stopCommandTree(s.command)
}

func startDevUIServer(ctx context.Context, root, devURL string, stderr io.Writer) (*devUIServer, error) {
	parsed, err := url.Parse(devURL)
	if err != nil || parsed.Host == "" {
		return nil, fmt.Errorf("invalid ui.devUrl %q", devURL)
	}
	if parsed.Scheme != "http" {
		return nil, fmt.Errorf("aiext dev starts a local HTTP UI; ui.devUrl is %q", devURL)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	host := parsed.Hostname()
	port := parsed.Port()
	if port == "" {
		port = "5173"
	}
	npm, err := exec.LookPath("npm")
	if err != nil {
		return nil, errors.New("npm was not found: starting the UI dev server needs Node.js and npm on PATH")
	}
	command := exec.Command(npm, "run", "dev", "--", "--host", host, "--port", port, "--strictPort")
	command.Dir = root
	command.Stdout = stderr
	command.Stderr = stderr
	if err := command.Start(); err != nil {
		return nil, fmt.Errorf("start UI dev server: %w", err)
	}
	server := &devUIServer{command: command, exit: make(chan error, 1)}
	go func() { server.exit <- command.Wait() }()
	if err := waitForPort(ctx, host, port, server.exit, 30*time.Second); err != nil {
		server.stop()
		return nil, err
	}
	return server, nil
}

func waitForPort(ctx context.Context, host, port string, exit <-chan error, timeout time.Duration) error {
	address := net.JoinHostPort(host, port)
	deadline := time.Now().Add(timeout)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-exit:
			return fmt.Errorf("UI dev server exited before it was ready: %v", err)
		default:
		}
		connection, err := net.DialTimeout("tcp", address, 250*time.Millisecond)
		if err == nil {
			_ = connection.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for the UI dev server at %s", address)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

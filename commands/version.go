package cli

import (
	"fmt"
	"io"
	"runtime"
	"runtime/debug"
)

// appVersion 可在发布构建时用 -ldflags "-X github.com/aicore-labs/cli/commands.appVersion=0.2.0" 覆盖。
var appVersion = "dev"

const usageVersion = "usage: aiext --version [--json]"

type versionInfo struct {
	Version   string `json:"version"`
	GoVersion string `json:"goVersion"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Commit    string `json:"commit,omitempty"`
}

func currentVersion() versionInfo {
	info := versionInfo{Version: appVersion, GoVersion: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH}
	build, ok := debug.ReadBuildInfo()
	if !ok {
		return info
	}
	if info.Version == "dev" && build.Main.Version != "" && build.Main.Version != "(devel)" {
		info.Version = build.Main.Version
	}
	for _, setting := range build.Settings {
		switch setting.Key {
		case "vcs.revision":
			info.Commit = setting.Value
			if len(info.Commit) > 12 {
				info.Commit = info.Commit[:12]
			}
		case "vcs.modified":
			if setting.Value == "true" && info.Commit != "" {
				info.Commit += "+dirty"
			}
		}
	}
	return info
}

func runVersion(args []string, stdout, stderr io.Writer) int {
	set := newFlagSet("version", usageVersion, stderr)
	jsonOut := set.Bool("json", false, "emit a structured JSON result")

	positionals, code, ok := parseFlagsWithPositional(set, args)
	if !ok {
		return code
	}
	if len(positionals) != 0 {
		return usageErrorf(set, stderr, "version accepts no positional arguments")
	}

	info := currentVersion()
	if *jsonOut {
		if err := writeJSON(stdout, info); err != nil {
			return failf(stderr, "encode version: %v", err)
		}
		return ExitOK
	}
	fmt.Fprintf(stdout, "aiext %s\n", info.Version)
	fmt.Fprintf(stdout, "go %s %s/%s\n", info.GoVersion, info.OS, info.Arch)
	if info.Commit != "" {
		fmt.Fprintf(stdout, "commit %s\n", info.Commit)
	}
	return ExitOK
}

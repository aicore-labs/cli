package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/aicore-labs/ext/manifest"
)

const usageCheck = "usage: aiext check [<dir|zip>] [--json | --quiet]"

// checkResult 是 check --json 的稳定输出结构。
type checkResult struct {
	Target   string             `json:"target"`
	OK       bool               `json:"ok"`
	ID       string             `json:"id,omitempty"`
	Name     string             `json:"name,omitempty"`
	Version  string             `json:"version,omitempty"`
	Kind     string             `json:"kind,omitempty"`
	Manifest *manifest.Manifest `json:"manifest,omitempty"`
	Problems []string           `json:"problems,omitempty"`
}

func runCheck(args []string, stdout, stderr io.Writer) int {
	set := newFlagSet("check", usageCheck, stderr)
	jsonOut := set.Bool("json", false, "emit a structured JSON result")
	quiet := set.Bool("quiet", false, "suppress success output")

	positionals, code, ok := parseFlagsWithPositional(set, args)
	if !ok {
		return code
	}
	if len(positionals) > 1 {
		return usageErrorf(set, stderr, "check accepts at most one <dir|zip> argument")
	}
	if *jsonOut && *quiet {
		return usageErrorf(set, stderr, "--json and --quiet are mutually exclusive")
	}
	target := targetOrDefault(firstPositional(positionals))

	item, loadErr := loadTarget(target)
	result := checkResult{Target: target, OK: loadErr == nil}
	if loadErr != nil {
		result.Problems = problemsOf(loadErr)
	} else {
		normalized := item
		result.ID = item.ID
		result.Name = item.Name
		result.Version = item.Version
		result.Kind = item.Kind
		result.Manifest = &normalized
	}

	if *jsonOut {
		if err := writeJSON(stdout, result); err != nil {
			return failf(stderr, "encode result: %v", err)
		}
		if loadErr != nil {
			return ExitFailure
		}
		return ExitOK
	}

	if loadErr != nil {
		return reportError(stderr, target, loadErr)
	}
	if !*quiet {
		printInspect(stdout, item)
	}
	return ExitOK
}

func firstPositional(positionals []string) string {
	if len(positionals) == 0 {
		return ""
	}
	return positionals[0]
}

func printInspect(w io.Writer, item manifest.Manifest) {
	fmt.Fprintf(w, "id:          %s\n", item.ID)
	fmt.Fprintf(w, "name:        %s\n", item.Name)
	fmt.Fprintf(w, "version:     %s\n", item.Version)
	fmt.Fprintf(w, "kind:        %s\n", item.Kind)
	fmt.Fprintf(w, "ui.type:     %s\n", item.UI.Type)
	if item.UI.Entry != "" {
		fmt.Fprintf(w, "ui.entry:    %s\n", item.UI.Entry)
	}
	fmt.Fprintf(w, "runtime:     %s\n", runtimeSummary(item.Runtime))
	fmt.Fprintf(w, "process:     %s\n", processSummary(item.Process))
	fmt.Fprintf(w, "agent tools: %d\n", len(item.Agent.Tools))
	for _, tool := range item.Agent.Tools {
		fmt.Fprintf(w, "  - %s handler=%s method=%s\n",
			manifest.ToolName(item.ID, tool.Name), tool.Handler.Kind, tool.Handler.Method)
	}
	fmt.Fprintf(w, "permissions: %s\n", permissionsSummary(item.Permissions))
}

func runtimeSummary(runtime *manifest.Runtime) string {
	if runtime == nil {
		return "-"
	}
	if runtime.Constraint == "" {
		return runtime.Kind
	}
	return runtime.Kind + " " + runtime.Constraint
}

func processSummary(process *manifest.Process) string {
	if process == nil {
		return "-"
	}
	parts := []string{process.Mode, "entry=" + process.Entry}
	if process.Start != "" {
		parts = append(parts, "start="+process.Start)
	}
	if len(process.Args) > 0 {
		parts = append(parts, fmt.Sprintf("args=%d", len(process.Args)))
	}
	if len(process.Env) > 0 {
		parts = append(parts, fmt.Sprintf("env=%d", len(process.Env)))
	}
	if len(process.Bridge.Methods) > 0 {
		parts = append(parts, fmt.Sprintf("bridge.methods=%d", len(process.Bridge.Methods)))
	}
	return strings.Join(parts, " ")
}

func permissionsSummary(permissions manifest.Permissions) string {
	parts := []string{"storage=" + permissions.Storage}
	flags := []struct {
		enabled bool
		name    string
	}{
		{permissions.AgentTools, "agentTools"},
		{permissions.OpenExternal, "openExternal"},
		{permissions.Notifications, "notifications"},
		{permissions.Popups, "popups"},
		{permissions.ClipboardWrite, "clipboardWrite"},
	}
	for _, flag := range flags {
		if flag.enabled {
			parts = append(parts, flag.name)
		}
	}
	if len(permissions.Network) > 0 {
		parts = append(parts, fmt.Sprintf("network=%d", len(permissions.Network)))
	}
	return strings.Join(parts, " ")
}

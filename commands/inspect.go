package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/aicore-labs/ext/manifest"
)

const usageInspect = "usage: agentstudio-ext inspect <zip|dir> [--json]"

func runInspect(args []string, stdout, stderr io.Writer) int {
	set := newFlagSet("inspect", usageInspect, stderr)
	jsonOut := set.Bool("json", false, "emit the normalized manifest as JSON")

	positionals, code, ok := parseFlagsWithPositional(set, args)
	if !ok {
		return code
	}
	if len(positionals) != 1 {
		return usageErrorf(set, stderr, "inspect requires exactly one <zip|dir> argument")
	}
	target := positionals[0]

	item, err := loadTarget(target)
	if err != nil {
		return reportError(stderr, target, err)
	}
	if *jsonOut {
		if err := writeJSON(stdout, item); err != nil {
			return failf(stderr, "encode manifest: %v", err)
		}
		return ExitOK
	}

	printInspect(stdout, item)
	return ExitOK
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

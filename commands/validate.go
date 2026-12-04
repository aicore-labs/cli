package cli

import (
	"fmt"
	"io"
)

const usageValidate = "usage: agentstudio-ext validate <dir|zip> [--json]"

// validateResult 是 --json 输出的结构。
type validateResult struct {
	Target   string   `json:"target"`
	OK       bool     `json:"ok"`
	ID       string   `json:"id,omitempty"`
	Name     string   `json:"name,omitempty"`
	Version  string   `json:"version,omitempty"`
	Kind     string   `json:"kind,omitempty"`
	Problems []string `json:"problems,omitempty"`
}

func runValidate(args []string, stdout, stderr io.Writer) int {
	set := newFlagSet("validate", usageValidate, stderr)
	jsonOut := set.Bool("json", false, "emit a structured JSON result")

	positionals, code, ok := parseFlagsWithPositional(set, args)
	if !ok {
		return code
	}
	if len(positionals) != 1 {
		return usageErrorf(set, stderr, "validate requires exactly one <dir|zip> argument")
	}
	target := positionals[0]

	item, loadErr := loadTarget(target)
	result := validateResult{Target: target, OK: loadErr == nil}
	if loadErr != nil {
		result.Problems = problemsOf(loadErr)
	} else {
		result.ID = item.ID
		result.Name = item.Name
		result.Version = item.Version
		result.Kind = item.Kind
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
	fmt.Fprintf(stdout, "ok: %s@%s (%s)\n", item.ID, item.Version, item.Name)
	return ExitOK
}

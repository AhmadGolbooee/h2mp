package cli

import (
	"encoding/json"
	"fmt"
	"io"

	"h2mp.local/h2mp/internal/version"
)

const usageText = `Usage:
  h2mp [--help] <command> [options]

Commands:
  version     Print build version information
  help        Show this help

Options:
  --help, -h  Show this help
`

const versionUsageText = `Usage:
  h2mp version [--json]

Print build version information. Use --json for machine-readable output.
`

// Run executes the placeholder h2mp CLI and returns the process exit code.
// It performs no network, listener, host-mutation, or file-write operations.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = io.WriteString(stderr, usageText)
		return 2
	}

	switch args[0] {
	case "-h", "--help", "help":
		if len(args) != 1 {
			_, _ = fmt.Fprintln(stderr, "error: help takes no arguments")
			return 2
		}
		_, _ = io.WriteString(stdout, usageText)
		return 0
	case "version":
		return runVersion(args[1:], stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usageText)
		return 2
	}
}

func runVersion(args []string, stdout, stderr io.Writer) int {
	jsonOutput := false
	for _, arg := range args {
		switch arg {
		case "--json":
			jsonOutput = true
		case "-h", "--help":
			_, _ = io.WriteString(stdout, versionUsageText)
			return 0
		default:
			_, _ = fmt.Fprintf(stderr, "unknown option %q for version\n\n%s", arg, versionUsageText)
			return 2
		}
	}

	info := version.Build()
	if jsonOutput {
		encoder := json.NewEncoder(stdout)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(info); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: write version output: %v\n", err)
			return 1
		}
		return 0
	}

	_, _ = fmt.Fprintln(stdout, info.String())
	return 0
}

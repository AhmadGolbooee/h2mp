package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"h2mp.local/h2mp/internal/version"
)

const usageText = `Usage:
  h2mp [global options] <command> [options]

Commands:
  version      Print build version information
  help         Show this help
  init         Local-only first-run bootstrap (TTY or --secret-fd secret delivery)
  status       Show authenticated system health summary
  doctor       Run redacted local/remote configuration checks
  auth         login | logout | me | change-password
  server       list | add | show | health | agent | token | revoke | remove | operations
  instance     list | create | show | delete | start | stop | restart | status
  config       show | validate | diff | rollback | apply
  user         list | show | create | update | enable | disable | delete | rotate-credential | kick
  subscription list | show | create | update | delete | rotate | render
  operation    list | show | cancel | retry
  audit        list
  apikey       list | show | create | rotate | revoke
  profile      list | show | create | update | delete
  backup       list | show | create | verify | preview | restore | delete | restore-history
  restore      Local break-glass offline restore-to-DB (requires root, services stopped)
  update       verify --bundle --public-key | status | apply (use h2mp-helper upgrade)

Deferred (not implemented in M11):
  cert, firewall, job, notify, generated SDK/M9 CLI parity (F-14)

Global options:
  --context <name>       Context name (env H2MP_CONTEXT, default "default")
  --output table|json    Output format (default table; env H2MP_OUTPUT)
  --config <path>        Context file path (env H2MP_CONFIG)
  --yes, -y              Confirm destructive operations non-interactively
  --wait                 Wait for enqueued operations to reach a terminal state
  --help, -h             Show help

Authentication/context:
  Context files are stored with mode 0600 and contain only URL, tenant slug,
  CA/token references and session-file references; raw tokens/passwords are
  never stored in the context file or accepted in argv. Provide secrets via
  --*-env, --*-fd, --*-stdin or an interactive TTY prompt. H2MP_TOKEN or
  H2MP_API_KEY may supply a Bearer API key. Non-loopback URLs require HTTPS.

Exit codes:
  0 success; 1 request/runtime error; 2 usage/validation/confirmation;
  3 unauthenticated/forbidden; 4 not found; 5 conflict/precondition;
  6 rate limited
`

const versionUsageText = `Usage:
  h2mp version [--json]

Print build version information. Use --json for machine-readable output.
`

type globalOptions struct {
	contextName string
	output      string
	configPath  string
	yes         bool
	wait        bool
	help        bool
}

type commandContext struct {
	globals  *globalOptions
	stdout   io.Writer
	stderr   io.Writer
	secretFD int
}

// Run executes the h2mp CLI and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	globals, rest, err := parseGlobals(args)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	if globals.output != "table" && globals.output != "json" {
		_, _ = fmt.Fprintf(stderr, "error: --output must be table or json\n")
		return 2
	}
	if globals.help || len(rest) == 0 {
		if globals.help {
			_, _ = io.WriteString(stdout, usageText)
			return 0
		}
		_, _ = io.WriteString(stderr, usageText)
		return 2
	}
	ctx := &commandContext{globals: globals, stdout: stdout, stderr: stderr}
	command := rest[0]
	cmdArgs := rest[1:]
	var runErr error
	switch command {
	case "-h", "--help", "help":
		if len(cmdArgs) != 0 {
			_, _ = fmt.Fprintln(stderr, "error: help takes no arguments")
			return 2
		}
		_, _ = io.WriteString(stdout, usageText)
		return 0
	case "version":
		return runVersion(cmdArgs, stdout, stderr)
	case "init":
		runErr = runInit(ctx, cmdArgs)
	case "status":
		runErr = runStatus(ctx, cmdArgs)
	case "doctor":
		runErr = runDoctor(ctx, cmdArgs)
	case "auth":
		runErr = runAuth(ctx, cmdArgs)
	case "server":
		runErr = runServer(ctx, cmdArgs)
	case "instance":
		runErr = runInstance(ctx, cmdArgs)
	case "config":
		runErr = runConfig(ctx, cmdArgs)
	case "user":
		runErr = runUser(ctx, cmdArgs)
	case "subscription":
		runErr = runSubscription(ctx, cmdArgs)
	case "operation":
		runErr = runOperation(ctx, cmdArgs)
	case "audit":
		runErr = runAudit(ctx, cmdArgs)
	case "apikey":
		runErr = runAPIKey(ctx, cmdArgs)
	case "profile":
		runErr = runProfile(ctx, cmdArgs)
	case "backup":
		runErr = runBackup(ctx, cmdArgs)
	case "restore":
		runErr = runRestore(ctx, cmdArgs)
	case "update":
		runErr = runUpdate(ctx, cmdArgs)
	case "cert", "firewall", "job", "notify":
		_, _ = fmt.Fprintf(stderr, "error: %s commands are deferred and not implemented in M11 (F-14/M12+ scope)\n", command)
		return 2
	default:
		_, _ = fmt.Fprintf(stderr, "unknown command %q\n\n%s", command, usageText)
		return 2
	}
	if runErr != nil {
		return reportError(stderr, runErr)
	}
	return 0
}

func reportError(stderr io.Writer, err error) int {
	var ce *cliError
	if errors.As(err, &ce) {
		if ce.code != "" {
			_, _ = fmt.Fprintf(stderr, "error [%s]: %s\n", ce.code, ce.message)
		} else {
			_, _ = fmt.Fprintf(stderr, "error: %s\n", ce.message)
		}
		if ce.exit == 0 {
			return 1
		}
		return ce.exit
	}
	_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
	return 1
}

func parseGlobals(args []string) (*globalOptions, []string, error) {
	g := &globalOptions{output: strings.ToLower(strings.TrimSpace(getenvDefault("H2MP_OUTPUT", "table")))}
	var rest []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			rest = append(rest, args[i:]...)
			break
		}
		nextValue := func(name string) (string, error) {
			if idx := strings.IndexByte(arg, '='); idx >= 0 {
				return arg[idx+1:], nil
			}
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s requires a value", name)
			}
			i++
			return args[i], nil
		}
		switch {
		case arg == "--help" || arg == "-h":
			g.help = true
		case arg == "--yes" || arg == "-y":
			g.yes = true
		case arg == "--wait":
			g.wait = true
		case arg == "--context" || strings.HasPrefix(arg, "--context="):
			val, err := nextValue("--context")
			if err != nil {
				return nil, nil, err
			}
			g.contextName = val
		case arg == "--output" || strings.HasPrefix(arg, "--output="):
			val, err := nextValue("--output")
			if err != nil {
				return nil, nil, err
			}
			g.output = strings.ToLower(strings.TrimSpace(val))
		case arg == "--config" || strings.HasPrefix(arg, "--config="):
			val, err := nextValue("--config")
			if err != nil {
				return nil, nil, err
			}
			g.configPath = val
		default:
			rest = append(rest, arg)
		}
	}
	return g, rest, nil
}

func getenvDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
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

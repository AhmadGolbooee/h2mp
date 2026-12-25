package main

import (
	"fmt"
	"os"
	"strings"

	"h2mp.local/h2mp/internal/release"
)

// runWizardEnroll prints the exact CP-side and node-side commands for Stage 4
// (node enrollment, spec §5). The wizard never transfers secrets between
// hosts itself: the one-time token is shown once for out-of-band transfer and
// the node-side install consumes it via 0600 file or fd.
func runWizardEnroll(args []string) int {
	stderr := os.Stderr
	// Node-side invocations use the helper install flag set; dispatch them
	// before the CP-side parser so their flags are not rejected as unknown.
	helpRequested, nodeSideRequested := false, false
	for _, arg := range args {
		switch arg {
		case "--help", "-h":
			helpRequested = true
		case "--node-side":
			nodeSideRequested = true
		}
	}
	if nodeSideRequested && !helpRequested {
		return enrollNodeSide(args, stderr)
	}
	nodeSide := false
	apiKeyEnv := ""
	baseURL := ""
	serverName := ""
	ttl := 900
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--help", "-h":
			fmt.Println(`h2mp-wizard enroll — guided remote-node enrollment

Usage:
  h2mp-wizard enroll [--api-key-env NAME] [--url CP_URL] [--server NAME] [--ttl SECONDS]
  h2mp-wizard enroll --node-side --bundle DIR --public-key FILE --control-plane URL
                     (--enrollment-token-file FILE | --enrollment-token-fd N)

CP side: creates a remote server entry + one-time enrollment token (shown
once, never logged). Node side: installs the agent bundle and enrolls.`)
			return 0
		case "--node-side":
			nodeSide = true
		case "--api-key-env":
			if i+1 >= len(args) {
				return usageError("--api-key-env requires a variable name")
			}
			i++
			apiKeyEnv = args[i]
		case "--url":
			if i+1 >= len(args) {
				return usageError("--url requires a value")
			}
			i++
			baseURL = strings.TrimRight(args[i], "/")
		case "--server":
			if i+1 >= len(args) {
				return usageError("--server requires a value")
			}
			i++
			serverName = strings.TrimSpace(args[i])
		case "--ttl":
			if i+1 >= len(args) {
				return usageError("--ttl requires seconds")
			}
			i++
			if _, err := fmt.Sscanf(args[i], "%d", &ttl); err != nil || ttl < 60 || ttl > 86400 {
				return usageError("--ttl must be 60..86400 seconds")
			}
		default:
			return usageError(fmt.Sprintf("unknown flag %q", args[i]))
		}
	}
	if nodeSide {
		return enrollNodeSide(args, stderr)
	}
	if baseURL == "" {
		baseURL = "http://127.0.0.1:8080"
	}
	apiKey := ""
	if apiKeyEnv != "" {
		value, err := readSecretEnv(apiKeyEnv)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		apiKey = value
	}
	client := newAPIClient(baseURL, apiKey)
	if apiKey == "" {
		fmt.Fprintln(stderr, "error: --api-key-env is required for the CP side (or use --node-side with a token file)")
		return 2
	}
	name := serverName
	if name == "" {
		fmt.Fprintln(stderr, "error: --server is required (the remote node name)")
		return 2
	}
	var server serverOut
	// Reuse an existing remote server entry with the same name when present.
	servers, listErr := client.listServers()
	if listErr != nil {
		fmt.Fprintf(stderr, "error: listing servers failed: %v\n", listErr)
		return 1
	}
	for _, s := range servers {
		if s.Name == name {
			server = s
			break
		}
	}
	if server.ID == "" {
		body := map[string]any{"name": name}
		if err := client.do("POST", "/api/v1/servers", body, &server); err != nil {
			fmt.Fprintf(stderr, "error: creating the remote server failed: %v\n", err)
			return 1
		}
		fmt.Fprintf(os.Stdout, "  remote server %q created (id %s)\n", name, server.ID)
	}
	token, tokenErr := client.createEnrollmentToken(server.ID, ttl)
	if tokenErr != nil {
		fmt.Fprintf(stderr, "error: creating the enrollment token failed: %v\n", tokenErr)
		return 1
	}
	fmt.Fprint(os.Stdout, `
=== CP side complete ===
Enrollment token (ONE-TIME, expires per TTL; shown once, never logged):

`)
	fmt.Fprintf(os.Stdout, "  %s\n", str(token["token"]))
	fmt.Fprint(os.Stdout, `
Transfer out-of-band to the node host (scp/paste), then run ON THE NODE:

  sudo h2mp-wizard enroll --node-side \
    --bundle /path/to/h2mp-agent-<ver>-linux-amd64 \
    --public-key /path/to/release.pub \
    --control-plane https://<panel-host> \
    --enrollment-token-file /root/enrollment-token   # 0600, delete after use

Verification after the node starts:
  - CP:  GET /api/v1/servers/{id}/health  (or `+"`h2mp server health <id>`"+`)
  - node: h2mp-helper doctor --mode agent
The node mTLS key is generated ON the node; only the CSR leaves it.
`)
	return 0
}

// enrollNodeSide executes the node-side install by delegating to the helper
// agent-mode verb (the wizard adds no install logic).
func enrollNodeSide(args []string, stderr *os.File) int {
	bundleDir, publicKeyPath := "", ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--bundle":
			if i+1 < len(args) {
				bundleDir = args[i+1]
				i++
			}
		case "--public-key":
			if i+1 < len(args) {
				publicKeyPath = args[i+1]
				i++
			}
		}
	}
	// Self-bootstrap: verify the signed Agent bundle and install the helper
	// from it before invoking any helper verb.
	if err := ensureHelperReady(bundleDir, publicKeyPath, release.ChannelAgent, os.Stdout); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	rest := make([]string, 0, len(args)+2)
	for i := 0; i < len(args); i++ {
		if args[i] == "--node-side" {
			continue
		}
		rest = append(rest, args[i])
	}
	// Map wizard flags 1:1 onto the helper install flags.
	mapped := []string{"install", "--mode", "agent"}
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "--bundle", "--public-key", "--control-plane", "--cp-ca-file", "--enrollment-token-file":
			if i+1 >= len(rest) {
				return usageError(rest[i] + " requires a value")
			}
			mapped = append(mapped, mapFlag(rest[i]), rest[i+1])
			i++
		case "--enrollment-token-fd":
			if i+1 >= len(rest) {
				return usageError("--enrollment-token-fd requires a number")
			}
			mapped = append(mapped, "--enrollment-token-fd", rest[i+1])
			i++
		case "--start", "--json":
			mapped = append(mapped, rest[i])
		default:
			return usageError(fmt.Sprintf("unknown node-side flag %q", rest[i]))
		}
	}
	code, runErr := runHelper(os.Stdout, stderr, mapped...)
	if runErr != nil || code != 0 {
		fmt.Fprintf(stderr, "\nerror: node install failed (helper exit code %d, %v)\nrecovery: `h2mp-helper uninstall --mode agent` preserves data; fix the cause and re-run\n", code, runErr)
		return firstNonZero(code, 1)
	}
	fmt.Fprintln(os.Stdout, "\nnode install complete; enrollment happens on first agent start.")
	fmt.Fprintln(os.Stdout, "verify with: h2mp-helper doctor --mode agent")
	return 0
}

func mapFlag(name string) string {
	switch name {
	case "--control-plane":
		return "--control-plane-url"
	default:
		return name
	}
}

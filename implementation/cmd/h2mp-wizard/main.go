// Package main implements `h2mp-wizard`, the unprivileged guided installer
// orchestrator (installer campaign G-2). It drives only existing interfaces:
// `h2mp-helper` install/upgrade/doctor verbs, the loopback panel API, and the
// `h2mp` CLI. It holds no install logic of its own and never performs
// privileged mutation outside the helper verbs.
package main

import (
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		usage()
		return
	}
	cmd := args[0]
	rest := args[1:]
	var code int
	switch cmd {
	case "install":
		code = runWizardInstall(rest)
	case "enroll":
		code = runWizardEnroll(rest)
	case "version":
		fmt.Println("h2mp-wizard " + version)
		code = 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", cmd)
		usage()
		code = 2
	}
	os.Exit(code)
}

func usage() {
	fmt.Printf(`h2mp-wizard — guided H2MP installer orchestrator (unprivileged)

Usage:
  h2mp-wizard install [flags]     guided install/upgrade on this host
  h2mp-wizard enroll [flags]      print CP-side + node-side enrollment steps
  h2mp-wizard version

Install flags:
  --profile <standalone|control-plane|node|all-in-one>   installation profile (default standalone)
  --bundle <dir>            signed release bundle directory (required; profile selects the channel)
  --public-key <file>       trusted Ed25519 release public key (required; never read from the bundle)
  --url <https://host>      panel base URL for API calls (control-plane/all-in-one TLS stage; default http://127.0.0.1:8080)
  --hostname <fqdn>         public panel hostname for DNS+TLS (legacy single-domain mode)
  --apex-domain <fqdn>      Hysteria2 apex domain; panel uses a random 5-char subdomain
  --panel-label <label>     optional manual 5-char lowercase panel subdomain label
  --cf-token-env <name>     env var holding the Cloudflare API token (secrets are never accepted in argv)
  --cf-token-fd <n>         fd holding the Cloudflare API token
  --cf-base-url <url>       override the Cloudflare API endpoint (loopback test fixtures / air-gapped only)
  --staging                 use the Let's Encrypt staging directory (recommended first run)
  --email <addr>            ACME contact email
  --api-key-env <name>      env var holding an admin API key (session login alternative)
  --yes                     skip the confirmation prompt
  --upgrade                 run the helper upgrade even when wizard state records install complete
  --no-tls                  skip the DNS+TLS stage entirely (loopback-only install)
  --no-firewall             skip firewall rules for 80/443/8443
  --state-file <path>       resumable wizard state (default /var/lib/h2mp/wizard-state.json; non-secret)
  --help                    show this help

Profiles: standalone and all-in-one install the full stack; control-plane is
panel-only (no local Agent service/binary, no Hysteria core). node uses
"h2mp-wizard enroll --node-side".

Prerequisites: Ubuntu 22.04/24.04, Debian 12+ or RHEL-family 9 with systemd
and nftables installed ("apt-get install -y nftables" or "dnf install -y
nftables"). The helper is bootstrapped automatically from the verified signed
bundle; no manual copy is required.

Secret conventions (mirrors the h2mp CLI): tokens are read via env/fd/stdin/
TTY only — never argv — and are never logged or written to the state file or
the report.
`)
}

func defaultStatePath() string {
	if v := os.Getenv("H2MP_STATE_DIR"); v != "" {
		return filepath.Join(v, "wizard-state.json")
	}
	return "/var/lib/h2mp/wizard-state.json"
}

// version is stamped at release build time with -X main.version=<release
// version>; development builds report "dev".
var version = "dev"

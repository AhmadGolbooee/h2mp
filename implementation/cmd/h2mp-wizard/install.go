package main

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/acme"
	"h2mp.local/h2mp/internal/release"
)

const (
	installMetadataPath = "/var/lib/h2mp/install.json"
	panelCertPath       = "/etc/h2mp/panel-tls/panel.crt"
	panelKeyPath        = "/etc/h2mp/panel-tls/panel.key"
	websiteCertPath     = "/etc/h2mp/panel-tls/website.crt"
	websiteKeyPath      = "/etc/h2mp/panel-tls/website.key"
	websiteStaticDir    = "/usr/local/share/h2mp/cloud-panah"
	flagsEnvPath        = "/etc/h2mp/server-flags.env"

	// Remote Agent gateway wiring (P3): the panel serves the mTLS Agent
	// gateway on this listener with its own Agent CA under the state root.
	agentGatewayListen = "0.0.0.0:8443"
	agentGatewayPort   = "8443"
	agentCADir         = "/var/lib/h2mp/agent-ca"
)

// ACME directories are variables so tests can point the wizard at a loopback
// mock CA without contacting the public ACME service.
var (
	leProductionDirectory = "https://acme-v02.api.letsencrypt.org/directory"
	leStagingDirectory    = "https://acme-staging-v02.api.letsencrypt.org/directory"
)

// stage hooks used for the resumable state file.
const (
	stageInstall  = "install"
	stageLogin    = "login"
	stageDNS      = "dns"
	stageCert     = "certificate"
	stageTLS      = "tls"
	stageFirewall = "firewall"
	stageReport   = "report"
)

func runWizardInstall(args []string) int {
	opts, code := parseWizardInstallArgs(args)
	if code != 0 {
		return code
	}
	return wizardInstallRun(opts, os.Stdout, os.Stderr)
}

func parseWizardInstallArgs(args []string) (*wizardOptions, int) {
	opts := &wizardOptions{
		Profile: "standalone", StatePath: defaultStatePath(),
		TenantSlug: "default", AdminUsername: "owner",
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		value := ""
		hasValue := func() bool {
			if i+1 < len(args) {
				value = args[i+1]
				return true
			}
			return false
		}
		switch arg {
		case "--help", "-h":
			usage()
			return opts, 0
		case "--profile":
			if !hasValue() {
				return opts, usageError("--profile requires a value")
			}
			opts.Profile = strings.ToLower(strings.TrimSpace(value))
			i++
		case "--bundle":
			if !hasValue() {
				return opts, usageError("--bundle requires a path")
			}
			opts.BundleDir = value
			i++
		case "--public-key":
			if !hasValue() {
				return opts, usageError("--public-key requires a path")
			}
			opts.PublicKeyPath = value
			i++
		case "--url":
			if !hasValue() {
				return opts, usageError("--url requires a value")
			}
			opts.BaseURL = strings.TrimRight(value, "/")
			i++
		case "--hostname":
			if !hasValue() {
				return opts, usageError("--hostname requires a value")
			}
			opts.Hostname = strings.TrimSpace(value)
			i++
		case "--apex-domain":
			if !hasValue() {
				return opts, usageError("--apex-domain requires a value")
			}
			opts.ApexDomain = strings.TrimSpace(value)
			i++
		case "--panel-label":
			if !hasValue() {
				return opts, usageError("--panel-label requires a value")
			}
			opts.PanelLabel = strings.ToLower(strings.TrimSpace(value))
			i++
		case "--ipv4":
			if !hasValue() {
				return opts, usageError("--ipv4 requires a value")
			}
			opts.IPv4 = strings.TrimSpace(value)
			i++
		case "--ipv6":
			if !hasValue() {
				return opts, usageError("--ipv6 requires a value")
			}
			opts.IPv6 = strings.TrimSpace(value)
			i++
		case "--panel-proxied":
			opts.PanelProxied = true
		case "--cf-token-env":
			if !hasValue() {
				return opts, usageError("--cf-token-env requires a variable name")
			}
			opts.CFTokenEnv = value
			i++
		case "--cf-token-fd":
			if !hasValue() {
				return opts, usageError("--cf-token-fd requires a number")
			}
			n := 0
			if _, err := fmt.Sscanf(value, "%d", &n); err != nil || n <= 0 {
				return opts, usageError("--cf-token-fd requires a positive file descriptor")
			}
			opts.CFTokenFD = n
			i++
		case "--cf-base-url":
			if !hasValue() {
				return opts, usageError("--cf-base-url requires a URL")
			}
			opts.CFBaseURL = strings.TrimRight(value, "/")
			i++
		case "--dns-method":
			if !hasValue() {
				return opts, usageError("--dns-method requires a value")
			}
			method := strings.ToLower(strings.TrimSpace(value))
			if method != "cloudflare" && method != "manual" {
				return opts, usageError("--dns-method must be cloudflare or manual")
			}
			opts.DNSMethod = method
			i++
		case "--staging":
			opts.Staging = true
		case "--email":
			if !hasValue() {
				return opts, usageError("--email requires a value")
			}
			opts.Email = strings.TrimSpace(value)
			i++
		case "--api-key-env", "--api-key":
			if !hasValue() {
				return opts, usageError("--api-key-env requires a variable name")
			}
			opts.APIKeyEnv = value
			i++
		case "--admin-username":
			if !hasValue() {
				return opts, usageError("--admin-username requires a value")
			}
			opts.AdminUsername = strings.TrimSpace(value)
			i++
		case "--tenant-slug":
			if !hasValue() {
				return opts, usageError("--tenant-slug requires a value")
			}
			opts.TenantSlug = strings.TrimSpace(value)
			i++
		case "--state-file":
			if !hasValue() {
				return opts, usageError("--state-file requires a path")
			}
			opts.StatePath = value
			i++
		case "--yes":
			opts.Yes = true
		case "--upgrade":
			opts.Upgrade = true
		case "--no-tls":
			opts.NoTLS = true
		case "--no-firewall":
			opts.NoFirewall = true
		default:
			return opts, usageError(fmt.Sprintf("unknown flag %q", arg))
		}
	}
	switch opts.Profile {
	case "standalone", "control-plane", "node":
	case "all-in-one":
		// Legacy stored/scripted value: All-in-one is the same full stack as
		// Standalone. Keep the explicit requested value in wizard state (so
		// existing records are not silently rewritten) while treating the
		// installation behavior identically to standalone.
		fmt.Fprintln(os.Stderr, "note: --profile all-in-one is a legacy alias for standalone (identical full-stack install); preserving the requested profile label in wizard state")
	default:
		return opts, usageError("--profile must be one of standalone|control-plane|node (legacy all-in-one is accepted as an alias for standalone)")
	}
	return opts, 0
}

func usageError(msg string) int {
	fmt.Fprintf(os.Stderr, "error: %s\n", msg)
	return 2
}

func wizardInstallRun(opts *wizardOptions, stdout, stderr io.Writer) int {
	if os.Geteuid() != 0 {
		fmt.Fprintln(stderr, "error: h2mp-wizard install must run as root (it drives the privileged helper verbs)")
		return 1
	}
	if opts.Stdin == nil {
		opts.Stdin = bufio.NewReader(os.Stdin)
	}
	state, err := loadState(opts.StatePath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	state.Profile = opts.Profile
	if state.StartedAt.IsZero() {
		state.StartedAt = time.Now().UTC()
	}

	// Stage 0 — preflight.
	fmt.Fprintln(stdout, "== Stage 0: preflight ==")
	existing := exists(installMetadataPath)
	if opts.BundleDir == "" && !existing {
		fmt.Fprintln(stderr, "error: --bundle is required for a fresh install")
		return 2
	}
	if opts.BundleDir != "" && opts.PublicKeyPath == "" {
		fmt.Fprintln(stderr, "error: --public-key is required (the trusted key is never taken from inside the bundle)")
		return 2
	}
	if _, err := os.Stat("/usr/sbin/nft"); err != nil {
		fmt.Fprintln(stderr, "error: nftables is required (missing /usr/sbin/nft); install it first: apt-get install -y nftables (Debian/Ubuntu) or dnf install -y nftables (RHEL-family)")
		return 1
	}
	diskFreeMiB, err := freeDiskMiB("/var/lib")
	if err == nil && diskFreeMiB < 256 {
		fmt.Fprintf(stderr, "error: only %d MiB free under /var/lib; at least 256 MiB is required\n", diskFreeMiB)
		return 1
	}
	if existing {
		// A previous (complete or partial) installation owns the listener;
		// resume/upgrade must not fail merely because the panel is running.
		fmt.Fprintln(stdout, "  existing installation detected: port 8080 preflight skipped")
	} else if portInUse("127.0.0.1:8080") {
		fmt.Fprintln(stderr, "error: 127.0.0.1:8080 is already in use; the panel default listener must be free")
		return 1
	}
	channel := release.ChannelStandalone
	if opts.Profile == "node" {
		channel = release.ChannelAgent
	}
	if err := ensureHelperReady(opts.BundleDir, opts.PublicKeyPath, channel, stdout); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	// Stage 1 — profile + plan.
	panelOnly := opts.Profile == "control-plane"
	mode := "standalone"
	if opts.Profile == "node" {
		mode = "agent"
	}
	fmt.Fprintln(stdout, "== Stage 1: plan ==")
	if panelOnly {
		fmt.Fprintf(stdout, "  profile:        %s (helper mode %s, panel-only: no local Agent service or Hysteria core)\n", opts.Profile, mode)
	} else {
		fmt.Fprintf(stdout, "  profile:        %s (helper mode %s)\n", opts.Profile, mode)
	}
	fmt.Fprintf(stdout, "  existing state: %s\n", map[bool]string{true: "installed -> upgrade/verify path", false: "fresh install"}[existing])
	if opts.NoTLS {
		fmt.Fprintln(stdout, "  DNS+TLS:        skipped (--no-tls; loopback-only install)")
	} else {
		if opts.ApexDomain != "" {
			panelDesc := opts.PanelLabel + "." + opts.ApexDomain
			if opts.PanelLabel == "" {
				panelDesc = "<generated-panel-subdomain>." + opts.ApexDomain
			}
			fmt.Fprintf(stdout, "  DNS+TLS:        configuration/apex=%s panel=%s directory=%s\n", opts.ApexDomain, panelDesc, map[bool]string{true: leStagingDirectory, false: "(chosen at the DNS stage)"}[opts.Staging])
		} else {
			fmt.Fprintf(stdout, "  DNS+TLS:        hostname=%s directory=%s\n", opts.Hostname, map[bool]string{true: leStagingDirectory, false: "(chosen at the DNS stage)"}[opts.Staging])
		}
	}
	fmt.Fprintf(stdout, "  firewall:       %s\n", map[bool]string{true: "unchanged (--no-firewall)", false: "optional 80/443 rules (prompted later)"}[opts.NoFirewall])
	if !opts.Yes {
		answer := promptLine(opts.Stdin, stdout, "Proceed with the plan? Type 'yes' to continue", "")
		if strings.ToLower(answer) != "yes" {
			fmt.Fprintln(stdout, "aborted before any change")
			return 0
		}
	}

	// Stage 2 — install / upgrade via the helper verb.
	if existing && state.isDone(stageInstall) && !opts.Upgrade {
		fmt.Fprintln(stdout, "== Stage 2: install already completed in wizard state; resuming ==")
	} else if !existing && opts.BundleDir != "" {
		fmt.Fprintln(stdout, "== Stage 2: install (h2mp-helper install) ==")
		args := []string{"install", "--mode", mode, "--bundle", opts.BundleDir, "--public-key", opts.PublicKeyPath,
			"--tenant-slug", opts.TenantSlug, "--admin-username", opts.AdminUsername}
		if panelOnly {
			args = append(args, "--panel-only")
		}
		var oneTime []byte
		if mode == "standalone" {
			// Relay the one-time admin credential through a private pipe
			// (os.Pipe) so it is printed exactly once and never logged
			// elsewhere: the helper writes it to fd 3 and exits; the wizard
			// then drains the read end and echoes it to the operator console.
			pr, pw, pipeErr := os.Pipe()
			if pipeErr != nil {
				fmt.Fprintf(stderr, "error: create secret pipe: %v\n", pipeErr)
				return 1
			}
			code, runErr := runHelperWithExtraFile(stdout, stderr, pw, append(args, "--secret-fd", "3")...)
			_ = pw.Close() // child has exited; flush our write-end copy
			oneTime = drainPipe(pr)
			_ = pr.Close()
			if runErr != nil || code != 0 {
				fmt.Fprintf(stderr, "\nerror: install failed (helper exit code %d, %v)\nrecovery: fix the reported cause and re-run; `h2mp-helper uninstall` preserves data\n", code, runErr)
				return code
			}
			if len(oneTime) > 0 {
				fmt.Fprintf(stdout, "\none_time_admin_password: %s\n", strings.TrimRight(string(oneTime), "\r\n"))
				fmt.Fprintln(stdout, "Store this one-time password now; it is shown only once and must be changed at first login.")
				opts.oneTimeSecret = strings.TrimRight(string(oneTime), "\r\n")
			}
		} else {
			// Agent-mode install requires the one-time enrollment token via
			// 0600 file or fd; the enroll command prints the CP-side steps.
			fmt.Fprintln(stderr, "error: node profile requires an enrollment token; run `h2mp-wizard enroll` on the CP first and pass --enrollment-token-file here (this path is driven by `h2mp-wizard enroll --node-side`)")
			return 2
		}
	} else if existing {
		if opts.BundleDir == "" {
			fmt.Fprintln(stdout, "== Stage 2: already installed; skipping (no --bundle given) ==")
		} else {
			fmt.Fprintln(stdout, "== Stage 2: upgrade (h2mp-helper upgrade) ==")
			upgradeArgs := []string{"upgrade", "--bundle", opts.BundleDir, "--public-key", opts.PublicKeyPath, "--confirm", "--mode", mode}
			if panelOnly {
				upgradeArgs = append(upgradeArgs, "--panel-only")
			}
			code, runErr := runHelper(stdout, stderr, upgradeArgs...)
			if runErr != nil || code != 0 {
				fmt.Fprintf(stderr, "\nerror: upgrade failed (helper exit code %d, %v)\nrecovery: `h2mp-helper rollback` restores the pre-upgrade snapshot\n", code, runErr)
				return code
			}
		}
	}
	state.markDone(stageInstall)
	state.AdminUser = opts.AdminUsername
	saveStateOrWarn(state, opts.StatePath, stderr)

	// Loopback panel client for the API stages.
	baseURL := opts.BaseURL
	if baseURL == "" {
		baseURL = "http://127.0.0.1:8080"
	}
	state.PanelURL = baseURL
	var client *wizardAPIClient
	standaloneish := opts.Profile != "node"
	needAPI := standaloneish && !opts.NoTLS && !state.isDone(stageTLS)
	if standaloneish && (!state.isDone(stageLogin) || opts.APIKeyEnv != "" || opts.oneTimeSecret != "") {
		fmt.Fprintln(stdout, "== Stage 2b: panel authentication ==")
		if err := waitHealthy(baseURL, 30*time.Second); err != nil {
			fmt.Fprintf(stderr, "error: panel health check failed: %v\n", err)
			return 1
		}
		apiKey := ""
		if opts.APIKeyEnv != "" {
			apiKey, err = readSecretEnv(opts.APIKeyEnv)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
		}
		client = newAPIClient(baseURL, apiKey)
		if apiKey == "" {
			password := opts.oneTimeSecret
			if password == "" {
				password, err = readSecretStdin(opts.Stdin, stdout, "admin password")
				if err != nil {
					fmt.Fprintf(stderr, "error: %v\n", err)
					return 1
				}
			}
			if loginErr := client.login(opts.TenantSlug, opts.AdminUsername, password); loginErr != nil {
				var challenge *totpChallengeError
				if !errors.As(loginErr, &challenge) {
					fmt.Fprintf(stderr, "error: login failed: %v\n", loginErr)
					return 1
				}
				code6, codeErr := readSecretStdin(opts.Stdin, stdout, "TOTP verification code")
				if codeErr != nil {
					fmt.Fprintf(stderr, "error: %v\n", codeErr)
					return 1
				}
				if verifyErr := client.verifyTOTP(challenge.ChallengeID, code6); verifyErr != nil {
					fmt.Fprintf(stderr, "error: TOTP verification failed: %v\n", verifyErr)
					return 1
				}
			}
			// Rotate the one-time bootstrap credential immediately when it was
			// machine-relayed (interactive logins use the rotated password).
			if opts.oneTimeSecret != "" {
				newPass, newErr := readSecretStdin(opts.Stdin, stdout, "new admin password (rotates the one-time credential)")
				if newErr != nil {
					fmt.Fprintf(stderr, "error: %v\n", newErr)
					return 1
				}
				if changeErr := client.changePassword(password, newPass); changeErr != nil {
					fmt.Fprintf(stderr, "error: password rotation failed: %v\n", changeErr)
					return 1
				}
				fmt.Fprintln(stdout, "  one-time credential rotated")
				opts.oneTimeSecret = ""
			}
		}
		state.markDone(stageLogin)
		saveStateOrWarn(state, opts.StatePath, stderr)
	} else if needAPI {
		// Resume after the login stage was recorded: re-establish an
		// authenticated client without repeating the bootstrap/rotation
		// stage. The admin password (or --api-key-env) is requested again
		// because secrets are never persisted.
		fmt.Fprintln(stdout, "== Stage 2b: panel authentication (resume) ==")
		if err := waitHealthy(baseURL, 30*time.Second); err != nil {
			fmt.Fprintf(stderr, "error: panel health check failed: %v\n", err)
			return 1
		}
		apiKey := ""
		if opts.APIKeyEnv != "" {
			apiKey, err = readSecretEnv(opts.APIKeyEnv)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
		}
		client = newAPIClient(baseURL, apiKey)
		if apiKey == "" {
			password, passErr := readSecretStdin(opts.Stdin, stdout, "admin password")
			if passErr != nil {
				fmt.Fprintf(stderr, "error: %v\n", passErr)
				return 1
			}
			user := opts.AdminUsername
			if state.AdminUser != "" {
				user = state.AdminUser
			}
			if loginErr := client.login(opts.TenantSlug, user, password); loginErr != nil {
				var challenge *totpChallengeError
				if !errors.As(loginErr, &challenge) {
					fmt.Fprintf(stderr, "error: login failed: %v\n", loginErr)
					return 1
				}
				code6, codeErr := readSecretStdin(opts.Stdin, stdout, "TOTP verification code")
				if codeErr != nil {
					fmt.Fprintf(stderr, "error: %v\n", codeErr)
					return 1
				}
				if verifyErr := client.verifyTOTP(challenge.ChallengeID, code6); verifyErr != nil {
					fmt.Fprintf(stderr, "error: TOTP verification failed: %v\n", verifyErr)
					return 1
				}
			}
		}
	}

	// Stage 3 — DNS + TLS.
	if standaloneish && !opts.NoTLS {
		if state.isDone(stageTLS) {
			fmt.Fprintln(stdout, "== Stage 3: DNS + TLS already completed in state; skipping ==")
		} else {
			code := wizardTLSStage(opts, state, &client, stdout, stderr)
			if code != 0 {
				return code
			}
		}
	}

	// Stage 5 — post-install report + doctor.
	fmt.Fprintln(stdout, "== Stage 5: post-install report ==")
	doctorArgs := []string{"doctor"}
	if opts.Profile == "node" {
		doctorArgs = append(doctorArgs, "--mode", "agent")
	}
	if out, code, runErr := captureHelper(stderr, doctorArgs...); runErr != nil || code != 0 {
		fmt.Fprintf(stderr, "warning: doctor exited with %d (%v); review its output above\n", code, runErr)
	} else {
		_, _ = stdout.Write(out)
	}
	if client != nil && state.CertID != "" {
		if expiring, expErr := client.expiringCertificates(30 * 24 * time.Hour); expErr == nil {
			for _, cert := range expiring {
				fmt.Fprintf(stdout, "  certificate %s expires %s (auto_renew=%v)\n", cert.Name, cert.NotAfter, cert.AutoRenew)
			}
		}
	}
	state.markDone(stageReport)
	saveStateOrWarn(state, opts.StatePath, stderr)
	fmt.Fprintln(stdout, "\nwizard finished. Next steps:")
	if opts.Profile == "control-plane" {
		fmt.Fprintln(stdout, "  - enroll remote nodes: run `h2mp-wizard enroll` (CP side) and follow the printed node commands")
	}
	fmt.Fprintln(stdout, "  - verify: `h2mp-helper doctor` / `h2mp-helper status`")
	return 0
}

// wizardTLSStage implements Stage 3 (DNS + TLS wiring). client is in-out so
// authentication failures surface cleanly.
func wizardTLSStage(opts *wizardOptions, state *wizardState, client **wizardAPIClient, stdout, stderr io.Writer) int {
	fmt.Fprintln(stdout, "== Stage 3: DNS + TLS ==")
	c := *client
	if c == nil {
		fmt.Fprintln(stderr, "error: panel authentication is required before the TLS stage")
		return 1
	}
	if opts.DNSMethod == "" && state.DNSMethod != "" {
		opts.DNSMethod = state.DNSMethod
	}
	dnsMethod, methodErr := resolveDNSMethod(opts, stdout)
	if methodErr != nil {
		fmt.Fprintf(stderr, "error: %v\n", methodErr)
		return 2
	}
	state.DNSMethod = dnsMethod
	saveStateOrWarn(state, opts.StatePath, stderr)
	apexMode := strings.TrimSpace(opts.ApexDomain) != ""
	var host string
	var cert certificateOut
	if apexMode {
		if code := wizardApexDomainProvision(opts, state, c, dnsMethod, stdout, stderr, &host, &cert); code != 0 {
			return code
		}
	} else {
		hostname := opts.Hostname
		if hostname == "" && state.Hostname != "" {
			hostname = state.Hostname
		}
		if hostname == "" {
			hostname = promptLine(opts.Stdin, stdout, "Public panel hostname (e.g. panel.example.com)", "")
		}
		normalized, normErr := acme.NormalizeHostname(hostname)
		if normErr != nil {
			fmt.Fprintf(stderr, "error: invalid hostname: %v\n", normErr)
			return 2
		}
		host = normalized
		state.Hostname = host
	}

	if !apexMode {
		if state.isDone(stageDNS) {
			fmt.Fprintln(stdout, "  DNS setup already completed in state; skipping DNS provider/preflight step")
		} else if dnsMethod == "manual" {
			ip4 := strings.TrimSpace(opts.IPv4)
			if ip4 == "" {
				ip4 = publicIPv4()
			}
			if ip4 == "" {
				ip4 = strings.TrimSpace(promptLine(opts.Stdin, stdout, "Public IPv4 address for the panel DNS A record (leave empty if IPv6-only)", ""))
			}
			if ip4 != "" && !isPublicIPv4(net.ParseIP(ip4)) {
				fmt.Fprintf(stderr, "error: invalid public IPv4 address: %s\n", ip4)
				return 2
			}
			ip6 := strings.TrimSpace(opts.IPv6)
			if ip6 == "" {
				if detected, v6Err := detectPublicIPv6(func(network, address string) (net.Conn, error) {
					return net.DialTimeout(network, address, 3*time.Second)
				}); v6Err == nil {
					if opts.Yes || strings.EqualFold(strings.TrimSpace(promptLine(opts.Stdin, stdout, fmt.Sprintf("Create DNS AAAA record for %s -> %s? [Y/n]", host, detected), "y")), "y") {
						ip6 = detected
					}
				} else {
					fmt.Fprintf(stdout, "  IPv6: no strict public IPv6 reachability detected (%v); AAAA record not required\n", v6Err)
				}
			}
			if ip4 == "" && ip6 == "" {
				fmt.Fprintln(stderr, "error: at least one public IPv4 or IPv6 address is required for manual DNS records")
				return 1
			}
			records := manualAddressRecords("", host, false, ip4, ip6)
			printManualDNSRecords(stdout, records)
			fmt.Fprintln(stdout, "  Create these records in your DNS provider now; waiting for public DNS propagation...")
			if err := verifyManualDNSRecords(c, records, stdout); err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			state.ProviderID = ""
			state.markDone(stageDNS)
			saveStateOrWarn(state, opts.StatePath, stderr)
		} else {
			// Cloudflare token via env/fd/stdin (never argv).
			token := ""
			switch {
			case opts.CFTokenEnv != "":
				t, err := readSecretEnv(opts.CFTokenEnv)
				if err != nil {
					fmt.Fprintf(stderr, "error: %v\n", err)
					return 1
				}
				token = t
			case opts.CFTokenFD > 0:
				t, err := readSecretFD(opts.CFTokenFD)
				if err != nil {
					fmt.Fprintf(stderr, "error: %v\n", err)
					return 1
				}
				token = t
			default:
				printTokenGuidance(stdout)
				t, err := readSecretStdin(opts.Stdin, stdout, "Cloudflare API token")
				if err != nil {
					fmt.Fprintf(stderr, "error: %v\n", err)
					return 1
				}
				token = t
			}

			// Preflight BEFORE storing: live Zone:Read + DNS:Edit probe, composed
			// from the existing provider primitives (spec G-3); the token never
			// leaves this process and the provider row is only stored on success.
			// The provider API base mirrors the panel's `api_base` credential when
			// provided (loopback-only, used by tests and air-gapped fixtures); it
			// defaults to the real Cloudflare endpoint.
			provider, provErr := acme.NewCloudflareProvider(token, opts.CFBaseURL)
			if provErr != nil {
				fmt.Fprintf(stderr, "error: %v\n", provErr)
				return 1
			}
			zone, preErr := provider.PreflightZone(ensureCtx2(), host, true)
			if preErr != nil {
				fmt.Fprintf(stderr, "error: Cloudflare preflight failed: %v\n", redactToken(preErr.Error(), token))
				return 1
			}
			fmt.Fprintf(stdout, "  preflight ok: zone %s verified (Zone:Read + DNS:Edit probe)\n", zone.Name)

			// Store the provider (token is encrypted at rest by the panel). On a
			// re-run, reuse the provider row created by a previous wizard pass with
			// the same name instead of piling up duplicates; the fresh token still
			// replaces the stored credential through create-then-compare below.
			providerName := "wizard-" + host
			stored := dnsProviderOut{}
			existingProviders, listErr := c.listDNSProviders()
			if listErr == nil {
				for _, p := range existingProviders {
					if p.Name == providerName {
						stored = p
						break
					}
				}
			}
			if stored.ID == "" {
				s, storeErr := c.createDNSProvider(providerName, token, opts.CFBaseURL)
				if storeErr != nil {
					fmt.Fprintf(stderr, "error: storing the DNS provider failed: %v\n", storeErr)
					return 1
				}
				stored = s
				fmt.Fprintf(stdout, "  DNS provider stored (id %s); plaintext token discarded from wizard memory\n", stored.ID)
			} else {
				updated, updateErr := c.updateDNSProvider(stored.ID, providerName, token, opts.CFBaseURL)
				if updateErr != nil {
					fmt.Fprintf(stderr, "error: updating the stored DNS provider credentials failed: %v\n", updateErr)
					return 1
				}
				stored = updated
				fmt.Fprintf(stdout, "  DNS provider reused and credentials updated (id %s)\n", stored.ID)
			}
			state.ProviderID = stored.ID

			// Optional A record for the panel hostname (opt-in; default manual DNS).
			ip := publicIPv4()
			answer := promptLine(opts.Stdin, stdout, fmt.Sprintf("Create/verify DNS A record %s -> %s? (wizard-managed; default keeps DNS manual) [y/N]", host, orDash(ip)), "n")
			if strings.EqualFold(strings.TrimSpace(answer), "y") {
				if ip == "" {
					ip = promptLine(opts.Stdin, stdout, "Public IPv4 address for the A record", "")
				}
				proxied := strings.EqualFold(promptLine(opts.Stdin, stdout, "Proxy the panel hostname through the Cloudflare edge? [Y/n]", "y"), "y")
				if proxied {
					ack := promptLine(opts.Stdin, stdout, "  Proxied mode requires zone SSL/TLS = Full (strict) end-to-end. The wizard NEVER changes zone settings. Type 'full-strict' to accept or 'dns-only' to keep the record unproxied", "")
					switch strings.ToLower(strings.TrimSpace(ack)) {
					case "full-strict":
					case "dns-only":
						proxied = false
					default:
						fmt.Fprintln(stderr, "error: explicit acknowledgement required; DNS record stage aborted (you can create the record manually)")
						return 1
					}
				}
				rec, upErr := c.upsertAddressRecord(stored.ID, host, "A", ip, proxied, 300)
				if upErr != nil {
					fmt.Fprintf(stderr, "error: A record upsert failed: %v\n", upErr)
					return 1
				}
				fmt.Fprintf(stdout, "  A record %s -> %s (%s)\n", host, ip, recordVerb(rec))
				if err := c.dnsVerify(host, "A", ip, proxied, 90*time.Second); err != nil {
					fmt.Fprintf(stderr, "warning: public DNS resolution not confirmed yet: %v\n", err)
				}
			}

			// Optional AAAA record: only when a strict public IPv6 reachability
			// check succeeds (global public IPv6 source + working outbound TCP6).
			if ip6, v6Err := detectPublicIPv6(func(network, address string) (net.Conn, error) {
				return net.DialTimeout(network, address, 3*time.Second)
			}); v6Err == nil {
				answer6 := promptLine(opts.Stdin, stdout, fmt.Sprintf("Create/verify DNS AAAA record %s -> %s? (wizard-managed; default keeps DNS manual) [y/N]", host, ip6), "n")
				if strings.EqualFold(strings.TrimSpace(answer6), "y") {
					proxied6 := strings.EqualFold(promptLine(opts.Stdin, stdout, "Proxy the panel hostname through the Cloudflare edge? [Y/n]", "y"), "y")
					if proxied6 {
						ack6 := promptLine(opts.Stdin, stdout, "  Proxied mode requires zone SSL/TLS = Full (strict) end-to-end. The wizard NEVER changes zone settings. Type 'full-strict' to accept or 'dns-only' to keep the record unproxied", "")
						switch strings.ToLower(strings.TrimSpace(ack6)) {
						case "full-strict":
						case "dns-only":
							proxied6 = false
						default:
							fmt.Fprintln(stderr, "error: explicit acknowledgement required; DNS record stage aborted (you can create the record manually)")
							return 1
						}
					}
					rec6, upErr := c.upsertAddressRecord(stored.ID, host, "AAAA", ip6, proxied6, 300)
					if upErr != nil {
						fmt.Fprintf(stderr, "error: AAAA record upsert failed: %v\n", upErr)
						return 1
					}
					fmt.Fprintf(stdout, "  AAAA record %s -> %s (%s)\n", host, ip6, recordVerb(rec6))
					if err := c.dnsVerify(host, "AAAA", ip6, proxied6, 90*time.Second); err != nil {
						fmt.Fprintf(stderr, "warning: public IPv6 DNS resolution not confirmed yet: %v\n", err)
					}
				}
			} else {
				fmt.Fprintf(stdout, "  IPv6: no strict public IPv6 reachability detected (%v); skipping AAAA record\n", v6Err)
			}
			state.markDone(stageDNS)
			saveStateOrWarn(state, opts.StatePath, stderr)
		}
	}

	// Issue the panel certificate via the regular DNS-01 pipeline. On a
	// re-run, reuse the certificate found for this hostname (the wizard
	// panel-certificate lookup is authoritative) instead of issuing again.
	if !apexMode && state.isDone(stageCert) && state.CertID != "" {
		fmt.Fprintf(stdout, "  certificate already issued in state (id %s); reusing\n", state.CertID)
		cert = certificateOut{ID: state.CertID, Name: "wizard-panel-" + host}
	} else if !apexMode {
		email := opts.Email
		if email == "" {
			email = promptLine(opts.Stdin, stdout, "ACME contact email", "")
		}
		if email == "" {
			fmt.Fprintln(stderr, "error: a contact email is required for the ACME account")
			return 2
		}
		normalizedEmail, emailErr := validateACMEContactEmail(email)
		if emailErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", emailErr)
			return 2
		}
		email = normalizedEmail
		directory := leProductionDirectory
		if opts.Staging {
			directory = leStagingDirectory
		}
		if existing, findErr := c.findPanelCertificate(host); findErr == nil && existing.ID != "" {
			fmt.Fprintf(stdout, "  reusing existing panel certificate %s (id %s, expires %s)\n", existing.Name, existing.ID, existing.NotAfter)
			state.CertID = existing.ID
			cert = existing
		}
		if cert.ID == "" {
			if dnsMethod == "manual" {
				fmt.Fprintln(stdout, "  issuing panel certificate via ACME HTTP-01 (port 80; this can take up to a minute)...")
				issued, issueErr := c.issuePanelCertificateChallenge("", host, "wizard-panel-"+host, "http01", wizardHTTP01Listen, "", directory, email, true)
				if issueErr != nil {
					fmt.Fprintf(stderr, "error: certificate issuance failed: %v\n", issueErr)
					return 1
				}
				cert = issued
				state.CertID = cert.ID
			} else {
				fmt.Fprintln(stdout, "  issuing panel certificate via DNS-01 (this can take up to a minute)...")
				providerID := state.ProviderID
				if providerID == "" {
					fmt.Fprintln(stderr, "error: DNS provider id is missing from wizard state; cannot issue the certificate")
					return 1
				}
				issued, issueErr := c.issuePanelCertificate(providerID, host, "", directory, email, true)
				if issueErr != nil {
					fmt.Fprintf(stderr, "error: certificate issuance failed: %v\n", issueErr)
					return 1
				}
				cert = issued
				state.CertID = cert.ID
			}
		}
		fmt.Fprintf(stdout, "  certificate %s (id %s, expires %s, auto_renew=%v)\n", cert.Name, cert.ID, cert.NotAfter, cert.AutoRenew)
		state.markDone(stageCert)
		saveStateOrWarn(state, opts.StatePath, stderr)
	}
	if apexMode {
		// Apex domain provisioning already completed DNS and both certs.
		state.markDone(stageDNS)
		state.markDone(stageCert)
		saveStateOrWarn(state, opts.StatePath, stderr)
	}

	// TLS wiring: fixed panel TLS files + bounded server-flags env file.
	fmt.Fprintln(stdout, "  wiring TLS (panel TLS files + server-flags.env)...")
	material, matErr := c.panelTLSMaterial(cert.ID, host)
	if matErr != nil {
		fmt.Fprintf(stderr, "error: retrieving TLS material failed: %v\n", matErr)
		return 1
	}
	if err := writeFileAtomic(panelCertPath, []byte(str(material["cert_pem"])), 0o644); err != nil {
		fmt.Fprintf(stderr, "error: writing %s: %v\n", panelCertPath, err)
		return 1
	}
	if err := grantPanelReadable(panelCertPath, 0o600); err != nil {
		fmt.Fprintf(stderr, "error: granting panel read access to %s: %v\n", panelCertPath, err)
		return 1
	}
	if err := writeFileAtomic(panelKeyPath, []byte(str(material["key_pem"])), 0o600); err != nil {
		fmt.Fprintf(stderr, "error: writing %s: %v\n", panelKeyPath, err)
		return 1
	}
	if err := grantPanelReadable(panelKeyPath, 0o600); err != nil {
		fmt.Fprintf(stderr, "error: granting panel read access to %s: %v\n", panelKeyPath, err)
		return 1
	}
	websiteHostForFlags := ""
	if apexMode && state.ApexCertID != "" {
		websiteHost := state.ApexDomain
		if websiteHost == "" {
			if normalizedApex, normErr := acme.NormalizeHostname(opts.ApexDomain); normErr == nil {
				websiteHost = normalizedApex
			}
		}
		if websiteHost != "" {
			if _, statErr := os.Stat(filepath.Join(websiteStaticDir, "index.html")); statErr != nil {
				fmt.Fprintf(stderr, "warning: static Cloud Panah website files are not installed at %s (%v); website serving skipped\n", websiteStaticDir, statErr)
			} else {
				websiteMaterial, websiteErr := c.panelTLSMaterial(state.ApexCertID, websiteHost)
				if websiteErr != nil {
					fmt.Fprintf(stderr, "error: retrieving website TLS material failed: %v\n", websiteErr)
					return 1
				}
				if err := writeFileAtomic(websiteCertPath, []byte(str(websiteMaterial["cert_pem"])), 0o644); err != nil {
					fmt.Fprintf(stderr, "error: writing %s: %v\n", websiteCertPath, err)
					return 1
				}
				if err := grantPanelReadable(websiteCertPath, 0o600); err != nil {
					fmt.Fprintf(stderr, "error: granting panel read access to %s: %v\n", websiteCertPath, err)
					return 1
				}
				if err := writeFileAtomic(websiteKeyPath, []byte(str(websiteMaterial["key_pem"])), 0o600); err != nil {
					fmt.Fprintf(stderr, "error: writing %s: %v\n", websiteKeyPath, err)
					return 1
				}
				if err := grantPanelReadable(websiteKeyPath, 0o600); err != nil {
					fmt.Fprintf(stderr, "error: granting panel read access to %s: %v\n", websiteKeyPath, err)
					return 1
				}
				websiteHostForFlags = websiteHost
				fmt.Fprintf(stdout, "  Cloud Panah static website configured: host=%s dir=%s (HTTPS via SNI on the shared listener)\n", websiteHost, websiteStaticDir)
			}
		}
	}
	port := promptLine(opts.Stdin, stdout, "Public panel HTTPS listen port", "443")
	if err := validatePanelPort(port); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	trusted := promptLine(opts.Stdin, stdout, "Trusted proxy CIDRs for X-Forwarded-For (comma-separated; empty = disabled; required only behind a reverse proxy)", "")
	if err := validateTrustedProxyList(trusted); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	if err := writeFileAtomic(flagsEnvPath, []byte(serverFlagsEnvFor(port, trusted, websiteHostForFlags)), 0o600); err != nil {
		fmt.Fprintf(stderr, "error: writing %s: %v\n", flagsEnvPath, err)
		return 1
	}
	// Restart through the fixed unit name (same allowlist the installer uses).
	if code, runErr := runProcess("/usr/bin/systemctl", stdout, stderr, "restart", "h2mp-server.service"); runErr != nil || code != 0 {
		fmt.Fprintf(stderr, "error: restarting h2mp-server.service failed (exit %d, %v)\nrecovery: check `journalctl -u h2mp-server.service`; the flags file is %s\n", code, runErr, flagsEnvPath)
		return firstNonZero(code, 1)
	}
	// Verify TLS locally (authoritative) and publicly (informational).
	loopURL := "https://127.0.0.1:" + port + "/healthz"
	if err := httpsCheck(loopURL, true, 30*time.Second); err != nil {
		fmt.Fprintf(stderr, "error: local HTTPS health check failed: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "  local HTTPS health check ok (%s, HSTS %s)\n", loopURL, map[bool]string{true: "present", false: "missing"}[hstsPresent(loopURL)])
	if websiteHostForFlags != "" {
		if err := httpsCheckHostHeader("127.0.0.1:"+port, websiteHostForFlags, "/healthz", true, 30*time.Second); err != nil {
			fmt.Fprintf(stderr, "error: local Cloud Panah website HTTPS health check failed for host %s: %v\n", websiteHostForFlags, err)
			return 1
		}
		fmt.Fprintf(stdout, "  local Cloud Panah website HTTPS health check ok (host %s)\n", websiteHostForFlags)
	}
	if err := waitTCP("127.0.0.1:"+agentGatewayPort, 10*time.Second); err != nil {
		fmt.Fprintf(stderr, "error: remote Agent gateway did not start on %s: %v\n", agentGatewayListen, err)
		return 1
	}
	fmt.Fprintf(stdout, "  remote Agent gateway listening on %s (Agent CA dir %s)\n", agentGatewayListen, agentCADir)
	publicURL := "https://" + host + "/healthz"
	if err := httpsCheck(publicURL, false, 10*time.Second); err != nil {
		fmt.Fprintf(stdout, "  note: public URL check not confirmed from this host (%v); verify from a client once DNS is live\n", err)
	} else {
		fmt.Fprintf(stdout, "  public HTTPS health check ok (%s)\n", publicURL)
	}
	if websiteHostForFlags != "" {
		websiteURL := "https://" + websiteHostForFlags + "/healthz"
		if err := httpsCheck(websiteURL, false, 10*time.Second); err != nil {
			fmt.Fprintf(stdout, "  note: public Cloud Panah website check not confirmed from this host (%v); verify from a client once DNS is live\n", err)
		} else {
			fmt.Fprintf(stdout, "  public Cloud Panah website health check ok (%s)\n", websiteURL)
		}
	}
	if apexMode {
		if err := httpRedirectCheck("http://" + host + "/healthz"); err != nil {
			fmt.Fprintf(stdout, "  note: HTTP->HTTPS redirect check not confirmed from this host (%v); verify from a client once DNS is live\n", err)
		} else {
			fmt.Fprintf(stdout, "  public HTTP->HTTPS redirect check ok (308 to https://%s)\n", host)
		}
		if err := subscriptionRouteCheck("https://" + host + "/sub/v1/"); err != nil {
			fmt.Fprintf(stdout, "  note: public subscription URL route check not confirmed from this host (%v); verify from a client once DNS is live\n", err)
		} else {
			fmt.Fprintf(stdout, "  public subscription URL base reachable (https://%s/sub/v1/)\n", host)
		}
		if strings.TrimSpace(opts.ApexDomain) != "" && state.ApexDomain != "" {
			fmt.Fprintf(stdout, "  Hysteria2 apex domain for subscriptions/configs: %s\n", state.ApexDomain)
		}
	}
	state.markDone(stageDNS)
	state.markDone(stageTLS)
	saveStateOrWarn(state, opts.StatePath, stderr)

	// The panel has been restarted on the public HTTPS listener. Point the
	// authenticated API client at that listener so the firewall stage below
	// does not keep calling the pre-TLS loopback HTTP address.
	c = c.withBase("https://127.0.0.1:" + port)
	*client = c

	// Firewall reconciliation. Standalone has a local Agent and can apply and
	// verify inet h2mp rules. Control Plane only has no local Agent, so local
	// panel firewall automation is honestly reported BLOCKED; remote node
	// Interface ports are reconciled/applied on the responsible node.
	if !state.isDone(stageFirewall) {
		fmt.Fprintln(stdout, "== Stage 3b: firewall ==")
		if opts.Profile == "control-plane" {
			fmt.Fprintln(stdout, "  firewall: BLOCKED on this Control Plane-only host (no local Agent service); open TCP 80/443/8443 in the provider/host firewall. Remote node Interface and hopping ports are applied and verified on the responsible node.")
		} else if opts.NoFirewall {
			fmt.Fprintln(stdout, "  firewall: skipped (--no-firewall); H2MP-managed local rules were not changed")
		} else {
			ans := "y"
			if !opts.Yes {
				ans = promptLine(opts.Stdin, stdout, "Reconcile H2MP-managed firewall rules for the panel HTTP/HTTPS and Agent gateway TCP ports? SSH rules and unrelated tables are untouched [Y/n]", "y")
			}
			if strings.EqualFold(strings.TrimSpace(ans), "y") {
				panelHTTPSPort, convErr := strconv.Atoi(strings.TrimSpace(port))
				if convErr != nil || panelHTTPSPort < 1 || panelHTTPSPort > 65535 {
					panelHTTPSPort = 443
				}
				rec, recErr := c.reconcileFirewall(firewallReconcileRequest{
					PanelHTTPPort: 80, PanelHTTPSPort: panelHTTPSPort, AgentGatewayPort: 8443, IncludePanel: true,
				})
				if recErr != nil {
					// The panel, DNS and TLS are already live. A firewall
					// automation problem must be reported honestly without
					// hiding the working panel or crashing onboarding; the
					// operator can retry reconcile from Infrastructure -> Firewall.
					fmt.Fprintf(stderr, "warning: firewall reconciliation did not complete: %v\nrecovery: open the panel Infrastructure -> Firewall (or POST /api/v1/firewall/reconcile) and re-run reconciliation\n", recErr)
				} else if len(rec.Conflicts) > 0 {
					fmt.Fprintf(stderr, "warning: firewall conflict detected: %s\nrecovery: resolve the conflicting rule in Infrastructure -> Firewall and re-run reconciliation\n", strings.Join(rec.Conflicts, "; "))
				} else if rec.Task != nil {
					if waitErr := c.waitOperation(rec.Task.taskID(), 60*time.Second); waitErr != nil {
						fmt.Fprintf(stderr, "warning: firewall apply did not confirm success: %v\nrecovery: review Operations/Firewall and re-run reconciliation from the panel\n", waitErr)
					}
				}
				report, reportErr := c.firewallReconciliationReport("")
				if reportErr != nil {
					fmt.Fprintf(stderr, "warning: firewall reconciliation report unavailable: %v\n", reportErr)
				} else {
					printFirewallReport(stdout, report)
				}
			}
		}
	}
	state.markDone(stageFirewall)
	saveStateOrWarn(state, opts.StatePath, stderr)
	return 0
}

func printFirewallReport(w io.Writer, report firewallPortReportOut) {
	fmt.Fprintf(w, "  firewall provider/network layer: %s (%s)\n",
		map[bool]string{true: "supported", false: "NOT SUPPORTED/BLOCKED"}[report.ProviderFirewallSupported], report.ProviderFirewallDetail)
	for _, p := range report.Ports {
		portLabel := fmt.Sprintf("%d", p.Port)
		if p.PortEnd > p.Port && p.PortEnd != p.Port {
			portLabel = fmt.Sprintf("%d-%d", p.Port, p.PortEnd)
		}
		role := p.Role
		if p.InstanceName != "" {
			role += "[" + p.InstanceName + "]"
		}
		fmt.Fprintf(w, "  port %s/%s (%s): overall=%s local_rule=%s local_listener=%s provider_firewall=%s\n",
			strings.ToUpper(p.Protocol), portLabel, role, strings.ToUpper(p.OverallStatus),
			strings.ToUpper(p.LocalRuleStatus), strings.ToUpper(p.LocalListenerStatus), strings.ToUpper(p.ProviderFirewallStatus))
	}
	if len(report.Ports) == 0 {
		fmt.Fprintln(w, "  firewall: no required ports reported yet")
	}
}

// wizardApexDomainProvision drives the separated apex/panel domain flow: it
// stores the Cloudflare provider after preflight, asks the panel to
// automatically provision DNS records and TLS certificates for both the apex
// domain and a random 5-char panel subdomain, then verifies the result.
func wizardApexDomainProvision(opts *wizardOptions, state *wizardState, c *wizardAPIClient, dnsMethod string, stdout, stderr io.Writer, hostOut *string, certOut *certificateOut) int {
	apex, err := acme.NormalizeHostname(opts.ApexDomain)
	if err != nil {
		fmt.Fprintf(stderr, "error: invalid apex domain: %v\n", err)
		return 2
	}
	state.ApexDomain = apex
	providerIDForSetup := ""
	if dnsMethod == "cloudflare" {
		token := ""
		switch {
		case opts.CFTokenEnv != "":
			t, readErr := readSecretEnv(opts.CFTokenEnv)
			if readErr != nil {
				fmt.Fprintf(stderr, "error: %v\n", readErr)
				return 1
			}
			token = t
		case opts.CFTokenFD > 0:
			t, readErr := readSecretFD(opts.CFTokenFD)
			if readErr != nil {
				fmt.Fprintf(stderr, "error: %v\n", readErr)
				return 1
			}
			token = t
		default:
			printTokenGuidance(stdout)
			t, readErr := readSecretStdin(opts.Stdin, stdout, "Cloudflare API token")
			if readErr != nil {
				fmt.Fprintf(stderr, "error: %v\n", readErr)
				return 1
			}
			token = t
		}
		provider, provErr := acme.NewCloudflareProvider(token, opts.CFBaseURL)
		if provErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", provErr)
			return 1
		}
		zone, preErr := provider.PreflightZone(ensureCtx2(), apex, true)
		if preErr != nil {
			fmt.Fprintf(stderr, "error: Cloudflare preflight failed: %v\n", redactToken(preErr.Error(), token))
			return 1
		}
		fmt.Fprintf(stdout, "  preflight ok: zone %s verified (Zone:Read + DNS:Edit probe)\n", zone.Name)
		providerName := "wizard-apex-" + apex
		stored := dnsProviderOut{}
		if existingProviders, listErr := c.listDNSProviders(); listErr == nil {
			for _, p := range existingProviders {
				if p.Name == providerName {
					stored = p
					break
				}
			}
		}
		if stored.ID == "" {
			s, storeErr := c.createDNSProvider(providerName, token, opts.CFBaseURL)
			if storeErr != nil {
				fmt.Fprintf(stderr, "error: storing the DNS provider failed: %v\n", storeErr)
				return 1
			}
			stored = s
			fmt.Fprintf(stdout, "  DNS provider stored (id %s); plaintext token discarded from wizard memory\n", stored.ID)
		} else {
			updated, updateErr := c.updateDNSProvider(stored.ID, providerName, token, opts.CFBaseURL)
			if updateErr != nil {
				fmt.Fprintf(stderr, "error: updating the stored DNS provider credentials failed: %v\n", updateErr)
				return 1
			}
			stored = updated
			fmt.Fprintf(stdout, "  DNS provider reused and credentials updated (id %s)\n", stored.ID)
		}
		state.ProviderID = stored.ID
		providerIDForSetup = stored.ID
	} else {
		state.ProviderID = ""
		fmt.Fprintln(stdout, "  DNS method: manual (no Cloudflare account or token required)")
		label, labelErr := normalizeWizardPanelLabel(opts.PanelLabel, apex)
		if labelErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", labelErr)
			return 2
		}
		opts.PanelLabel = label
	}

	ip4 := strings.TrimSpace(opts.IPv4)
	if ip4 == "" {
		ip4 = publicIPv4()
	}
	if ip4 == "" {
		ip4 = strings.TrimSpace(promptLine(opts.Stdin, stdout, "Public IPv4 address for the apex and panel DNS A records (leave empty if IPv6-only)", ""))
	}
	if ip4 != "" && !isPublicIPv4(net.ParseIP(ip4)) {
		fmt.Fprintf(stderr, "error: invalid public IPv4 address: %s\n", ip4)
		return 2
	}
	ip6 := strings.TrimSpace(opts.IPv6)
	if ip6 == "" {
		if detected, v6Err := detectPublicIPv6(func(network, address string) (net.Conn, error) {
			return net.DialTimeout(network, address, 3*time.Second)
		}); v6Err == nil {
			if opts.Yes {
				// Automatic dual-stack provisioning: create all four required
				// records without an extra prompt in unattended installs.
				ip6 = detected
			} else if strings.EqualFold(strings.TrimSpace(promptLine(opts.Stdin, stdout, fmt.Sprintf("Create DNS AAAA records for %s and the panel subdomain -> %s? [Y/n]", apex, detected), "y")), "y") {
				ip6 = detected
			}
		} else {
			fmt.Fprintf(stdout, "  IPv6: no strict public IPv6 reachability detected (%v); AAAA records will not be created\n", v6Err)
		}
	}
	if ip4 == "" && ip6 == "" {
		fmt.Fprintln(stderr, "error: at least one public IPv4 or IPv6 address is required for automatic DNS")
		return 1
	}
	panelProxied := opts.PanelProxied
	if dnsMethod == "cloudflare" {
		if !opts.Yes && !panelProxied {
			panelProxied = strings.EqualFold(strings.TrimSpace(promptLine(opts.Stdin, stdout, "Proxy the panel subdomain through the Cloudflare edge? (apex stays DNS-only for Hysteria2 UDP) [y/N]", "n")), "y")
		}
		if panelProxied {
			if !opts.PanelProxied || !opts.Yes {
				ack := promptLine(opts.Stdin, stdout, "  Proxied mode requires zone SSL/TLS = Full (strict) end-to-end. The wizard NEVER changes zone settings. Type 'full-strict' to accept or 'dns-only' to keep the panel record unproxied", "")
				switch strings.ToLower(strings.TrimSpace(ack)) {
				case "full-strict":
				case "dns-only":
					panelProxied = false
				default:
					fmt.Fprintln(stderr, "error: explicit acknowledgement required; domain provisioning aborted")
					return 1
				}
			}
		}
	} else {
		panelProxied = false
	}
	email := opts.Email
	if email == "" {
		email = strings.TrimSpace(promptLine(opts.Stdin, stdout, "ACME contact email", ""))
	}
	if email == "" {
		fmt.Fprintln(stderr, "error: a contact email is required for the ACME account")
		return 2
	}
	normalizedEmail, emailErr := validateACMEContactEmail(email)
	if emailErr != nil {
		fmt.Fprintf(stderr, "error: %v\n", emailErr)
		return 2
	}
	email = normalizedEmail
	directory := leProductionDirectory
	if opts.Staging {
		directory = leStagingDirectory
	}
	panelOnly := opts.Profile == "control-plane"
	panelHostForManual := opts.PanelLabel + "." + apex
	if dnsMethod == "manual" {
		if panelOnly {
			fmt.Fprintf(stdout, "  manual DNS for panel %s (Control Plane only: only panel A/AAAA records are needed here; Remote Node creates apex endpoint records)\n", panelHostForManual)
		} else {
			fmt.Fprintf(stdout, "  manual DNS for apex %s and panel %s\n", apex, panelHostForManual)
		}
		records := manualAddressRecords(apex, panelHostForManual, panelOnly, ip4, ip6)
		printManualDNSRecords(stdout, records)
		fmt.Fprintln(stdout, "  Create these records in your DNS provider now; waiting for public DNS propagation...")
		if err := verifyManualDNSRecords(c, records, stdout); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		// Pre-issue certificates with the wizard inventory names so the manual
		// domain setup below reuses them instead of attempting a provider API.
		panelCert, certErr := ensureManualWizardCertificate(c, panelHostForManual, "wizard-panel-"+panelHostForManual, "http01", directory, email, stdout, stderr)
		if certErr != nil {
			fmt.Fprintf(stderr, "error: panel certificate issuance failed: %v\n", certErr)
			return 1
		}
		apexChallenge := "http01"
		if panelOnly {
			// In Control Plane-only mode apex DNS points at the Remote Node,
			// not this panel, so HTTP-01 cannot validate the apex: use a
			// manually-created DNS-01 TXT record instead.
			apexChallenge = "dns01-manual"
		}
		apexCert, certErr := ensureManualWizardCertificate(c, apex, "wizard-apex-"+apex, apexChallenge, directory, email, stdout, stderr)
		if certErr != nil {
			fmt.Fprintf(stderr, "error: apex certificate issuance failed: %v\n", certErr)
			return 1
		}
		state.CertID = panelCert.ID
		state.ApexCertID = apexCert.ID
		saveStateOrWarn(state, opts.StatePath, stderr)
	} else if panelOnly {
		fmt.Fprintf(stdout, "  provisioning panel DNS+TLS for apex %s and panel subdomain (Control Plane only: only panel A/AAAA records are created here; Remote Node creates apex endpoint records)...\n", apex)
	} else {
		fmt.Fprintf(stdout, "  provisioning DNS+TLS for apex %s and panel subdomain (this can take a minute)...\n", apex)
	}
	var result domainSetupResultOut
	var setupErr error
	if dnsMethod == "manual" {
		result, setupErr = c.setupDomainConfigurationWithMethod(apex, opts.PanelLabel, "manual", "", wizardHTTP01Listen, ip4, ip6, false, panelOnly, directory, email)
	} else {
		result, setupErr = c.setupDomainConfiguration(apex, opts.PanelLabel, providerIDForSetup, ip4, ip6, panelProxied, panelOnly, directory, email)
	}
	if setupErr != nil {
		fmt.Fprintf(stderr, "error: domain provisioning failed: %v\n", setupErr)
		return 1
	}
	host := result.Mapping.PanelHostname
	if host == "" || result.PanelCertificate.ID == "" {
		fmt.Fprintln(stderr, "error: domain provisioning returned an incomplete panel mapping/certificate")
		return 1
	}
	state.ApexCertID = result.ApexCertificate.ID
	saveStateOrWarn(state, opts.StatePath, stderr)
	fmt.Fprintf(stdout, "  apex domain:     %s (Hysteria2 subscriptions/configs + Cloud Panah website)\n", result.Mapping.ApexDomain)
	fmt.Fprintf(stdout, "  panel hostname:  %s (label %s)\n", host, result.Mapping.PanelLabel)
	if opts.PanelLabel == "" {
		fmt.Fprintf(stdout, "  generated panel subdomain confirmed: %s\n", host)
	}
	for _, rec := range result.DNSRecords {
		state := "verified"
		if rec.Created {
			state = "created"
		} else if dnsMethod == "manual" {
			state = "verified (manual)"
		}
		if !rec.Verified {
			state += " (public resolution not yet confirmed)"
		}
		purpose := rec.Purpose
		if purpose == "" {
			purpose = "required DNS address record"
		}
		fmt.Fprintf(stdout, "  DNS %s %s -> %s [%s, proxied=%v] purpose: %s\n", rec.Type, rec.Hostname, rec.Content, state, rec.Proxied, purpose)
	}
	if ip4 == "" {
		fmt.Fprintln(stdout, "  DNS A records: NOT CREATED (no public IPv4 address provided/detected)")
	}
	if ip6 == "" {
		fmt.Fprintln(stdout, "  DNS AAAA records: NOT CREATED (no strict public IPv6 connectivity detected/provided); IPv4-only deployment")
	}
	fmt.Fprintf(stdout, "  certificates:    panel=%s (%s), apex=%s (%s)\n",
		result.PanelCertificate.ID, result.PanelCertificate.NotAfter, result.ApexCertificate.ID, result.ApexCertificate.NotAfter)
	for _, mig := range result.InstanceMigrations {
		if mig.OperationID != "" {
			if waitErr := c.waitOperation(mig.OperationID, 2*time.Minute); waitErr != nil {
				fmt.Fprintf(stderr, "warning: instance %s apex config apply did not confirm: %v\n", mig.InstanceName, waitErr)
			} else {
				fmt.Fprintf(stdout, "  instance %s: apex config generation %d applied\n", mig.InstanceName, mig.Generation)
			}
		} else if mig.ApplyError != "" {
			fmt.Fprintf(stderr, "warning: instance %s apex config generation %d created but apply not queued: %s\n", mig.InstanceName, mig.Generation, mig.ApplyError)
		}
	}
	verify, verifyErr := c.verifyDomainConfiguration()
	if verifyErr != nil {
		fmt.Fprintf(stderr, "warning: domain verification request failed: %v\n", verifyErr)
	} else {
		fmt.Fprintf(stdout, "  domain verification: valid=%v apex_dns=%v panel_dns=%v\n",
			boolField(verify, "valid"), boolField(verify, "apex_dns_ok"), boolField(verify, "panel_dns_ok"))
		if errs, ok := verify["certificate_errors"].([]any); ok && len(errs) > 0 {
			fmt.Fprintf(stderr, "error: domain certificate verification failed: %v\n", errs)
			return 1
		}
		if checks, ok := verify["instances"].([]any); ok {
			for _, raw := range checks {
				if item, ok := raw.(map[string]any); ok {
					status, _ := item["status"].(string)
					if status != "pass" {
						name, _ := item["instance_name"].(string)
						detail, _ := item["detail"].(string)
						fmt.Fprintf(stderr, "error: instance %s apex verification failed: %s\n", name, detail)
						return 1
					}
				}
			}
		}
	}
	state.Hostname = host
	state.ApexDomain = result.Mapping.ApexDomain
	state.CertID = result.PanelCertificate.ID
	*hostOut = host
	*certOut = result.PanelCertificate
	state.markDone(stageDNS)
	state.markDone(stageCert)
	saveStateOrWarn(state, opts.StatePath, stderr)
	return 0
}

// httpRedirectCheck verifies the plain-HTTP listener issues a 308 redirect to
// the same host over HTTPS without following it.
func httpRedirectCheck(url string) error {
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPermanentRedirect {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); !strings.HasPrefix(loc, "https://") {
		return fmt.Errorf("redirect location is not https")
	}
	return nil
}

// subscriptionRouteCheck verifies the public subscription route is reachable
// (an empty token path should return a bounded 4xx, never a 5xx/network error).
func subscriptionRouteCheck(url string) error {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return nil
}

func boolField(m map[string]any, key string) bool {
	v, _ := m[key].(bool)
	return v
}

func validatePanelPort(port string) error {
	port = strings.TrimSpace(port)
	if port == "" {
		return errors.New("public panel HTTPS port is required")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("public panel HTTPS port must be between 1 and 65535")
	}
	return nil
}

func validateTrustedProxyList(raw string) error {
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.ContainsAny(part, "\r\n\x00") {
			return errors.New("trusted proxy list contains control characters")
		}
		if _, _, err := net.ParseCIDR(part); err != nil {
			return fmt.Errorf("invalid trusted proxy CIDR %q", part)
		}
	}
	return nil
}

// serverFlagsEnv renders the bounded non-secret serve flag environment written
// to /etc/h2mp/server-flags.env: panel TLS wiring + the remote Agent gateway
// listener and dedicated Agent CA directory (P3 needs no manual flags).
func serverFlagsEnv(port, trusted string) string {
	return serverFlagsEnvFor(port, trusted, "")
}

func serverFlagsEnvFor(port, trusted, websiteHost string) string {
	var env strings.Builder
	env.WriteString("# h2mp-wizard: bounded, non-secret serve flag environment (G-1).\n")
	env.WriteString("# Loaded by h2mp-server.service EnvironmentFile; explicit argv flags take precedence.\n")
	env.WriteString("H2MP_SERVE_LISTEN=0.0.0.0:" + port + "\n")
	env.WriteString("H2MP_SERVE_TLS_CERT=" + panelCertPath + "\n")
	env.WriteString("H2MP_SERVE_TLS_KEY=" + panelKeyPath + "\n")
	if strings.TrimSpace(websiteHost) != "" {
		env.WriteString("H2MP_SERVE_WEBSITE_DIR=" + websiteStaticDir + "\n")
		env.WriteString("H2MP_SERVE_WEBSITE_HOST=" + strings.TrimSpace(websiteHost) + "\n")
		env.WriteString("H2MP_SERVE_WEBSITE_TLS_CERT=" + websiteCertPath + "\n")
		env.WriteString("H2MP_SERVE_WEBSITE_TLS_KEY=" + websiteKeyPath + "\n")
	}
	env.WriteString("H2MP_SERVE_HTTP_REDIRECT=0.0.0.0:80\n")
	if strings.TrimSpace(trusted) != "" {
		env.WriteString("H2MP_SERVE_TRUSTED_PROXY=" + strings.TrimSpace(trusted) + "\n")
	}
	env.WriteString("H2MP_SERVE_AGENT_LISTEN=" + agentGatewayListen + "\n")
	env.WriteString("H2MP_SERVE_AGENT_CA_DIR=" + agentCADir + "\n")
	return env.String()
}

// grantPanelReadable transfers wizard-written TLS material to the unprivileged
// panel service user (User=h2mp in h2mp-server.service): the directory becomes
// 0700 h2mp:h2mp and the file h2mp:h2mp with mode. Ownership by the service
// user lets h2mp-server refresh the files after ACME certificate renewal.
func grantPanelReadable(path string, mode os.FileMode) error {
	usr, err := user.Lookup("h2mp")
	if err != nil {
		return fmt.Errorf("lookup h2mp user: %w", err)
	}
	uid, err := strconv.Atoi(usr.Uid)
	if err != nil {
		return fmt.Errorf("parse h2mp uid: %w", err)
	}
	grp, err := user.LookupGroup("h2mp")
	if err != nil {
		return fmt.Errorf("lookup h2mp group: %w", err)
	}
	gid, err := strconv.Atoi(grp.Gid)
	if err != nil {
		return fmt.Errorf("parse h2mp gid: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.Chown(dir, uid, gid); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chown(path, uid, gid); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}

func printTokenGuidance(w io.Writer) {
	fmt.Fprintln(w, `
Create a scoped Cloudflare API token (the wizard cannot do this for you):
  1. Open https://dash.cloudflare.com/profile/api-tokens -> Create Token -> Custom token
  2. Permissions: Zone -> Zone -> Read  AND  Zone -> DNS -> Edit
  3. Zone Resources: Include -> Specific zone (recommended: only the target zone)
  4. Continue -> Create; copy the token (it is shown once)
The token is used for zone lookups, the wizard DNS:Edit probe, DNS-01
challenges and (optionally) A/AAAA record management. No account, SSL/TLS
zone, or cache permissions are needed or used.`)
}

func redactToken(msg, token string) string {
	if token != "" && strings.Contains(msg, token) {
		return strings.ReplaceAll(msg, token, "[REDACTED]")
	}
	return msg
}

func waitHealthy(baseURL string, within time.Duration) error {
	deadline := time.Now().Add(within)
	client := &http.Client{Timeout: 3 * time.Second}
	var last error
	for {
		resp, err := client.Get(baseURL + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode < 500 {
				return nil
			}
			last = fmt.Errorf("healthz returned %d", resp.StatusCode)
		} else {
			last = err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("panel did not become healthy within %s: %w", within, last)
		}
		time.Sleep(time.Second)
	}
}

func httpsCheck(url string, insecure bool, within time.Duration) error {
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: insecure}, //nolint:gosec // loopback verification path
		},
	}
	deadline := time.Now().Add(within)
	var last error
	for {
		resp, err := client.Get(url)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode < 400 {
				return nil
			}
			last = fmt.Errorf("%s returned %d", url, resp.StatusCode)
		} else {
			last = err
		}
		if time.Now().After(deadline) {
			return last
		}
		time.Sleep(time.Second)
	}
}

// httpsCheckHostHeader verifies a local HTTPS listener with a specific Host
// header (used to test the static website hostname on the shared 443 listener
// before public DNS points at this server).
func httpsCheckHostHeader(addr, hostHeader, requestPath string, insecure bool, within time.Duration) error {
	deadline := time.Now().Add(within)
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: insecure}, //nolint:gosec // loopback verification path
		},
	}
	var last error
	for {
		req, err := http.NewRequest(http.MethodGet, "https://"+addr+requestPath, nil)
		if err != nil {
			return err
		}
		req.Host = hostHeader
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			last = fmt.Errorf("host %s %s returned %d", hostHeader, requestPath, resp.StatusCode)
		} else {
			last = err
		}
		if time.Now().After(deadline) {
			return last
		}
		time.Sleep(time.Second)
	}
}

func hstsPresent(url string) bool {
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}, //nolint:gosec // loopback verification path
		},
	}
	resp, err := client.Get(url)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return strings.Contains(strings.ToLower(resp.Header.Get("Strict-Transport-Security")), "max-age")
}

func publicIPv4() string {
	conn, err := net.DialTimeout("udp", "1.1.1.1:80", 3*time.Second)
	if err != nil {
		return ""
	}
	defer conn.Close()
	addr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || !isPublicIPv4(addr.IP) {
		return ""
	}
	return addr.IP.String()
}

// isPublicIPv4 reports whether ip is a globally routable unicast IPv4 address
// (never loopback, RFC1918/CGNAT private, link-local, multicast or unspecified).
func isPublicIPv4(ip net.IP) bool {
	if ip == nil || ip.To4() == nil {
		return false
	}
	if !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	return true
}

// waitTCP waits until a TCP listener accepts a connection on addr, bounded by
// within. Used to verify the restarted panel/agent-gateway listeners are up
// without arbitrary sleeps.
func waitTCP(addr string, within time.Duration) error {
	deadline := time.Now().Add(within)
	var last error
	for {
		conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		last = err
		if time.Now().After(deadline) {
			return last
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// isPublicIPv6 reports whether ip is a globally routable unicast IPv6 address
// (never loopback, link-local, multicast, unspecified or RFC1918/ULA private).
func isPublicIPv6(ip net.IP) bool {
	if ip == nil || ip.To4() != nil || ip.To16() == nil {
		return false
	}
	if !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	return true
}

// detectPublicIPv6 performs a strict IPv6 reachability check: it must open an
// outbound TCP6 connection to a stable global IPv6 endpoint and the chosen
// local source address must itself be a public global IPv6 address.
func detectPublicIPv6(dial func(network, address string) (net.Conn, error)) (string, error) {
	targets := []string{"[2606:4700:4700::1111]:443", "[2001:4860:4860::8888]:443"}
	var lastErr error
	for _, target := range targets {
		conn, err := dial("tcp6", target)
		if err != nil {
			lastErr = err
			continue
		}
		localAddr := conn.LocalAddr()
		_ = conn.Close()
		tcpAddr, ok := localAddr.(*net.TCPAddr)
		if ok && isPublicIPv6(tcpAddr.IP) {
			return tcpAddr.IP.String(), nil
		}
		lastErr = fmt.Errorf("local address %v is not a public IPv6 address", localAddr)
	}
	if lastErr == nil {
		lastErr = errors.New("no public IPv6 connectivity")
	}
	return "", lastErr
}

func portInUse(addr string) bool {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return true
	}
	_ = ln.Close()
	return false
}

func freeDiskMiB(path string) (uint64, error) {
	// Bounded statfs without cgo: parse `df -Pm` output for the mount point.
	out, err := exec.Command("/usr/bin/df", "-Pm", path).Output()
	if err != nil {
		return 0, err
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) < 2 {
		return 0, errors.New("df output unexpected")
	}
	fields := strings.Fields(lines[len(lines)-1])
	if len(fields) < 4 {
		return 0, errors.New("df output unexpected")
	}
	var avail uint64
	for _, ch := range fields[3] {
		if ch < '0' || ch > '9' {
			return 0, errors.New("df output unexpected")
		}
		avail = avail*10 + uint64(ch-'0')
	}
	return avail, nil
}

func runHelperWithExtraFile(stdout, stderr io.Writer, extra *os.File, args ...string) (int, error) {
	const bin = "/usr/local/lib/h2mp/h2mp-helper"
	if _, err := os.Stat(bin); err != nil {
		return 127, fmt.Errorf("%s not found", bin)
	}
	// #nosec G204 -- fixed binary path, argv list, no shell.
	cmd := exec.Command(bin, args...)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Stdin = os.Stdin
	cmd.ExtraFiles = []*os.File{extra} // child sees fd 3 (pipe write-end)
	err := cmd.Run()
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	return 1, err
}

// drainPipe reads one bounded write from the pipe read-end after the child
// exits (the child wrote the one-time credential to fd 3 before finishing).
func drainPipe(pr *os.File) []byte {
	type result struct {
		data []byte
	}
	ch := make(chan result, 1)
	go func() {
		buf := make([]byte, 512)
		n, _ := pr.Read(buf)
		ch <- result{data: buf[:n]}
	}()
	select {
	case r := <-ch:
		return r.data
	case <-time.After(5 * time.Second):
		return nil
	}
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func recordVerb(rec map[string]any) string {
	if created, ok := rec["created"].(bool); ok && created {
		return "created"
	}
	return "verified existing"
}

func orDash(s string) string {
	if s == "" {
		return "(detect failed; will prompt)"
	}
	return s
}

func firstNonZero(a, b int) int {
	if a != 0 {
		return a
	}
	return b
}

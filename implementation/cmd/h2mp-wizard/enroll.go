package main

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/acme"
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
                     [--apex-domain DOMAIN --ipv4 ADDR --ipv6 ADDR
                      --dns-method cloudflare|manual
                      [(--cf-token-env NAME | --cf-token-fd N) for cloudflare]]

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
    --enrollment-token-file /root/enrollment-token \
    --apex-domain <apex-domain> --cf-token-fd 3 3< /root/cf-token   # 0600 files, delete after use

Verification after the node starts:
  - CP:  GET /api/v1/servers/{id}/health  (or `+"`h2mp server health <id>`"+`)
  - node: h2mp-helper doctor --mode agent
The node mTLS key is generated ON the node; only the CSR leaves it.
`)
	return 0
}

// enrollNodeSide executes the node-side install by delegating to the helper
// agent-mode verb (the wizard adds no install logic).
type nodeDNSOptions struct {
	apexDomain string
	ipv4       string
	ipv6       string
	cfTokenEnv string
	cfTokenFD  int
	cfBaseURL  string
	dnsMethod  string
}

// nodeAddressRecordCheck is a test seam for manual-DNS propagation checks.
var nodeAddressRecordCheck = acme.CheckAddressRecordResolution

func enrollNodeSide(args []string, stderr *os.File) int {
	bundleDir, publicKeyPath := "", ""
	rest := make([]string, 0, len(args)+2)
	var dnsOpts nodeDNSOptions
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--node-side":
			continue
		case "--bundle":
			if i+1 >= len(args) {
				return usageError("--bundle requires a value")
			}
			bundleDir = args[i+1]
			rest = append(rest, "--bundle", args[i+1])
			i++
		case "--public-key":
			if i+1 >= len(args) {
				return usageError("--public-key requires a value")
			}
			publicKeyPath = args[i+1]
			rest = append(rest, "--public-key", args[i+1])
			i++
		case "--apex-domain", "--ipv4", "--ipv6", "--cf-token-env", "--cf-token-fd", "--cf-base-url", "--dns-method":
			if i+1 >= len(args) {
				return usageError(args[i] + " requires a value")
			}
			value := strings.TrimSpace(args[i+1])
			switch args[i] {
			case "--apex-domain":
				dnsOpts.apexDomain = value
			case "--ipv4":
				dnsOpts.ipv4 = value
			case "--ipv6":
				dnsOpts.ipv6 = value
			case "--cf-token-env":
				dnsOpts.cfTokenEnv = value
			case "--cf-token-fd":
				n := 0
				if _, err := fmt.Sscanf(value, "%d", &n); err != nil || n <= 0 {
					return usageError("--cf-token-fd requires a positive file descriptor")
				}
				dnsOpts.cfTokenFD = n
			case "--cf-base-url":
				dnsOpts.cfBaseURL = strings.TrimRight(value, "/")
			case "--dns-method":
				method := strings.ToLower(value)
				if method != "cloudflare" && method != "manual" {
					return usageError("--dns-method must be cloudflare or manual")
				}
				dnsOpts.dnsMethod = method
			}
			i++
		default:
			rest = append(rest, args[i])
		}
	}
	// Self-bootstrap: verify the signed Agent bundle and install the helper
	// from it before invoking any helper verb.
	if err := ensureHelperReady(bundleDir, publicKeyPath, release.ChannelAgent, os.Stdout); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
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
	if dnsOpts.apexDomain != "" {
		if dnsCode := provisionNodeApexDNS(dnsOpts, os.Stdout, stderr); dnsCode != 0 {
			return dnsCode
		}
	} else {
		fmt.Fprintln(os.Stdout, "DNS: skipped (no apex domain supplied); apex endpoint A/AAAA records were not created")
	}
	fmt.Fprintln(os.Stdout, "verify with: h2mp-helper doctor --mode agent")
	return 0
}

// provisionNodeApexDNS creates/updates the Hysteria2 apex A/AAAA endpoint
// records on the Remote Node itself using the Cloudflare token supplied via a
// 0600 file descriptor (or env/interactive prompt). Existing single apex
// records pointing at another host are replaced so a newly enrolled node can
// take ownership of the apex endpoint; IPv6 is created only when a public
// address is available/provided and missing IPv6 is reported explicitly.
func provisionNodeApexDNS(opts nodeDNSOptions, stdout, stderr *os.File) int {
	apex, err := acme.NormalizeHostname(opts.apexDomain)
	if err != nil {
		fmt.Fprintf(stderr, "error: invalid apex domain: %v\n", err)
		return 2
	}
	method := strings.ToLower(strings.TrimSpace(opts.dnsMethod))
	if method == "" {
		switch {
		case opts.cfTokenEnv != "" || opts.cfTokenFD > 0:
			method = "cloudflare"
		default:
			fmt.Fprintln(stdout, "Choose the DNS configuration method for apex records:")
			fmt.Fprintln(stdout, "  1) Cloudflare API  (automatic records; requires a Cloudflare API token)")
			fmt.Fprintln(stdout, "  2) Manual DNS      (you create the displayed A/AAAA records)")
			answer := strings.ToLower(strings.TrimSpace(promptLine(bufio.NewReader(os.Stdin), stdout, "Select DNS method [1-2] (default 1)", "1")))
			switch answer {
			case "", "1", "cloudflare", "cloudflare api":
				method = "cloudflare"
			case "2", "manual", "manual dns":
				method = "manual"
			default:
				fmt.Fprintln(stderr, "error: invalid DNS method choice")
				return 2
			}
		}
	}
	if method != "cloudflare" && method != "manual" {
		fmt.Fprintln(stderr, "error: --dns-method must be cloudflare or manual")
		return 2
	}
	ip4 := strings.TrimSpace(opts.ipv4)
	if ip4 == "" {
		ip4 = publicIPv4()
	}
	ip6 := strings.TrimSpace(opts.ipv6)
	if ip6 == "" {
		if detected, v6Err := detectPublicIPv6(func(network, address string) (net.Conn, error) {
			return net.DialTimeout(network, address, 3*time.Second)
		}); v6Err == nil {
			ip6 = detected
		}
	}
	if ip4 == "" && ip6 == "" {
		fmt.Fprintln(stderr, "error: no public IPv4 or IPv6 address available for apex DNS records")
		return 1
	}
	if ip4 != "" {
		normalized, valErr := acme.ValidateAddressContent(acme.RecordTypeA, ip4)
		if valErr != nil {
			fmt.Fprintf(stderr, "error: invalid public IPv4 address: %v\n", valErr)
			return 2
		}
		ip4 = normalized
	}
	if ip6 != "" {
		normalized, valErr := acme.ValidateAddressContent(acme.RecordTypeAAAA, ip6)
		if valErr != nil {
			fmt.Fprintf(stderr, "error: invalid public IPv6 address: %v\n", valErr)
			return 2
		}
		ip6 = normalized
	}
	if method == "manual" {
		fmt.Fprintln(stdout, "  DNS method: manual (no Cloudflare account or token required)")
		records := manualAddressRecords(apex, "", false, ip4, ip6)
		printManualDNSRecords(stdout, records)
		fmt.Fprintln(stdout, "  Create these records in your DNS provider now; waiting for public DNS propagation...")
		for _, rec := range records {
			rtype := acme.RecordTypeA
			if rec.Type == "AAAA" {
				rtype = acme.RecordTypeAAAA
			}
			verifyCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			_, verifyErr := nodeAddressRecordCheck(verifyCtx, rec.Name, rtype, rec.Value, true, 2*time.Minute)
			cancel()
			if verifyErr != nil {
				fmt.Fprintf(stderr, "error: manual DNS record %s %s -> %s was not verified: %v\n", rec.Type, rec.Name, rec.Value, verifyErr)
				return 1
			}
			fmt.Fprintf(stdout, "  DNS %s %s -> %s [manual, verified, proxied=false]\n", rec.Type, rec.Name, rec.Value)
		}
		if ip4 == "" {
			fmt.Fprintln(stdout, "  DNS A records: SKIPPED (no public IPv4 address provided/detected)")
		}
		if ip6 == "" {
			fmt.Fprintln(stdout, "  DNS AAAA records: SKIPPED (no strict public IPv6 connectivity detected/provided); IPv4-only node")
		}
		return 0
	}
	token := ""
	switch {
	case opts.cfTokenEnv != "":
		t, readErr := readSecretEnv(opts.cfTokenEnv)
		if readErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", readErr)
			return 1
		}
		token = t
	case opts.cfTokenFD > 0:
		t, readErr := readSecretFD(opts.cfTokenFD)
		if readErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", readErr)
			return 1
		}
		token = t
	default:
		printTokenGuidance(stdout)
		t, readErr := readSecretStdin(bufio.NewReader(os.Stdin), stdout, "Cloudflare API token")
		if readErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", readErr)
			return 1
		}
		token = t
	}
	provider, err := acme.NewCloudflareProvider(token, opts.cfBaseURL)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	zone, err := provider.PreflightZone(ensureCtx2(), apex, true)
	if err != nil {
		fmt.Fprintf(stderr, "error: Cloudflare preflight failed: %v\n", redactToken(err.Error(), token))
		return 1
	}
	fmt.Fprintf(stdout, "  preflight ok: zone %s verified (Zone:Read + DNS:Edit probe)\n", zone.Name)
	upsert := func(rtype acme.AddressRecordType, content, purpose string) error {
		opCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		res, upErr := provider.ReplaceAddressRecord(opCtx, apex, rtype, content, false, 300)
		if upErr != nil {
			return upErr
		}
		state := "verified"
		if res.Created {
			state = "created"
		} else if res.Updated {
			state = "updated"
		} else if res.FoundExisting {
			state = "existing"
		}
		verifyCtx, verifyCancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer verifyCancel()
		if _, verifyErr := acme.CheckAddressRecordResolution(verifyCtx, apex, rtype, content, true, 2*time.Minute); verifyErr != nil {
			return fmt.Errorf("%s %s did not resolve as expected: %w", rtype, apex, verifyErr)
		}
		fmt.Fprintf(stdout, "  DNS %s %s -> %s [%s, proxied=false] purpose: %s\n", rtype, apex, content, state+" verified", purpose)
		return nil
	}
	if ip4 != "" {
		if err := upsert(acme.RecordTypeA, ip4, "Hysteria2 configuration/apex endpoint (IPv4); used as subscription server address and TLS identity on this Remote Node"); err != nil {
			fmt.Fprintf(stderr, "error: apex A record failed: %v\n", redactToken(err.Error(), token))
			return 1
		}
	} else {
		fmt.Fprintln(stdout, "  DNS A records: NOT CREATED (no public IPv4 address provided/detected)")
	}
	if ip6 != "" {
		if err := upsert(acme.RecordTypeAAAA, ip6, "Hysteria2 configuration/apex endpoint (IPv6); used as subscription server address and TLS identity on this Remote Node"); err != nil {
			fmt.Fprintf(stderr, "error: apex AAAA record failed: %v\n", redactToken(err.Error(), token))
			return 1
		}
	} else {
		fmt.Fprintln(stdout, "  DNS AAAA records: NOT CREATED (no strict public IPv6 connectivity detected/provided); IPv4-only node")
	}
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

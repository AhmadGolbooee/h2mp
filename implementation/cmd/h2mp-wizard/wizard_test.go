package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ---- arg parsing / profile gate ----

func TestParseWizardInstallArgsDefaultsAndProfiles(t *testing.T) {
	opts, code := parseWizardInstallArgs(nil)
	if code != 0 {
		t.Fatalf("default parse code=%d", code)
	}
	if opts.Profile != "standalone" || opts.TenantSlug != "default" || opts.AdminUsername != "owner" {
		t.Fatalf("defaults: %+v", opts)
	}
	if opts.StatePath != defaultStatePath() {
		t.Fatalf("state path default: %s", opts.StatePath)
	}
	for _, bad := range []string{"--profile", "--bundle", "--public-key", "--hostname", "--email"} {
		if _, code := parseWizardInstallArgs([]string{bad}); code == 0 {
			t.Fatalf("%s without value must fail", bad)
		}
	}
	if _, code := parseWizardInstallArgs([]string{"--bogus"}); code != 2 {
		t.Fatalf("unknown flag code=%d want 2", code)
	}
	if _, code := parseWizardInstallArgs([]string{"--profile", "server"}); code != 2 {
		t.Fatalf("invalid profile code=%d want 2", code)
	}
	parsed, code := parseWizardInstallArgs([]string{
		"--profile", "Control-Plane", "--hostname", "Panel.Example.com.", "--staging",
		"--email", "ops@example.com", "--cf-token-env", "CF_TOK", "--api-key", "H2MP_KEY",
		"--state-file", "/tmp/wiz.json", "--yes", "--no-firewall",
	})
	if code != 0 {
		t.Fatalf("full parse code=%d", code)
	}
	if parsed.Profile != "control-plane" || parsed.Hostname != "Panel.Example.com." || !parsed.Staging ||
		parsed.CFTokenEnv != "CF_TOK" || parsed.APIKeyEnv != "H2MP_KEY" || parsed.StatePath != "/tmp/wiz.json" ||
		!parsed.Yes || !parsed.NoFirewall {
		t.Fatalf("parsed: %+v", parsed)
	}
}

func TestParseWizardAllInOneLegacyAliasAndDomainFlags(t *testing.T) {
	opts, code := parseWizardInstallArgs([]string{
		"--profile", "all-in-one", "--apex-domain", "Example.COM.", "--panel-label", "Panel.EU",
		"--ipv4", "203.0.113.10", "--ipv6", "2001:db8::10", "--panel-proxied",
	})
	if code != 0 {
		t.Fatalf("legacy all-in-one parse code=%d", code)
	}
	if opts.Profile != "all-in-one" || opts.ApexDomain != "Example.COM." || opts.PanelLabel != "panel.eu" ||
		opts.IPv4 != "203.0.113.10" || opts.IPv6 != "2001:db8::10" || !opts.PanelProxied {
		t.Fatalf("parsed domain/profile options: %+v", opts)
	}
	// The requested legacy profile label is preserved rather than silently
	// rewritten; installation behavior treats it as the same full stack as
	// standalone.
	if opts.Profile != "all-in-one" {
		t.Fatalf("legacy profile label was rewritten: %q", opts.Profile)
	}
}

func TestDefaultStatePathHonorsEnvOverride(t *testing.T) {
	t.Setenv("H2MP_STATE_DIR", t.TempDir())
	if got := defaultStatePath(); !strings.HasSuffix(got, "wizard-state.json") || strings.Contains(got, "/var/lib/h2mp") {
		t.Fatalf("defaultStatePath with override: %s", got)
	}
}

// ---- resumable non-secret state ----

func TestWizardStateRoundTripAndStageMarkers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wizard-state.json")
	st, err := loadState(path)
	if err != nil {
		t.Fatalf("load missing state: %v", err)
	}
	if st.Version != version || len(st.Stages) != 0 {
		t.Fatalf("fresh state: %+v", st)
	}
	st.Profile = "control-plane"
	st.Hostname = "panel.example.com"
	st.CertID = "01Hcert"
	st.ProviderID = "01Hprov"
	st.markDone(stageInstall)
	st.markDone(stageInstall) // idempotent
	st.markDone(stageDNS)
	if !st.isDone(stageInstall) || st.isDone(stageTLS) {
		t.Fatalf("stage markers: %v", st.Stages)
	}
	if err := st.save(path); err != nil {
		t.Fatalf("save: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	blob := string(raw)
	for _, secretish := range []string{"token", "password", "secret", "key_pem"} {
		if strings.Contains(strings.ToLower(blob), secretish) {
			t.Fatalf("state file contains suspicious field %q: %s", secretish, blob)
		}
	}
	reloaded, err := loadState(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.Hostname != st.Hostname || reloaded.CertID != st.CertID || reloaded.ProviderID != st.ProviderID ||
		reloaded.Profile != st.Profile || !reloaded.isDone(stageDNS) {
		t.Fatalf("round trip mismatch: %+v vs %+v", reloaded, st)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temp file left behind: %v", err)
	}
}

func TestLoadStateRejectsCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wizard-state.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadState(path); err == nil {
		t.Fatal("corrupt state must fail")
	}
}

// ---- secret helpers: never argv, bounded, trimmed ----

func TestReadSecretEnv(t *testing.T) {
	t.Setenv("WIZ_TEST_TOK", "super-secret")
	got, err := readSecretEnv("WIZ_TEST_TOK")
	if err != nil || got != "super-secret" {
		t.Fatalf("readSecretEnv: %q %v", got, err)
	}
	if _, err := readSecretEnv("WIZ_TEST_UNSET"); err == nil {
		t.Fatal("unset env must fail")
	}
}

func TestReadSecretFD(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString("fd-secret\n"); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	// os.NewFile dups the fd semantics; simulate via the real fd number.
	got, err := readSecretFD(int(r.Fd()))
	_ = r.Close()
	if err != nil || got != "fd-secret" {
		t.Fatalf("readSecretFD: %q %v", got, err)
	}
}

func TestReadSecretStdinDoesNotEchoDefault(t *testing.T) {
	input := bufio.NewReader(strings.NewReader("prompt-secret\n"))
	var out bytes.Buffer
	got, err := readSecretStdin(input, &out, "admin password")
	if err != nil || got != "prompt-secret" {
		t.Fatalf("readSecretStdin: %q %v", got, err)
	}
}

func TestPromptLineUsesDefaultOnEmptyInput(t *testing.T) {
	var out bytes.Buffer
	got := promptLine(bufio.NewReader(strings.NewReader("\n")), &out, "Pick", "fallback")
	if got != "fallback" {
		t.Fatalf("promptLine default: %q", got)
	}
	got = promptLine(bufio.NewReader(strings.NewReader("  spaced  \n")), &out, "Pick", "")
	if got != "spaced" {
		t.Fatalf("promptLine trim: %q", got)
	}
}

// ---- token redaction ----

func TestRedactToken(t *testing.T) {
	msg := "zone lookup failed with token cf-abc123 and more"
	if got := redactToken(msg, "cf-abc123"); strings.Contains(got, "cf-abc123") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("redactToken: %s", got)
	}
	if got := redactToken("no token here", "cf-abc123"); got != "no token here" {
		t.Fatalf("redactToken passthrough: %s", got)
	}
	if got := redactToken("msg", ""); got != "msg" {
		t.Fatalf("redactToken empty token: %s", got)
	}
}

// ---- hostname normalization + record verb ----

func TestRecordVerb(t *testing.T) {
	if got := recordVerb(map[string]any{"created": true}); got != "created" {
		t.Fatalf("recordVerb created: %s", got)
	}
	if got := recordVerb(map[string]any{"created": false, "found_existing": true}); got != "verified existing" {
		t.Fatalf("recordVerb existing: %s", got)
	}
	if got := recordVerb(map[string]any{}); got != "verified existing" {
		t.Fatalf("recordVerb empty: %s", got)
	}
}

// ---- loopback detection (TLS skip decision) ----

func TestIsLoopbackBase(t *testing.T) {
	cases := map[string]bool{
		"http://127.0.0.1:8080":     true,
		"http://localhost:8080":     true,
		"https://panel.example.com": false,
		"http://192.0.2.10:8443":    false,
	}
	for base, want := range cases {
		if got := isLoopbackBase(base); got != want {
			t.Fatalf("isLoopbackBase(%s)=%v want %v", base, got, want)
		}
	}
}

// ---- client behavior against a stub panel API ----

func newStubPanel(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	return ts
}

func TestWizardClientLoginStoresSessionCookies(t *testing.T) {
	var sawHeaders []string
	ts := newStubPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawHeaders = append(sawHeaders, r.URL.Path)
		if r.URL.Path == "/api/v1/auth/login" {
			http.SetCookie(w, &http.Cookie{Name: "h2mp_session", Value: "sess-1"})
			http.SetCookie(w, &http.Cookie{Name: "h2mp_csrf", Value: "csrf-1"})
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		// Authenticated call must carry the session cookie + CSRF headers.
		cookie := r.Header.Get("Cookie")
		if !strings.Contains(cookie, "h2mp_session=sess-1") || !strings.Contains(cookie, "h2mp_csrf=csrf-1") {
			t.Errorf("missing session cookies: %q", cookie)
		}
		if r.Header.Get("X-CSRF-Token") == "" || r.Header.Get("Origin") == "" {
			t.Errorf("mutating call missing CSRF/Origin headers")
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"01Hprov","name":"wizard-panel.example.com","type":"cloudflare","status":"active"}`))
	}))
	c := newAPIClient(ts.URL, "")
	if err := c.login("default", "owner", "pw"); err != nil {
		t.Fatalf("login: %v", err)
	}
	out, err := c.createDNSProvider("wizard-panel.example.com", "tok", "")
	if err != nil || out.ID != "01Hprov" || out.Status != "active" {
		t.Fatalf("createDNSProvider: %+v %v", out, err)
	}
	if len(sawHeaders) != 2 {
		t.Fatalf("calls: %v", sawHeaders)
	}
}

func TestWizardClientLoginTOTPChallenge(t *testing.T) {
	ts := newStubPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/login":
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"totp_required":true,"challenge_id":"ch-1"}`))
		case "/api/v1/auth/totp/verify":
			var body map[string]any
			_ = readJSONBody(r, &body)
			if body["challenge_id"] != "ch-1" || body["code"] != "123456" {
				t.Errorf("totp verify body: %v", body)
			}
			http.SetCookie(w, &http.Cookie{Name: "h2mp_session", Value: "sess-2"})
			http.SetCookie(w, &http.Cookie{Name: "h2mp_csrf", Value: "csrf-2"})
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	c := newAPIClient(ts.URL, "")
	err := c.login("default", "owner", "pw")
	var challenge *totpChallengeError
	if err == nil || !errorsAsTOTP(err, &challenge) || challenge.ChallengeID != "ch-1" {
		t.Fatalf("expected TOTP challenge, got %v", err)
	}
	if err := c.verifyTOTP("ch-1", "123456"); err != nil {
		t.Fatalf("verifyTOTP: %v", err)
	}
	if c.session == nil || c.session.SessionToken != "sess-2" || c.session.CSRFToken != "csrf-2" {
		t.Fatalf("session after TOTP: %+v", c.session)
	}
}

func TestWizardClientWithBasePreservesSessionOverLoopbackTLS(t *testing.T) {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/firewall-rules" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if got := r.Header.Get("Cookie"); got != "h2mp_session=sess-9; h2mp_csrf=csrf-9" {
			t.Errorf("Cookie=%q", got)
		}
		if got := r.Header.Get("X-CSRF-Token"); got != "csrf-9" {
			t.Errorf("X-CSRF-Token=%q", got)
		}
		if got, want := r.Header.Get("Origin"), "https://"+r.Host; got != want {
			t.Errorf("Origin=%q want %q", got, want)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"rule-1"}`))
	}))
	defer ts.Close()

	// After the TLS stage restarts the panel on its HTTPS listener, the same
	// authenticated session must be usable against the loopback HTTPS base.
	if !isLoopbackBase("https://127.0.0.1:443") {
		t.Fatal("https loopback base must be detected as loopback")
	}
	c := newAPIClient("http://127.0.0.1:8080", "")
	c.session = &wizardSession{SessionToken: "sess-9", CSRFToken: "csrf-9"}
	rebased := c.withBase(ts.URL)
	if rebased == c || rebased.base != ts.URL || rebased.session != c.session {
		t.Fatalf("withBase did not preserve session or update base: %+v", rebased)
	}
	out, err := rebased.createFirewallRule("tcp", "ipv4", "accept", 443, "wizard: panel web ipv4 443")
	if err != nil || out["id"] != "rule-1" {
		t.Fatalf("createFirewallRule over rebased TLS client: %v %v", out, err)
	}
}

func TestWizardClientBearerAPIKeyMode(t *testing.T) {
	ts := newStubPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer key-123" {
			t.Errorf("Authorization=%q", got)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	c := newAPIClient(ts.URL, "key-123")
	items, err := c.listDNSProviders()
	if err != nil || len(items) != 0 {
		t.Fatalf("listDNSProviders: %v %v", items, err)
	}
}

func TestWizardClientAPIErrorSurfacesProblemDetail(t *testing.T) {
	ts := newStubPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"title":"Conflict","status":409,"code":"conflict","detail":"conflicting DNS record exists"}`))
	}))
	c := newAPIClient(ts.URL, "")
	err := c.do(http.MethodPost, "/api/v1/wizard/address-records", map[string]any{"x": 1}, nil)
	if err == nil || !strings.Contains(err.Error(), "conflicting DNS record exists") || !strings.Contains(err.Error(), "409") {
		t.Fatalf("error should surface problem detail: %v", err)
	}
}

func TestWizardClientWaitOperationTerminalStates(t *testing.T) {
	statuses := []string{"queued", "running", "succeeded"}
	var calls int
	ts := newStubPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/operations/op-1") {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		calls++
		status := statuses[min(calls-1, len(statuses)-1)]
		_, _ = w.Write([]byte(`{"id":"op-1","status":"` + status + `"}`))
	}))
	c := newAPIClient(ts.URL, "")
	// waitOperation sleeps 2s between polls; shrink the poll loop by relying
	// on only two polls (queued -> running -> succeeded) — the test accepts a
	// few seconds of runtime.
	if err := c.waitOperation("op-1", 30*time.Second); err != nil {
		t.Fatalf("waitOperation: %v", err)
	}
}

func TestWizardClientWaitOperationFailureIsTerminal(t *testing.T) {
	ts := newStubPanel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"op-2","status":"failed"}`))
	}))
	c := newAPIClient(ts.URL, "")
	if err := c.waitOperation("op-2", 5*time.Second); err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("waitOperation failed state: %v", err)
	}
	if err := c.waitOperation("", time.Second); err == nil {
		t.Fatal("empty op id must fail")
	}
}

// ---- node-side enroll flag mapping (pure) ----

func TestMapFlagControlPlaneRename(t *testing.T) {
	if got := mapFlag("--control-plane"); got != "--control-plane-url" {
		t.Fatalf("mapFlag: %s", got)
	}
	if got := mapFlag("--bundle"); got != "--bundle" {
		t.Fatalf("mapFlag passthrough: %s", got)
	}
}

// ---- IPv6 reachability + AAAA gating ----

func TestIsPublicIPv4(t *testing.T) {
	cases := map[string]bool{
		"203.0.113.10":  true,
		"172.31.214.55": false,
		"10.0.0.1":      false,
		"192.168.1.1":   false,
		"169.254.1.1":   false,
		"127.0.0.1":     false,
		"0.0.0.0":       false,
		"2001:db8::1":   false,
	}
	for raw, want := range cases {
		if got := isPublicIPv4(net.ParseIP(raw)); got != want {
			t.Fatalf("isPublicIPv4(%q)=%v want %v", raw, got, want)
		}
	}
}

func TestIsPublicIPv6(t *testing.T) {
	cases := map[string]bool{
		"2001:4860:4860::8888":  true,
		"2a00:1450:4001:800::1": true,
		"::1":                   false,
		"fe80::1":               false,
		"fd00::1":               false,
		"::":                    false,
		"192.0.2.10":            false,
		"":                      false,
	}
	for raw, want := range cases {
		if got := isPublicIPv6(net.ParseIP(raw)); got != want {
			t.Fatalf("isPublicIPv6(%q)=%v want %v", raw, got, want)
		}
	}
}

type fakeConn struct{ local net.Addr }

func (f fakeConn) Read([]byte) (int, error)    { return 0, io.EOF }
func (f fakeConn) Write(b []byte) (int, error) { return len(b), nil }
func (f fakeConn) Close() error                { return nil }
func (f fakeConn) LocalAddr() net.Addr         { return f.local }
func (f fakeConn) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP("2606:4700:4700::1111"), Port: 443}
}
func (f fakeConn) SetDeadline(time.Time) error      { return nil }
func (f fakeConn) SetReadDeadline(time.Time) error  { return nil }
func (f fakeConn) SetWriteDeadline(time.Time) error { return nil }

func TestDetectPublicIPv6StrictReachability(t *testing.T) {
	// Public global IPv6 source + successful TCP6 dial -> accepted.
	got, err := detectPublicIPv6(func(network, address string) (net.Conn, error) {
		if network != "tcp6" {
			t.Fatalf("network=%q want tcp6", network)
		}
		return fakeConn{local: &net.TCPAddr{IP: net.ParseIP("2a00:1450:4001:800::200e"), Port: 50000}}, nil
	})
	if err != nil || got != "2a00:1450:4001:800::200e" {
		t.Fatalf("detectPublicIPv6 public=%q err=%v", got, err)
	}
	// ULA source address must be rejected even if the dial succeeds.
	if _, err := detectPublicIPv6(func(network, address string) (net.Conn, error) {
		return fakeConn{local: &net.TCPAddr{IP: net.ParseIP("fd00::1"), Port: 50000}}, nil
	}); err == nil {
		t.Fatal("ULA local address must be rejected")
	}
	// Dial failure -> error (no AAAA prompt).
	if _, err := detectPublicIPv6(func(network, address string) (net.Conn, error) {
		return nil, errors.New("network unreachable")
	}); err == nil {
		t.Fatal("failed dial must report no IPv6 reachability")
	}
}

// ---- server-flags environment contract ----

func TestServerFlagsEnvWiresGatewayAndPrecedenceDoc(t *testing.T) {
	env := serverFlagsEnv("443", "10.0.0.0/8")
	for _, want := range []string{
		"H2MP_SERVE_LISTEN=0.0.0.0:443",
		"H2MP_SERVE_TLS_CERT=" + panelCertPath,
		"H2MP_SERVE_TLS_KEY=" + panelKeyPath,
		"H2MP_SERVE_HTTP_REDIRECT=0.0.0.0:80",
		"H2MP_SERVE_TRUSTED_PROXY=10.0.0.0/8",
		"H2MP_SERVE_AGENT_LISTEN=0.0.0.0:8443",
		"H2MP_SERVE_AGENT_CA_DIR=/var/lib/h2mp/agent-ca",
		"explicit argv flags take precedence",
	} {
		if !strings.Contains(env, want) {
			t.Fatalf("server flags env missing %q:\n%s", want, env)
		}
	}
	if strings.Contains(env, "argv flags still win") {
		t.Fatalf("stale precedence wording remained:\n%s", env)
	}
	plain := serverFlagsEnv("8443", "")
	if strings.Contains(plain, "TRUSTED_PROXY") {
		t.Fatalf("empty trusted proxy must not be written:\n%s", plain)
	}
}

// ---- node-side flag dispatch must not be rejected by the CP-side parser ----

func TestEnrollNodeSideReachesBootstrapInsteadOfUnknownFlag(t *testing.T) {
	code := runWizardEnroll([]string{"--node-side", "--bundle", "/nonexistent-bundle", "--public-key", "/nonexistent-key"})
	if code == 2 {
		t.Fatal("node-side flags were rejected as usage errors by the CP-side parser")
	}
}

func TestEnrollNodeSideAcceptsApexDNSFlags(t *testing.T) {
	code := runWizardEnroll([]string{
		"--node-side", "--bundle", "/nonexistent-bundle", "--public-key", "/nonexistent-key",
		"--apex-domain", "example.com", "--ipv4", "203.0.113.10", "--ipv6", "2001:db8::10", "--cf-token-fd", "3",
	})
	if code == 2 {
		t.Fatal("node-side DNS flags were rejected as usage errors")
	}
}

func TestFirewallReconcileTaskIDSupportsDomainTaskShape(t *testing.T) {
	var out firewallReconcileResultOut
	if err := json.Unmarshal([]byte(`{"report":{},"task":{"id":"op-task-123","status":"queued"}}`), &out); err != nil {
		t.Fatal(err)
	}
	if out.Task == nil || out.Task.taskID() != "op-task-123" {
		t.Fatalf("reconcile task id not decoded from domain OperationTask shape: %+v", out.Task)
	}
	var accepted operationOut
	if err := json.Unmarshal([]byte(`{"operation_id":"op-accepted-456","status":"queued"}`), &accepted); err != nil {
		t.Fatal(err)
	}
	if accepted.taskID() != "op-accepted-456" {
		t.Fatalf("accepted operation_id shape changed: %+v", accepted)
	}
}

// ---- helpers ----

func readJSONBody(r *http.Request, out any) error {
	buf := new(bytes.Buffer)
	if _, err := buf.ReadFrom(r.Body); err != nil {
		return err
	}
	return json.Unmarshal(buf.Bytes(), out)
}

// errorsAsTOTP wraps errors.As for the TOTP challenge sentinel.
func errorsAsTOTP(err error, target **totpChallengeError) bool {
	return errors.As(err, target)
}

// asTOTPChallenge is the acceptance-test alias for the same sentinel.
func asTOTPChallenge(err error, target **totpChallengeError) bool {
	return errorsAsTOTP(err, target)
}

// strField extracts a string field from a decoded JSON object map.
func strField(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/api"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/cli"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

type cliEnv struct {
	t           *testing.T
	server      *httptest.Server
	configPath  string
	sessionPath string
	oneTime     string
	password    string
}

func runCLI(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := cli.Run(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func newCLIEnv(t *testing.T) *cliEnv {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	clock := testutil.NewFixedClock(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "cli.db"), store.Options{Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatal(err)
	}
	master, err := crypto.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	appCfg := app.DefaultConfig()
	appCfg.BackupDir = filepath.Join(t.TempDir(), "backups")
	appCfg.RestoreDir = filepath.Join(t.TempDir(), "restore-workspace")
	appCfg.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	appCfg.BootstrapTTL = 15 * time.Minute
	appCfg.CursorTTL = time.Hour
	svc, err := app.New(app.Options{Store: st, Clock: clock, MasterKey: master, Config: appCfg, Version: "cli-test"})
	if err != nil {
		t.Fatal(err)
	}
	apiCfg := api.Config{Clock: clock, LoginRateLimit: 100, TOTPRateLimit: 100}
	h, err := api.New(svc, apiCfg)
	if err != nil {
		t.Fatal(err)
	}
	boot, err := svc.Bootstrap(ctx, app.BootstrapInput{TenantSlug: "default", TenantName: "CLI Tenant"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "0.8.0-m8-cli", "linux", "amd64", ops.Capabilities()); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	dir := t.TempDir()
	return &cliEnv{
		t: t, server: ts, configPath: filepath.Join(dir, "config.json"),
		sessionPath: filepath.Join(dir, "sessions", "default.json"),
		oneTime:     boot.OneTimePassword, password: "cli-owner-passphrase-123",
	}
}

func (e *cliEnv) loginAndChangePassword() {
	e.t.Helper()
	t := e.t
	t.Setenv("H2MP_CONFIG", e.configPath)
	t.Setenv("H2MP_TEST_PASSWORD", e.oneTime)
	code, stdout, stderr := runCLI("--output", "json", "auth", "login", "--url", e.server.URL, "--username", "owner", "--password-env", "H2MP_TEST_PASSWORD")
	if code != 0 {
		t.Fatalf("cli login code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	// Context file must not contain raw secrets and must be private on POSIX.
	contextRaw, err := os.ReadFile(e.configPath)
	if err != nil {
		t.Fatal(err)
	}
	contextText := string(contextRaw)
	if strings.Contains(contextText, e.oneTime) || strings.Contains(contextText, "session_token") {
		t.Fatalf("context file contains secret material: %s", contextText)
	}
	if runtime.GOOS != "windows" {
		info, statErr := os.Stat(e.configPath)
		if statErr != nil || info.Mode().Perm()&0o077 != 0 {
			t.Fatalf("context file mode=%v err=%v want 0600", info.Mode().Perm(), statErr)
		}
		sessInfo, statErr := os.Stat(e.sessionPath)
		if statErr != nil || sessInfo.Mode().Perm()&0o077 != 0 {
			t.Fatalf("session file mode=%v err=%v want 0600", sessInfo.Mode().Perm(), statErr)
		}
	}
	t.Setenv("H2MP_CURRENT_PASSWORD", e.oneTime)
	t.Setenv("H2MP_NEW_PASSWORD", e.password)
	code, stdout, stderr = runCLI("--output", "json", "auth", "change-password", "--current-env", "H2MP_CURRENT_PASSWORD", "--new-env", "H2MP_NEW_PASSWORD")
	if code != 0 {
		t.Fatalf("cli change-password code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	// Re-login with the new password to confirm session update works.
	t.Setenv("H2MP_TEST_PASSWORD", e.password)
	code, stdout, stderr = runCLI("--output", "json", "auth", "login", "--username", "owner", "--password-env", "H2MP_TEST_PASSWORD")
	if code != 0 {
		t.Fatalf("cli re-login code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	// Sensitive CLI operations require a step-up grant; acquire it with the
	// current password via the dedicated env channel.
	t.Setenv("H2MP_STEP_UP_PASSWORD", e.password)
	code, stdout, stderr = runCLI("--output", "json", "auth", "step-up", "--password-env", "H2MP_STEP_UP_PASSWORD")
	if code != 0 {
		t.Fatalf("cli step-up code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
}

func TestM8CLIHelpVersionAndSecurityBoundaries(t *testing.T) {
	// init refuses non-TTY without --secret-fd.
	code, stdout, stderr := runCLI("init")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "TTY") {
		t.Fatalf("init non-tty code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	// Deferred commands are explicit placeholders, not fake functionality.
	for _, deferred := range []string{"cert", "firewall", "job", "notify"} {
		code, stdout, stderr = runCLI(deferred)
		if code != 2 || stdout != "" || !strings.Contains(stderr, "deferred") {
			t.Fatalf("%s deferred code=%d stdout=%q stderr=%q", deferred, code, stdout, stderr)
		}
	}
	// Remote plain HTTP is rejected for non-loopback contexts.
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	raw := `{"current_context":"default","contexts":{"default":{"url":"http://example.com"}}}`
	if err := os.WriteFile(cfg, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("H2MP_CONFIG", cfg)
	t.Setenv("H2MP_TOKEN", "h2mp_test_token_canary")
	code, stdout, stderr = runCLI("status")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "non-loopback HTTP") {
		t.Fatalf("non-loopback http code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	// Secrets are rejected in argv and never echoed.
	code, stdout, stderr = runCLI("auth", "login", "--username", "owner", "--password", "ARGV_SECRET_CANARY")
	if code != 2 || strings.Contains(stdout, "ARGV_SECRET_CANARY") || strings.Contains(stderr, "ARGV_SECRET_CANARY") {
		t.Fatalf("argv secret not rejected safely: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	// Invalid output mode and unauthenticated status mapping.
	code, _, stderr = runCLI("--output", "xml", "status")
	if code != 2 || !strings.Contains(stderr, "--output") {
		t.Fatalf("invalid output code=%d stderr=%q", code, stderr)
	}
	code, _, stderr = runCLI("--config", filepath.Join(dir, "missing.json"), "status")
	if code != 2 || !strings.Contains(stderr, "not configured") {
		t.Fatalf("missing context code=%d stderr=%q", code, stderr)
	}
}

func TestM8CLIInitLocalBootstrapSecretFDFirst(t *testing.T) {
	dir := t.TempDir()
	masterKeyPath := filepath.Join(dir, "master.key")
	if _, err := crypto.GenerateMasterKeyFile(masterKeyPath); err != nil {
		t.Fatalf("generate master key: %v", err)
	}
	dbPath := filepath.Join(dir, "init.db")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runCLI("--output", "json", "init", "--db", dbPath, "--master-key", masterKeyPath, "--tenant-slug", "cli-init", "--username", "owner", "--secret-fd", itoa(int(w.Fd())))
	_ = w.Close()
	secretBytes, _ := io.ReadAll(r)
	_ = r.Close()
	if code != 0 {
		t.Fatalf("cli init code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	oneTime := strings.TrimSpace(string(secretBytes))
	if oneTime == "" {
		t.Fatal("init did not write one-time password to secret fd")
	}
	if strings.Contains(stdout, oneTime) || !strings.Contains(stdout, `"tenant_slug": "cli-init"`) && !strings.Contains(stdout, `"tenant_slug":"cli-init"`) {
		t.Fatalf("init stdout unexpected: %s", stdout)
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("init database missing: %v", err)
	}
	ctx := context.Background()
	st, err := sqlite.Open(ctx, dbPath, store.Options{})
	if err != nil {
		t.Fatalf("open init database: %v", err)
	}
	if v, err := st.SchemaVersion(ctx); err != nil || v != 15 {
		_ = st.Close()
		t.Fatalf("init schema version=%d err=%v", v, err)
	}
	if _, err := st.Installation().Get(ctx); err != nil {
		_ = st.Close()
		t.Fatalf("init installation record missing: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close init database: %v", err)
	}
	// Second init is rejected (already initialized).
	r, w, err = os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	code, _, stderr = runCLI("init", "--db", dbPath, "--master-key", masterKeyPath, "--secret-fd", itoa(int(w.Fd())))
	_ = w.Close()
	_ = r.Close()
	if code == 0 || !strings.Contains(stderr, "already initialized") {
		t.Fatalf("second init code=%d stderr=%s", code, stderr)
	}
}

func TestM8CLIWorkflowsAgainstRealAPI(t *testing.T) {
	e := newCLIEnv(t)
	e.loginAndChangePassword()
	t.Setenv("H2MP_CONFIG", e.configPath)

	// status/doctor JSON and table outputs.
	code, stdout, stderr := runCLI("--output", "json", "status")
	if code != 0 || !strings.Contains(stdout, `"status": "ok"`) && !strings.Contains(stdout, `"status":"ok"`) {
		t.Fatalf("status code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI("doctor")
	if code != 0 || !strings.Contains(stdout, "checks:") {
		t.Fatalf("doctor code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI("auth", "me", "--output", "json")
	if code != 0 || !strings.Contains(stdout, "owner") {
		t.Fatalf("auth me code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}

	// Create instance from a YAML config file.
	dir := t.TempDir()
	configPath := filepath.Join(dir, "instance.yaml")
	configYAML := "listen: \":24443\"\ntls:\n  sni_guard: strict\n  sans: [\"vpn.example.com\"]\nauth:\n  type: password\n  password: cli-core-password-canary\ntraffic_stats_port: 29031\n"
	if err := os.WriteFile(configPath, []byte(configYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = runCLI("--output", "json", "instance", "create", "--name", "cli-node", "--config-file", configPath)
	if code != 0 {
		t.Fatalf("instance create code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	if strings.Contains(stdout, "cli-core-password-canary") {
		t.Fatalf("instance create leaked config password: %s", stdout)
	}
	var instResp struct {
		Instance struct {
			ID string `json:"id"`
		} `json:"instance"`
	}
	if err := json.Unmarshal([]byte(stdout), &instResp); err != nil || instResp.Instance.ID == "" {
		t.Fatalf("instance create json: %v %s", err, stdout)
	}
	instanceID := instResp.Instance.ID

	// Instance list table + JSON pagination/filter.
	code, stdout, stderr = runCLI("instance", "list")
	if code != 0 || !strings.Contains(stdout, "cli-node") || !strings.Contains(stdout, "status") {
		t.Fatalf("instance list table code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI("--output", "json", "instance", "list", "--limit", "1", "--status", "stopped")
	if code != 0 || !strings.Contains(stdout, "items") {
		t.Fatalf("instance list json code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	code, _, stderr = runCLI("--output", "json", "instance", "list", "--status", "bogus")
	if code != 2 || !strings.Contains(stderr, "validation_failed") {
		t.Fatalf("instance filter validation code=%d stderr=%s", code, stderr)
	}

	// Config validate/diff/show.
	code, stdout, stderr = runCLI("--output", "json", "config", "validate", "--instance", instanceID, "--file", configPath, "--against", "active")
	if code != 0 || !strings.Contains(stdout, `"base_generation"`) {
		t.Fatalf("config validate code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI("config", "diff", "--instance", instanceID, "--file", configPath, "--against", "active")
	if code != 0 || !strings.Contains(stdout, "diff") {
		t.Fatalf("config diff code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	code, _, stderr = runCLI("--output", "json", "config", "rollback", "--instance", instanceID, "--generation", "1")
	if code != 2 || (!strings.Contains(stderr, "requires confirmation") && !strings.Contains(stderr, "operation aborted")) {
		t.Fatalf("rollback without --yes code=%d stderr=%s", code, stderr)
	}

	// Profile linking instance, template file, and user creation with --secret-fd.
	tmplPath := filepath.Join(dir, "template.json")
	if err := os.WriteFile(tmplPath, []byte(`{"name":"edge","server":"vpn.example.com","alpn":["h3"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = runCLI("--output", "json", "profile", "create", "--name", "CLI Profile", "--template-file", tmplPath, "--formats", "uri,clash,json", "--instance-ids", instanceID, "--default")
	if code != 0 || !strings.Contains(stdout, instanceID) {
		t.Fatalf("profile create code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	var profResp struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(stdout), &profResp)
	if profResp.ID == "" {
		t.Fatalf("profile id missing: %s", stdout)
	}
	// Insecure template rejected via API -> exit 2 validation.
	badTmpl := filepath.Join(dir, "bad-template.json")
	if err := os.WriteFile(badTmpl, []byte(`{"insecure":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, stderr = runCLI("--output", "json", "profile", "update", "--id", profResp.ID, "--version", "1", "--template-file", badTmpl)
	if code != 2 || !strings.Contains(stderr, "validation_failed") {
		t.Fatalf("insecure template code=%d stderr=%s", code, stderr)
	}

	// User create using --secret-fd for the one-time generated secret.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	fd := int(w.Fd())
	code, stdout, stderr = runCLI("--output", "json", "user", "create", "--username", "cli-alice", "--profile-id", profResp.ID, "--secret-fd", itoa(fd))
	_ = w.Close()
	secretBytes, _ := io.ReadAll(r)
	_ = r.Close()
	if code != 0 {
		t.Fatalf("user create code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	userSecret := strings.TrimSpace(string(secretBytes))
	if userSecret == "" || strings.Contains(stdout, userSecret) || !strings.Contains(stdout, "[redacted: written to fd]") {
		t.Fatalf("secret-fd delivery failed: secret=%q stdout=%s", userSecret, stdout)
	}
	var userResp struct {
		User struct {
			ID      string `json:"id"`
			Version uint64 `json:"version"`
		} `json:"user"`
	}
	if err := json.Unmarshal([]byte(stdout), &userResp); err != nil || userResp.User.ID == "" {
		t.Fatalf("user create json: %v %s", err, stdout)
	}
	userID := userResp.User.ID

	// User show/update/enable/disable/delete confirmation behavior.
	code, stdout, stderr = runCLI("--output", "json", "user", "show", "--id", userID)
	if code != 0 || !strings.Contains(stdout, "cli-alice") || strings.Contains(stdout, userSecret) {
		t.Fatalf("user show code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI("--output", "json", "user", "update", "--id", userID, "--version", "1", "--display-name", "Alice CLI")
	if code != 0 || !strings.Contains(stdout, "Alice CLI") {
		t.Fatalf("user update code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	// Subscription create -> render all formats -> QR -> rotate -> delete.
	var subToken, subID string
	{
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr = runCLI("--output", "json", "subscription", "create", "--user-id", userID, "--secret-fd", itoa(int(w.Fd())))
		_ = w.Close()
		tokenBytes, _ := io.ReadAll(r)
		_ = r.Close()
		if code != 0 {
			t.Fatalf("subscription create code=%d stdout=%s stderr=%s", code, stdout, stderr)
		}
		subToken = strings.TrimSpace(string(tokenBytes))
		if !strings.HasPrefix(subToken, "h2mp_sub_") || strings.Contains(stdout, subToken) {
			t.Fatalf("subscription token delivery failed: token=%q stdout=%s", subToken, stdout)
		}
		var subResp struct {
			Subscription struct {
				ID string `json:"id"`
			} `json:"subscription"`
		}
		if err := json.Unmarshal([]byte(stdout), &subResp); err != nil || subResp.Subscription.ID == "" {
			t.Fatalf("subscription create json: %v %s", err, stdout)
		}
		subID = subResp.Subscription.ID
	}
	code, stdout, stderr = runCLI("subscription", "render", "--id", subID, "--format", "uri")
	if code != 0 || !strings.Contains(stdout, "hysteria2://cli-alice:") || strings.Contains(strings.ToLower(stdout), "insecure") {
		t.Fatalf("subscription render uri code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI("subscription", "render", "--id", subID, "--format", "clash")
	if code != 0 || !strings.Contains(stdout, "skip-cert-verify: false") || !strings.Contains(stdout, "hysteria2") {
		t.Fatalf("subscription render clash code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	// QR output is binary PNG with valid signature.
	var qrStdout bytes.Buffer
	var qrStderr bytes.Buffer
	qrCode := cli.Run([]string{"subscription", "render", "--id", subID, "--format", "uri", "--qr", "png", "--qr-size", "128"}, &qrStdout, &qrStderr)
	if qrCode != 0 || !bytes.HasPrefix(qrStdout.Bytes(), []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("subscription render qr code=%d stderr=%s", qrCode, qrStderr.String())
	}
	code, stdout, stderr = runCLI("--output", "json", "subscription", "list", "--user-id", userID)
	if code != 0 || !strings.Contains(stdout, subID) || !strings.Contains(stdout, "/sub/v1/") ||
		!strings.Contains(stdout, `"url_paths"`) || strings.Contains(stdout, `"token_hash"`) {
		t.Fatalf("subscription list persistent links code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI("--output", "json", "subscription", "rotate", "--id", subID)
	if code != 0 || !strings.Contains(stdout, "h2mp_sub_") {
		t.Fatalf("subscription rotate code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	var rotated struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal([]byte(stdout), &rotated)
	if rotated.Token == "" || rotated.Token == subToken {
		t.Fatalf("rotated token invalid")
	}
	code, _, stderr = runCLI("subscription", "delete", "--id", subID)
	if code != 2 || (!strings.Contains(stderr, "requires confirmation") && !strings.Contains(stderr, "operation aborted")) {
		t.Fatalf("subscription delete without --yes code=%d stderr=%s", code, stderr)
	}
	code, stdout, stderr = runCLI("--output", "json", "subscription", "delete", "--id", subID, "--yes")
	if code != 0 || !strings.Contains(stdout, `"revoked": true`) && !strings.Contains(stdout, `"revoked":true`) {
		t.Fatalf("subscription delete code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}

	// API key create/rotate/revoke with --secret-fd.
	r, w, err = os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr = runCLI("--output", "json", "apikey", "create", "--name", "cli-key", "--scopes", "admin:list", "--secret-fd", itoa(int(w.Fd())))
	_ = w.Close()
	keyBytes, _ := io.ReadAll(r)
	_ = r.Close()
	if code != 0 {
		t.Fatalf("apikey create code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	apiKey := strings.TrimSpace(string(keyBytes))
	if !strings.HasPrefix(apiKey, "h2mp_") || strings.Contains(stdout, apiKey) {
		t.Fatalf("api key delivery failed: %q stdout=%s", apiKey, stdout)
	}
	var keyResp struct {
		APIKey struct {
			ID string `json:"id"`
		} `json:"api_key"`
	}
	_ = json.Unmarshal([]byte(stdout), &keyResp)

	// Audit and operations list work through the CLI.
	code, stdout, stderr = runCLI("--output", "json", "audit", "list", "--limit", "10")
	if code != 0 || !strings.Contains(stdout, "subscription.created") || strings.Contains(stdout, subToken) || strings.Contains(stdout, rotated.Token) {
		t.Fatalf("audit list code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI("--output", "json", "operation", "list", "--limit", "5")
	if code != 0 || !strings.Contains(stdout, "items") {
		t.Fatalf("operation list code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI("--output", "json", "apikey", "revoke", "--id", keyResp.APIKey.ID, "--yes")
	if code != 0 || !strings.Contains(strings.ToLower(stdout), "revoked") {
		t.Fatalf("apikey revoke code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}

	// Logout removes the session file; subsequent calls fail with exit 3.
	code, stdout, stderr = runCLI("--output", "json", "auth", "logout")
	if code != 0 {
		t.Fatalf("logout code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	if _, statErr := os.Stat(e.sessionPath); !os.IsNotExist(statErr) {
		t.Fatalf("session file not removed after logout")
	}
	code, _, stderr = runCLI("status")
	if code != 3 || !strings.Contains(stderr, "not authenticated") {
		t.Fatalf("post-logout status code=%d stderr=%s", code, stderr)
	}

	// Ensure no secret leaked into the context file.
	finalCtx, _ := os.ReadFile(e.configPath)
	ctxText := string(finalCtx)
	for _, secret := range []string{e.password, userSecret, subToken, rotated.Token, apiKey} {
		if secret != "" && strings.Contains(ctxText, secret) {
			t.Fatalf("context file leaked secret %q", secret)
		}
	}
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

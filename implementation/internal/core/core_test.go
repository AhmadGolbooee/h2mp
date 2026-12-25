package core

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPinMetadataAndVersionParsing(t *testing.T) {
	pin := Pinned()
	if pin.Version != "v2.14.1" || pin.Commit != "9e099131c474a699d2c310bab676d0d717c497f0" || pin.SHA256 != ExpectedSHA256LinuxAMD64 {
		t.Fatalf("unexpected pin: %+v", pin)
	}
	output := "logo\nVersion:\tv2.14.1\nBuildDate:\t2026-12-15T21:57:24Z\nBuildType:\trelease\nToolchain:\tgo1.27.3\nCommitHash:\t9e099131c474a699d2c310bab676d0d717c497f0\nPlatform:\tlinux\nArchitecture:\tamd64\nLibraries:\tquic-go=github.com/apernet/quic-go/v0.65.1-0.20261109005002-2895f039137a\n"
	info, err := ParseVersionOutput(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateVersionInfo(info, pin); err != nil {
		t.Fatalf("pinned version rejected: %v", err)
	}
	for name, mutate := range map[string]func(*VersionInfo){
		"version":   func(i *VersionInfo) { i.Version = "v2.14.2" },
		"commit":    func(i *VersionInfo) { i.CommitHash = "deadbeef" },
		"platform":  func(i *VersionInfo) { i.Platform = "windows" },
		"arch":      func(i *VersionInfo) { i.Architecture = "arm64" },
		"toolchain": func(i *VersionInfo) { i.Toolchain = "go1.27.5" },
		"quic":      func(i *VersionInfo) { i.Libraries = "quic-go=other" },
		"type":      func(i *VersionInfo) { i.BuildType = "dev" },
	} {
		bad := info
		mutate(&bad)
		if err := ValidateVersionInfo(bad, pin); err == nil {
			t.Fatalf("mismatched %s accepted", name)
		}
	}
	if _, err := ParseVersionOutput("garbage"); err == nil {
		t.Fatal("incomplete version output accepted")
	}

	// VerifyBinary detects tampering and symlinks.
	dir := t.TempDir()
	path := dir + "/binary"
	data := []byte("official-core-fixture")
	if err := os.WriteFile(path, data, 0o755); err != nil {
		t.Fatal(err)
	}
	sha := SHA256Hex(data)
	if got, size, err := VerifyBinary(path, sha, int64(len(data))); err != nil || got != sha || size != int64(len(data)) {
		t.Fatalf("verify binary: %s %d %v", got, size, err)
	}
	if _, _, err := VerifyBinary(path, strings.Repeat("0", 64), 0); err == nil {
		t.Fatal("tampered digest accepted")
	}
	if _, _, err := VerifyBinary(path, sha, int64(len(data)+1)); err == nil {
		t.Fatal("wrong size accepted")
	}
	link := dir + "/link"
	if err := os.Symlink(path, link); err == nil {
		if _, _, err := VerifyBinary(link, sha, 0); err == nil {
			t.Fatal("symlink binary accepted")
		}
	}
	if raw := os.Getenv("H2MP_M5_CORE_BIN"); raw != "" {
		gotSHA, gotSize, err := VerifyBinary(raw, ExpectedSHA256LinuxAMD64, ExpectedSizeLinuxAMD64)
		if err != nil || gotSHA != ExpectedSHA256LinuxAMD64 || gotSize != ExpectedSizeLinuxAMD64 {
			t.Fatalf("pinned core binary verification failed: sha=%s size=%d err=%v", gotSHA, gotSize, err)
		}
	} else {
		t.Log("H2MP_M5_CORE_BIN not set; actual pinned binary verification runs in Linux harness")
	}
}

func TestConfigInputValidationRenderAndRedaction(t *testing.T) {
	valid := ConfigInput{
		Listen: ":443", TLS: TLSInput{SNIGuard: "strict"},
		Auth:             AuthInput{Type: "password", Password: "strong-password-1"},
		TrafficStatsPort: 19001,
	}
	raw, _ := json.Marshal(valid)
	parsed, err := ParseConfigInput(raw)
	if err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if parsed.TLS.SNIGuard != "strict" || len(parsed.TLS.SANs) != 2 {
		t.Fatalf("normalization mismatch: %+v", parsed)
	}
	doc, err := GenerateConfigDocument(parsed, "node-1", time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("generate document: %v", err)
	}
	if len(doc.StatsSecret) != 64 || doc.ConfigSHA256 != SHA256Hex([]byte(doc.ConfigYAML)) {
		t.Fatalf("document metadata invalid: %+v", doc)
	}
	if err := VerifyConfigYAML(doc.ConfigYAML, doc.ConfigSHA256); err != nil {
		t.Fatalf("verify rendered config: %v", err)
	}
	for _, want := range []string{`listen: ":443"`, `cert: "/etc/h2mp/instances/node-1/tls/fullchain.pem"`, `key: "/etc/h2mp/instances/node-1/tls/privkey.pem"`, `sniGuard: "strict"`, `type: "password"`, `listen: "127.0.0.1:19001"`, `secret: "`} {
		if !strings.Contains(doc.ConfigYAML, want) {
			t.Fatalf("rendered YAML missing %q:\n%s", want, doc.ConfigYAML)
		}
	}
	if strings.Contains(doc.ConfigYAML, "insecure") || doc.Input.Auth.Password == "" {
		t.Fatalf("unexpected rendered config: %s", doc.ConfigYAML)
	}
	doc2, err := GenerateConfigDocument(parsed, "node-1", time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if doc2.StatsSecret == doc.StatsSecret || doc2.Certificate.FingerprintSHA256 == doc.Certificate.FingerprintSHA256 {
		t.Fatal("per-revision secrets/certificates were reused")
	}
	rawDoc, _ := json.Marshal(doc)
	round, err := ParseConfigDocument(rawDoc, time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	if err != nil || round.ConfigSHA256 != doc.ConfigSHA256 || round.Certificate.KeyPEM != doc.Certificate.KeyPEM {
		t.Fatalf("document roundtrip failed: %v", err)
	}
	red := RedactedConfig(doc.Input)
	redJSON, _ := json.Marshal(red)
	if strings.Contains(string(redJSON), doc.Input.Auth.Password) || strings.Contains(string(redJSON), doc.StatsSecret) {
		t.Fatalf("redaction leaked secret: %s", redJSON)
	}
	if strings.Contains(string(redJSON), doc.Certificate.KeyPEM) {
		t.Fatal("redaction leaked certificate key")
	}

	invalidInputs := []ConfigInput{
		{Listen: "relay.example:443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "password", Password: "strong-password-1"}, TrafficStatsPort: 19001},
		{Listen: ":443-500", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "password", Password: "strong-password-1"}, TrafficStatsPort: 19001},
		{Listen: ":0", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "password", Password: "strong-password-1"}, TrafficStatsPort: 19001},
		{Listen: ":443", TLS: TLSInput{SNIGuard: "disable"}, Auth: AuthInput{Type: "password", Password: "strong-password-1"}, TrafficStatsPort: 19001},
		{Listen: ":443", TLS: TLSInput{SNIGuard: "strict", SANs: []string{"bad name"}}, Auth: AuthInput{Type: "password", Password: "strong-password-1"}, TrafficStatsPort: 19001},
		{Listen: ":443", TLS: TLSInput{SNIGuard: "strict", SANs: []string{"*.bad..name"}}, Auth: AuthInput{Type: "password", Password: "strong-password-1"}, TrafficStatsPort: 19001},
		{Listen: ":443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "password", Password: "short"}, TrafficStatsPort: 19001},
		{Listen: ":443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "password", Password: "password\nwith-newline"}, TrafficStatsPort: 19001},
		{Listen: ":443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "command", Password: "strong-password-1"}, TrafficStatsPort: 19001},
		{Listen: ":443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "http", HTTP: &AuthHTTPInput{URL: "https://127.0.0.1:9443/auth", Insecure: true}}, TrafficStatsPort: 19001},
		{Listen: ":443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "http", HTTP: &AuthHTTPInput{URL: "http://127.0.0.1:9443/auth"}}, TrafficStatsPort: 19001},
		{Listen: ":443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "http", HTTP: &AuthHTTPInput{URL: "https://198.51.100.1:9443/auth"}}, TrafficStatsPort: 19001},
		{Listen: ":443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "password", Password: "strong-password-1"}, TrafficStatsPort: 0},
		{Listen: ":443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "userpass", UserPass: map[string]string{"bad user": "strong-password-1"}}, TrafficStatsPort: 19001},
		{Listen: ":443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "password", Password: "strong-password-1", HTTP: &AuthHTTPInput{URL: "https://127.0.0.1:9443/auth"}}, TrafficStatsPort: 19001},
	}
	for i := range invalidInputs {
		in := invalidInputs[i]
		if err := ValidateConfigInput(&in); err == nil {
			t.Fatalf("invalid config case %d accepted: %+v", i, in)
		}
	}
	for _, rawBad := range []string{
		`{}`,
		`{"listen":":443","listen":":8443"}`,
		`{"listen":":443","tls":{"sni_guard":"strict"},"auth":{"type":"password","password":"strong-password-1","command":"/bin/sh"},"traffic_stats_port":19001}`,
		`null`, `[]`,
	} {
		if _, err := ParseConfigInput([]byte(rawBad)); err == nil {
			t.Fatalf("invalid raw config accepted: %s", rawBad)
		}
	}
	// Userpass and placeholder loopback HTTPS auth validate and render.
	up := ConfigInput{Listen: "0.0.0.0:443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "userpass", UserPass: map[string]string{"Alice": "strong-password-1"}}, TrafficStatsPort: 19002}
	if err := ValidateConfigInput(&up); err != nil {
		t.Fatalf("userpass rejected: %v", err)
	}
	if _, err := RenderYAML(up, strings.Repeat("a", 64), "node-2"); err != nil {
		t.Fatalf("userpass render: %v", err)
	}
	hp := ConfigInput{Listen: ":443", TLS: TLSInput{SNIGuard: "strict"}, Auth: AuthInput{Type: "http", HTTP: &AuthHTTPInput{URL: "https://127.0.0.1:9443/auth"}}, TrafficStatsPort: 19003}
	if err := ValidateConfigInput(&hp); err != nil {
		t.Fatalf("loopback https auth placeholder rejected: %v", err)
	}
	if _, err := RenderYAML(hp, strings.Repeat("b", 64), "node-3"); err != nil {
		t.Fatalf("http auth render: %v", err)
	}
	// Optional mTLS client CA renders the fixed helper-managed path.
	caCert, err := GenerateSelfSigned([]string{"client-ca"}, time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	mtls := ConfigInput{Listen: ":443", TLS: TLSInput{SNIGuard: "strict", ClientCAPEM: caCert.CertPEM}, Auth: AuthInput{Type: "password", Password: "strong-password-1"}, TrafficStatsPort: 19004}
	mtlsYAML, err := RenderYAML(mtls, strings.Repeat("c", 64), "node-4")
	if err != nil {
		t.Fatalf("mTLS clientCA render rejected: %v", err)
	}
	if !strings.Contains(mtlsYAML, `clientCA: "/etc/h2mp/instances/node-4/tls/client-ca.pem"`) {
		t.Fatalf("mTLS clientCA path missing:\n%s", mtlsYAML)
	}
	if _, err := RenderYAML(valid, "weak", "node-1"); err == nil {
		t.Fatal("weak stats secret rendered")
	}
	if _, err := ParseConfigInput(raw); err != nil {
		t.Fatalf("reparse: %v", err)
	}
	// Rendered invariant checks.
	if err := ValidateRenderedInvariants("listen: \":443\"\ntrafficStats:\n  listen: \"0.0.0.0:9000\"\n  secret: \"x\"\n"); err == nil {
		t.Fatal("non-loopback rendered config accepted")
	}
}

func TestConfigInputObfsSalamanderRenderAndRedaction(t *testing.T) {
	in := ConfigInput{
		Listen: ":443", TLS: TLSInput{SNIGuard: "strict"},
		Auth:             AuthInput{Type: "password", Password: "strong-password-1"},
		Obfs:             &ObfsInput{Type: "SALAMANDER", Password: "obfs-secret-2026"},
		TrafficStatsPort: 19005,
	}
	if err := ValidateConfigInput(&in); err != nil {
		t.Fatalf("salamander obfs rejected: %v", err)
	}
	if in.Obfs == nil || in.Obfs.Type != "salamander" {
		t.Fatalf("obfs normalization: %+v", in.Obfs)
	}
	rendered, err := RenderYAML(in, strings.Repeat("d", 64), "node-obfs")
	if err != nil {
		t.Fatalf("render obfs: %v", err)
	}
	want := "obfs:\n  type: \"salamander\"\n  salamander:\n    password: \"obfs-secret-2026\"\n"
	if !strings.Contains(rendered, want) {
		t.Fatalf("rendered YAML missing obfs block:\n%s", rendered)
	}
	redJSON := mustJSON(RedactedConfig(in))
	if strings.Contains(redJSON, "obfs-secret-2026") || !strings.Contains(redJSON, `"type":"salamander"`) {
		t.Fatalf("obfs redaction mismatch: %s", redJSON)
	}
	placeholder := in
	placeholder.Obfs = &ObfsInput{Type: "salamander", Password: "[REDACTED]"}
	if err := ValidateConfigInput(&placeholder); err != nil {
		t.Fatalf("redacted obfs placeholder must pass core validation: %v", err)
	}
	for _, bad := range []*ObfsInput{
		{Type: "other", Password: "obfs-secret-2026"},
		{Type: "salamander", Password: "short"},
		{Password: "obfs-secret-2026"},
	} {
		invalid := in
		invalid.Obfs = bad
		if err := ValidateConfigInput(&invalid); err == nil {
			t.Fatalf("invalid obfs accepted: %+v", bad)
		}
	}
}

func TestCertificateGenerationAndValidation(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	cert, err := GenerateSelfSigned([]string{"localhost", "127.0.0.1", "example.com"}, now)
	if err != nil {
		t.Fatalf("generate cert: %v", err)
	}
	if len(cert.FingerprintSHA256) != 64 {
		t.Fatal("missing pin")
	}
	if err := ValidateCertificateMaterial(cert.CertPEM, cert.KeyPEM, cert.FingerprintSHA256, now); err != nil {
		t.Fatalf("generated cert invalid: %v", err)
	}
	if len(cert.Public().SANs) != 3 {
		t.Fatalf("public SAN metadata missing: %+v", cert.Public())
	}
	if strings.Contains(mustJSON(cert.Public()), "PRIVATE KEY") {
		t.Fatal("public cert metadata leaked private key")
	}
	if err := ValidateCertificateMaterial(cert.CertPEM, cert.KeyPEM, strings.Repeat("0", 64), now); err == nil {
		t.Fatal("wrong fingerprint accepted")
	}
	if err := ValidateCertificateMaterial(cert.CertPEM, cert.KeyPEM, cert.FingerprintSHA256, now.Add(200*24*time.Hour)); err == nil {
		t.Fatal("expired cert accepted")
	}
	other, err := GenerateSelfSigned([]string{"localhost"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateCertificateMaterial(cert.CertPEM, other.KeyPEM, cert.FingerprintSHA256, now); err == nil {
		t.Fatal("mismatched key accepted")
	}
	for _, bad := range [][]string{{}, {"bad name"}, {"a..b"}, {"*"}, {"-bad"}, {"bad-"}, {"a/b"}, {strings.Repeat("a", 300)}} {
		if _, err := GenerateSelfSigned(bad, now); err == nil {
			t.Fatalf("invalid SAN %v accepted", bad)
		}
	}
	// Client CA validation.
	if err := ValidateClientCAPEM(cert.CertPEM); err != nil {
		t.Fatalf("self-signed CA cert rejected: %v", err)
	}
	keyPEM := cert.KeyPEM
	if err := ValidateClientCAPEM(cert.CertPEM + keyPEM); err == nil {
		t.Fatal("client CA with private key accepted")
	}
	if err := ValidateClientCAPEM("not pem"); err == nil {
		t.Fatal("invalid client CA accepted")
	}
}

func mustJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

func TestStatsClientLoopbackAuthNoClearAndErrors(t *testing.T) {
	for _, bad := range []string{"0.0.0.0:9000", "127.0.0.1:0", "localhost:9000", "[::]:9000", "127.0.0.1", "http://127.0.0.1:9000"} {
		if _, err := NewStatsClient(bad, strings.Repeat("a", 64), time.Second); err == nil {
			t.Fatalf("non-loopback listen accepted: %s", bad)
		}
	}
	for _, badSecret := range []string{"", "short", strings.Repeat(" ", 40), "secret\r\nInjected: x"} {
		if _, err := NewStatsClient("127.0.0.1:9000", badSecret, time.Second); err == nil {
			t.Fatalf("weak stats secret accepted: %q", badSecret)
		}
	}
	secret := strings.Repeat("ab", 32)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	mode := "ok"
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/traffic" || r.URL.RawQuery != "" {
			t.Errorf("unexpected stats request %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
		}
		if r.Header.Get("Authorization") != secret {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch mode {
		case "ok":
			_, _ = w.Write([]byte(`{"user":{"tx":12,"rx":34}}`))
		case "malformed":
			_, _ = w.Write([]byte(`{"user":{"tx":12,"extra":1}}`))
		case "error":
			http.Error(w, "down", http.StatusServiceUnavailable)
		case "slow":
			time.Sleep(300 * time.Millisecond)
			_, _ = w.Write([]byte(`{}`))
		}
	})
	srv := &http.Server{Handler: handler}
	go srv.Serve(ln)
	defer srv.Close()
	client, err := NewStatsClient(ln.Addr().String(), secret, 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	traffic, err := client.Traffic(context.Background())
	if err != nil || traffic["user"].Tx != 12 || traffic["user"].Rx != 34 {
		t.Fatalf("traffic result: %+v err=%v", traffic, err)
	}
	wrong, err := NewStatsClient(ln.Addr().String(), strings.Repeat("cd", 32), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wrong.Traffic(context.Background()); !hasStatsCode(err, StatsCodeUnauthorized) {
		t.Fatalf("wrong secret error: %v", err)
	}
	mode = "malformed"
	if _, err := client.Traffic(context.Background()); !hasStatsCode(err, StatsCodeMalformed) {
		t.Fatalf("malformed response error: %v", err)
	}
	mode = "error"
	if _, err := client.Traffic(context.Background()); !hasStatsCode(err, StatsCodeUnavailable) {
		t.Fatalf("unavailable error: %v", err)
	}
	mode = "slow"
	if _, err := client.Traffic(context.Background()); !hasStatsCode(err, StatsCodeTimeout) {
		t.Fatalf("timeout error: %v", err)
	}
	if strings.Contains(errString(client), secret) {
		t.Fatal("error leaked secret")
	}
}

func hasStatsCode(err error, code string) bool {
	var se *StatsError
	return errors.As(err, &se) && se.Code == code
}

func errString(c *StatsClient) string {
	_, err := c.Traffic(context.Background())
	if err == nil {
		return ""
	}
	return err.Error()
}

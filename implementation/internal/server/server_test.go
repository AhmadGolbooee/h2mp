package server

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/logging"
	"h2mp.local/h2mp/internal/testutil"
)

func testServerConfig(t *testing.T) (Config, string) {
	t.Helper()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	if _, err := crypto.GenerateMasterKeyFile(keyPath); err != nil {
		t.Fatalf("generate master key: %v", err)
	}
	clock := testutil.NewFixedClock(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	cfg := DefaultConfig()
	cfg.ListenAddr = "127.0.0.1:0"
	cfg.DBPath = filepath.Join(dir, "h2mp.db")
	cfg.MasterKeyPath = keyPath
	cfg.Clock = clock
	cfg.AppConfig.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	logger, err := logging.New(io.Discard, logging.Options{Service: "h2mp-server"})
	if err != nil {
		t.Fatalf("logger: %v", err)
	}
	cfg.Logger = logger
	return cfg, dir
}

func TestServerConfigValidationAndMasterKeyFailClosed(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	// Missing master key fails closed.
	cfg := DefaultConfig()
	cfg.DBPath = filepath.Join(dir, "missing.db")
	cfg.MasterKeyPath = filepath.Join(dir, "does-not-exist.key")
	cfg.AppConfig.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	if _, err := New(ctx, cfg); err == nil || !strings.Contains(err.Error(), "master key") {
		t.Fatalf("missing master key: err=%v", err)
	}
	// Default is loopback.
	loopback, err := IsLoopbackListen(DefaultConfig().ListenAddr)
	testutil.RequireNoError(t, err, "default listen parse")
	if !loopback {
		t.Fatalf("default listen %q is not loopback", DefaultConfig().ListenAddr)
	}
	if loopback, _ := IsLoopbackListen("0.0.0.0:8080"); loopback {
		t.Fatal("0.0.0.0 treated as loopback")
	}
	if loopback, _ := IsLoopbackListen("[::]:8080"); loopback {
		t.Fatal("empty host IPv6 treated as loopback")
	}
	if _, err := IsLoopbackListen("not-an-address"); err == nil {
		t.Fatal("invalid listen address accepted")
	}

	validCfg, _ := testServerConfig(t)
	// Non-loopback plain HTTP is refused.
	plain := validCfg
	plain.ListenAddr = "0.0.0.0:8080"
	if _, err := New(ctx, plain); err == nil || !strings.Contains(err.Error(), "non-loopback plain HTTP") {
		t.Fatalf("non-loopback plain HTTP accepted: %v", err)
	}
	// TLS cert/key must be paired.
	certOnly := validCfg
	certOnly.TLSCertFile = "cert.pem"
	if _, err := New(ctx, certOnly); err == nil || !strings.Contains(err.Error(), "must be configured together") {
		t.Fatalf("half TLS config accepted: %v", err)
	}
	// Loopback works with existing key.
	srv, err := New(ctx, validCfg)
	testutil.RequireNoError(t, err, "new loopback server")
	defer srv.Close()
	if srv.Handler() == nil || srv.Service() == nil || srv.Store() == nil {
		t.Fatal("server components missing")
	}
}

func TestBootstrapLocalAndServerSmokeGracefulShutdown(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg, _ := testServerConfig(t)
	// Bootstrap with missing key fails closed.
	bad := BootstrapConfig{DBPath: cfg.DBPath, MasterKeyPath: cfg.MasterKeyPath + ".missing"}
	if _, err := Bootstrap(ctx, bad); err == nil || !strings.Contains(err.Error(), "master key") {
		t.Fatalf("bootstrap with missing key: %v", err)
	}
	bootCfg := BootstrapConfig{DBPath: cfg.DBPath, MasterKeyPath: cfg.MasterKeyPath, Clock: cfg.Clock, AppConfig: cfg.AppConfig}
	result, err := Bootstrap(ctx, bootCfg)
	testutil.RequireNoError(t, err, "bootstrap")
	if result.OneTimePassword == "" || result.TenantSlug != "default" || result.AdminUsername != "owner" {
		t.Fatalf("unexpected bootstrap result: %+v", result)
	}
	if _, err := Bootstrap(ctx, bootCfg); !domain.IsCode(err, domain.ProblemConflict) {
		t.Fatalf("second bootstrap: %v", err)
	}
	// Start server on a loopback ephemeral listener.
	srv, err := New(ctx, cfg)
	testutil.RequireNoError(t, err, "new server")
	defer srv.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	testutil.RequireNoError(t, err, "listen")
	serveCtx, stopServe := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(serveCtx, ln) }()
	baseURL := "http://" + ln.Addr().String()
	client := &http.Client{Timeout: 5 * time.Second}
	var resp *http.Response
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err = client.Get(baseURL + "/healthz")
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not become ready: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	healthBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(healthBody), `"status":"ok"`) {
		t.Fatalf("healthz status=%d body=%s", resp.StatusCode, healthBody)
	}
	if resp.Header.Get("X-Request-Id") == "" {
		t.Fatal("missing X-Request-Id from server")
	}
	for _, path := range []string{"/readyz", "/api/v1/openapi.json"} {
		r, err := client.Get(baseURL + path)
		testutil.RequireNoError(t, err, "GET "+path)
		body, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("%s status=%d body=%s", path, r.StatusCode, body)
		}
	}
	// Login through real HTTP; bootstrap password must force change.
	loginBody, _ := json.Marshal(map[string]string{"username": "owner", "password": result.OneTimePassword})
	r, err := client.Post(baseURL+"/api/v1/auth/login", "application/json", bytes.NewReader(loginBody))
	testutil.RequireNoError(t, err, "login")
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusOK || !strings.Contains(string(body), `"must_change_password":true`) {
		t.Fatalf("login status=%d body=%s", r.StatusCode, body)
	}
	// Graceful shutdown.
	stopServe()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("serve shutdown error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}
}

func TestServeTLSAndCLIHelpers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg, dir := testServerConfig(t)
	certPath, keyPath := writeSelfSignedCert(t, dir)
	cfg.TLSCertFile = certPath
	cfg.TLSKeyFile = keyPath
	// Non-loopback is accepted only with TLS configured (validated before key/db open).
	tlsCfg := cfg
	tlsCfg.ListenAddr = "0.0.0.0:8443"
	srv0, err := New(ctx, tlsCfg)
	if err != nil {
		t.Fatalf("non-loopback with TLS rejected: %v", err)
	}
	_ = srv0.Close()

	srv, err := New(ctx, cfg)
	testutil.RequireNoError(t, err, "new tls server")
	defer srv.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	testutil.RequireNoError(t, err, "listen")
	serveCtx, stop := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(serveCtx, ln) }()
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} //nolint:gosec // test self-signed cert
	var resp *http.Response
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err = client.Get("https://" + ln.Addr().String() + "/healthz")
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("TLS server not ready: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Strict-Transport-Security") == "" {
		t.Fatalf("TLS health status=%d hsts=%q", resp.StatusCode, resp.Header.Get("Strict-Transport-Security"))
	}
	stop()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("TLS shutdown error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("TLS server did not shut down")
	}

	// CLI helpers: version, keygen (refuses overwrite), bootstrap output.
	var out, errOut bytes.Buffer
	if code := Main([]string{"version"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), Version) {
		t.Fatalf("version CLI code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	keyFile := filepath.Join(dir, "cli-master.key")
	if code := Main([]string{"keygen", "--path", keyFile}, &out, &errOut); code != 0 {
		t.Fatalf("keygen code=%d err=%q", code, errOut.String())
	}
	info, err := os.Stat(keyFile)
	testutil.RequireNoError(t, err, "stat generated key")
	if info.Size() != crypto.MasterKeySize {
		t.Fatalf("generated key size=%d", info.Size())
	}
	out.Reset()
	errOut.Reset()
	if code := Main([]string{"keygen", "--path", keyFile}, &out, &errOut); code == 0 {
		t.Fatal("keygen overwrote existing key")
	}
	out.Reset()
	errOut.Reset()
	cliDB := filepath.Join(dir, "cli.db")
	if code := Main([]string{"bootstrap", "--db", cliDB, "--master-key", keyFile}, &out, &errOut); code != 0 {
		t.Fatalf("bootstrap CLI code=%d err=%q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "one_time_password:") || !strings.Contains(out.String(), "tenant_slug: default") {
		t.Fatalf("unexpected bootstrap CLI output: %q", out.String())
	}
	// Serve CLI refuses non-loopback plain HTTP.
	out.Reset()
	errOut.Reset()
	if code := Main([]string{"serve", "--listen", "0.0.0.0:9999", "--db", cliDB, "--master-key", keyFile}, &out, &errOut); code == 0 {
		t.Fatal("serve accepted non-loopback plain HTTP")
	}
	if !strings.Contains(errOut.String(), "non-loopback") {
		t.Fatalf("serve error not explanatory: %q", errOut.String())
	}
	_ = app.DefaultConfig()
}

func writeSelfSignedCert(t *testing.T, dir string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	testutil.RequireNoError(t, err, "generate test key")
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	testutil.RequireNoError(t, err, "create cert")
	certPath := filepath.Join(dir, "tls.crt")
	keyPath := filepath.Join(dir, "tls.key")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyBytes, err := x509.MarshalECPrivateKey(key)
	testutil.RequireNoError(t, err, "marshal key")
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes})
	testutil.RequireNoError(t, os.WriteFile(certPath, certPEM, 0o600), "write cert")
	testutil.RequireNoError(t, os.WriteFile(keyPath, keyPEM, 0o600), "write key")
	return certPath, keyPath
}

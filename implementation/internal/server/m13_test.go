package server

import (
	"bytes"
	"context"
	"encoding/json"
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
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
)

func freeListenAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func TestM13PanelHTTPRedirectToHTTPS(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg, dir := testServerConfig(t)
	certPath, keyPath := writeSelfSignedCert(t, dir)
	cfg.TLSCertFile = certPath
	cfg.TLSKeyFile = keyPath
	cfg.HTTPRedirectAddr = freeListenAddr(t)
	srv, err := New(ctx, cfg)
	if err != nil {
		t.Fatalf("new server with redirect: %v", err)
	}
	defer srv.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	serveCtx, stop := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(serveCtx, ln) }()
	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	var resp *http.Response
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err = client.Get("http://" + cfg.HTTPRedirectAddr + "/api/v1/auth/me?x=1")
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			stop()
			t.Fatalf("redirect listener not ready: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusPermanentRedirect {
		t.Fatalf("redirect status=%d want 308", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	if !strings.HasPrefix(loc, "https://") || !strings.HasSuffix(loc, "/api/v1/auth/me?x=1") {
		t.Fatalf("unexpected redirect location: %q", loc)
	}
	stop()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("serve shutdown: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}
}

func TestM13RotateKeyCLIDataAndAtomicKeySwap(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "rotate.db")
	oldKeyPath := filepath.Join(dir, "master.key")
	newKeyPath := filepath.Join(dir, "new-master.key")
	if _, err := crypto.GenerateMasterKeyFile(oldKeyPath); err != nil {
		t.Fatal(err)
	}
	if _, err := crypto.GenerateMasterKeyFile(newKeyPath); err != nil {
		t.Fatal(err)
	}
	oldBytes, _ := os.ReadFile(oldKeyPath)
	newBytes, _ := os.ReadFile(newKeyPath)
	st, err := sqlite.Open(ctx, dbPath, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatal(err)
	}
	oldMaster, err := crypto.LoadMasterKeyFile(oldKeyPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg := app.DefaultConfig()
	cfg.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	svc, err := app.New(app.Options{Store: st, MasterKey: oldMaster, Config: cfg, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	boot, err := svc.Bootstrap(ctx, app.BootstrapInput{})
	if err != nil {
		t.Fatal(err)
	}
	login, err := svc.Login(ctx, app.LoginInput{Username: boot.AdminUsername, Password: boot.OneTimePassword, ClientIP: "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := svc.AuthenticateSession(ctx, login.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	channel, err := svc.CreateNotificationChannel(ctx, principal, app.NotificationChannelInput{
		Name: "cli-rotate", Type: "webhook", Config: []byte(`{"url":"https://93.184.216.34/hook"}`), Secret: "cli-rotate-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	var out, errOut bytes.Buffer
	if code := Main([]string{"rotate-key", "--db", dbPath, "--master-key", oldKeyPath, "--new-master-key", newKeyPath, "--dry-run"}, &out, &errOut); code != 0 {
		t.Fatalf("dry-run rotate-key code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	oldAfterDry, _ := os.ReadFile(oldKeyPath)
	if !bytes.Equal(oldAfterDry, oldBytes) {
		t.Fatal("dry-run changed master key file")
	}
	out.Reset()
	errOut.Reset()
	if code := Main([]string{"rotate-key", "--db", dbPath, "--master-key", oldKeyPath, "--new-master-key", newKeyPath}, &out, &errOut); code != 0 {
		t.Fatalf("rotate-key code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	var report app.KeyRotationReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.Total < 1 || report.NotificationSecrets != 1 {
		t.Fatalf("rotate report: %+v body=%s err=%v", report, out.String(), err)
	}
	swapped, _ := os.ReadFile(oldKeyPath)
	if !bytes.Equal(swapped, newBytes) {
		t.Fatal("master key file was not atomically swapped to new key")
	}
	previous, err := os.ReadFile(oldKeyPath + ".previous")
	if err != nil || !bytes.Equal(previous, oldBytes) {
		t.Fatalf("previous key backup missing/invalid: %v", err)
	}
	// Reopen with new key and verify encrypted data is readable under new master only.
	reopened, err := sqlite.Open(ctx, dbPath, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	scope, _ := domain.NewTenantScope(boot.TenantID)
	row, err := reopened.Notifications().GetChannel(ctx, scope, channel.ID)
	if err != nil {
		t.Fatal(err)
	}
	newMaster, err := crypto.LoadMasterKeyFile(oldKeyPath)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := crypto.NewEnvelopeCipher(newMaster).Decrypt(row.SecretCiphertext, app.SecretAAD(boot.TenantID, channel.ID, "notification_channel_secret"))
	if err != nil || string(plain) != "cli-rotate-secret" {
		t.Fatalf("decrypt after CLI rotation: %q %v", plain, err)
	}
	if _, err := crypto.NewEnvelopeCipher(oldMaster).Decrypt(row.SecretCiphertext, app.SecretAAD(boot.TenantID, channel.ID, "notification_channel_secret")); err == nil {
		t.Fatal("old master still decrypts rotated data")
	}
}

func TestM13RedirectListenerRequiresTLSAndDistinctAddress(t *testing.T) {
	cfg, _ := testServerConfig(t)
	cfg.HTTPRedirectAddr = "127.0.0.1:8081"
	if err := validateListener(cfg); err == nil {
		t.Fatal("redirect listener accepted without TLS")
	}
	certPath, keyPath := writeSelfSignedCert(t, t.TempDir())
	cfg.TLSCertFile = certPath
	cfg.TLSKeyFile = keyPath
	cfg.ListenAddr = "127.0.0.1:8443"
	cfg.HTTPRedirectAddr = cfg.ListenAddr
	if err := validateListener(cfg); err == nil {
		t.Fatal("redirect listener accepted same address as HTTPS")
	}
}

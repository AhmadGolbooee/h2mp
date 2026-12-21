package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
)

func TestM10ACMEAccountEncryptionAndRenewFailurePreservesCertificate(t *testing.T) {
	e := newTestEnv(t)
	e.bootstrap()
	login := e.login("owner", e.boot.OneTimePassword)
	principal, err := e.svc.AuthenticateSession(e.ctx, login.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ChangePassword(e.ctx, principal, e.boot.OneTimePassword, "m10-owner-passphrase-123"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	account, err := e.svc.CreateACMEAccount(e.ctx, principal, app.ACMEAccountInput{
		Name: "unreachable test CA", DirectoryURL: "http://127.0.0.1:1/directory", ContactEmail: "ops@example.com",
	})
	if err != nil {
		t.Fatalf("create ACME account: %v", err)
	}
	scope, _ := domain.NewTenantScope(e.boot.TenantID)
	row, err := e.st.ACMEAccounts().Get(e.ctx, scope, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(row.AccountKeyCiphertext), "PRIVATE KEY") {
		t.Fatal("ACME account key stored in plaintext")
	}
	now := e.clock.Now().UTC()
	material, err := core.GenerateSelfSigned([]string{"vpn.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}
	certID := mustID(t)
	aad := []byte("h2mp:certificate:key:v1:" + string(e.boot.TenantID) + ":" + string(certID))
	keyCiphertext, err := e.svc.EncryptSecret([]byte(material.KeyPEM), aad)
	if err != nil {
		t.Fatal(err)
	}
	cert := domain.Certificate{
		ID: certID, TenantID: e.boot.TenantID, Name: "existing acme", Kind: "acme", Origin: domain.CertificateOriginACME,
		Subject: "CN=vpn.example.com", SANs: []string{"vpn.example.com"}, FingerprintSHA256: material.FingerprintSHA256,
		Serial: material.Serial, Issuer: "CN=H2MP", NotBefore: material.NotBefore, NotAfter: material.NotAfter,
		CertPEM: material.CertPEM, KeyCiphertext: keyCiphertext, Status: "valid", Challenge: "http01",
		ACMEAccountRef: &account.ID, AutoRenew: true, RenewalStatus: "none", KeyAlgorithm: "ecdsa-p256",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := e.st.Certificates().Create(e.ctx, scope, cert); err != nil {
		t.Fatal(err)
	}
	originalPEM := cert.CertPEM
	originalFP := cert.FingerprintSHA256
	ctx, cancel := contextWithTimeout(e)
	defer cancel()
	if _, err := e.svc.RenewCertificate(ctx, principal, certID, app.ACMERenewInput{HTTP01Listen: "127.0.0.1:0"}); err == nil {
		t.Fatal("renew against unreachable CA unexpectedly succeeded")
	}
	got, err := e.st.Certificates().Get(e.ctx, scope, certID)
	if err != nil {
		t.Fatal(err)
	}
	if got.CertPEM != originalPEM || got.FingerprintSHA256 != originalFP || got.KeyCiphertext == nil {
		t.Fatal("failed renewal replaced the working certificate material")
	}
	if got.RenewalStatus != "failed" || got.RenewalAttempts != 1 || got.LastRenewError == "" {
		t.Fatalf("failed renewal status not recorded: %+v", got)
	}
	if strings.Contains(got.LastRenewError, "PRIVATE KEY") {
		t.Fatal("renewal error leaked key material")
	}
}

func contextWithTimeout(e *testEnv) (context.Context, context.CancelFunc) {
	return context.WithTimeout(e.ctx, 10*time.Second)
}

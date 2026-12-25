package app_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
)

func trustedLeafPEM(t *testing.T, now time.Time, dnsName string) (string, string) {
	t.Helper()
	now = now.UTC().Add(-time.Hour)
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1001), Subject: pkix.Name{CommonName: "Test CA"},
		NotBefore: now, NotAfter: now.Add(365 * 24 * time.Hour), IsCA: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1002), Subject: pkix.Name{CommonName: dnsName},
		NotBefore: now, NotAfter: now.Add(60 * 24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames: []string{dnsName},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(leafKey)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return string(certPEM), string(keyPEM)
}

func TestInstanceAutoTrustedCertDefaultProfileAndAuthReconcile(t *testing.T) {
	e := newTestEnv(t)
	boot := e.bootstrap()
	login := e.login(boot.AdminUsername, boot.OneTimePassword)
	changed := e.changeBootstrapPassword(login.SessionToken, boot.OneTimePassword, "AutoCert-Strong-Pass-2026!")
	principal, err := e.svc.AuthenticateSession(e.ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Ops().EnsureLocalAgent(e.ctx, "default", "local", agentproto.ProtocolVersion, "test", "linux", "amd64", ops.Capabilities()); err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM := trustedLeafPEM(t, e.clock.Now(), "trusted.example.com")
	cert, err := e.svc.ImportCertificate(e.ctx, principal, app.CertificateImportInput{Name: "trusted-panel-cert", CertPEM: certPEM, KeyPEM: keyPEM})
	if err != nil {
		t.Fatalf("import trusted cert: %v", err)
	}

	created, err := e.svc.CreateInstance(e.ctx, principal, app.CreateInstanceInput{
		Name: "auto-node",
		Config: core.ConfigInput{
			Listen: ":24443", TLS: core.TLSInput{SANs: []string{"trusted.example.com"}},
			Auth: core.AuthInput{Type: "http"}, TrafficStatsPort: 29031,
		},
	})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if created.Instance.AuthMode != domain.AuthModeHTTP {
		t.Fatalf("created auth mode=%s want http", created.Instance.AuthMode)
	}
	cfgView, err := e.svc.GetInstanceConfig(e.ctx, principal, created.Instance.ID)
	if err != nil || len(cfgView.Revisions) == 0 {
		t.Fatalf("config history: %v", err)
	}
	if got := cfgView.Revisions[0].Certificate.FingerprintSHA256; got != cert.FingerprintSHA256 {
		t.Fatalf("auto-selected certificate fingerprint=%s want trusted %s", got, cert.FingerprintSHA256)
	}

	profiles, err := e.svc.ListAccessProfiles(e.ctx, principal, 20)
	if err != nil || len(profiles) == 0 {
		t.Fatalf("profiles: %v", err)
	}
	var linked bool
	var defaultProfile domain.AccessProfile
	for _, p := range profiles {
		if p.IsDefault {
			defaultProfile = p
		}
		ids, _ := e.svc.ProfileInstanceIDs(e.ctx, principal, p.ID)
		for _, id := range ids {
			if id == string(created.Instance.ID) {
				linked = true
			}
		}
	}
	if !linked || defaultProfile.ID == "" {
		t.Fatalf("default profile not linked to new instance: linked=%v profiles=%+v", linked, profiles)
	}
	if !strings.Contains(defaultProfile.ClientTemplate, "trusted.example.com") {
		t.Fatalf("default profile template not populated: %s", defaultProfile.ClientTemplate)
	}

	// Stale metadata repair: persisted auth_mode must be reconciled from active config.
	scope, _ := domain.NewTenantScope(boot.TenantID)
	row, err := e.st.Instances().Get(e.ctx, scope, created.Instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	activeID, err := domain.ParseID(cfgView.Revisions[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	row.AuthMode = domain.AuthModeStaticPassword
	row.ActiveConfigID = &activeID
	row.Status = domain.InstanceRunning
	sha := cfgView.Revisions[0].ConfigSHA256
	row.ObservedConfigSHA256 = &sha
	if err := e.st.Instances().Update(e.ctx, scope, row); err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.GetInstance(e.ctx, principal, created.Instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Instance.AuthMode != domain.AuthModeHTTP {
		t.Fatalf("reconciled auth mode=%s want http", got.Instance.AuthMode)
	}
	persisted, _ := e.st.Instances().Get(e.ctx, scope, created.Instance.ID)
	if persisted.AuthMode != domain.AuthModeHTTP {
		t.Fatalf("persisted auth mode not repaired: %s", persisted.AuthMode)
	}

	diag, err := e.svc.InstanceDiagnostics(e.ctx, principal, created.Instance.ID)
	if err != nil {
		t.Fatalf("diagnostics: %v", err)
	}
	if diag.CertificateTrusted != true {
		t.Fatalf("diagnostics certificate should be trusted: %+v", diag)
	}
	statuses := map[string]string{}
	for _, c := range diag.Checks {
		statuses[c.ID] = c.Status
	}
	if statuses["auth"] != "pass" || statuses["provider_firewall"] != "unverified" || statuses["profiles"] != "pass" {
		t.Fatalf("unexpected diagnostic statuses: %+v", statuses)
	}
	if diag.ProviderFirewallVerified {
		t.Fatal("provider firewall must never be reported verified from local listener")
	}
}

func TestSelfSignedSubscriptionAutoPinsCurrentFingerprint(t *testing.T) {
	e := newTestEnv(t)
	boot := e.bootstrap()
	login := e.login(boot.AdminUsername, boot.OneTimePassword)
	changed := e.changeBootstrapPassword(login.SessionToken, boot.OneTimePassword, "AutoPin-Strong-Pass-2026!")
	principal, err := e.svc.AuthenticateSession(e.ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Ops().EnsureLocalAgent(e.ctx, "default", "local", agentproto.ProtocolVersion, "test", "linux", "amd64", ops.Capabilities()); err != nil {
		t.Fatal(err)
	}
	created, err := e.svc.CreateInstance(e.ctx, principal, app.CreateInstanceInput{
		Name: "pin-node",
		Config: core.ConfigInput{
			Listen: ":24443", TLS: core.TLSInput{SANs: []string{"localhost"}},
			Auth: core.AuthInput{Type: "http"}, TrafficStatsPort: 29031,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfgView, err := e.svc.GetInstanceConfig(e.ctx, principal, created.Instance.ID)
	if err != nil || len(cfgView.Revisions) == 0 {
		t.Fatalf("config history: %v", err)
	}
	expectedPin := cfgView.Revisions[0].Certificate.FingerprintSHA256
	// The default profile must be linked automatically so the default user and
	// subscription render without manual CLI steps.
	user, err := e.svc.CreateUser(e.ctx, principal, app.CreateUserInput{Username: "pinuser", DisplayName: "Pin User"})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	sub, err := e.svc.CreateSubscription(e.ctx, principal, app.CreateSubscriptionInput{UserID: string(user.User.ID)})
	if err != nil {
		t.Fatalf("create subscription: %v", err)
	}
	rendered, err := e.svc.RenderSubscription(e.ctx, principal, sub.Subscription.ID, domain.SubscriptionFormatURI)
	if err != nil {
		t.Fatalf("render subscription: %v", err)
	}
	body := string(rendered.Body)
	if !strings.Contains(body, "pinSHA256="+expectedPin) {
		t.Fatalf("self-signed subscription URI missing current automatic pin %s: %s", expectedPin, body)
	}
}

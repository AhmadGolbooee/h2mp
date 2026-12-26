package app_test

import (
	"fmt"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
)

func TestCertificateExpiryAlertCategorySeedsDefaultRule(t *testing.T) {
	if !domain.ValidAlertCategory(domain.AlertCategoryCertificateExpiry) {
		t.Fatal("certificate_expiry alert category is not valid")
	}
	e := newTestEnv(t)
	boot := e.bootstrap()
	if err := e.svc.InitializeTenantAutomation(e.ctx, boot.TenantID); err != nil {
		t.Fatalf("InitializeTenantAutomation: %v", err)
	}
	scope, err := domain.NewTenantScope(boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	rule, err := e.st.Alerts().GetAlertRuleByName(e.ctx, scope, "Certificate expiring")
	if err != nil {
		t.Fatalf("default certificate expiry alert rule missing: %v", err)
	}
	if rule.Category != domain.AlertCategoryCertificateExpiry || rule.Threshold != 14 || !rule.Enabled {
		t.Fatalf("unexpected certificate expiry rule: %+v", rule)
	}
}

func TestMasterKeyRotationRewrapsSubscriptionTokenCiphertext(t *testing.T) {
	e := newTestEnv(t)
	boot := e.bootstrap()
	login := e.login(boot.AdminUsername, boot.OneTimePassword)
	changed := e.changeBootstrapPassword(login.SessionToken, boot.OneTimePassword, "Rotate-Token-Pass-2026!")
	principal, err := e.svc.AuthenticateSession(e.ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	user, err := e.svc.CreateUser(e.ctx, principal, app.CreateUserInput{Username: "rotateuser", DisplayName: "Rotate User"})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := e.svc.CreateSubscription(e.ctx, principal, app.CreateSubscriptionInput{UserID: string(user.User.ID)})
	if err != nil {
		t.Fatal(err)
	}
	beforePath, beforePaths := e.svc.SubscriptionLinks(sub.Subscription)
	if beforePath == "" || beforePaths["xray"] == "" {
		t.Fatalf("expected stored subscription links before rotation: %q %v", beforePath, beforePaths)
	}
	newMaster, err := crypto.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	report, err := e.svc.RotateMasterKeyData(e.ctx, newMaster, false)
	if err != nil {
		t.Fatalf("rotate master key: %v", err)
	}
	if report.SubscriptionTokens != 1 {
		t.Fatalf("rotated subscription tokens=%d want 1", report.SubscriptionTokens)
	}
	rotatedSvc, err := app.New(app.Options{Store: e.st, Clock: e.clock, MasterKey: newMaster, Config: e.cfg, Version: "test-rotated"})
	if err != nil {
		t.Fatal(err)
	}
	scope, err := domain.NewTenantScope(boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	row, err := e.st.Subscriptions().Get(e.ctx, scope, sub.Subscription.ID)
	if err != nil {
		t.Fatal(err)
	}
	afterPath, afterPaths := rotatedSvc.SubscriptionLinks(row)
	if afterPath != beforePath || afterPaths["xray"] != beforePaths["xray"] {
		t.Fatalf("subscription links changed after rotation: before=%q after=%q", beforePath, afterPath)
	}
}

func TestMasterKeyRotationRewrapsMoreThan200SubscriptionTokens(t *testing.T) {
	e := newTestEnv(t)
	boot := e.bootstrap()
	login := e.login(boot.AdminUsername, boot.OneTimePassword)
	changed := e.changeBootstrapPassword(login.SessionToken, boot.OneTimePassword, "Bulk-Rotate-Pass-2026!")
	principal, err := e.svc.AuthenticateSession(e.ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	user, err := e.svc.CreateUser(e.ctx, principal, app.CreateUserInput{Username: "bulkrotate", DisplayName: "Bulk Rotate"})
	if err != nil {
		t.Fatal(err)
	}
	scope, err := domain.NewTenantScope(boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	now := e.clock.Now().UTC()
	for i := 0; i < 205; i++ {
		id, idErr := domain.NewID()
		if idErr != nil {
			t.Fatal(idErr)
		}
		aad := app.SecretAAD(boot.TenantID, id, "subscription_token")
		ciphertext, encErr := e.svc.EncryptSecret([]byte(fmt.Sprintf("token-%d", i)), aad)
		if encErr != nil {
			t.Fatal(encErr)
		}
		sub := domain.Subscription{
			ID: id, TenantID: boot.TenantID, UserID: user.User.ID, AccessProfileID: user.User.AccessProfileID,
			TokenPrefix: fmt.Sprintf("%08x", i+1), TokenHash: fmt.Sprintf("%064x", i+1), TokenCiphertext: ciphertext,
			Status: domain.SubscriptionRevoked, Formats: `["uri"]`, CreatedAt: now, UpdatedAt: now, Version: 1,
		}
		if err := e.st.Subscriptions().Create(e.ctx, scope, sub); err != nil {
			t.Fatalf("create subscription %d: %v", i, err)
		}
	}
	newMaster, err := crypto.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	report, err := e.svc.RotateMasterKeyData(e.ctx, newMaster, false)
	if err != nil {
		t.Fatalf("rotate master key with >200 subscriptions: %v", err)
	}
	if report.SubscriptionTokens < 205 {
		t.Fatalf("rotated subscription tokens=%d want >=205", report.SubscriptionTokens)
	}
}

func TestImportedSelfSignedCertificateIsPinnedInSubscriptions(t *testing.T) {
	e := newTestEnv(t)
	boot := e.bootstrap()
	login := e.login(boot.AdminUsername, boot.OneTimePassword)
	changed := e.changeBootstrapPassword(login.SessionToken, boot.OneTimePassword, "Imported-SelfSigned-Pass-2026!")
	principal, err := e.svc.AuthenticateSession(e.ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Ops().EnsureLocalAgent(e.ctx, "default", "local", agentproto.ProtocolVersion, "test", "linux", "amd64", ops.Capabilities()); err != nil {
		t.Fatal(err)
	}
	material, err := core.GenerateSelfSigned([]string{"localhost"}, e.clock.Now())
	if err != nil {
		t.Fatalf("generate self-signed material: %v", err)
	}
	imported, err := e.svc.ImportCertificate(e.ctx, principal, app.CertificateImportInput{
		Name: "imported-self-signed", CertPEM: material.CertPEM, KeyPEM: material.KeyPEM,
	})
	if err != nil {
		t.Fatalf("import self-signed certificate: %v", err)
	}
	if imported.Origin != domain.CertificateOriginImported || imported.Issuer != imported.Subject {
		t.Fatalf("expected imported self-signed certificate, got origin=%s issuer=%q subject=%q", imported.Origin, imported.Issuer, imported.Subject)
	}
	created, err := e.svc.CreateInstance(e.ctx, principal, app.CreateInstanceInput{
		Name: "pin-imported",
		Config: core.ConfigInput{
			Listen: ":24443", TLS: core.TLSInput{SANs: []string{"localhost"}},
			Auth: core.AuthInput{Type: "http"}, TrafficStatsPort: 29031,
		},
	})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	if _, err := e.svc.AssignCertificate(e.ctx, principal, imported.ID, created.Instance.ID, nil); err != nil {
		t.Fatalf("assign imported self-signed certificate: %v", err)
	}
	user, err := e.svc.CreateUser(e.ctx, principal, app.CreateUserInput{Username: "importedpin", DisplayName: "Imported Pin"})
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
	if !strings.Contains(body, "pinSHA256="+imported.FingerprintSHA256) {
		t.Fatalf("subscription for imported self-signed certificate omitted pin %s: %s", imported.FingerprintSHA256, body)
	}
}

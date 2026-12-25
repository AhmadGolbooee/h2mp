package app_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
)

func TestM13StepUpEnforcesPasswordAndExpiry(t *testing.T) {
	e := newTestEnvTuned(t, func(cfg *app.Config) {
		cfg.StepUpTTL = 2 * time.Minute
		cfg.SessionIdleTimeout = 30 * time.Minute
	})
	boot := e.bootstrap()
	login := e.login(boot.AdminUsername, boot.OneTimePassword)
	changed := e.changeBootstrapPassword(login.SessionToken, boot.OneTimePassword, "M13-StepUp-Pass-2026!")
	principal, err := e.svc.AuthenticateSession(e.ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	if principal.HasValidStepUp(e.clock.Now()) {
		t.Fatal("fresh session unexpectedly has step-up grant")
	}
	if _, err := e.svc.StepUp(e.ctx, principal, "wrong-password", ""); err == nil {
		t.Fatal("step-up accepted wrong password")
	}
	expires, err := e.svc.StepUp(e.ctx, principal, "M13-StepUp-Pass-2026!", "")
	if err != nil {
		t.Fatalf("step-up failed: %v", err)
	}
	if !expires.After(e.clock.Now()) {
		t.Fatalf("step-up expiry not in future: %v", expires)
	}
	principal, err = e.svc.AuthenticateSession(e.ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	if !principal.HasValidStepUp(e.clock.Now()) {
		t.Fatal("session missing valid step-up after re-authentication")
	}
	e.clock.Advance(e.cfg.StepUpTTL + time.Second)
	principal, err = e.svc.AuthenticateSession(e.ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	if principal.HasValidStepUp(e.clock.Now()) {
		t.Fatal("expired step-up grant still accepted")
	}
	if err := e.svc.Logout(e.ctx, principal); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.AuthenticateSession(e.ctx, changed.SessionToken); err == nil {
		t.Fatal("logged-out session still accepted")
	}
}

func TestM13NotificationChannelSecretEncryptionAndConfigValidation(t *testing.T) {
	e := newTestEnv(t)
	boot := e.bootstrap()
	login := e.login(boot.AdminUsername, boot.OneTimePassword)
	changed := e.changeBootstrapPassword(login.SessionToken, boot.OneTimePassword, "M13-Notify-Pass-2026!")
	principal, err := e.svc.AuthenticateSession(e.ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	// Private target must be rejected even without sending a request.
	_, err = e.svc.CreateNotificationChannel(e.ctx, principal, app.NotificationChannelInput{
		Name: "bad", Type: "webhook", Config: []byte(`{"url":"https://127.0.0.1/hook"}`),
	})
	if err == nil || !strings.Contains(err.Error(), "disallowed") && !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("private webhook target not rejected: %v", err)
	}
	channel, err := e.svc.CreateNotificationChannel(e.ctx, principal, app.NotificationChannelInput{
		Name: "public", Type: "webhook", Config: []byte(`{"url":"https://93.184.216.34/hook"}`),
		Secret: "webhook-signing-secret", MinSeverity: "warning",
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if strings.Contains(string(channel.SecretCiphertext), "webhook-signing-secret") {
		t.Fatal("channel secret stored in plaintext")
	}
	scope, _ := domain.NewTenantScope(boot.TenantID)
	row, err := e.st.Notifications().GetChannel(e.ctx, scope, channel.ID)
	if err != nil {
		t.Fatal(err)
	}
	aad := app.SecretAAD(boot.TenantID, channel.ID, "notification_channel_secret")
	plain, err := e.svc.DecryptSecret(row.SecretCiphertext, aad)
	if err != nil || string(plain) != "webhook-signing-secret" {
		t.Fatalf("decrypt channel secret: %q %v", plain, err)
	}
	if _, err := e.svc.CreateNotificationChannel(e.ctx, principal, app.NotificationChannelInput{
		Name: "bad-type", Type: "email", Config: []byte(`{"url":"https://93.184.216.34/hook"}`),
	}); err == nil {
		t.Fatal("unsupported channel type accepted")
	}
}

func TestM13RetentionPrunesAuditAndVerifiesChain(t *testing.T) {
	e := newTestEnv(t)
	boot := e.bootstrap()
	scope, _ := domain.NewTenantScope(boot.TenantID)
	now := e.clock.Now().UTC()
	mustAppend := func(action string, actor domain.AuditActorType, ts time.Time) domain.AuditEvent {
		ev, err := e.st.Audit().Append(e.ctx, domain.AuditAppend{
			TenantID: &boot.TenantID, ActorType: actor, Action: action, ResourceType: "test",
			Outcome: domain.AuditSuccess, Metadata: `{}`, TS: ts,
		})
		if err != nil {
			t.Fatal(err)
		}
		return ev
	}
	oldGeneral := mustAppend("test.general", domain.ActorSystem, now.AddDate(-2, 0, 0))
	oldSecurityKept := mustAppend("auth.login", domain.ActorAdmin, now.AddDate(0, 0, -400))
	oldSecurityPruned := mustAppend("auth.login", domain.ActorAdmin, now.AddDate(0, 0, -800))
	recent := mustAppend("test.recent", domain.ActorSystem, now.Add(-time.Hour))
	if _, err := e.st.Retention().PruneAuditBefore(e.ctx, &scope, now.AddDate(0, 0, -365), now.AddDate(0, 0, -730), now); err != nil {
		t.Fatalf("prune audit: %v", err)
	}
	events, err := e.st.Audit().List(e.ctx, &scope, 100)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[domain.ID]bool{}
	for _, ev := range events {
		seen[ev.ID] = true
	}
	if seen[oldGeneral.ID] {
		t.Fatal("old general audit event was not pruned")
	}
	if seen[oldSecurityPruned.ID] {
		t.Fatal("aged security audit event was not pruned")
	}
	if !seen[oldSecurityKept.ID] {
		t.Fatal("security audit event within retention window was pruned")
	}
	if !seen[recent.ID] {
		t.Fatal("recent audit event was pruned")
	}
	if err := e.st.Audit().VerifyChain(e.ctx, &scope); err != nil {
		t.Fatalf("verify audit chain after retention: %v", err)
	}
	// Direct insertion/deletion bypass remains blocked.
	if _, err := e.st.DB().ExecContext(e.ctx, `DELETE FROM audit_events WHERE id=?`, string(recent.ID)); err == nil {
		t.Fatal("direct audit delete succeeded without retention tombstone")
	}
}

func TestM13RetentionPreservesUsageTotalsAfterRawAndHourlyPrune(t *testing.T) {
	e := newTestEnv(t)
	boot := e.bootstrap()
	login := e.login(boot.AdminUsername, boot.OneTimePassword)
	changed := e.changeBootstrapPassword(login.SessionToken, boot.OneTimePassword, "M13-UsageRetention-Pass-2026!")
	principal, err := e.svc.AuthenticateSession(e.ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	scope, _ := domain.NewTenantScope(boot.TenantID)
	agent, err := e.svc.Ops().EnsureLocalAgent(e.ctx, "default", "local", agentproto.ProtocolVersion, "126.0.0-m13", "linux", "amd64", ops.Capabilities())
	if err != nil {
		t.Fatal(err)
	}
	inst, err := e.svc.CreateInstance(e.ctx, principal, app.CreateInstanceInput{
		Name: "retention-node",
		Config: core.ConfigInput{
			Listen: "127.0.0.1:24443", TLS: core.TLSInput{SANs: []string{"localhost", "127.0.0.1"}},
			Auth: core.AuthInput{Type: "http"}, TrafficStatsPort: 29001,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	user, err := e.svc.CreateUser(e.ctx, principal, app.CreateUserInput{Username: "retentionuser", DisplayName: "Retention User"})
	if err != nil {
		t.Fatal(err)
	}
	now := e.clock.Now().UTC()
	insert := func(seq int64, age time.Duration, tx, rx int64) {
		model := domain.TrafficUsageEvent{
			EventID: fmt.Sprintf("retention-evt-%d", seq), AgentSequence: seq, InstanceID: inst.Instance.ID,
			ServerID: agent.ServerID, AgentID: agent.AgentID, UserID: user.User.ID, TxBytes: tx, RxBytes: rx, Source: "core.traffic",
			WindowStart: now.Add(-age), WindowEnd: now.Add(-age + time.Minute),
		}
		model.PayloadHash = domain.UsagePayloadHash(model)
		if _, err := e.st.Usage().InsertEvent(e.ctx, scope, model); err != nil {
			t.Fatalf("insert usage %d: %v", seq, err)
		}
	}
	insert(1, 100*24*time.Hour, 100, 200)
	insert(2, 40*24*time.Hour, 10, 20)
	insert(3, time.Hour, 1, 2)
	before, err := e.st.Accounting().UsageBytes(e.ctx, scope, user.User.ID, nil, nil)
	if err != nil || before != 333 {
		t.Fatalf("usage before retention=%d err=%v want 333", before, err)
	}
	raw, hourly, rollups, err := e.st.Retention().PruneUsageBefore(e.ctx, scope,
		now.AddDate(0, 0, -30), now.AddDate(0, 0, -90), now.AddDate(0, 0, -395), now)
	if err != nil {
		t.Fatalf("prune usage: %v", err)
	}
	if raw != 2 || hourly != 1 || rollups != 0 {
		t.Fatalf("pruned raw=%d hourly=%d rollups=%d want 2/1/0", raw, hourly, rollups)
	}
	after, err := e.st.Accounting().UsageBytes(e.ctx, scope, user.User.ID, nil, nil)
	if err != nil || after != before {
		t.Fatalf("usage after retention=%d err=%v want %d", after, err, before)
	}
	recent, err := e.st.Accounting().UsageBytes(e.ctx, scope, user.User.ID, ptrTime(now.Add(-2*time.Hour)), ptrTime(now.Add(time.Hour)))
	if err != nil || recent != 3 {
		t.Fatalf("recent usage=%d err=%v want 3", recent, err)
	}
}

func ptrTime(v time.Time) *time.Time { return &v }

func TestM13MasterKeyRotationRewrapsSecretsAndFailsClosed(t *testing.T) {
	e := newTestEnv(t)
	boot := e.bootstrap()
	login := e.login(boot.AdminUsername, boot.OneTimePassword)
	changed := e.changeBootstrapPassword(login.SessionToken, boot.OneTimePassword, "M13-Rotate-Pass-2026!")
	principal, err := e.svc.AuthenticateSession(e.ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	scope, _ := domain.NewTenantScope(boot.TenantID)
	channel, err := e.svc.CreateNotificationChannel(e.ctx, principal, app.NotificationChannelInput{
		Name: "rotate", Type: "webhook", Config: []byte(`{"url":"https://93.184.216.34/hook"}`), Secret: "rotate-secret-value",
	})
	if err != nil {
		t.Fatal(err)
	}
	now := e.clock.Now().UTC()
	material, err := core.GenerateSelfSigned([]string{"rotate.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := e.svc.ImportCertificate(e.ctx, principal, app.CertificateImportInput{
		Name: "rotate-cert", CertPEM: material.CertPEM, KeyPEM: material.KeyPEM,
	})
	if err != nil {
		t.Fatalf("import certificate: %v", err)
	}
	newMaster, err := crypto.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	dry, err := e.svc.RotateMasterKeyData(e.ctx, newMaster, true)
	if err != nil {
		t.Fatalf("dry-run rotation: %v", err)
	}
	if dry.Total < 2 || dry.NotificationSecrets != 1 || dry.CertificateKeys != 1 {
		t.Fatalf("unexpected dry-run counts: %+v", dry)
	}
	// Dry-run must not mutate ciphertext.
	rowBefore, _ := e.st.Notifications().GetChannel(e.ctx, scope, channel.ID)
	if _, err := e.svc.DecryptSecret(rowBefore.SecretCiphertext, app.SecretAAD(boot.TenantID, channel.ID, "notification_channel_secret")); err != nil {
		t.Fatal("dry-run changed channel ciphertext")
	}
	report, err := e.svc.RotateMasterKeyData(e.ctx, newMaster, false)
	if err != nil {
		t.Fatalf("rotation: %v", err)
	}
	if report.Total < 2 {
		t.Fatalf("unexpected rotation report: %+v", report)
	}
	rowAfter, _ := e.st.Notifications().GetChannel(e.ctx, scope, channel.ID)
	aad := app.SecretAAD(boot.TenantID, channel.ID, "notification_channel_secret")
	plain, err := crypto.NewEnvelopeCipher(newMaster).Decrypt(rowAfter.SecretCiphertext, aad)
	if err != nil || string(plain) != "rotate-secret-value" {
		t.Fatalf("new master cannot decrypt rotated channel secret: %q %v", plain, err)
	}
	if _, err := e.svc.DecryptSecret(rowAfter.SecretCiphertext, aad); err == nil {
		t.Fatal("old master still decrypts rotated channel secret")
	}
	certRow, err := e.st.Certificates().Get(e.ctx, scope, cert.ID)
	if err != nil {
		t.Fatal(err)
	}
	certAAD := []byte("h2mp:certificate:key:v1:" + string(boot.TenantID) + ":" + string(cert.ID))
	if _, err := crypto.NewEnvelopeCipher(newMaster).Decrypt(certRow.KeyCiphertext, certAAD); err != nil {
		t.Fatalf("new master cannot decrypt rotated certificate key: %v", err)
	}
	if _, err := e.svc.DecryptSecret(certRow.KeyCiphertext, certAAD); err == nil {
		t.Fatal("old master still decrypts rotated certificate key")
	}
	// Reverse rotation (data rollback) using a service bound to the new master.
	rotatedSvc, err := app.New(app.Options{Store: e.st, Clock: e.clock, MasterKey: newMaster, Config: e.cfg, Version: "test-rotated"})
	if err != nil {
		t.Fatal(err)
	}
	rollback, err := rotatedSvc.RotateMasterKeyData(e.ctx, e.master, false)
	if err != nil || rollback.Total < 2 {
		t.Fatalf("reverse rotation: %+v %v", rollback, err)
	}
	restoredRow, _ := e.st.Notifications().GetChannel(e.ctx, scope, channel.ID)
	if plain, err := crypto.NewEnvelopeCipher(e.master).Decrypt(restoredRow.SecretCiphertext, aad); err != nil || string(plain) != "rotate-secret-value" {
		t.Fatalf("old master cannot decrypt after rollback: %q %v", plain, err)
	}
	if _, err := crypto.NewEnvelopeCipher(newMaster).Decrypt(restoredRow.SecretCiphertext, aad); err == nil {
		t.Fatal("new master still decrypts after rollback rotation")
	}
}

func TestM13SystemInfoReportsLiveSchemaVersion(t *testing.T) {
	e := newTestEnv(t)
	boot := e.bootstrap()
	installation, err := e.st.Installation().Get(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	installation.SchemaVersion = 5
	installation.UpdatedAt = e.clock.Now().UTC()
	if err := e.st.Installation().Update(e.ctx, installation); err != nil {
		t.Fatal(err)
	}
	info, err := e.svc.SystemInfo(e.ctx, &app.Principal{TenantID: boot.TenantID})
	if err != nil {
		t.Fatal(err)
	}
	if info.SchemaVersion != 14 {
		t.Fatalf("system info schema_version=%d, want live schema 14", info.SchemaVersion)
	}
}

func TestM13CertRenewJobIsSeededAndExecutable(t *testing.T) {
	e := newTestEnv(t)
	boot := e.bootstrap()
	scope, _ := domain.NewTenantScope(boot.TenantID)
	if err := e.svc.EnsureDefaultScheduledJobs(e.ctx, boot.TenantID); err != nil {
		t.Fatal(err)
	}
	job, err := e.st.Jobs().GetScheduledJobByName(e.ctx, scope, "cert-renew")
	if err != nil {
		t.Fatalf("default cert-renew job missing: %v", err)
	}
	if job.Kind != "cert_renew" {
		t.Fatalf("cert-renew kind=%q want cert_renew", job.Kind)
	}
	login := e.login(boot.AdminUsername, boot.OneTimePassword)
	changed := e.changeBootstrapPassword(login.SessionToken, boot.OneTimePassword, "M13-CertJob-Pass-2026!")
	principal, err := e.svc.AuthenticateSession(e.ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RunScheduledJobNow(e.ctx, principal, job.ID, false); err != nil {
		t.Fatalf("run cert_renew job: %v", err)
	}
	// A tenant scoped explicit job creation is also accepted now.
	created, err := e.svc.CreateScheduledJob(e.ctx, principal, app.ScheduledJobInput{
		Name: "manual cert renew", Kind: "cert_renew", ScheduleCron: "0 4 * * *", Timezone: "UTC",
	})
	if err != nil || created.Kind != "cert_renew" {
		t.Fatalf("create cert_renew job: %+v %v", created, err)
	}
	var _ = store.AuditFilter{}
}

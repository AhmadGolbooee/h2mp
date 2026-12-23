package app_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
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
	"h2mp.local/h2mp/internal/store/postgres"
	"h2mp.local/h2mp/internal/testutil"
)

func TestM13PostgresNotificationStepUpRetentionAndRotation(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("H2MP_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("H2MP_TEST_POSTGRES_DSN not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	clock := testutil.NewFixedClock(time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC))
	admin, err := postgres.Open(ctx, dsn, store.Options{Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		t.Fatal(err)
	}
	schema := "m13_closure_" + hex.EncodeToString(buf)
	if _, err := admin.DB().ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = admin.DB().ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	}()
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	st, err := postgres.Open(ctx, dsn+sep+"search_path="+schema, store.Options{Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatal(err)
	}
	master, err := crypto.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	cfg := app.DefaultConfig()
	cfg.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	cfg.SessionIdleTimeout = 30 * time.Minute
	cfg.SessionAbsoluteTimeout = 2 * time.Hour
	cfg.StepUpTTL = 2 * time.Minute
	svc, err := app.New(app.Options{Store: st, Clock: clock, MasterKey: master, Config: cfg, Version: "m13-pg"})
	if err != nil {
		t.Fatal(err)
	}
	boot, err := svc.Bootstrap(ctx, app.BootstrapInput{})
	if err != nil {
		t.Fatal(err)
	}
	login, err := svc.Login(ctx, app.LoginInput{Username: boot.AdminUsername, Password: boot.OneTimePassword, ClientIP: "127.0.0.1", UserAgent: "m13-pg"})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := svc.AuthenticateSession(ctx, login.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := svc.ChangePassword(ctx, principal, boot.OneTimePassword, "M13-PG-Owner-Pass-2026!")
	if err != nil {
		t.Fatal(err)
	}
	principal, err = svc.AuthenticateSession(ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	scope, _ := domain.NewTenantScope(boot.TenantID)

	// Step-up: wrong password rejected, correct grant works and expires.
	if _, err := svc.StepUp(ctx, principal, "wrong", ""); err == nil {
		t.Fatal("PostgreSQL step-up accepted wrong password")
	}
	if _, err := svc.StepUp(ctx, principal, "M13-PG-Owner-Pass-2026!", ""); err != nil {
		t.Fatalf("PostgreSQL step-up failed: %v", err)
	}
	principal, _ = svc.AuthenticateSession(ctx, changed.SessionToken)
	if !principal.HasValidStepUp(clock.Now()) {
		t.Fatal("PostgreSQL step-up grant missing")
	}
	clock.Advance(3 * time.Minute)
	principal, _ = svc.AuthenticateSession(ctx, changed.SessionToken)
	if principal.HasValidStepUp(clock.Now()) {
		t.Fatal("PostgreSQL expired step-up grant accepted")
	}
	// Notification channel + encrypted secret + delivery persistence.
	channel, err := svc.CreateNotificationChannel(ctx, principal, app.NotificationChannelInput{
		Name: "pg-channel", Type: "webhook", Config: []byte(`{"url":"https://93.184.216.34/hook"}`), Secret: "pg-channel-secret", MinSeverity: "warning",
	})
	if err != nil {
		t.Fatal(err)
	}
	channelRow, err := st.Notifications().GetChannel(ctx, scope, channel.ID)
	if err != nil {
		t.Fatal(err)
	}
	channelAAD := app.SecretAAD(boot.TenantID, channel.ID, "notification_channel_secret")
	plain, err := svc.DecryptSecret(channelRow.SecretCiphertext, channelAAD)
	if err != nil || string(plain) != "pg-channel-secret" {
		t.Fatalf("PostgreSQL notification secret decrypt: %q %v", plain, err)
	}
	now := clock.Now().UTC()
	deliveryID := mustID(t)
	delivery := domain.NotificationDelivery{
		ID: deliveryID, TenantID: boot.TenantID, ChannelID: channel.ID, DedupeKey: "pg-dedupe",
		Status: "pending", NextAttemptAt: now, Payload: `{"test":true}`, CreatedAt: now, UpdatedAt: now,
	}
	if err := st.Notifications().CreateDelivery(ctx, scope, delivery); err != nil {
		t.Fatal(err)
	}
	delivery.Status = "delivered"
	delivery.Attempts = 1
	delivery.DeliveredAt = &now
	delivery.UpdatedAt = now
	if err := st.Notifications().UpdateDelivery(ctx, scope, delivery); err != nil {
		t.Fatal(err)
	}
	deliveries, err := st.Notifications().ListDeliveries(ctx, scope, &channel.ID, 10)
	if err != nil || len(deliveries) != 1 || deliveries[0].Status != "delivered" {
		t.Fatalf("PostgreSQL notification delivery persistence: %+v %v", deliveries, err)
	}

	// Certificate secret for rotation coverage.
	material, err := core.GenerateSelfSigned([]string{"pg-rotate.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := svc.ImportCertificate(ctx, principal, app.CertificateImportInput{
		Name: "pg-rotate-cert", CertPEM: material.CertPEM, KeyPEM: material.KeyPEM,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Audit retention + chain verification + direct delete block.
	mustAppend := func(action string, actor domain.AuditActorType, ts time.Time) domain.AuditEvent {
		ev, err := st.Audit().Append(ctx, domain.AuditAppend{
			TenantID: &boot.TenantID, ActorType: actor, Action: action, ResourceType: "pg-test",
			Outcome: domain.AuditSuccess, Metadata: `{}`, TS: ts,
		})
		if err != nil {
			t.Fatal(err)
		}
		return ev
	}
	oldGeneral := mustAppend("pg.general", domain.ActorSystem, now.AddDate(-2, 0, 0))
	oldSecurityKept := mustAppend("auth.login", domain.ActorAdmin, now.AddDate(0, 0, -400))
	oldSecurityPruned := mustAppend("auth.login", domain.ActorAdmin, now.AddDate(0, 0, -800))
	recent := mustAppend("pg.recent", domain.ActorSystem, now.Add(-time.Hour))
	if _, err := st.Retention().PruneAuditBefore(ctx, &scope, now.AddDate(0, 0, -365), now.AddDate(0, 0, -730), now); err != nil {
		t.Fatalf("PostgreSQL audit prune: %v", err)
	}
	events, err := st.Audit().List(ctx, &scope, 100)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[domain.ID]bool{}
	for _, ev := range events {
		seen[ev.ID] = true
	}
	if seen[oldGeneral.ID] || seen[oldSecurityPruned.ID] || !seen[oldSecurityKept.ID] || !seen[recent.ID] {
		t.Fatalf("PostgreSQL audit retention mismatch: seen=%v", seen)
	}
	if err := st.Audit().VerifyChain(ctx, &scope); err != nil {
		t.Fatalf("PostgreSQL audit chain verification after prune: %v", err)
	}
	if _, err := st.DB().ExecContext(ctx, `DELETE FROM audit_events WHERE tenant_id=$1 AND id=$2`, string(boot.TenantID), string(recent.ID)); err == nil {
		t.Fatal("PostgreSQL direct audit delete bypassed append-only guard")
	}

	// Usage retention + quota totals across raw/hourly prune.
	agent, err := svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "126.0.0-m13", "linux", "amd64", ops.Capabilities())
	if err != nil {
		t.Fatal(err)
	}
	inst, err := svc.CreateInstance(ctx, principal, app.CreateInstanceInput{
		Name: "pg-retention-node",
		Config: core.ConfigInput{
			Listen: "127.0.0.1:24443", TLS: core.TLSInput{SANs: []string{"localhost", "127.0.0.1"}},
			Auth: core.AuthInput{Type: "http"}, TrafficStatsPort: 29001,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	user, err := svc.CreateUser(ctx, principal, app.CreateUserInput{Username: "pgretentionuser", DisplayName: "PG Retention User"})
	if err != nil {
		t.Fatal(err)
	}
	insertUsage := func(seq int64, age time.Duration, tx, rx int64) {
		model := domain.TrafficUsageEvent{
			EventID: fmt.Sprintf("pg-retention-evt-%d", seq), AgentSequence: seq, InstanceID: inst.Instance.ID,
			ServerID: agent.ServerID, AgentID: agent.AgentID, UserID: user.User.ID, TxBytes: tx, RxBytes: rx, Source: "core.traffic",
			WindowStart: now.Add(-age), WindowEnd: now.Add(-age + time.Minute),
		}
		model.PayloadHash = domain.UsagePayloadHash(model)
		if _, err := st.Usage().InsertEvent(ctx, scope, model); err != nil {
			t.Fatalf("PostgreSQL insert usage %d: %v", seq, err)
		}
	}
	insertUsage(1, 100*24*time.Hour, 100, 200)
	insertUsage(2, 40*24*time.Hour, 10, 20)
	insertUsage(3, time.Hour, 1, 2)
	before, err := st.Accounting().UsageBytes(ctx, scope, user.User.ID, nil, nil)
	if err != nil || before != 333 {
		t.Fatalf("PostgreSQL usage before retention=%d err=%v", before, err)
	}
	raw, hourly, rollups, err := st.Retention().PruneUsageBefore(ctx, scope,
		now.AddDate(0, 0, -30), now.AddDate(0, 0, -90), now.AddDate(0, 0, -395), now)
	if err != nil {
		t.Fatalf("PostgreSQL usage prune: %v", err)
	}
	if raw != 2 || hourly != 1 || rollups != 0 {
		t.Fatalf("PostgreSQL usage prune counts raw=%d hourly=%d rollups=%d", raw, hourly, rollups)
	}
	after, err := st.Accounting().UsageBytes(ctx, scope, user.User.ID, nil, nil)
	if err != nil || after != before {
		t.Fatalf("PostgreSQL usage after retention=%d err=%v want %d", after, err, before)
	}
	recentStart := now.Add(-2 * time.Hour)
	recentEnd := now.Add(time.Hour)
	recentUsage, err := st.Accounting().UsageBytes(ctx, scope, user.User.ID, &recentStart, &recentEnd)
	if err != nil || recentUsage != 3 {
		t.Fatalf("PostgreSQL recent usage=%d err=%v want 3", recentUsage, err)
	}

	// Master-key rotation: dry-run, real forward, and reverse rollback.
	newMaster, err := crypto.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	dry, err := svc.RotateMasterKeyData(ctx, newMaster, true)
	if err != nil {
		t.Fatalf("PostgreSQL rotation dry-run: %v", err)
	}
	if dry.Total < 2 || dry.NotificationSecrets != 1 || dry.CertificateKeys != 1 {
		t.Fatalf("PostgreSQL dry-run counts: %+v", dry)
	}
	report, err := svc.RotateMasterKeyData(ctx, newMaster, false)
	if err != nil {
		t.Fatalf("PostgreSQL rotation: %v", err)
	}
	if report.Total < 2 {
		t.Fatalf("PostgreSQL rotation report: %+v", report)
	}
	rotatedChannel, err := st.Notifications().GetChannel(ctx, scope, channel.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := crypto.NewEnvelopeCipher(newMaster).Decrypt(rotatedChannel.SecretCiphertext, channelAAD); err != nil {
		t.Fatalf("PostgreSQL new master cannot decrypt channel: %v", err)
	}
	if _, err := svc.DecryptSecret(rotatedChannel.SecretCiphertext, channelAAD); err == nil {
		t.Fatal("PostgreSQL old master still decrypts channel after rotation")
	}
	certRow, err := st.Certificates().Get(ctx, scope, cert.ID)
	if err != nil {
		t.Fatal(err)
	}
	certAAD := []byte("h2mp:certificate:key:v1:" + string(boot.TenantID) + ":" + string(cert.ID))
	if _, err := crypto.NewEnvelopeCipher(newMaster).Decrypt(certRow.KeyCiphertext, certAAD); err != nil {
		t.Fatalf("PostgreSQL new master cannot decrypt certificate: %v", err)
	}
	// Reverse rotation (rollback of encrypted data to the old key) using a
	// service bound to the new master.
	rotatedSvc, err := app.New(app.Options{Store: st, Clock: clock, MasterKey: newMaster, Config: cfg, Version: "m13-pg-rotated"})
	if err != nil {
		t.Fatal(err)
	}
	rollback, err := rotatedSvc.RotateMasterKeyData(ctx, master, false)
	if err != nil {
		t.Fatalf("PostgreSQL reverse rotation: %v", err)
	}
	if rollback.Total < 2 {
		t.Fatalf("PostgreSQL reverse rotation report: %+v", rollback)
	}
	restoredChannel, err := st.Notifications().GetChannel(ctx, scope, channel.ID)
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := crypto.NewEnvelopeCipher(master).Decrypt(restoredChannel.SecretCiphertext, channelAAD); err != nil || string(plain) != "pg-channel-secret" {
		t.Fatalf("PostgreSQL old master cannot decrypt after rollback: %q %v", plain, err)
	}
	if _, err := crypto.NewEnvelopeCipher(newMaster).Decrypt(restoredChannel.SecretCiphertext, channelAAD); err == nil {
		t.Fatal("PostgreSQL new master still decrypts after rollback rotation")
	}
}

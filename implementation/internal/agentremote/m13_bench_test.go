package agentremote_test

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agent"
	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/agentremote"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/postgres"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

type m13BenchEnv struct {
	svc       *app.Service
	st        store.Store
	clock     *testutil.FixedClock
	principal *app.Principal
	ctx       context.Context
	serverID  domain.ID
	agentID   string
	client    *agent.RemoteHTTPClient
}

func m13RandomHex(b *testing.B, n int) string {
	b.Helper()
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		b.Fatal(err)
	}
	return hex.EncodeToString(buf)
}

func m13OpenBenchStore(b *testing.B, ctx context.Context, clock *testutil.FixedClock, dir string) store.Store {
	b.Helper()
	dsn := strings.TrimSpace(os.Getenv("H2MP_BENCH_POSTGRES_DSN"))
	if dsn == "" {
		st, err := sqlite.Open(ctx, filepath.Join(dir, "m13-bench.db"), store.Options{Clock: clock})
		if err != nil {
			b.Fatalf("open sqlite: %v", err)
		}
		b.Cleanup(func() { _ = st.Close() })
		if _, err := st.Migrate(ctx, 0); err != nil {
			b.Fatalf("migrate sqlite: %v", err)
		}
		return st
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		b.Fatalf("open postgres admin: %v", err)
	}
	b.Cleanup(func() { _ = admin.Close() })
	schema := "m13_bench_" + m13RandomHex(b, 6)
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		b.Fatalf("create schema: %v", err)
	}
	b.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	})
	parsed, err := url.Parse(dsn)
	if err != nil {
		b.Fatalf("parse postgres dsn: %v", err)
	}
	q := parsed.Query()
	q.Set("search_path", schema)
	parsed.RawQuery = q.Encode()
	st, err := postgres.Open(ctx, parsed.String(), store.Options{Clock: clock, IDs: domain.NewIDGenerator(clock)})
	if err != nil {
		b.Fatalf("open postgres: %v", err)
	}
	b.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(ctx, 0); err != nil {
		b.Fatalf("migrate postgres: %v", err)
	}
	return st
}

func newM13BenchEnv(b *testing.B) (*m13BenchEnv, string) {
	b.Helper()
	ctx := context.Background()
	clock := testutil.NewFixedClock(time.Now().UTC().Truncate(time.Second))
	dir := b.TempDir()
	st := m13OpenBenchStore(b, ctx, clock, dir)
	master, err := crypto.GenerateMasterKey()
	if err != nil {
		b.Fatal(err)
	}
	cfg := app.DefaultConfig()
	cfg.UpdateDir = filepath.Join(dir, "updates")
	cfg.BackupDir = filepath.Join(dir, "backups")
	cfg.RestoreDir = filepath.Join(dir, "restore")
	cfg.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	svc, err := app.New(app.Options{Store: st, Clock: clock, MasterKey: master, Config: cfg, Version: "m13-bench"})
	if err != nil {
		b.Fatal(err)
	}
	boot, err := svc.Bootstrap(ctx, app.BootstrapInput{})
	if err != nil {
		b.Fatal(err)
	}
	login, err := svc.Login(ctx, app.LoginInput{Username: boot.AdminUsername, Password: boot.OneTimePassword, ClientIP: "127.0.0.1", UserAgent: "m13-bench"})
	if err != nil {
		b.Fatal(err)
	}
	principal, err := svc.AuthenticateSession(ctx, login.SessionToken)
	if err != nil {
		b.Fatal(err)
	}
	changed, err := svc.ChangePassword(ctx, principal, boot.OneTimePassword, "M13-Bench-Passphrase-2026!")
	if err != nil {
		b.Fatal(err)
	}
	principal, err = svc.AuthenticateSession(ctx, changed.SessionToken)
	if err != nil {
		b.Fatal(err)
	}
	ca, err := agentremote.LoadOrCreateCA(filepath.Join(dir, "agent-ca"))
	if err != nil {
		b.Fatal(err)
	}
	gw, err := agentremote.NewGateway(agentremote.Config{
		Store: st, Engine: svc.Ops(), Clock: clock, CA: ca, HashToken: svc.HashEnrollmentToken,
		DesiredState: svc, AccountingTargets: svc, Usage: svc, AuthdState: svc,
		BackupKeys: svc, UpdateArtifacts: svc,
		CertificateTTL: 24 * time.Hour, RotationOverlap: time.Hour, HeartbeatInterval: 15,
	})
	if err != nil {
		b.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(gw)
	srv.TLS = &tls.Config{ClientAuth: tls.RequestClientCert, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	b.Cleanup(srv.Close)
	if srv.Certificate() == nil {
		b.Fatal("httptest TLS certificate missing")
	}
	view, err := svc.CreateRemoteServer(ctx, principal, app.CreateRemoteServerInput{Name: "m13-bench-node"})
	if err != nil {
		b.Fatal(err)
	}
	serverID := domain.ID(view.ServerID)
	tok, err := svc.CreateEnrollmentToken(ctx, principal, serverID, time.Hour)
	if err != nil {
		b.Fatal(err)
	}
	cfgDir := filepath.Join(dir, "agent-config")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		b.Fatal(err)
	}
	caPath := filepath.Join(cfgDir, "cp-ca.pem")
	// Use the gateway's own TLS server certificate as the trust CA.
	caBundle := certificatePEM(srv)
	if err := os.WriteFile(caPath, caBundle, 0o600); err != nil {
		b.Fatal(err)
	}
	tokenPath := filepath.Join(cfgDir, "enroll.token")
	if err := os.WriteFile(tokenPath, []byte(tok.Token), 0o600); err != nil {
		b.Fatal(err)
	}
	agentCfg := agent.Config{
		Mode: "remote", ControlPlaneURL: srv.URL,
		TLSCAFile: caPath, TLSCertFile: filepath.Join(cfgDir, "agent.crt"), TLSKeyFile: filepath.Join(cfgDir, "agent.key"),
		EnrollmentTokenFile: tokenPath, HelperSocket: filepath.Join(cfgDir, "helper.sock"), StateDir: filepath.Join(cfgDir, "state"),
		RequestTimeoutSeconds: 5, HelperTimeoutSeconds: 5, HeartbeatIntervalSeconds: 15,
		PollWaitSeconds: 0, MaxBackoffSeconds: 10, LogLevel: "info",
	}
	if err := agentCfg.Validate(); err != nil {
		b.Fatalf("agent config invalid: %v", err)
	}
	if _, err := agent.EnrollRemote(ctx, agentCfg); err != nil {
		b.Fatalf("enroll: %v", err)
	}
	client, err := agent.NewRemoteHTTPClient(agentCfg, 5*time.Second, clock, nil)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = client.Close() })
	hb, err := client.Heartbeat(ctx, "", agentproto.HeartbeatRequest{
		Sequence: 1, AgentVersion: "m13-bench", ProtocolVersion: agentproto.ProtocolVersion, Capabilities: ops.Capabilities(),
	})
	if err != nil {
		b.Fatalf("initial heartbeat: %v", err)
	}
	dialect := "sqlite"
	if st.Dialect() == "postgres" {
		dialect = "postgres"
	}
	return &m13BenchEnv{svc: svc, st: st, clock: clock, principal: principal, ctx: ctx, serverID: serverID, agentID: hb.AgentID, client: client}, dialect
}

func certificatePEM(srv *httptest.Server) []byte {
	cert := srv.Certificate()
	if cert == nil {
		return nil
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
}

func BenchmarkM13AgentHeartbeat(b *testing.B) {
	e, dialect := newM13BenchEnv(b)
	seq := int64(2)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		seq++
		if _, err := e.client.Heartbeat(e.ctx, e.agentID, agentproto.HeartbeatRequest{
			Sequence: seq, AgentVersion: "m13-bench", ProtocolVersion: agentproto.ProtocolVersion, Capabilities: ops.Capabilities(),
		}); err != nil {
			b.Fatalf("heartbeat: %v", err)
		}
	}
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "heartbeats/s")
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/1e6, "ms/op")
	_ = dialect
}

func BenchmarkM13AgentPollShort(b *testing.B) {
	e, dialect := newM13BenchEnv(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.client.Poll(e.ctx, e.agentID, agentproto.PollRequest{WaitSeconds: 0, MaxItems: 4}); err != nil {
			b.Fatalf("poll: %v", err)
		}
	}
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "polls/s")
	_ = dialect
}

func BenchmarkM13AgentUsageUpload(b *testing.B) {
	e, dialect := newM13BenchEnv(b)
	inst, err := e.svc.CreateInstance(e.ctx, e.principal, app.CreateInstanceInput{
		Name: "bench-edge", ServerID: stringPtr(string(e.serverID)),
		Config: core.ConfigInput{Listen: "127.0.0.1:24443", TrafficStatsPort: 29001, Auth: core.AuthInput{Type: "password", Password: "0123456789abcdef0123456789abcdef"}},
	})
	if err != nil {
		b.Fatal(err)
	}
	userRes, err := e.svc.CreateUser(e.ctx, e.principal, app.CreateUserInput{Username: "benchuser", DisplayName: "Bench User"})
	if err != nil {
		b.Fatal(err)
	}
	now := time.Now().UTC()
	seq := int64(10)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		seq++
		eventID := fmt.Sprintf("m13-bench-evt-%d", seq)
		model := domain.TrafficUsageEvent{
			EventID: eventID, AgentSequence: seq, InstanceID: inst.Instance.ID, UserID: userRes.User.ID,
			TxBytes: 100, RxBytes: 50, Source: "core.traffic",
			WindowStart: now.Add(-5 * time.Second), WindowEnd: now,
		}
		ev := agentproto.UsageEvent{
			EventID: eventID, AgentSequence: seq, InstanceID: string(inst.Instance.ID), UserID: string(userRes.User.ID),
			TxBytes: 100, RxBytes: 50, WindowStart: model.WindowStart, WindowEnd: model.WindowEnd,
			Source: model.Source, PayloadHash: domain.UsagePayloadHash(model),
		}
		up, err := e.client.UploadUsage(e.ctx, e.agentID, agentproto.UsageUploadRequest{Events: []agentproto.UsageEvent{ev}})
		if err != nil {
			b.Fatalf("usage upload: %v", err)
		}
		if len(up.Results) != 1 || up.Results[0].Outcome != "applied" {
			raw, _ := json.Marshal(up)
			b.Fatalf("usage result unexpected: %s", raw)
		}
	}
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "events/s")
	_ = dialect
}

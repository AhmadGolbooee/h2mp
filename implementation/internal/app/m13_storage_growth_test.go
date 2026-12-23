package app_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

type m13StorageEnv struct {
	svc       *app.Service
	st        store.Store
	clock     *testutil.FixedClock
	principal *app.Principal
	scope     domain.TenantScope
	ctx       context.Context
	pgAdmin   *postgres.Store
	pgSchema  string
	sqliteDB  *sqlite.Store
}

func m13StorageSize(t *testing.T, e *m13StorageEnv) int64 {
	t.Helper()
	if e.sqliteDB != nil {
		var pages, pageSize int64
		if err := e.sqliteDB.DB().QueryRowContext(e.ctx, "PRAGMA page_count").Scan(&pages); err != nil {
			t.Fatal(err)
		}
		if err := e.sqliteDB.DB().QueryRowContext(e.ctx, "PRAGMA page_size").Scan(&pageSize); err != nil {
			t.Fatal(err)
		}
		return pages * pageSize
	}
	var size int64
	if err := e.pgAdmin.DB().QueryRowContext(e.ctx, "SELECT pg_database_size(current_database())").Scan(&size); err != nil {
		t.Fatal(err)
	}
	return size
}

func newM13StorageEnv(t *testing.T) *m13StorageEnv {
	t.Helper()
	ctx := context.Background()
	clock := testutil.NewFixedClock(time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC))
	dir := t.TempDir()
	var st store.Store
	var sqliteDB *sqlite.Store
	var pgAdmin *postgres.Store
	var pgSchema string
	dsn := strings.TrimSpace(os.Getenv("H2MP_M13_STORAGE_POSTGRES_DSN"))
	if dsn == "" {
		var err error
		sqliteDB, err = sqlite.Open(ctx, filepath.Join(dir, "growth.db"), store.Options{Clock: clock})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = sqliteDB.Close() })
		st = sqliteDB
	} else {
		admin, err := postgres.Open(ctx, dsn, store.Options{Clock: clock, IDs: domain.NewIDGenerator(clock)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = admin.Close() })
		buf := make([]byte, 6)
		if _, err := rand.Read(buf); err != nil {
			t.Fatal(err)
		}
		pgSchema = "m13_growth_" + hex.EncodeToString(buf)
		if _, err := admin.DB().ExecContext(ctx, "CREATE SCHEMA "+pgSchema); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = admin.DB().ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+pgSchema+" CASCADE")
		})
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		pgStore, err := postgres.Open(ctx, dsn+sep+"search_path="+pgSchema, store.Options{Clock: clock, IDs: domain.NewIDGenerator(clock)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = pgStore.Close() })
		st = pgStore
		pgAdmin = admin
	}
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatal(err)
	}
	master, err := crypto.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	cfg := app.DefaultConfig()
	cfg.PasswordParams = crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
	cfg.BackupDir = filepath.Join(dir, "backups")
	cfg.RestoreDir = filepath.Join(dir, "restore")
	svc, err := app.New(app.Options{Store: st, Clock: clock, MasterKey: master, Config: cfg, Version: "m13-storage"})
	if err != nil {
		t.Fatal(err)
	}
	boot, err := svc.Bootstrap(ctx, app.BootstrapInput{})
	if err != nil {
		t.Fatal(err)
	}
	login, err := svc.Login(ctx, app.LoginInput{Username: boot.AdminUsername, Password: boot.OneTimePassword, ClientIP: "127.0.0.1", UserAgent: "m13-storage"})
	if err != nil {
		t.Fatal(err)
	}
	principal, err := svc.AuthenticateSession(ctx, login.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := svc.ChangePassword(ctx, principal, boot.OneTimePassword, "M13-Storage-Pass-2026!")
	if err != nil {
		t.Fatal(err)
	}
	principal, err = svc.AuthenticateSession(ctx, changed.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := domain.NewTenantScope(boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	return &m13StorageEnv{svc: svc, st: st, clock: clock, principal: principal, scope: scope, ctx: ctx, pgAdmin: pgAdmin, pgSchema: pgSchema, sqliteDB: sqliteDB}
}

func TestM13StorageGrowthAndRetention(t *testing.T) {
	reportPath := os.Getenv("H2MP_M13_STORAGE_REPORT")
	if strings.TrimSpace(reportPath) == "" {
		t.Skip("H2MP_M13_STORAGE_REPORT not set")
	}
	e := newM13StorageEnv(t)
	dialect := "sqlite"
	if e.sqliteDB == nil {
		dialect = "postgres"
	}
	baseSize := m13StorageSize(t, e)
	now := e.clock.Now().UTC()

	// Metrics growth (bounded rows per sample: ~15 metrics; 2000 rows here).
	metrics := make([]domain.MonitoringMetric, 0, 2000)
	for i := 0; i < 2000; i++ {
		id, err := domain.NewID()
		if err != nil {
			t.Fatal(err)
		}
		metrics = append(metrics, domain.MonitoringMetric{
			ID: id, TenantID: &e.scope.TenantID, MetricName: "m13_bench_metric", Labels: "{}",
			TS: now.Add(-time.Duration(i) * time.Second), Value: float64(i), Granularity: "raw", CreatedAt: now,
		})
	}
	if err := e.st.Monitoring().InsertMetrics(e.ctx, e.scope, metrics); err != nil {
		t.Fatalf("insert metrics: %v", err)
	}
	afterMetrics := m13StorageSize(t, e)

	// Audit growth (hash-chained append-only events; 300 rows).
	auditIDs := make([]domain.ID, 0, 300)
	for i := 0; i < 300; i++ {
		ev, err := e.st.Audit().Append(e.ctx, domain.AuditAppend{
			TenantID: &e.scope.TenantID, ActorType: domain.ActorSystem,
			Action: "bench.metric", ResourceType: "benchmark", Outcome: domain.AuditSuccess, Metadata: `{"n":1}`,
		})
		if err != nil {
			t.Fatalf("append audit %d: %v", i, err)
		}
		auditIDs = append(auditIDs, ev.ID)
	}
	afterAudit := m13StorageSize(t, e)

	// Usage event growth (500 events through the real ingest path).
	agent, err := e.svc.Ops().EnsureLocalAgent(e.ctx, "default", "local", agentproto.ProtocolVersion, "126.0.0-m13", "linux", "amd64", ops.Capabilities())
	if err != nil {
		t.Fatal(err)
	}
	instView, err := e.svc.CreateInstance(e.ctx, e.principal, app.CreateInstanceInput{
		Name: "growth-node",
		Config: core.ConfigInput{
			Listen: "127.0.0.1:24443", TLS: core.TLSInput{SANs: []string{"localhost", "127.0.0.1"}},
			Auth: core.AuthInput{Type: "http"}, TrafficStatsPort: 29001,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	userRes, err := e.svc.CreateUser(e.ctx, e.principal, app.CreateUserInput{Username: "growthuser", DisplayName: "Growth User"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 500; i++ {
		model := domain.TrafficUsageEvent{
			EventID: fmt.Sprintf("growth-evt-%06d", i), AgentSequence: int64(i), InstanceID: instView.Instance.ID,
			ServerID: agent.ServerID, AgentID: agent.AgentID, UserID: userRes.User.ID, TxBytes: 100, RxBytes: 200, Source: "core.traffic",
			WindowStart: now.Add(time.Duration(i) * time.Second), WindowEnd: now.Add(time.Duration(i+1) * time.Second),
		}
		model.PayloadHash = domain.UsagePayloadHash(model)
		_, err := e.st.Usage().InsertEvent(e.ctx, e.scope, model)
		if err != nil {
			t.Fatalf("insert usage %d: %v", i, err)
		}
	}
	afterUsage := m13StorageSize(t, e)

	// Retention boundary: delete metrics older than 10 minutes (the seeded rows
	// are 0..1999 seconds old; keep 600 rows).
	removedMetrics, err := e.st.Monitoring().DeleteMetricsBefore(e.ctx, e.scope, now.Add(-600*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	afterRetention := m13StorageSize(t, e)

	report := map[string]any{
		"dialect":                   dialect,
		"base_bytes":                baseSize,
		"metrics_rows":              len(metrics),
		"metrics_bytes_delta":       afterMetrics - baseSize,
		"metrics_bytes_per_row":     float64(afterMetrics-baseSize) / float64(len(metrics)),
		"audit_rows":                len(auditIDs),
		"audit_bytes_delta":         afterAudit - afterMetrics,
		"audit_bytes_per_row":       float64(afterAudit-afterMetrics) / float64(len(auditIDs)),
		"usage_rows":                500,
		"usage_bytes_delta":         afterUsage - afterAudit,
		"usage_bytes_per_row":       float64(afterUsage-afterAudit) / 500.0,
		"retention_removed_metrics": removedMetrics,
		"retention_bytes_delta":     afterRetention - afterUsage,
		"total_bytes":               afterRetention,
		"notes":                     "Metrics rows are deleted by retention; audit and raw usage rows are retained (documented M13 storage limitation). SQLite may reuse freed pages without shrinking the file; PostgreSQL pg_database_size may require VACUUM to shrink.",
	}
	raw, _ := json.MarshalIndent(report, "", "  ")
	if err := os.WriteFile(reportPath, append(raw, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("M13 storage report: %s", string(raw))
}

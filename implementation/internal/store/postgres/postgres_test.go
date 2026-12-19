package postgres_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/migrations"
	"h2mp.local/h2mp/internal/store/postgres"
	"h2mp.local/h2mp/internal/store/storetest"
	"h2mp.local/h2mp/internal/testutil"
)

func fixedNow() time.Time { return time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC) }

func adminDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("H2MP_TEST_POSTGRES_DSN")
	if strings.TrimSpace(dsn) == "" {
		t.Skip("H2MP_TEST_POSTGRES_DSN not set; PostgreSQL integration tests require a running server")
	}
	return dsn
}

func randomHex(t *testing.T, n int) string {
	t.Helper()
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(buf)
}

func createSchema(t *testing.T) (string, string) {
	t.Helper()
	base := adminDSN(t)
	admin, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	ctx := context.Background()
	schema := "m1_test_" + randomHex(t, 6)
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	})
	parsed, err := url.Parse(base)
	if err != nil {
		t.Fatalf("parse postgres dsn: %v", err)
	}
	q := parsed.Query()
	q.Set("search_path", schema)
	parsed.RawQuery = q.Encode()
	return schema, parsed.String()
}

func rebind(query string) string {
	var b strings.Builder
	idx := 1
	for _, r := range query {
		if r == '?' {
			b.WriteString(fmt.Sprintf("$%d", idx))
			idx++
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func newPostgresEnv(t *testing.T) *storetest.Env {
	t.Helper()
	ctx := context.Background()
	_, dsn := createSchema(t)
	clock := testutil.NewFixedClock(fixedNow())
	st, err := postgres.Open(ctx, dsn, store.Options{Clock: clock, IDs: domain.NewIDGenerator(clock)})
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	version, err := st.Migrate(ctx, 0)
	if err != nil {
		t.Fatalf("migrate postgres: %v", err)
	}
	if version != 4 {
		t.Fatalf("migrated version=%d, want 4", version)
	}
	exec := func(t *testing.T, query string, args ...any) error {
		t.Helper()
		_, err := st.DB().ExecContext(ctx, rebind(query), args...)
		return err
	}
	env := &storetest.Env{
		Store:   st,
		DB:      st.DB(),
		Advance: clock.Advance,
		Exec:    exec,
	}
	env.SeedReference = func(t *testing.T, tenantID domain.ID) storetest.ReferenceIDs {
		t.Helper()
		now := clock.Now()
		refs := storetest.ReferenceIDs{
			TenantID:      tenantID,
			ServerID:      mustNewID(t),
			AgentID:       mustNewID(t),
			CoreVersionID: mustNewID(t),
			InstanceID:    mustNewID(t),
			ProfileID:     mustNewID(t),
			UserID:        mustNewID(t),
		}
		mustExec := func(query string, args ...any) {
			t.Helper()
			if err := exec(t, query, args...); err != nil {
				t.Fatalf("seed postgres reference: %v\nquery: %s", err, query)
			}
		}
		mustExec(`INSERT INTO hysteria_core_versions (id, version, channel, os, arch, artifact_url, sha256, signature, released_at, status, created_at) VALUES (?, ?, 'stable', 'linux', 'amd64', 'https://example.invalid/core', ?, 'sig', ?, 'available', ?)`,
			string(refs.CoreVersionID), "2.14.1-"+string(refs.CoreVersionID), strings.Repeat("a", 64), now, now)
		mustExec(`INSERT INTO servers (id, tenant_id, name, kind, status, created_at, updated_at, version) VALUES (?, ?, ?, 'local', 'pending', ?, ?, 1)`,
			string(refs.ServerID), string(tenantID), "server-"+string(refs.ServerID), now, now)
		mustExec(`INSERT INTO server_agents (id, tenant_id, server_id, status, protocol_version, agent_version, created_at, updated_at) VALUES (?, ?, ?, 'online', '1.0', '0.0.1', ?, ?)`,
			string(refs.AgentID), string(tenantID), string(refs.ServerID), now, now)
		instName := "inst-" + string(refs.InstanceID)[:8]
		mustExec(`INSERT INTO hysteria_instances (id, tenant_id, server_id, name, core_version_id, status, auth_mode, unit_name, created_at, updated_at, version) VALUES (?, ?, ?, ?, ?, 'stopped', 'http', ?, ?, ?, 1)`,
			string(refs.InstanceID), string(tenantID), string(refs.ServerID), instName, string(refs.CoreVersionID), "h2mp-instance@"+instName+".service", now, now)
		mustExec(`INSERT INTO access_profiles (id, tenant_id, name, created_at, updated_at, version) VALUES (?, ?, ?, ?, ?, 1)`,
			string(refs.ProfileID), string(tenantID), "profile-"+string(refs.ProfileID), now, now)
		mustExec(`INSERT INTO users (id, tenant_id, username, status, access_profile_id, created_at, updated_at, version) VALUES (?, ?, ?, 'active', ?, ?, ?, 1)`,
			string(refs.UserID), string(tenantID), "user-"+string(refs.UserID)[:8], string(refs.ProfileID), now, now)
		return refs
	}
	env.ForgeAuditEvent = func(t *testing.T, tenantID domain.ID, id domain.ID, ts time.Time) error {
		t.Helper()
		return exec(t, `INSERT INTO audit_events (id, tenant_id, ts, actor_type, action, resource_type, outcome, metadata, prev_hash, event_hash) VALUES (?, ?, ?, 'system', 'forged', 'x', 'success', '{}'::jsonb, ?, ?)`,
			string(id), string(tenantID), ts.UTC(), "bad-prev", strings.Repeat("0", 64))
	}
	return env
}

func mustNewID(t *testing.T) domain.ID {
	t.Helper()
	id, err := domain.NewID()
	if err != nil {
		t.Fatalf("new id: %v", err)
	}
	return id
}

func TestPostgresContractSuite(t *testing.T) {
	storetest.Run(t, func(t *testing.T) *storetest.Env { return newPostgresEnv(t) })
}

func TestPostgresMigrationLifecycle(t *testing.T) {
	ctx := context.Background()
	t.Run("fresh-upgrade-rerun", func(t *testing.T) {
		_, dsn := createSchema(t)
		st, err := postgres.Open(ctx, dsn, store.Options{Clock: testutil.NewFixedClock(fixedNow())})
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		v, err := st.SchemaVersion(ctx)
		if err != nil || v != 0 {
			t.Fatalf("initial schema version=%d err=%v, want 0", v, err)
		}
		v, err = st.Migrate(ctx, 1)
		if err != nil || v != 1 {
			t.Fatalf("migrate target 1: v=%d err=%v", v, err)
		}
		var tableName string
		if err := st.DB().QueryRowContext(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = 'tenants'`).Scan(&tableName); err != nil {
			t.Fatalf("tenants table missing after v1: %v", err)
		}
		v, err = st.Migrate(ctx, 0)
		if err != nil || v != 4 {
			t.Fatalf("upgrade latest: v=%d err=%v", v, err)
		}
		v, err = st.Migrate(ctx, 0)
		if err != nil || v != 4 {
			t.Fatalf("rerun: v=%d err=%v", v, err)
		}
		var tableCount int
		if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name IN ('operation_tasks','traffic_usage_events','audit_events','certificates')`).Scan(&tableCount); err != nil {
			t.Fatal(err)
		}
		if tableCount != 4 {
			t.Fatalf("expected 4 core tables, got %d", tableCount)
		}
	})
	t.Run("checksum-tamper", func(t *testing.T) {
		_, dsn := createSchema(t)
		st, err := postgres.Open(ctx, dsn, store.Options{})
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		if _, err := st.Migrate(ctx, 0); err != nil {
			t.Fatal(err)
		}
		if _, err := st.DB().ExecContext(ctx, `UPDATE schema_migrations SET checksum = $1 WHERE version = 1`, strings.Repeat("b", 64)); err != nil {
			t.Fatal(err)
		}
		_, err = st.Migrate(ctx, 0)
		if !domain.IsCode(err, domain.ProblemChecksumMismatch) {
			t.Fatalf("checksum tamper: got %v, want checksum_mismatch", err)
		}
	})
	t.Run("newer-schema", func(t *testing.T) {
		_, dsn := createSchema(t)
		st, err := postgres.Open(ctx, dsn, store.Options{})
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		if _, err := st.Migrate(ctx, 0); err != nil {
			t.Fatal(err)
		}
		if _, err := st.DB().ExecContext(ctx, `INSERT INTO schema_migrations(version, name, checksum, applied_at) VALUES (999, 'future', 'abc', now())`); err != nil {
			t.Fatal(err)
		}
		_, err = st.Migrate(ctx, 0)
		if !domain.IsCode(err, domain.ProblemSchemaNewer) {
			t.Fatalf("newer schema: got %v, want schema_newer", err)
		}
	})
	t.Run("failed-migration-rollback", func(t *testing.T) {
		_, dsn := createSchema(t)
		db, err := sql.Open("pgx", dsn)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		okSQL := "CREATE TABLE mig_ok (id TEXT PRIMARY KEY);"
		badSQL := "CREATE TABLE mig_bad_step (id TEXT PRIMARY KEY);\n-- h2mp:statement\nTHIS IS NOT VALID SQL;"
		list := []migrations.Migration{
			{Version: 1, Name: "ok", Filename: "0001_ok.sql", SQL: okSQL, Checksum: migrations.Checksum([]byte(okSQL))},
			{Version: 2, Name: "bad", Filename: "0002_bad.sql", SQL: badSQL, Checksum: migrations.Checksum([]byte(badSQL))},
		}
		v, err := migrations.ApplyMigrations(ctx, db, migrations.DialectPostgres, list, 0, nil)
		if !domain.IsCode(err, domain.ProblemMigrationFailed) {
			t.Fatalf("failed migration error=%v, want migration_failed", err)
		}
		if v != 1 {
			t.Fatalf("version after failed migration=%d, want 1", v)
		}
		var badTable int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = 'mig_bad_step'`).Scan(&badTable); err != nil {
			t.Fatal(err)
		}
		if badTable != 0 {
			t.Fatal("failed migration left partial table behind")
		}
		ledgerVersion, err := migrations.CurrentVersion(ctx, db, migrations.DialectPostgres)
		if err != nil || ledgerVersion != 1 {
			t.Fatalf("ledger version=%d err=%v, want 1", ledgerVersion, err)
		}
	})
}

func TestPostgresLockContention(t *testing.T) {
	ctx := context.Background()
	env := newPostgresEnv(t)
	st := env.Store
	now := fixedNow()
	tenant := domain.Tenant{ID: mustNewID(t), Slug: "pg-lock", Name: "Lock", Status: domain.TenantActive, Settings: "{}", CreatedAt: now, UpdatedAt: now}
	if err := st.Tenants().Create(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	holder, err := env.DB.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	tx, err := holder.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var lockedID string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM tenants WHERE id = $1 FOR UPDATE`, string(tenant.ID)).Scan(&lockedID); err != nil {
		t.Fatal(err)
	}
	// Lock timeout path.
	contender, err := env.DB.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer contender.Close()
	if _, err := contender.ExecContext(ctx, `SET lock_timeout = '150ms'`); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = contender.ExecContext(ctx, `UPDATE tenants SET name = $1 WHERE id = $2`, "blocked", string(tenant.ID))
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "lock timeout") {
		t.Fatalf("lock timeout error=%v, want lock timeout", err)
	}
	if elapsed < 50*time.Millisecond {
		t.Logf("lock timeout returned quickly: %v", elapsed)
	}
	// Blocking writer waits until release.
	if _, err := contender.ExecContext(ctx, `SET lock_timeout = '5s'`); err != nil {
		t.Fatal(err)
	}
	waitDone := make(chan error, 1)
	go func() {
		_, err := contender.ExecContext(ctx, `UPDATE tenants SET name = $1 WHERE id = $2`, "waited", string(tenant.ID))
		waitDone <- err
	}()
	time.Sleep(400 * time.Millisecond)
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-waitDone:
		if err != nil {
			t.Fatalf("blocking writer after release: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("blocking writer did not complete after lock release")
	}
	got, err := st.Tenants().Get(ctx, tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "waited" {
		t.Fatalf("tenant name=%q, want waited", got.Name)
	}
}

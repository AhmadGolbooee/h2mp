package sqlite_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/migrations"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/store/storetest"
	"h2mp.local/h2mp/internal/testutil"
)

func fixedNow() time.Time { return time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC) }

func newSQLiteEnv(t *testing.T) *storetest.Env {
	t.Helper()
	ctx := context.Background()
	clock := testutil.NewFixedClock(fixedNow())
	dbPath := filepath.Join(t.TempDir(), "state", "h2mp.db")
	st, err := sqlite.Open(ctx, dbPath, store.Options{Clock: clock, IDs: domain.NewIDGenerator(clock)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	version, err := st.Migrate(ctx, 0)
	if err != nil {
		t.Fatalf("migrate sqlite: %v", err)
	}
	if version != 12 {
		t.Fatalf("migrated version=%d, want 12", version)
	}
	exec := func(t *testing.T, query string, args ...any) error {
		t.Helper()
		_, err := st.DB().ExecContext(ctx, query, args...)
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
		now := domain.FormatTimestamp(clock.Now())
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
				t.Fatalf("seed sqlite reference: %v\nquery: %s", err, query)
			}
		}
		mustExec(`INSERT INTO hysteria_core_versions (id, version, channel, os, arch, artifact_url, sha256, signature, manifest, released_at, status, created_at) VALUES (?, ?, 'stable', 'linux', 'amd64', 'https://example.invalid/core', ?, 'sig', '{}', ?, 'available', ?)`,
			string(refs.CoreVersionID), "2.14.1-"+string(refs.CoreVersionID), strings.Repeat("a", 64), now, now)
		mustExec(`INSERT INTO servers (id, tenant_id, name, kind, status, created_at, updated_at, version) VALUES (?, ?, ?, 'local', 'pending', ?, ?, 1)`,
			string(refs.ServerID), string(tenantID), "server-"+string(refs.ServerID), now, now)
		mustExec(`INSERT INTO server_agents (id, tenant_id, server_id, status, protocol_version, agent_version, created_at, updated_at) VALUES (?, ?, ?, 'online', '1.0', '0.0.1', ?, ?)`,
			string(refs.AgentID), string(tenantID), string(refs.ServerID), now, now)
		mustExec(`INSERT INTO hysteria_instances (id, tenant_id, server_id, name, core_version_id, status, auth_mode, unit_name, created_at, updated_at, version) VALUES (?, ?, ?, ?, ?, 'stopped', 'http', ?, ?, ?, 1)`,
			string(refs.InstanceID), string(tenantID), string(refs.ServerID), "inst-"+string(refs.InstanceID)[:8], string(refs.CoreVersionID), "h2mp-instance@inst-"+string(refs.InstanceID)[:8]+".service", now, now)
		mustExec(`INSERT INTO access_profiles (id, tenant_id, name, created_at, updated_at, version) VALUES (?, ?, ?, ?, ?, 1)`,
			string(refs.ProfileID), string(tenantID), "profile-"+string(refs.ProfileID), now, now)
		mustExec(`INSERT INTO users (id, tenant_id, username, status, access_profile_id, created_at, updated_at, version) VALUES (?, ?, ?, 'active', ?, ?, ?, 1)`,
			string(refs.UserID), string(tenantID), "user-"+string(refs.UserID)[:8], string(refs.ProfileID), now, now)
		return refs
	}
	env.ForgeAuditEvent = func(t *testing.T, tenantID domain.ID, id domain.ID, ts time.Time) error {
		t.Helper()
		return exec(t, `INSERT INTO audit_events (id, tenant_id, ts, actor_type, action, resource_type, outcome, metadata, prev_hash, event_hash) VALUES (?, ?, ?, 'system', 'forged', 'x', 'success', '{}', ?, ?)`,
			string(id), string(tenantID), domain.FormatTimestamp(ts), "bad-prev", strings.Repeat("0", 64))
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

func TestSQLiteContractSuite(t *testing.T) {
	storetest.Run(t, func(t *testing.T) *storetest.Env { return newSQLiteEnv(t) })
}

func TestSQLitePRAGMAsAndPermissions(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "state", "h2mp.db")
	st, err := sqlite.Open(ctx, dbPath, store.Options{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	pragmas, err := st.ReadPRAGMAs(ctx)
	if err != nil {
		t.Fatalf("read pragmas: %v", err)
	}
	if !strings.EqualFold(pragmas.JournalMode, "wal") {
		t.Fatalf("journal_mode=%q, want wal", pragmas.JournalMode)
	}
	if pragmas.Synchronous != 2 {
		t.Fatalf("synchronous=%d, want 2 (FULL)", pragmas.Synchronous)
	}
	if pragmas.ForeignKeys != 1 {
		t.Fatalf("foreign_keys=%d, want 1", pragmas.ForeignKeys)
	}
	if pragmas.BusyTimeout < 1000 {
		t.Fatalf("busy_timeout=%d, want configured timeout", pragmas.BusyTimeout)
	}
	info, err := os.Stat(dbPath)
	if err != nil {
		t.Fatalf("stat db: %v", err)
	}
	if runtime.GOOS == "windows" {
		t.Log("POSIX mode enforcement is not available on Windows; Linux mode test runs separately")
		return
	}
	dirInfo, err := os.Stat(filepath.Dir(dbPath))
	if err != nil {
		t.Fatalf("stat db dir: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("db mode=%o, want 600", info.Mode().Perm())
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("db dir mode=%o, want 900", dirInfo.Mode().Perm())
	}
}

func TestSQLiteMigrationLifecycle(t *testing.T) {
	ctx := context.Background()
	t.Run("fresh-upgrade-rerun", func(t *testing.T) {
		st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "fresh", "db.sqlite"), store.Options{Clock: testutil.NewFixedClock(fixedNow())})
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
		if err := st.DB().QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name='tenants'`).Scan(&tableName); err != nil {
			t.Fatalf("tenants table missing after v1: %v", err)
		}
		v, err = st.Migrate(ctx, 0)
		if err != nil || v != 12 {
			t.Fatalf("upgrade to latest: v=%d err=%v", v, err)
		}
		v, err = st.Migrate(ctx, 0)
		if err != nil || v != 12 {
			t.Fatalf("rerun no-op: v=%d err=%v", v, err)
		}
		var tableCount int
		if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('operation_tasks','traffic_usage_events','audit_events','certificates')`).Scan(&tableCount); err != nil {
			t.Fatal(err)
		}
		if tableCount != 4 {
			t.Fatalf("expected core tables after latest migration, found %d", tableCount)
		}
	})
	t.Run("checksum-tamper", func(t *testing.T) {
		st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "checksum", "db.sqlite"), store.Options{})
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		if _, err := st.Migrate(ctx, 0); err != nil {
			t.Fatal(err)
		}
		if _, err := st.DB().ExecContext(ctx, `UPDATE schema_migrations SET checksum = ? WHERE version = 1`, strings.Repeat("b", 64)); err != nil {
			t.Fatal(err)
		}
		_, err = st.Migrate(ctx, 0)
		if !domain.IsCode(err, domain.ProblemChecksumMismatch) {
			t.Fatalf("checksum tamper: got %v, want checksum_mismatch", err)
		}
	})
	t.Run("newer-schema", func(t *testing.T) {
		st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "newer", "db.sqlite"), store.Options{})
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		if _, err := st.Migrate(ctx, 0); err != nil {
			t.Fatal(err)
		}
		if _, err := st.DB().ExecContext(ctx, `INSERT INTO schema_migrations(version, name, checksum, applied_at) VALUES (999, 'future', 'abc', '2026-12-20T00:00:00.000000000Z')`); err != nil {
			t.Fatal(err)
		}
		_, err = st.Migrate(ctx, 0)
		if !domain.IsCode(err, domain.ProblemSchemaNewer) {
			t.Fatalf("newer schema: got %v, want schema_newer", err)
		}
	})
	t.Run("failed-migration-rollback", func(t *testing.T) {
		st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "failure", "db.sqlite"), store.Options{})
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		okSQL := "CREATE TABLE mig_ok (id TEXT PRIMARY KEY);"
		badSQL := "CREATE TABLE mig_bad_step (id TEXT PRIMARY KEY);\n-- h2mp:statement\nTHIS IS NOT VALID SQL;"
		list := []migrations.Migration{
			{Version: 1, Name: "ok", Filename: "0001_ok.sql", SQL: okSQL, Checksum: migrations.Checksum([]byte(okSQL))},
			{Version: 2, Name: "bad", Filename: "0002_bad.sql", SQL: badSQL, Checksum: migrations.Checksum([]byte(badSQL))},
		}
		v, err := migrations.ApplyMigrations(ctx, st.DB(), migrations.DialectSQLite, list, 0, nil)
		if !domain.IsCode(err, domain.ProblemMigrationFailed) {
			t.Fatalf("failed migration error=%v, want migration_failed", err)
		}
		if v != 1 {
			t.Fatalf("version after failed migration=%d, want 1", v)
		}
		var badTable int
		if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='mig_bad_step'`).Scan(&badTable); err != nil {
			t.Fatal(err)
		}
		if badTable != 0 {
			t.Fatal("failed migration left partial table behind")
		}
		ledgerVersion, err := migrations.CurrentVersion(ctx, st.DB(), migrations.DialectSQLite)
		if err != nil || ledgerVersion != 1 {
			t.Fatalf("ledger version after failed migration=%d err=%v, want 1", ledgerVersion, err)
		}
	})
}

func TestSQLiteBackupAndLocking(t *testing.T) {
	ctx := context.Background()
	clock := testutil.NewFixedClock(fixedNow())
	dbPath := filepath.Join(t.TempDir(), "backup", "db.sqlite")
	st, err := sqlite.Open(ctx, dbPath, store.Options{Clock: clock, IDs: domain.NewIDGenerator(clock)})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatal(err)
	}
	now := fixedNow()
	// Seed rows.
	for i := 0; i < 5; i++ {
		tenant := domain.Tenant{ID: mustNewID(t), Slug: fmt.Sprintf("backup-%d", i), Name: "Backup", Status: domain.TenantActive, Settings: "{}", CreatedAt: now, UpdatedAt: now}
		if err := st.Tenants().Create(ctx, tenant); err != nil {
			t.Fatalf("create tenant for backup: %v", err)
		}
	}
	done := make(chan error, 1)
	go func() {
		for i := 0; i < 30; i++ {
			tenant := domain.Tenant{ID: mustNewID(t), Slug: fmt.Sprintf("live-%d", i), Name: "Live", Status: domain.TenantActive, Settings: "{}", CreatedAt: now, UpdatedAt: now}
			if err := st.Tenants().Create(ctx, tenant); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	backupPath := filepath.Join(t.TempDir(), "backup.sqlite")
	if err := st.BackupTo(ctx, backupPath); err != nil {
		t.Fatalf("backup: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("concurrent writer during backup: %v", err)
	}
	backupStore, err := sqlite.Open(ctx, backupPath, store.Options{})
	if err != nil {
		t.Fatalf("open backup: %v", err)
	}
	defer backupStore.Close()
	if err := backupStore.VerifyIntegrity(ctx); err != nil {
		t.Fatalf("backup integrity: %v", err)
	}
	var fkViolations int
	if err := backupStore.DB().QueryRowContext(ctx, "PRAGMA foreign_key_check").Scan(&fkViolations); err != nil && err != sql.ErrNoRows {
		// PRAGMA foreign_key_check returns no rows when clean; QueryRow returns ErrNoRows.
		if !strings.Contains(strings.ToLower(err.Error()), "no rows") {
			t.Fatalf("foreign key check: %v", err)
		}
	}
	// Verify counts are consistent (backup may be before or after some writes, but at least seeded 5).
	var tenantCount int
	if err := backupStore.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM tenants`).Scan(&tenantCount); err != nil {
		t.Fatal(err)
	}
	if tenantCount < 5 || tenantCount > 35 {
		t.Fatalf("unexpected backup tenant count %d", tenantCount)
	}

	// Lock contention: second writer waits for first transaction to release.
	st2, err := sqlite.Open(ctx, dbPath, store.Options{Clock: clock, IDs: domain.NewIDGenerator(clock)})
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	st2.DB().SetMaxOpenConns(1)
	conn, err := st.DB().Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `UPDATE tenants SET name = name WHERE slug = ?`, "backup-0"); err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	release := make(chan struct{})
	go func() {
		time.Sleep(500 * time.Millisecond)
		_, _ = conn.ExecContext(ctx, "COMMIT")
		close(release)
	}()
	start := time.Now()
	waiter := domain.Tenant{ID: mustNewID(t), Slug: "locked-writer", Name: "Locked", Status: domain.TenantActive, Settings: "{}", CreatedAt: now, UpdatedAt: now}
	err = st2.Tenants().Create(ctx, waiter)
	elapsed := time.Since(start)
	<-release
	if err != nil {
		t.Fatalf("second writer after wait: %v", err)
	}
	if elapsed < 300*time.Millisecond {
		t.Fatalf("second writer did not appear to wait for lock (elapsed=%v)", elapsed)
	}

	// Short timeout returns database is locked rather than hanging.
	st3, err := sqlite.Open(ctx, dbPath, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer st3.Close()
	st3.DB().SetMaxOpenConns(1)
	if _, err := st3.DB().ExecContext(ctx, "PRAGMA busy_timeout = 100"); err != nil {
		t.Fatal(err)
	}
	conn2, err := st.DB().Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn2.Close()
	if _, err := conn2.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	shortErr := st3.Tenants().Create(ctx, domain.Tenant{ID: mustNewID(t), Slug: "short-timeout", Name: "Short", Status: domain.TenantActive, Settings: "{}", CreatedAt: now, UpdatedAt: now})
	_, _ = conn2.ExecContext(ctx, "ROLLBACK")
	if shortErr == nil || !strings.Contains(strings.ToLower(shortErr.Error()), "locked") {
		t.Fatalf("short timeout error=%v, want database is locked", shortErr)
	}
}

func TestSQLiteFilePermissionsOnPOSIX(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX mode enforcement not available on Windows; run Linux test binary for mode evidence")
	}
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "perm", "db.sqlite")
	st, err := sqlite.Open(ctx, dbPath, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		if _, err := os.Stat(path); err == nil {
			info, _ := os.Stat(path)
			if info.Mode().Perm()&0o077 != 0 {
				t.Fatalf("file %s mode=%o exposes group/other permissions", path, info.Mode().Perm())
			}
		}
	}
	_ = rand.Reader
	_ = hex.EncodeToString
}

func TestSQLiteM2MigrationBackfillsExistingAuditRows(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "upgrade-m2", "db.sqlite"), store.Options{Clock: testutil.NewFixedClock(fixedNow())})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if v, err := st.Migrate(ctx, 4); err != nil || v != 4 {
		t.Fatalf("migrate to 4: v=%d err=%v", v, err)
	}
	now := fixedNow()
	insertExisting := func(id domain.ID, ts time.Time, action, prev string) string {
		t.Helper()
		ev := domain.AuditEvent{
			ID: id, TS: ts, ActorType: domain.ActorAdmin, Action: action, ResourceType: "x",
			Outcome: domain.AuditSuccess, Metadata: "{}", PrevHash: prev,
		}
		hash, err := domain.ComputeAuditEventHash(ev)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.DB().ExecContext(ctx, `INSERT INTO audit_events (id, tenant_id, ts, actor_type, action, resource_type, outcome, metadata, prev_hash, event_hash) VALUES (?, NULL, ?, 'admin', ?, 'x', 'success', '{}', ?, ?)`,
			string(id), domain.FormatTimestamp(ts), action, prev, hash); err != nil {
			t.Fatalf("insert pre-M2 audit row: %v", err)
		}
		return hash
	}
	id1, id2 := mustNewID(t), mustNewID(t)
	h1 := insertExisting(id1, now.Add(time.Second), "a.event", "")
	insertExisting(id2, now.Add(2*time.Second), "b.event", h1)
	if v, err := st.Migrate(ctx, 0); err != nil || v != 12 {
		t.Fatalf("upgrade to latest: v=%d err=%v", v, err)
	}
	var seq1, seq2 int64
	if err := st.DB().QueryRowContext(ctx, `SELECT chain_seq FROM audit_events WHERE id = ?`, string(id1)).Scan(&seq1); err != nil {
		t.Fatal(err)
	}
	if err := st.DB().QueryRowContext(ctx, `SELECT chain_seq FROM audit_events WHERE id = ?`, string(id2)).Scan(&seq2); err != nil {
		t.Fatal(err)
	}
	if seq1 != 1 || seq2 != 2 {
		t.Fatalf("backfilled chain_seq=(%d,%d), want (1,2)", seq1, seq2)
	}
	if err := st.Audit().VerifyChain(ctx, nil); err != nil {
		t.Fatalf("verify backfilled chain: %v", err)
	}
	if _, err := st.DB().ExecContext(ctx, `UPDATE audit_events SET action = 'tampered' WHERE id = ?`, string(id1)); err == nil {
		t.Fatal("append-only trigger not re-created after M2 migration")
	}
	if _, err := st.DB().ExecContext(ctx, `DELETE FROM audit_events WHERE id = ?`, string(id1)); err == nil {
		t.Fatal("append-only delete trigger not re-created after M2 migration")
	}
}

func TestSQLiteM7MigrationUpgradeAndBackupRestore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "upgrade.db")
	st, err := sqlite.Open(ctx, dbPath, store.Options{Clock: testutil.NewFixedClock(fixedNow())})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if v, err := st.Migrate(ctx, 5); err != nil || v != 5 {
		t.Fatalf("migrate to M6 schema v5: v=%d err=%v", v, err)
	}
	now := fixedNow()
	tenantID, profileID, userID, quotaID := mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t)
	ts := domain.FormatTimestamp(now)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := st.DB().ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("seed M6 row: %v\n%s", err, query)
		}
	}
	exec(`INSERT INTO tenants (id, slug, name, status, settings, created_at, updated_at) VALUES (?, 'm7-upgrade', 'M7 Upgrade', 'active', '{}', ?, ?)`, string(tenantID), ts, ts)
	exec(`INSERT INTO access_profiles (id, tenant_id, name, created_at, updated_at, version) VALUES (?, ?, 'Default', ?, ?, 1)`, string(profileID), string(tenantID), ts, ts)
	exec(`INSERT INTO users (id, tenant_id, username, status, access_profile_id, created_at, updated_at, version) VALUES (?, ?, 'legacy', 'active', ?, ?, ?, 1)`, string(userID), string(tenantID), string(profileID), ts, ts)
	exec(`INSERT INTO traffic_quotas (id, tenant_id, subject_type, subject_id, period, limit_bytes, reset_anchor, action, enabled, created_at, updated_at, version) VALUES (?, ?, 'user', ?, 'monthly', 123456, '2026-01-01T00:00:00Z', 'block_auth', 1, ?, ?, 1)`, string(quotaID), string(tenantID), string(userID), ts, ts)
	// Upgrade forward-only to M7 schema v6.
	v, err := st.Migrate(ctx, 0)
	if err != nil || v != 12 {
		t.Fatalf("upgrade M6->M7: v=%d err=%v", v, err)
	}
	// Existing quota data preserved; zero limit now accepted.
	var limit int64
	if err := st.DB().QueryRowContext(ctx, `SELECT limit_bytes FROM traffic_quotas WHERE id=?`, string(quotaID)).Scan(&limit); err != nil || limit != 123456 {
		t.Fatalf("preserved quota limit=%d err=%v", limit, err)
	}
	zeroID := mustNewID(t)
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO traffic_quotas (id, tenant_id, subject_type, subject_id, period, limit_bytes, reset_anchor, action, enabled, created_at, updated_at, version) VALUES (?, ?, 'user', ?, 'total', 0, '2026-01-01T00:00:00Z', 'disable', 1, ?, ?, 1)`,
		string(zeroID), string(tenantID), string(userID), ts, ts); err != nil {
		t.Fatalf("insert zero quota after 0006: %v", err)
	}
	for _, table := range []string{"quota_reservations", "usage_resets", "agent_usage_checkpoints", "online_sessions", "offline_overruns", "offline_conflicts"} {
		var name string
		if err := st.DB().QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name); err != nil {
			t.Fatalf("missing M7 table %s: %v", table, err)
		}
	}
	// Rerun is a no-op and checksum guarded.
	if v, err := st.Migrate(ctx, 0); err != nil || v != 12 {
		t.Fatalf("rerun migration: v=%d err=%v", v, err)
	}
	// Online backup of upgraded DB restores with M7 tables, quota and integrity.
	backupPath := filepath.Join(dir, "backup.db")
	if err := st.BackupTo(ctx, backupPath); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	restored, err := sqlite.Open(ctx, backupPath, store.Options{Clock: testutil.NewFixedClock(fixedNow())})
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if v, err := restored.SchemaVersion(ctx); err != nil || v != 12 {
		t.Fatalf("backup schema version=%d err=%v", v, err)
	}
	var count int
	if err := restored.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM traffic_quotas WHERE tenant_id=?`, string(tenantID)).Scan(&count); err != nil || count != 2 {
		t.Fatalf("backup quota count=%d err=%v", count, err)
	}
	var integrity string
	if err := restored.DB().QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("restored integrity=%q err=%v", integrity, err)
	}
	var reservationTable string
	if err := restored.DB().QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name='quota_reservations'`).Scan(&reservationTable); err != nil {
		t.Fatalf("restored M7 table missing: %v", err)
	}
	// M7 contract still runs on restored DB.
	if _, err := restored.Accounting().ListGaps(ctx, mustScope(t, tenantID), nil, 10); err != nil {
		t.Fatalf("restored M7 repository query: %v", err)
	}
}

func TestSQLiteM8MigrationUpgradeAndBackupRestore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "upgrade-m8.db")
	st, err := sqlite.Open(ctx, dbPath, store.Options{Clock: testutil.NewFixedClock(fixedNow())})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if v, err := st.Migrate(ctx, 6); err != nil || v != 6 {
		t.Fatalf("migrate to M7 schema v6: v=%d err=%v", v, err)
	}
	now := fixedNow()
	tenantID, profileID, userID, subID := mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t)
	ts := domain.FormatTimestamp(now)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := st.DB().ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("seed M7 row: %v\n%s", err, query)
		}
	}
	exec(`INSERT INTO tenants (id, slug, name, status, settings, created_at, updated_at) VALUES (?, 'm8-upgrade', 'M8 Upgrade', 'active', '{}', ?, ?)`, string(tenantID), ts, ts)
	exec(`INSERT INTO access_profiles (id, tenant_id, name, created_at, updated_at, version) VALUES (?, ?, 'Default', ?, ?, 1)`, string(profileID), string(tenantID), ts, ts)
	exec(`INSERT INTO users (id, tenant_id, username, status, access_profile_id, created_at, updated_at, version) VALUES (?, ?, 'legacy', 'active', ?, ?, ?, 1)`, string(userID), string(tenantID), string(profileID), ts, ts)
	hash := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	exec(`INSERT INTO subscriptions (id, tenant_id, user_id, access_profile_id, token_prefix, token_hash, status, formats, fetch_count, created_at) VALUES (?, ?, ?, ?, 'a1b2c3d4', ?, 'active', '["uri","clash"]', 7, ?)`,
		string(subID), string(tenantID), string(userID), string(profileID), hash, ts)
	// Upgrade forward-only to M8 schema v7.
	v, err := st.Migrate(ctx, 0)
	if err != nil || v != 12 {
		t.Fatalf("upgrade M7->M8: v=%d err=%v", v, err)
	}
	scope := mustScope(t, tenantID)
	sub, err := st.Subscriptions().Get(ctx, scope, subID)
	if err != nil {
		t.Fatalf("get migrated subscription: %v", err)
	}
	if sub.Version != 1 || !sub.UpdatedAt.Equal(now) || !sub.CreatedAt.Equal(now) {
		t.Fatalf("migrated subscription version=%d updated_at=%v created_at=%v", sub.Version, sub.UpdatedAt, sub.CreatedAt)
	}
	if sub.TokenPrefix != "a1b2c3d4" || sub.FetchCount != 7 {
		t.Fatalf("migrated subscription fields prefix=%q fetch=%d", sub.TokenPrefix, sub.FetchCount)
	}
	// Optimistic concurrency works on upgraded rows.
	sub.Formats = `["uri"]`
	sub.UpdatedAt = now.Add(time.Minute)
	if err := st.Subscriptions().Update(ctx, scope, sub); err != nil {
		t.Fatalf("update migrated subscription: %v", err)
	}
	updated, err := st.Subscriptions().Get(ctx, scope, subID)
	if err != nil || updated.Version != 2 {
		t.Fatalf("updated version=%d err=%v", updated.Version, err)
	}
	if v, err := st.Migrate(ctx, 0); err != nil || v != 12 {
		t.Fatalf("rerun migration: v=%d err=%v", v, err)
	}
	backupPath := filepath.Join(dir, "backup-m8.db")
	if err := st.BackupTo(ctx, backupPath); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	restored, err := sqlite.Open(ctx, backupPath, store.Options{Clock: testutil.NewFixedClock(fixedNow())})
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if v, err := restored.SchemaVersion(ctx); err != nil || v != 12 {
		t.Fatalf("restored schema version=%d err=%v", v, err)
	}
	restoredSub, err := restored.Subscriptions().Get(ctx, scope, subID)
	if err != nil || restoredSub.Version != 2 || restoredSub.Formats != `["uri"]` {
		t.Fatalf("restored subscription=%+v err=%v", restoredSub, err)
	}
	var integrity string
	if err := restored.DB().QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("restored integrity=%q err=%v", integrity, err)
	}
}

func mustScope(t *testing.T, tenantID domain.ID) domain.TenantScope {
	t.Helper()
	scope, err := domain.NewTenantScope(tenantID)
	if err != nil {
		t.Fatal(err)
	}
	return scope
}

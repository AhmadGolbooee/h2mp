package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"

	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

func TestSQLiteM10MigrationUpgradeAndBackupRestore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "upgrade-m10.db")
	st, err := sqlite.Open(ctx, dbPath, store.Options{Clock: testutil.NewFixedClock(fixedNow())})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if v, err := st.Migrate(ctx, 8); err != nil || v != 8 {
		t.Fatalf("migrate to M9 v8: v=%d err=%v", v, err)
	}
	v, err := st.Migrate(ctx, 9)
	if err != nil || v != 9 {
		t.Fatalf("upgrade M9->M10: v=%d err=%v", v, err)
	}
	for _, table := range []string{"acme_accounts", "hopping_profiles", "firewall_state"} {
		var name string
		if err := st.DB().QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name); err != nil {
			t.Fatalf("missing M10 table %s: %v", table, err)
		}
	}
	for _, col := range []string{"origin", "last_verified_at", "renewal_status", "renewal_attempts", "renewal_next_at", "key_algorithm"} {
		if _, err := st.DB().ExecContext(ctx, `SELECT `+col+` FROM certificates LIMIT 1`); err != nil {
			t.Fatalf("missing certificates.%s: %v", col, err)
		}
	}
	if v, err := st.Migrate(ctx, 9); err != nil || v != 9 {
		t.Fatalf("rerun migration: v=%d err=%v", v, err)
	}
	backupPath := filepath.Join(dir, "backup-m10.db")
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
	if v, err := restored.SchemaVersion(ctx); err != nil || v != 9 {
		t.Fatalf("restored schema version=%d err=%v", v, err)
	}
	var integrity string
	if err := restored.DB().QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("restored integrity=%q err=%v", integrity, err)
	}
	var tableName string
	if err := restored.DB().QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name='hopping_profiles'`).Scan(&tableName); err != nil {
		t.Fatalf("restored M10 table missing: %v", err)
	}
}

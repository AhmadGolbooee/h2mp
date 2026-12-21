package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"

	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

func TestSQLiteM9MigrationUpgradeAndBackupRestore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "upgrade-m9.db")
	st, err := sqlite.Open(ctx, dbPath, store.Options{Clock: testutil.NewFixedClock(fixedNow())})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if v, err := st.Migrate(ctx, 7); err != nil || v != 7 {
		t.Fatalf("migrate to M8 v7: v=%d err=%v", v, err)
	}
	v, err := st.Migrate(ctx, 0)
	if err != nil || v != 8 {
		t.Fatalf("upgrade M8->M9: v=%d err=%v", v, err)
	}
	for _, table := range []string{
		"admin_preferences", "saved_views", "user_groups", "user_group_members", "user_notes",
		"subscription_plans", "subscription_delivery_stats", "alert_rules", "alert_user_states", "operation_templates",
	} {
		var name string
		if err := st.DB().QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name); err != nil {
			t.Fatalf("missing M9 table %s: %v", table, err)
		}
	}
	if v, err := st.Migrate(ctx, 0); err != nil || v != 8 {
		t.Fatalf("rerun migration: v=%d err=%v", v, err)
	}
	backupPath := filepath.Join(dir, "backup-m9.db")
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
	if v, err := restored.SchemaVersion(ctx); err != nil || v != 8 {
		t.Fatalf("restored schema version=%d err=%v", v, err)
	}
	var integrity string
	if err := restored.DB().QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("restored integrity=%q err=%v", integrity, err)
	}
	var tableName string
	if err := restored.DB().QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name='saved_views'`).Scan(&tableName); err != nil {
		t.Fatalf("restored M9 table missing: %v", err)
	}
}

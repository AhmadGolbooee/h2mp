package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"

	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

func TestSQLiteM12MigrationUpgradeFromM11PreservesData(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "upgrade-m12.db"), store.Options{Clock: testutil.NewFixedClock(fixedNow())})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if v, err := st.Migrate(ctx, 9); err != nil || v != 9 {
		t.Fatalf("migrate to M11 v9: v=%d err=%v", v, err)
	}
	now := fixedNow().UTC().Format("2006-01-02T15:04:05.000000000Z")
	_, err = st.DB().ExecContext(ctx, `INSERT INTO tenants (id, slug, name, status, settings, created_at, updated_at) VALUES ('tenant-m12', 'm12', 'M12', 'active', '{}', ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.DB().ExecContext(ctx, `INSERT INTO servers (id, tenant_id, name, kind, status, created_at, updated_at, version) VALUES ('server-m12', 'tenant-m12', 'legacy-node', 'remote', 'pending', ?, ?, 1)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	v, err := st.Migrate(ctx, 10)
	if err != nil || v != 10 {
		t.Fatalf("upgrade M11->M12: v=%d err=%v", v, err)
	}
	var name, kind, status string
	if err := st.DB().QueryRowContext(ctx, `SELECT name, kind, status FROM servers WHERE id='server-m12'`).Scan(&name, &kind, &status); err != nil ||
		name != "legacy-node" || kind != "remote" || status != "pending" {
		t.Fatalf("legacy server row lost: name=%q kind=%q status=%q err=%v", name, kind, status, err)
	}
	for _, col := range []string{"revoked_at", "revoked_reason", "decommissioned_at"} {
		if _, err := st.DB().ExecContext(ctx, `SELECT `+col+` FROM servers LIMIT 1`); err != nil {
			t.Fatalf("missing servers.%s after M12 migration: %v", col, err)
		}
	}
	if _, err := st.DB().ExecContext(ctx, `SELECT rotated_from FROM server_credentials LIMIT 1`); err != nil {
		t.Fatalf("missing server_credentials.rotated_from after M12 migration: %v", err)
	}
	if v, err := st.Migrate(ctx, 10); err != nil || v != 10 {
		t.Fatalf("rerun M12 migration: v=%d err=%v", v, err)
	}
}

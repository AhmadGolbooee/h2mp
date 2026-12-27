package sqlite_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

func TestSQLiteM16HoppingPortSetMigrationPreservesRanges(t *testing.T) {
	ctx := context.Background()
	clock := testutil.NewFixedClock(time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC))
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "upgrade-m16.db"), store.Options{Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if v, err := st.Migrate(ctx, 15); err != nil || v != 15 {
		t.Fatalf("migrate to v15: v=%d err=%v", v, err)
	}
	now := clock.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
	tenantID, serverID, coreID, instanceID, instance2ID, singleID, rangeID := mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := st.DB().ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("exec: %v\n%s", err, query)
		}
	}
	exec(`INSERT INTO tenants (id, slug, name, status, settings, created_at, updated_at) VALUES (?, 'm16', 'M16', 'active', '{}', ?, ?)`, string(tenantID), now, now)
	exec(`INSERT INTO servers (id, tenant_id, name, kind, status, created_at, updated_at, version) VALUES (?, ?, 'srv', 'local', 'pending', ?, ?, 1)`, string(serverID), string(tenantID), now, now)
	exec(`INSERT INTO hysteria_core_versions (id, version, channel, os, arch, artifact_url, sha256, signature, released_at, status, created_at) VALUES (?, '2.14.1-m16', 'stable', 'linux', 'amd64', 'https://example.invalid/core', ?, 'sig', ?, 'available', ?)`, string(coreID), strings.Repeat("a", 64), now, now)
	exec(`INSERT INTO hysteria_instances (id, tenant_id, server_id, name, core_version_id, status, auth_mode, unit_name, created_at, updated_at, version) VALUES (?, ?, ?, 'edge', ?, 'running', 'http', 'h2mp-instance@edge.service', ?, ?, 1)`, string(instanceID), string(tenantID), string(serverID), string(coreID), now, now)
	exec(`INSERT INTO hysteria_instances (id, tenant_id, server_id, name, core_version_id, status, auth_mode, unit_name, created_at, updated_at, version) VALUES (?, ?, ?, 'edge2', ?, 'running', 'http', 'h2mp-instance@edge2.service', ?, ?, 1)`, string(instance2ID), string(tenantID), string(serverID), string(coreID), now, now)
	insertHopping := `INSERT INTO hopping_profiles (id, tenant_id, server_id, instance_id, name, protocol, port_start, port_end, interval_mode, interval_seconds, enabled, status, version, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'udp', ?, ?, 'fixed', 30, 1, 'active', 1, ?, ?)`
	exec(insertHopping, string(singleID), string(tenantID), string(serverID), string(instanceID), "single", 8443, 8443, now, now)
	exec(insertHopping, string(rangeID), string(tenantID), string(serverID), string(instance2ID), "range", 20000, 20010, now, now)
	if v, err := st.Migrate(ctx, 0); err != nil || v != 17 {
		t.Fatalf("upgrade to v16: v=%d err=%v", v, err)
	}
	rows, err := st.DB().QueryContext(ctx, `SELECT id, port_set, port_start, port_end FROM hopping_profiles ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var id, portSet string
		var start, end int
		if err := rows.Scan(&id, &portSet, &start, &end); err != nil {
			t.Fatal(err)
		}
		got[id] = portSet
		if id == string(singleID) && (start != 8443 || end != 8443) {
			t.Fatalf("single bounds changed: %d-%d", start, end)
		}
		if id == string(rangeID) && (start != 20000 || end != 20010) {
			t.Fatalf("range bounds changed: %d-%d", start, end)
		}
	}
	if got[string(singleID)] != "8443" || got[string(rangeID)] != "20000-20010" {
		t.Fatalf("migrated port sets = %+v", got)
	}
	if _, err := st.DB().ExecContext(ctx, `UPDATE hopping_profiles SET port_set=? WHERE id=?`, "443,8443,2053-2096", string(rangeID)); err != nil {
		t.Fatalf("port_set update failed: %v", err)
	}
	var stored string
	if err := st.DB().QueryRowContext(ctx, `SELECT port_set FROM hopping_profiles WHERE id=?`, string(rangeID)).Scan(&stored); err != nil || !strings.Contains(stored, "2053-2096") {
		t.Fatalf("stored port_set=%q err=%v", stored, err)
	}
}

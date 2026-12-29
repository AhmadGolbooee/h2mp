package postgres_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/postgres"
	"h2mp.local/h2mp/internal/testutil"
)

func TestPostgresM16HoppingPortSetMigrationPreservesRanges(t *testing.T) {
	ctx := context.Background()
	_, dsn := createSchema(t)
	clock := testutil.NewFixedClock(time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC))
	st, err := postgres.Open(ctx, dsn, store.Options{Clock: clock, IDs: domain.NewIDGenerator(clock)})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if v, err := st.Migrate(ctx, 15); err != nil || v != 15 {
		t.Fatalf("migrate to v15: v=%d err=%v", v, err)
	}
	now := clock.Now().UTC()
	tenantID, serverID, coreID, instanceID, instance2ID, singleID, rangeID := mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := st.DB().ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("exec: %v\n%s", err, query)
		}
	}
	exec(`INSERT INTO tenants (id, slug, name, status, settings, created_at, updated_at) VALUES ($1, 'm16', 'M16', 'active', '{}'::jsonb, $2, $2)`, string(tenantID), now)
	exec(`INSERT INTO servers (id, tenant_id, name, kind, status, created_at, updated_at, version) VALUES ($1, $2, 'srv', 'local', 'pending', $3, $3, 1)`, string(serverID), string(tenantID), now)
	exec(`INSERT INTO hysteria_core_versions (id, version, channel, os, arch, artifact_url, sha256, signature, released_at, status, created_at) VALUES ($1, '2.14.1-m16', 'stable', 'linux', 'amd64', 'https://example.invalid/core', $2, 'sig', $3, 'available', $3)`, string(coreID), strings.Repeat("a", 64), now)
	insertInst := `INSERT INTO hysteria_instances (id, tenant_id, server_id, name, core_version_id, status, auth_mode, unit_name, created_at, updated_at, version) VALUES ($1, $2, $3, $4, $5, 'running', 'http', $6, $7, $7, 1)`
	exec(insertInst, string(instanceID), string(tenantID), string(serverID), "edge", string(coreID), "h2mp-instance@edge.service", now)
	exec(insertInst, string(instance2ID), string(tenantID), string(serverID), "edge2", string(coreID), "h2mp-instance@edge2.service", now)
	insertHopping := `INSERT INTO hopping_profiles (id, tenant_id, server_id, instance_id, name, protocol, port_start, port_end, interval_mode, interval_seconds, enabled, status, version, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, 'udp', $6, $7, 'fixed', 30, TRUE, 'active', 1, $8, $8)`
	exec(insertHopping, string(singleID), string(tenantID), string(serverID), string(instanceID), "single", 8443, 8443, now)
	exec(insertHopping, string(rangeID), string(tenantID), string(serverID), string(instance2ID), "range", 20000, 20010, now)
	if v, err := st.Migrate(ctx, 0); err != nil || v != 20 {
		t.Fatalf("upgrade to v16: v=%d err=%v", v, err)
	}
	got := map[string]string{}
	rows, err := st.DB().QueryContext(ctx, `SELECT id, port_set FROM hopping_profiles`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, portSet string
		if err := rows.Scan(&id, &portSet); err != nil {
			t.Fatal(err)
		}
		got[id] = portSet
	}
	if got[string(singleID)] != "8443" || got[string(rangeID)] != "20000-20010" {
		t.Fatalf("migrated port sets = %+v", got)
	}
	exec(`UPDATE hopping_profiles SET port_set=$1, port_start=443, port_end=8443 WHERE id=$2`, "443,8443,2053-2096", string(rangeID))
	var stored string
	if err := st.DB().QueryRowContext(ctx, `SELECT port_set FROM hopping_profiles WHERE id=$1`, string(rangeID)).Scan(&stored); err != nil || stored != "443,8443,2053-2096" {
		t.Fatalf("port_set update failed: %q %v", stored, err)
	}
}

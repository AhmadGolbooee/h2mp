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

func TestSQLiteM15DomainAccountingLimitsMigrationPreservesData(t *testing.T) {
	ctx := context.Background()
	clock := testutil.NewFixedClock(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "upgrade-m15.db"), store.Options{Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if v, err := st.Migrate(ctx, 14); err != nil || v != 14 {
		t.Fatalf("migrate to v14: v=%d err=%v", v, err)
	}
	now := clock.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
	tenantID, profileID, userID, subID := mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := st.DB().ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("exec: %v\n%s", err, query)
		}
	}
	exec(`INSERT INTO tenants (id, slug, name, status, settings, created_at, updated_at) VALUES (?, 'm15', 'M15', 'active', '{}', ?, ?)`, string(tenantID), now, now)
	exec(`INSERT INTO access_profiles (id, tenant_id, name, subscription_formats, created_at, updated_at, version) VALUES (?, ?, 'M15 Profile', '["uri"]', ?, ?, 1)`, string(profileID), string(tenantID), now, now)
	exec(`INSERT INTO users (id, tenant_id, username, status, access_profile_id, created_at, updated_at, version) VALUES (?, ?, 'm15user', 'active', ?, ?, ?, 1)`, string(userID), string(tenantID), string(profileID), now, now)
	exec(`INSERT INTO subscriptions (id, tenant_id, user_id, access_profile_id, token_prefix, token_hash, status, formats, fetch_count, created_at, updated_at, version) VALUES (?, ?, ?, ?, 'a1b2c3d4', ?, 'active', '["uri"]', 3, ?, ?, 1)`,
		string(subID), string(tenantID), string(userID), string(profileID), strings.Repeat("cd", 32), now, now)
	if v, err := st.Migrate(ctx, 0); err != nil || v != 17 {
		t.Fatalf("upgrade to v15: v=%d err=%v", v, err)
	}
	var limit int
	if err := st.DB().QueryRowContext(ctx, `SELECT max_concurrent_connections FROM subscriptions WHERE id=?`, string(subID)).Scan(&limit); err != nil {
		t.Fatal(err)
	}
	if limit != 0 {
		t.Fatalf("legacy subscription limit=%d want 0 unlimited", limit)
	}
	exec(`UPDATE subscriptions SET max_concurrent_connections=5 WHERE id=?`, string(subID))
	var fetchCount int
	if err := st.DB().QueryRowContext(ctx, `SELECT fetch_count, max_concurrent_connections FROM subscriptions WHERE id=?`, string(subID)).Scan(&fetchCount, &limit); err != nil {
		t.Fatal(err)
	}
	if fetchCount != 3 || limit != 5 {
		t.Fatalf("migration lost data or rejected valid limit: fetch=%d limit=%d", fetchCount, limit)
	}
	if _, err := st.DB().ExecContext(ctx, `UPDATE subscriptions SET max_concurrent_connections=-1 WHERE id=?`, string(subID)); err == nil {
		t.Fatal("negative concurrent connection limit accepted")
	}
	// New reservation/domain tables enforce basic constraints. Migration 0017
	// deliberately relaxes the legacy 5-character-only panel label check so
	// operators can choose an explicit panel subdomain; Go validation enforces
	// DNS-label syntax and the apex relationship.
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO tenant_domain_mappings (tenant_id, apex_domain, panel_label, panel_hostname, created_at, updated_at, version) VALUES (?, 'example.com', '', '', ?, ?, 1)`, string(tenantID), now, now); err == nil {
		t.Fatal("empty panel label accepted")
	}
	exec(`INSERT INTO tenant_domain_mappings (tenant_id, apex_domain, panel_label, panel_hostname, created_at, updated_at, version) VALUES (?, 'example.com', 'ab12c', 'ab12c.example.com', ?, ?, 1)`, string(tenantID), now, now)
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO connection_reservations (id, tenant_id, subscription_id, user_id, instance_id, decision_id, source, status, created_at, expires_at, last_seen_at) VALUES ('r1', ?, ?, ?, 'missing-instance', 'd1', 'auth', 'active', ?, ?, ?)`, string(tenantID), string(subID), string(userID), now, now, now); err == nil {
		t.Fatal("reservation with missing instance accepted (FK should fail)")
	}
}

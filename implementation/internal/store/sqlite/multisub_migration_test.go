package sqlite_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

func TestSQLiteMultisubMigrationBackfillsQuotaOriginAndCredential(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "multisub-backfill.db"), store.Options{Clock: testutil.NewFixedClock(fixedNow())})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if v, err := st.Migrate(ctx, 17); err != nil || v != 17 {
		t.Fatalf("migrate to v17: v=%d err=%v", v, err)
	}
	now := fixedNow().UTC().Format("2006-01-02T15:04:05.000000000Z")
	tenantID, profileID, userID, subID, credID, userQuotaID, profileQuotaID, gapID := mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := st.DB().ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("seed: %v\n%s", err, query)
		}
	}
	exec(`INSERT INTO tenants (id, slug, name, status, settings, created_at, updated_at) VALUES (?, 'multisub', 'MultiSub', 'active', '{}', ?, ?)`, string(tenantID), now, now)
	exec(`INSERT INTO access_profiles (id, tenant_id, name, subscription_formats, created_at, updated_at, version) VALUES (?, ?, 'Default', '["uri"]', ?, ?, 1)`, string(profileID), string(tenantID), now, now)
	exec(`INSERT INTO users (id, tenant_id, username, status, access_profile_id, created_at, updated_at, version) VALUES (?, ?, 'alice', 'active', ?, ?, ?, 1)`, string(userID), string(tenantID), string(profileID), now, now)
	exec(`INSERT INTO subscriptions (id, tenant_id, user_id, access_profile_id, token_prefix, token_hash, status, formats, fetch_count, created_at, updated_at, version) VALUES (?, ?, ?, ?, 'a1b2c3d4', ?, 'active', '["uri"]', 0, ?, ?, 1)`, string(subID), string(tenantID), string(userID), string(profileID), strings.Repeat("ab", 32), now, now)
	exec(`INSERT INTO user_credentials (id, tenant_id, user_id, kind, secret_ciphertext, lookup_hash, version, status, created_at) VALUES (?, ?, ?, 'userpass', X'01', ?, 1, 'active', ?)`, string(credID), string(tenantID), string(userID), strings.Repeat("cd", 32), now)
	exec(`INSERT INTO traffic_quotas (id, tenant_id, subject_type, subject_id, period, limit_bytes, reset_anchor, action, enabled, created_at, updated_at, version) VALUES (?, ?, 'user', ?, 'monthly', 100, '2026-01-01T00:00:00Z', 'block_auth', 1, ?, ?, 1)`, string(userQuotaID), string(tenantID), string(userID), now, now)
	exec(`INSERT INTO traffic_quotas (id, tenant_id, subject_type, subject_id, period, limit_bytes, reset_anchor, action, enabled, created_at, updated_at, version) VALUES (?, ?, 'access_profile', ?, 'monthly', 200, '2026-01-01T00:00:00Z', 'notify_only', 1, ?, ?, 1)`, string(profileQuotaID), string(tenantID), string(profileID), now, now)
	exec(`INSERT INTO accounting_gaps (id, tenant_id, agent_id, user_id, kind, detail, created_at, status, gap_key) VALUES (?, ?, ?, ?, 'sequence', '', ?, 'open', '')`, string(gapID), string(tenantID), string(userID), string(userID), now)

	if v, err := st.Migrate(ctx, 0); err != nil || v != 20 {
		t.Fatalf("migrate latest: v=%d err=%v", v, err)
	}
	var boundSub string
	if err := st.DB().QueryRowContext(ctx, `SELECT subscription_id FROM user_credentials WHERE id=?`, string(credID)).Scan(&boundSub); err != nil || boundSub != string(subID) {
		t.Fatalf("credential subscription=%q err=%v", boundSub, err)
	}
	rows, err := st.DB().QueryContext(ctx, `SELECT origin_key, subject_type, limit_bytes, action FROM traffic_quotas WHERE tenant_id=? AND subject_type='subscription' AND subject_id=? AND period='monthly' ORDER BY origin_key`, string(tenantID), string(subID))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type quotaRow struct {
		origin, action string
		limit          int64
	}
	var got []quotaRow
	for rows.Next() {
		var q quotaRow
		var subjectType string
		if err := rows.Scan(&q.origin, &subjectType, &q.limit, &q.action); err != nil {
			t.Fatal(err)
		}
		got = append(got, q)
	}
	if len(got) != 2 || got[0].origin != "access_profile:"+string(profileQuotaID) || got[0].limit != 200 || got[0].action != "notify_only" ||
		got[1].origin != "legacy_user" || got[1].limit != 100 || got[1].action != "block_auth" {
		t.Fatalf("subscription quotas not preserved: %+v", got)
	}
	var gapSub string
	if err := st.DB().QueryRowContext(ctx, `SELECT subscription_id FROM accounting_gaps WHERE id=?`, string(gapID)).Scan(&gapSub); err != nil || gapSub != string(subID) {
		t.Fatalf("gap subscription=%q err=%v", gapSub, err)
	}
	var completed string
	if err := st.DB().QueryRowContext(ctx, `SELECT status FROM data_migrations WHERE name='multisub_backfill_v17'`).Scan(&completed); err != nil || completed != "completed" {
		t.Fatalf("backfill record=%q err=%v", completed, err)
	}
	// Re-running migration is idempotent and does not duplicate quotas.
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatalf("repeat migrate: %v", err)
	}
	var count int
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM traffic_quotas WHERE tenant_id=? AND subject_type='subscription' AND subject_id=? AND period='monthly'`, string(tenantID), string(subID)).Scan(&count); err != nil || count != 2 {
		t.Fatalf("quota count=%d err=%v", count, err)
	}
}

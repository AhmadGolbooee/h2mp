package sqlite_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

func TestSQLiteM13NativeFormatsMigrationPreservesDataAndEnablesFormats(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "upgrade-m13-native.db"), store.Options{Clock: testutil.NewFixedClock(fixedNow())})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if v, err := st.Migrate(ctx, 12); err != nil || v != 12 {
		t.Fatalf("migrate to v12: v=%d err=%v", v, err)
	}
	now := fixedNow().UTC().Format("2006-01-02T15:04:05.000000000Z")
	tenantID, profile2ID, emptyProfileID, userID, subID, planID := mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t), mustNewID(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := st.DB().ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("seed v12 row: %v\n%s", err, query)
		}
	}
	exec(`INSERT INTO tenants (id, slug, name, status, settings, created_at, updated_at) VALUES (?, 'm13-native', 'M13 Native', 'active', '{}', ?, ?)`, string(tenantID), now, now)
	exec(`INSERT INTO access_profiles (id, tenant_id, name, subscription_formats, created_at, updated_at, version) VALUES (?, ?, 'Legacy Fragments', '["uri","clash"]', ?, ?, 1)`, string(profile2ID), string(tenantID), now, now)
	// Empty profile format lists remain empty and use the runtime default.
	exec(`INSERT INTO access_profiles (id, tenant_id, name, subscription_formats, created_at, updated_at, version) VALUES (?, ?, 'Empty Profile', '[]', ?, ?, 1)`, string(emptyProfileID), string(tenantID), now, now)
	exec(`INSERT INTO users (id, tenant_id, username, status, access_profile_id, created_at, updated_at, version) VALUES (?, ?, 'legacy-native', 'active', ?, ?, ?, 1)`, string(userID), string(tenantID), string(profile2ID), now, now)
	hash := strings.Repeat("ab", 32)
	exec(`INSERT INTO subscriptions (id, tenant_id, user_id, access_profile_id, token_prefix, token_hash, status, formats, fetch_count, created_at) VALUES (?, ?, ?, ?, 'a1b2c3d4', ?, 'active', '["uri","clash"]', 7, ?)`,
		string(subID), string(tenantID), string(userID), string(profile2ID), hash, now)
	exec(`INSERT INTO subscription_plans (id, tenant_id, name, access_profile_id, formats, quotas, created_at, updated_at, version) VALUES (?, ?, 'Legacy Plan', ?, '["uri"]', '[]', ?, ?, 1)`,
		string(planID), string(tenantID), string(profile2ID), now, now)
	exec(`INSERT INTO subscription_delivery_stats (tenant_id, subscription_id, bucket_start, format, outcome, count, updated_at) VALUES (?, ?, ?, 'uri', 'success', 9, ?)`,
		string(tenantID), string(subID), now, now)

	if v, err := st.Migrate(ctx, 0); err != nil || v != 14 {
		t.Fatalf("upgrade to v14: v=%d err=%v", v, err)
	}
	var legacyProfileFormats, subFormats, planFormats string
	if err := st.DB().QueryRowContext(ctx, `SELECT subscription_formats FROM access_profiles WHERE id=?`, string(profile2ID)).Scan(&legacyProfileFormats); err != nil {
		t.Fatal(err)
	}
	if err := st.DB().QueryRowContext(ctx, `SELECT formats FROM subscriptions WHERE id=?`, string(subID)).Scan(&subFormats); err != nil {
		t.Fatal(err)
	}
	if err := st.DB().QueryRowContext(ctx, `SELECT formats FROM subscription_plans WHERE id=?`, string(planID)).Scan(&planFormats); err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string]string{"profile": legacyProfileFormats, "subscription": subFormats, "plan": planFormats} {
		formats, err := domain.ParseSubscriptionFormats(raw, true)
		if err != nil {
			t.Fatalf("%s formats invalid after migration: %v (%s)", name, err, raw)
		}
		present := map[string]bool{}
		for _, f := range formats {
			present[f] = true
		}
		for _, legacy := range []string{"uri"} {
			if !present[legacy] {
				t.Fatalf("%s lost legacy format %q: %s", name, legacy, raw)
			}
		}
		for _, native := range domain.NativeSubscriptionFormats() {
			if !present[native] {
				t.Fatalf("%s missing native format %q: %s", name, native, raw)
			}
		}
	}
	if strings.Count(subFormats, `"xray"`) != 1 || strings.Count(legacyProfileFormats, `"mihomo"`) != 1 {
		t.Fatalf("migration duplicated formats: profile=%s sub=%s", legacyProfileFormats, subFormats)
	}
	var defaultFormats string
	if err := st.DB().QueryRowContext(ctx, `SELECT subscription_formats FROM access_profiles WHERE id=?`, string(emptyProfileID)).Scan(&defaultFormats); err != nil {
		t.Fatal(err)
	}
	if defaultFormats != "[]" {
		t.Fatalf("empty profile formats should remain empty for runtime defaults, got %q", defaultFormats)
	}
	var preserved int64
	if err := st.DB().QueryRowContext(ctx, `SELECT count FROM subscription_delivery_stats WHERE subscription_id=? AND format='uri'`, string(subID)).Scan(&preserved); err != nil || preserved != 9 {
		t.Fatalf("legacy delivery stat lost: count=%d err=%v", preserved, err)
	}
	// New format rows are accepted by the expanded CHECK constraint.
	scope := mustScope(t, tenantID)
	if err := st.Plans().IncrementDeliveryStat(ctx, scope, subID, fixedNow(), "xray", "success", fixedNow()); err != nil {
		t.Fatalf("new native delivery stat rejected: %v", err)
	}
	if v, err := st.Migrate(ctx, 0); err != nil || v != 14 {
		t.Fatalf("rerun migration to v14: v=%d err=%v", v, err)
	}
	var legacyCiphertext []byte
	if err := st.DB().QueryRowContext(ctx, `SELECT token_ciphertext FROM subscriptions WHERE id=?`, string(subID)).Scan(&legacyCiphertext); err != nil {
		t.Fatalf("legacy subscription token_ciphertext column missing: %v", err)
	}
	if len(legacyCiphertext) != 0 {
		t.Fatalf("legacy subscription ciphertext default=%x want empty", legacyCiphertext)
	}
}

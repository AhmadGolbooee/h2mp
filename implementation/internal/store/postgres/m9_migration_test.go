package postgres_test

import (
	"context"
	"testing"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/postgres"
	"h2mp.local/h2mp/internal/testutil"
)

func TestPostgresM9MigrationUpgradeFromM8(t *testing.T) {
	ctx := context.Background()
	_, dsn := createSchema(t)
	clock := testutil.NewFixedClock(fixedNow())
	st, err := postgres.Open(ctx, dsn, store.Options{Clock: clock, IDs: domain.NewIDGenerator(clock)})
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	defer st.Close()
	if v, err := st.Migrate(ctx, 7); err != nil || v != 7 {
		t.Fatalf("migrate to M8 v7: v=%d err=%v", v, err)
	}
	v, err := st.Migrate(ctx, 8)
	if err != nil || v != 8 {
		t.Fatalf("upgrade M8->M9 postgres: v=%d err=%v", v, err)
	}
	for _, table := range []string{
		"admin_preferences", "saved_views", "user_groups", "user_group_members", "user_notes",
		"subscription_plans", "subscription_delivery_stats", "alert_rules", "alert_user_states", "operation_templates",
	} {
		var name string
		if err := st.DB().QueryRowContext(ctx, `SELECT tablename FROM pg_tables WHERE schemaname=current_schema() AND tablename=$1`, table).Scan(&name); err != nil {
			t.Fatalf("missing postgres M9 table %s: %v", table, err)
		}
	}
	if v, err := st.Migrate(ctx, 8); err != nil || v != 8 {
		t.Fatalf("postgres rerun migration: v=%d err=%v", v, err)
	}
}

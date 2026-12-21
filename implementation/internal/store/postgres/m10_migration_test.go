package postgres_test

import (
	"context"
	"testing"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/postgres"
	"h2mp.local/h2mp/internal/testutil"
)

func TestPostgresM10MigrationUpgradeFromM9(t *testing.T) {
	ctx := context.Background()
	_, dsn := createSchema(t)
	clock := testutil.NewFixedClock(fixedNow())
	st, err := postgres.Open(ctx, dsn, store.Options{Clock: clock, IDs: domain.NewIDGenerator(clock)})
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	defer st.Close()
	if v, err := st.Migrate(ctx, 8); err != nil || v != 8 {
		t.Fatalf("migrate to M9 v8: v=%d err=%v", v, err)
	}
	v, err := st.Migrate(ctx, 9)
	if err != nil || v != 9 {
		t.Fatalf("upgrade M9->M10 postgres: v=%d err=%v", v, err)
	}
	for _, table := range []string{"acme_accounts", "hopping_profiles", "firewall_state"} {
		var name string
		if err := st.DB().QueryRowContext(ctx, `SELECT tablename FROM pg_tables WHERE schemaname=current_schema() AND tablename=$1`, table).Scan(&name); err != nil {
			t.Fatalf("missing postgres M10 table %s: %v", table, err)
		}
	}
	for _, col := range []string{"origin", "last_verified_at", "renewal_status", "renewal_attempts", "renewal_next_at", "key_algorithm"} {
		if _, err := st.DB().ExecContext(ctx, `SELECT `+col+` FROM certificates LIMIT 1`); err != nil {
			t.Fatalf("missing certificates.%s: %v", col, err)
		}
	}
	if v, err := st.Migrate(ctx, 9); err != nil || v != 9 {
		t.Fatalf("postgres rerun migration: v=%d err=%v", v, err)
	}
}

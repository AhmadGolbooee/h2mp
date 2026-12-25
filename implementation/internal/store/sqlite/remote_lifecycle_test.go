package sqlite_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

func TestSQLiteRemoteLifecycleListAllReturnsEveryBackupKey(t *testing.T) {
	ctx := context.Background()
	clock := testutil.NewFixedClock(fixedNow())
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "lifecycle.db"), store.Options{Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatal(err)
	}
	now := fixedNow()
	nowText := domain.FormatTimestamp(now)
	tenantID := mustNewID(t)
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO tenants (id, slug, name, status, settings, created_at, updated_at) VALUES (?, 'rot', 'Rotation', 'active', '{}', ?, ?)`, string(tenantID), nowText, nowText); err != nil {
		t.Fatal(err)
	}
	scope, err := domain.NewTenantScope(tenantID)
	if err != nil {
		t.Fatal(err)
	}
	const total = 60
	for i := 0; i < total; i++ {
		record := domain.RemoteLifecycleRecord{
			TenantID: tenantID, Kind: "backup_key", ID: fmt.Sprintf("backup-%03d", i),
			Status: "active", Payload: `{"ciphertext":"x"}`, CreatedAt: now, UpdatedAt: now, Version: 1,
		}
		if err := st.RemoteLifecycle().Create(ctx, scope, record); err != nil {
			t.Fatalf("create record %d: %v", i, err)
		}
	}
	all, err := st.RemoteLifecycle().ListAll(ctx, scope, "backup_key")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != total {
		t.Fatalf("ListAll returned %d records, want %d", len(all), total)
	}
	// The request-facing bounded list keeps its documented small limit.
	limited, err := st.RemoteLifecycle().List(ctx, scope, "backup_key", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(limited) != 10 {
		t.Fatalf("List returned %d records, want 10", len(limited))
	}
}

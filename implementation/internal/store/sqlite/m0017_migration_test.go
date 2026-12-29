package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

func TestSQLiteM17PanelSubdomainAndFirewallVerificationMigration(t *testing.T) {
	ctx := context.Background()
	clock := testutil.NewFixedClock(time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC))
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "upgrade-m17.db"), store.Options{Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if v, err := st.Migrate(ctx, 16); err != nil || v != 16 {
		t.Fatalf("migrate to v16: v=%d err=%v", v, err)
	}
	now := clock.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
	tenantID := mustNewID(t)
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO tenants (id, slug, name, status, settings, created_at, updated_at) VALUES (?, 'm17', 'M17', 'active', '{}', ?, ?)`, string(tenantID), now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO tenant_domain_mappings (tenant_id, apex_domain, panel_label, panel_hostname, created_at, updated_at, version) VALUES (?, 'example.com', 'ab12c', 'ab12c.example.com', ?, ?, 1)`, string(tenantID), now, now); err != nil {
		t.Fatal(err)
	}
	if v, err := st.Migrate(ctx, 0); err != nil || v != 20 {
		t.Fatalf("upgrade to v17: v=%d err=%v", v, err)
	}
	// Existing 5-char mapping preserved; explicit arbitrary subdomain accepted.
	var label, host string
	if err := st.DB().QueryRowContext(ctx, `SELECT panel_label, panel_hostname FROM tenant_domain_mappings WHERE tenant_id=?`, string(tenantID)).Scan(&label, &host); err != nil || label != "ab12c" || host != "ab12c.example.com" {
		t.Fatalf("mapping lost: %q %q err=%v", label, host, err)
	}
	if _, err := st.DB().ExecContext(ctx, `UPDATE tenant_domain_mappings SET panel_label='panel.eu', panel_hostname='panel.eu.example.com' WHERE tenant_id=?`, string(tenantID)); err != nil {
		t.Fatalf("explicit panel subdomain rejected after m17: %v", err)
	}
	if _, err := st.DB().ExecContext(ctx, `UPDATE tenant_domain_mappings SET panel_label='' WHERE tenant_id=?`, string(tenantID)); err == nil {
		t.Fatal("empty panel label accepted after m17")
	}
	// Firewall verification column exists with safe default and persists JSON.
	serverID := mustNewID(t)
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO servers (id, tenant_id, name, kind, status, created_at, updated_at, version) VALUES (?, ?, 'srv', 'local', 'pending', ?, ?, 1)`, string(serverID), string(tenantID), now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO firewall_state (server_id, tenant_id, source) VALUES (?, ?, 'test')`, string(serverID), string(tenantID)); err != nil {
		t.Fatal(err)
	}
	var verification string
	if err := st.DB().QueryRowContext(ctx, `SELECT verification_json FROM firewall_state WHERE server_id=?`, string(serverID)).Scan(&verification); err != nil || verification != "{}" {
		t.Fatalf("verification_json default=%q err=%v", verification, err)
	}
}

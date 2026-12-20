package app_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/testutil"
)

func TestAuditQueryPaginationCursorBindingAndTamperDetection(t *testing.T) {
	e := newTestEnv(t)
	owner, _ := e.ownerPrincipalAndPassword()
	metaCtx := app.WithRequestMeta(e.ctx, app.RequestMeta{RequestID: "req_audit_001", ClientIP: "198.51.100.9", UserAgent: "audit-test-agent"})
	created := make([]app.RoleWithPermissions, 0, 5)
	for i := 0; i < 5; i++ {
		role, err := e.svc.CreateRole(metaCtx, owner, app.CreateRoleInput{
			Name: fmt.Sprintf("role-%d", i), Permissions: []string{"server:read"},
		})
		testutil.RequireNoError(t, err, "create role for audit")
		created = append(created, role)
	}
	// Request metadata flows from context into audit records.
	page, err := e.svc.QueryAudit(e.ctx, owner, app.AuditQueryInput{Action: "role.create", Limit: 100})
	testutil.RequireNoError(t, err, "query role.create")
	if len(page.Events) != 5 {
		t.Fatalf("expected 5 role.create events, got %d", len(page.Events))
	}
	for _, ev := range page.Events {
		if ev.RequestID == nil || *ev.RequestID != "req_audit_001" || ev.IP == nil || *ev.IP != "198.51.100.9" || ev.UserAgent != "audit-test-agent" {
			t.Fatalf("request metadata not recorded: %+v", ev)
		}
		if ev.ChainSeq <= 0 || ev.PrevHash == "" && ev.ChainSeq != 1 || len(ev.EventHash) != 64 {
			t.Fatalf("chain fields invalid: %+v", ev)
		}
	}
	// Paginate all events with signed cursor, ensuring no duplicates/omissions.
	seen := map[domain.ID]bool{}
	var cursor string
	pages := 0
	for {
		p, err := e.svc.QueryAudit(e.ctx, owner, app.AuditQueryInput{Limit: 2, Cursor: cursor})
		testutil.RequireNoError(t, err, "paged query")
		for _, ev := range p.Events {
			if seen[ev.ID] {
				t.Fatalf("duplicate event across pages: %s", ev.ID)
			}
			seen[ev.ID] = true
		}
		pages++
		if p.NextCursor == "" {
			break
		}
		cursor = p.NextCursor
		if pages > 50 {
			t.Fatal("pagination did not terminate")
		}
	}
	if pages < 3 || len(seen) < 6 {
		t.Fatalf("expected multiple pages and events, pages=%d events=%d", pages, len(seen))
	}
	// First page ordering is reverse chronological keyset (ts/id).
	first, err := e.svc.QueryAudit(e.ctx, owner, app.AuditQueryInput{Limit: 10})
	testutil.RequireNoError(t, err, "first page")
	for i := 1; i < len(first.Events); i++ {
		prev, cur := first.Events[i-1], first.Events[i]
		if cur.TS.After(prev.TS) || (cur.TS.Equal(prev.TS) && cur.ID > prev.ID) {
			t.Fatalf("audit ordering violated at %d", i)
		}
	}
	// Tampered cursor rejected.
	tampered := page.NextCursor
	if tampered == "" {
		// Use a small page to obtain a cursor.
		small, err := e.svc.QueryAudit(e.ctx, owner, app.AuditQueryInput{Limit: 2})
		testutil.RequireNoError(t, err, "small page")
		tampered = small.NextCursor
	}
	if tampered != "" {
		bad := tampered[:len(tampered)-2] + "AA"
		if bad == tampered {
			bad = tampered[:len(tampered)-1] + "B"
		}
		if _, err := e.svc.QueryAudit(e.ctx, owner, app.AuditQueryInput{Cursor: bad}); !domain.IsCode(err, domain.ProblemInvalidCursor) {
			t.Fatalf("tampered cursor accepted: %v", err)
		}
	}
	// Cursor is bound to principal: a different audit reader cannot reuse it.
	roles, err := e.svc.ListRoles(e.ctx, owner)
	testutil.RequireNoError(t, err, "list roles")
	auditorRoleID := domain.ID("")
	for _, r := range roles {
		if r.Role.Name == "Auditor" {
			auditorRoleID = r.Role.ID
		}
	}
	auditor, _ := e.createActiveAdmin(owner, "auditor1", []domain.ID{auditorRoleID}, "auditor-passphrase")
	small, err := e.svc.QueryAudit(e.ctx, owner, app.AuditQueryInput{Limit: 2})
	testutil.RequireNoError(t, err, "owner small page")
	if small.NextCursor == "" {
		t.Fatal("expected next cursor")
	}
	if _, err := e.svc.QueryAudit(e.ctx, auditor, app.AuditQueryInput{Cursor: small.NextCursor}); !domain.IsCode(err, domain.ProblemInvalidCursor) {
		t.Fatalf("cursor reused across principals: %v", err)
	}
	// Auditor can read audit (role check) but invalid filters are rejected.
	if _, err := e.svc.QueryAudit(e.ctx, auditor, app.AuditQueryInput{ActorType: "not-a-type"}); !domain.IsCode(err, domain.ProblemValidationFailed) {
		t.Fatalf("invalid actor_type accepted: %v", err)
	}
	if _, err := e.svc.QueryAudit(e.ctx, auditor, app.AuditQueryInput{Limit: 500}); !domain.IsCode(err, domain.ProblemValidationFailed) {
		t.Fatalf("oversized limit accepted: %v", err)
	}
	future := e.clock.Now().Add(time.Hour)
	past := e.clock.Now()
	if _, err := e.svc.QueryAudit(e.ctx, auditor, app.AuditQueryInput{From: &future, To: &past}); !domain.IsCode(err, domain.ProblemValidationFailed) {
		t.Fatalf("inverted time range accepted: %v", err)
	}
	// Cursor expires.
	expiringPage, err := e.svc.QueryAudit(e.ctx, owner, app.AuditQueryInput{Limit: 2})
	testutil.RequireNoError(t, err, "cursor for expiry")
	if expiringPage.NextCursor == "" {
		t.Fatal("expected cursor")
	}
	e.clock.Advance(e.cfg.CursorTTL + time.Second)
	if _, err := e.svc.QueryAudit(e.ctx, owner, app.AuditQueryInput{Cursor: expiringPage.NextCursor}); !domain.IsCode(err, domain.ProblemInvalidCursor) {
		t.Fatalf("expired cursor accepted: %v", err)
	}
	// Chain verifies before tampering.
	e.clock.Advance(-e.cfg.CursorTTL - time.Second)
	testutil.RequireNoError(t, e.svc.VerifyAudit(e.ctx, owner), "verify audit chain")
	// Forged row (bad chain_seq/hash) is detected by VerifyAudit.
	now := e.clock.Now().Add(time.Minute)
	forgedID := mustID(t)
	_, err = e.st.DB().ExecContext(e.ctx, `INSERT INTO audit_events
		(id, tenant_id, ts, actor_type, action, resource_type, outcome, user_agent, metadata, chain_seq, prev_hash, event_hash)
		VALUES (?, ?, ?, 'admin', 'forged.event', 'x', 'success', '', '{}', 0, 'bad', 'bad')`,
		string(forgedID), string(e.boot.TenantID), domain.FormatTimestamp(now))
	testutil.RequireNoError(t, err, "insert forged audit row")
	if err := e.svc.VerifyAudit(e.ctx, owner); !domain.IsCode(err, domain.ProblemChecksumMismatch) {
		t.Fatalf("forged audit row undetected: %v", err)
	}
	_ = created
}

func TestAuditMetadataSanitizationAndTransactionalRollback(t *testing.T) {
	e := newTestEnv(t)
	owner, _ := e.ownerPrincipalAndPassword()
	const canary = "CANARY_SUPER_SECRET_VALUE_9f3a"
	rawMetadata := `{"password":"` + canary + `","nested":{"token":"` + canary + `","safe":"ok"},"note":"password=` + canary + `","auth":"Bearer ` + canary + `","list":["public-entry"]}`
	ev, err := e.svc.AppendAudit(e.ctx, domain.AuditAppend{
		TenantID: &e.boot.TenantID, ActorType: domain.ActorAdmin, Action: "test.redact", ResourceType: "test",
		Outcome: domain.AuditSuccess, Metadata: rawMetadata,
	})
	testutil.RequireNoError(t, err, "append redacted audit")
	if strings.Contains(ev.Metadata, canary) {
		t.Fatalf("secret canary persisted in audit metadata: %s", ev.Metadata)
	}
	var parsed map[string]any
	testutil.RequireNoError(t, json.Unmarshal([]byte(ev.Metadata), &parsed), "sanitized metadata must be valid JSON")
	if parsed["password"] != "[REDACTED]" {
		t.Fatalf("password key not redacted: %v", parsed["password"])
	}
	if parsed["note"] != "password=[REDACTED]" {
		t.Fatalf("secret pattern in string not redacted: %v", parsed["note"])
	}
	nested := parsed["nested"].(map[string]any)
	if nested["token"] != "[REDACTED]" || nested["safe"] != "ok" {
		t.Fatalf("nested sanitization wrong: %+v", nested)
	}
	if parsed["auth"] != "Bearer [REDACTED]" {
		t.Fatalf("bearer token not redacted: %v", parsed["auth"])
	}
	// Invalid metadata is rejected by domain validation (not silently stored).
	if _, err := e.svc.AppendAudit(e.ctx, domain.AuditAppend{
		TenantID: &e.boot.TenantID, ActorType: domain.ActorAdmin, Action: "test.bad", ResourceType: "test",
		Outcome: domain.AuditSuccess, Metadata: "not-json",
	}); !domain.IsCode(err, domain.ProblemValidationFailed) {
		t.Fatalf("invalid audit metadata accepted: %v", err)
	}
	// Transactional rollback: failed CreateAdmin leaves no admin row and no audit event.
	adminsBefore, err := e.svc.ListAdmins(e.ctx, owner)
	testutil.RequireNoError(t, err, "list admins before")
	badRole := domain.ID(mustID(t))
	if _, _, err := e.svc.CreateAdmin(e.ctx, owner, app.CreateAdminInput{Username: "rollback-user", RoleIDs: []domain.ID{badRole}}); !domain.IsCode(err, domain.ProblemNotFound) {
		t.Fatalf("create admin with unknown role: %v", err)
	}
	adminsAfter, err := e.svc.ListAdmins(e.ctx, owner)
	testutil.RequireNoError(t, err, "list admins after")
	if len(adminsAfter) != len(adminsBefore) {
		t.Fatalf("failed CreateAdmin leaked admin row: before=%d after=%d", len(adminsBefore), len(adminsAfter))
	}
	for _, ev := range e.allAuditEvents() {
		if ev.Action == "admin.create" && ev.ResourceType == "administrator" && ev.Outcome == domain.AuditSuccess {
			t.Fatalf("rolled-back admin.create audit leaked: %+v", ev)
		}
	}
	// Failed login is audited with failure outcome and no password canary.
	_, _ = e.svc.Login(app.WithRequestMeta(e.ctx, app.RequestMeta{RequestID: "req_fail_login", ClientIP: "192.0.2.44", UserAgent: "ua"}), app.LoginInput{Username: "owner", Password: canary})
	page, err := e.svc.QueryAudit(e.ctx, owner, app.AuditQueryInput{Action: "auth.login", Outcome: "failure"})
	testutil.RequireNoError(t, err, "query failures")
	if len(page.Events) == 0 || page.Events[0].RequestID == nil || *page.Events[0].RequestID != "req_fail_login" {
		t.Fatalf("failed login audit missing request metadata: %+v", page.Events)
	}
	all := append(e.allAuditEvents(), ev)
	assertNoSecretInAudit(t, all, canary)
}

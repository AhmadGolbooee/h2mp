package domain_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/testutil"
)

func TestUUIDv7(t *testing.T) {
	ts := time.Date(2026, 12, 20, 12, 34, 56, 789000000, time.UTC)
	entropy := []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a}
	id1, err := domain.NewIDAt(ts, entropy)
	testutil.RequireNoError(t, err, "new id at")
	id2, err := domain.NewIDAt(ts, entropy)
	testutil.RequireNoError(t, err, "new id at repeat")
	testutil.RequireEqual(t, id1, id2, "deterministic UUIDv7")
	if !id1.Valid() {
		t.Fatalf("generated ID invalid: %s", id1)
	}
	parsed, err := domain.ParseID(string(id1))
	testutil.RequireNoError(t, err, "parse id")
	testutil.RequireEqual(t, parsed, id1, "parsed id")
	gotTime, err := id1.Time()
	testutil.RequireNoError(t, err, "id time")
	if gotTime.UnixMilli() != ts.UnixMilli() {
		t.Fatalf("id time=%v, want millis %d", gotTime, ts.UnixMilli())
	}
	// Version nibble is 7 and variant is RFC 9562.
	testutil.RequireEqual(t, string(id1)[14], byte('7'), "version nibble")
	if !strings.ContainsRune("89ab", rune(string(id1)[19])) {
		t.Fatalf("variant nibble unexpected: %s", string(id1))
	}
	other, err := domain.NewIDAt(ts, []byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa})
	testutil.RequireNoError(t, err, "new id other entropy")
	if other == id1 {
		t.Fatal("different entropy produced same ID")
	}
	// Random generator works and is valid.
	randomID, err := domain.NewID()
	testutil.RequireNoError(t, err, "new random id")
	if !randomID.Valid() {
		t.Fatalf("random ID invalid: %s", randomID)
	}
	// Invalid forms.
	for _, bad := range []string{"", "not-a-uuid", "0190f0e0-0000-4000-8000-000000000001", "0190f0e0-0000-7000-0000-000000000001", "0190f0e0-0000-7000-c000-000000000001"} {
		if domain.ID(bad).Valid() {
			t.Fatalf("invalid ID %q accepted", bad)
		}
	}
	if _, err := domain.NewIDAt(ts, []byte{1, 2, 3}); !domain.IsCode(err, domain.ProblemValidationFailed) {
		t.Fatalf("short entropy error=%v, want validation_failed", err)
	}
}

func TestValidators(t *testing.T) {
	validUsernames := []string{"abc", "alice", "Alice_01", "a-b.c"}
	for _, u := range validUsernames {
		testutil.RequireNoError(t, domain.ValidateUsername("username", u), "valid username "+u)
	}
	for _, u := range []string{"ab", "a", "-alice", "alice-", "bad user", "user@example.com", strings.Repeat("a", 65)} {
		if err := domain.ValidateUsername("username", u); !domain.IsCode(err, domain.ProblemValidationFailed) {
			t.Fatalf("invalid username %q accepted: %v", u, err)
		}
	}
	for _, slug := range []string{"abc", "tenant-a", "a1-b2"} {
		testutil.RequireNoError(t, domain.ValidateTenantSlug(slug), "valid slug "+slug)
	}
	for _, slug := range []string{"ab", "Tenant-A", "-abc", "abc-", "a_b", strings.Repeat("a", 64)} {
		if err := domain.ValidateTenantSlug(slug); err == nil {
			t.Fatalf("invalid slug %q accepted", slug)
		}
	}
	for _, name := range []string{"a", "node-1", "h2mp"} {
		testutil.RequireNoError(t, domain.ValidateInstanceName(name), "valid instance name "+name)
	}
	for _, name := range []string{"", "Node", "-node", "node_1", strings.Repeat("a", 33)} {
		if err := domain.ValidateInstanceName(name); err == nil {
			t.Fatalf("invalid instance name %q accepted", name)
		}
	}
	testutil.RequireNoError(t, domain.ValidateUnitName("h2mp-instance@node-1.service"), "valid unit")
	for _, unit := range []string{"ssh.service", "h2mp-instance@Node.service", "h2mp-instance@node-1.service;rm", "h2mp-instance@node-1"} {
		if err := domain.ValidateUnitName(unit); err == nil {
			t.Fatalf("invalid unit %q accepted", unit)
		}
	}
	for _, p := range []string{"/etc/h2mp/instances/node-1/config.yaml", "/var/lib/h2mp/master.key"} {
		testutil.RequireNoError(t, domain.ValidatePath("path", p), "valid path "+p)
	}
	for _, p := range []string{"", "relative/path", "/etc/../etc/passwd", "/etc//h2mp", "/etc/h2mp/", "/etc/h2mp\\config", "/etc/\x00bad", strings.Repeat("/a", 3000)} {
		if err := domain.ValidatePath("path", p); err == nil {
			t.Fatalf("invalid path %q accepted", p)
		}
	}
	testutil.RequireNoError(t, domain.ValidateSHA256Hex("digest", strings.Repeat("a", 64)), "valid digest")
	for _, d := range []string{"", "abc", strings.Repeat("A", 64), strings.Repeat("g", 64), strings.Repeat("a", 63)} {
		if err := domain.ValidateSHA256Hex("digest", d); err == nil {
			t.Fatalf("invalid digest %q accepted", d)
		}
	}
	if err := domain.ValidateNonNegativeBytes("bytes", -1); err == nil {
		t.Fatal("negative bytes accepted")
	}
	testutil.RequireNoError(t, domain.ValidateNonNegativeBytes("bytes", 0), "zero bytes")
	if err := domain.ValidatePositiveBytes("limit", 0); err == nil {
		t.Fatal("zero positive bytes accepted")
	}
	testutil.RequireNoError(t, domain.ValidatePortRange("ports", 443, 443), "valid port range")
	for _, pair := range [][2]int{{0, 10}, {10, 9}, {1, 65536}} {
		if err := domain.ValidatePortRange("ports", pair[0], pair[1]); err == nil {
			t.Fatalf("invalid port range %v accepted", pair)
		}
	}
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	if err := domain.ValidateTimeRange("range", now.Add(time.Second), now); err == nil {
		t.Fatal("reversed time range accepted")
	}
	testutil.RequireNoError(t, domain.ValidateTimeRange("range", now, now), "equal time range")
	if err := domain.ValidateJSONObject("json", "[]", false); err == nil {
		t.Fatal("JSON array accepted as object")
	}
	testutil.RequireNoError(t, domain.ValidateJSONObject("json", "{}", false), "empty JSON object")
	testutil.RequireNoError(t, domain.ValidateJSONObject("json", "", true), "empty allowed")
}

func TestSecretRedaction(t *testing.T) {
	secret := domain.Secret([]byte("canary-secret-value"))
	if secret.String() != "[REDACTED]" || secret.GoString() != "[REDACTED]" {
		t.Fatalf("secret not redacted: %s / %s", secret.String(), secret.GoString())
	}
	raw, err := json.Marshal(secret)
	testutil.RequireNoError(t, err, "marshal secret")
	testutil.RequireEqual(t, string(raw), `"[REDACTED]"`, "secret json redaction")
	if bytes.Contains(raw, []byte("canary")) {
		t.Fatal("secret leaked in JSON")
	}
	copied := secret.Bytes()
	copied[0] = 'X'
	if string(secret.Bytes()) != "canary-secret-value" {
		t.Fatal("Secret.Bytes did not return a copy")
	}
}

func TestQuotaWindows(t *testing.T) {
	anchor := time.Date(2026, 1, 15, 4, 30, 0, 0, time.UTC) // 15th at 04:30 UTC
	t.Run("daily", func(t *testing.T) {
		now := time.Date(2026, 3, 10, 3, 0, 0, 0, time.UTC)
		start, end, err := domain.QuotaWindow(domain.QuotaDaily, anchor, now)
		testutil.RequireNoError(t, err, "daily window")
		testutil.RequireEqual(t, start, time.Date(2026, 3, 9, 4, 30, 0, 0, time.UTC), "daily start")
		testutil.RequireEqual(t, end, time.Date(2026, 3, 10, 4, 30, 0, 0, time.UTC), "daily end")
		now = time.Date(2026, 3, 10, 5, 0, 0, 0, time.UTC)
		start, end, err = domain.QuotaWindow(domain.QuotaDaily, anchor, now)
		testutil.RequireNoError(t, err, "daily window after reset")
		testutil.RequireEqual(t, start, time.Date(2026, 3, 10, 4, 30, 0, 0, time.UTC), "daily start after reset")
		testutil.RequireEqual(t, end, time.Date(2026, 3, 11, 4, 30, 0, 0, time.UTC), "daily end after reset")
	})
	t.Run("weekly", func(t *testing.T) {
		// Anchor 2026-01-15 is Thursday; now 2026-03-10 is Tuesday.
		now := time.Date(2026, 3, 10, 3, 0, 0, 0, time.UTC)
		start, end, err := domain.QuotaWindow(domain.QuotaWeekly, anchor, now)
		testutil.RequireNoError(t, err, "weekly window")
		testutil.RequireEqual(t, start.Weekday(), time.Thursday, "weekly start weekday")
		testutil.RequireEqual(t, end.Sub(start), 7*24*time.Hour, "weekly length")
		if !start.After(now.Add(-7*24*time.Hour)) || start.After(now) {
			t.Fatalf("weekly start %v not within previous 7 days of %v", start, now)
		}
	})
	t.Run("monthly and month-end clamp", func(t *testing.T) {
		monthAnchor := time.Date(2026, 1, 31, 2, 0, 0, 0, time.UTC)
		now := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
		start, end, err := domain.QuotaWindow(domain.QuotaMonthly, monthAnchor, now)
		testutil.RequireNoError(t, err, "monthly window")
		testutil.RequireEqual(t, start, time.Date(2026, 2, 28, 2, 0, 0, 0, time.UTC), "monthly clamped start")
		testutil.RequireEqual(t, end, time.Date(2026, 3, 31, 2, 0, 0, 0, time.UTC), "monthly clamped end")
		leapNow := time.Date(2028, 3, 1, 0, 0, 0, 0, time.UTC)
		start, end, err = domain.QuotaWindow(domain.QuotaMonthly, monthAnchor, leapNow)
		testutil.RequireNoError(t, err, "leap monthly window")
		testutil.RequireEqual(t, start, time.Date(2028, 2, 29, 2, 0, 0, 0, time.UTC), "leap clamped start")
		testutil.RequireEqual(t, end, time.Date(2028, 3, 31, 2, 0, 0, 0, time.UTC), "leap clamped end")
	})
	t.Run("total and invalid", func(t *testing.T) {
		start, end, err := domain.QuotaWindow(domain.QuotaTotal, time.Time{}, time.Now())
		testutil.RequireNoError(t, err, "total window")
		if !start.IsZero() || !end.IsZero() {
			t.Fatal("total window should have zero boundaries")
		}
		if _, _, err := domain.QuotaWindow(domain.QuotaPeriod("yearly"), anchor, time.Now()); err == nil {
			t.Fatal("invalid quota period accepted")
		}
		if _, _, err := domain.QuotaWindow(domain.QuotaDaily, time.Time{}, time.Now()); err == nil {
			t.Fatal("zero anchor accepted")
		}
	})
}

func TestStateMachines(t *testing.T) {
	validTask := [][2]domain.OperationTaskStatus{
		{domain.TaskQueued, domain.TaskLeased},
		{domain.TaskLeased, domain.TaskDispatched},
		{domain.TaskDispatched, domain.TaskRunning},
		{domain.TaskRunning, domain.TaskSucceeded},
		{domain.TaskRunning, domain.TaskFailed},
		{domain.TaskRunning, domain.TaskRollingBack},
		{domain.TaskRollingBack, domain.TaskRolledBack},
		{domain.TaskRollingBack, domain.TaskFailedRollback},
		{domain.TaskQueued, domain.TaskCancelled},
	}
	for _, pair := range validTask {
		testutil.RequireNoError(t, domain.ValidateOperationTaskTransition(pair[0], pair[1]), "valid task transition")
	}
	invalidTask := [][2]domain.OperationTaskStatus{
		{domain.TaskQueued, domain.TaskRunning},
		{domain.TaskSucceeded, domain.TaskFailed},
		{domain.TaskFailedRollback, domain.TaskQueued},
		{domain.TaskRolledBack, domain.TaskSucceeded},
	}
	for _, pair := range invalidTask {
		if err := domain.ValidateOperationTaskTransition(pair[0], pair[1]); !domain.IsCode(err, domain.ProblemConflict) {
			t.Fatalf("invalid task transition %s->%s: got %v, want conflict", pair[0], pair[1], err)
		}
	}
	if !domain.TaskSucceeded.IsTerminal() || !domain.TaskFailedRollback.IsTerminal() || domain.TaskRunning.IsTerminal() {
		t.Fatal("task terminal classification incorrect")
	}
	testutil.Require(t, domain.CredentialActive.CanTransitionTo(domain.CredentialRevoked), "credential active->revoked")
	if domain.CredentialRevoked.CanTransitionTo(domain.CredentialActive) {
		t.Fatal("credential revoked->active should be invalid")
	}
	testutil.Require(t, domain.BackupCreating.CanTransitionTo(domain.BackupCompleted), "backup creating->completed")
	testutil.Require(t, domain.BackupCompleted.CanTransitionTo(domain.BackupVerified), "backup completed->verified")
	if domain.BackupDeleted.CanTransitionTo(domain.BackupCompleted) {
		t.Fatal("backup deleted->completed should be invalid")
	}
	testutil.Require(t, domain.RestorePlanned.CanTransitionTo(domain.RestoreValidating), "restore planned->validating")
	testutil.Require(t, domain.RestoreApplying.CanTransitionTo(domain.RestoreRolledBack), "restore applying->rolled_back")
	if domain.RestoreSucceeded.CanTransitionTo(domain.RestoreFailed) {
		t.Fatal("restore succeeded->failed should be invalid")
	}
}

func TestAuditHashCanonicalAndValidation(t *testing.T) {
	tenant := domain.ID("0190f0e0-0000-7000-8000-000000000001")
	ts := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	base := domain.AuditEvent{
		ID: domain.ID("0190f0e0-0000-7000-8000-000000000002"), TenantID: &tenant, TS: ts,
		ActorType: domain.ActorAdmin, Action: "instance.create", ResourceType: "instance",
		Outcome: domain.AuditSuccess, Metadata: `{"b":2,"a":1}`,
	}
	hash1, err := domain.ComputeAuditEventHash(base)
	testutil.RequireNoError(t, err, "hash base")
	reordered := base
	reordered.Metadata = `{"a":1,"b":2}`
	hash2, err := domain.ComputeAuditEventHash(reordered)
	testutil.RequireNoError(t, err, "hash reordered metadata")
	testutil.RequireEqual(t, hash1, hash2, "metadata canonicalization")
	chained := base
	chained.PrevHash = hash1
	hash3, err := domain.ComputeAuditEventHash(chained)
	testutil.RequireNoError(t, err, "hash chained")
	if hash3 == hash1 {
		t.Fatal("prev_hash did not change event hash")
	}
	invalid := base
	invalid.Action = ""
	if _, err := domain.ComputeAuditEventHash(invalid); !domain.IsCode(err, domain.ProblemValidationFailed) {
		t.Fatalf("invalid audit event error=%v, want validation_failed", err)
	}
	if _, err := domain.ComputeAuditEventHash(base); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestIdentityAndTaskModelValidation(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	tenant := domain.Tenant{ID: domain.ID("0190f0e0-0000-7000-8000-000000000010"), Slug: "tenant-a", Name: "Tenant A", Status: domain.TenantActive, Settings: "{}", CreatedAt: now, UpdatedAt: now}
	testutil.RequireNoError(t, tenant.Validate(), "valid tenant")
	badTenant := tenant
	badTenant.Slug = "Bad Slug"
	if err := badTenant.Validate(); err == nil {
		t.Fatal("invalid tenant accepted")
	}
	admin := domain.Administrator{
		ID: domain.ID("0190f0e0-0000-7000-8000-000000000011"), TenantID: tenant.ID, Username: "alice",
		DisplayName: "Alice", PasswordHash: "hash", Status: domain.AdministratorActive,
		Locale: "en", CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	testutil.RequireNoError(t, admin.Validate(), "valid admin")
	badAdmin := admin
	badAdmin.Username = "a"
	if err := badAdmin.Validate(); err == nil {
		t.Fatal("invalid admin username accepted")
	}
	task := domain.OperationTask{
		ID: domain.ID("0190f0e0-0000-7000-8000-000000000012"), TenantID: tenant.ID, Type: "config.apply",
		TargetType: "instance", TargetID: "target-1", Parameters: "{}", Preconditions: "{}",
		Status: domain.TaskQueued, MaxAttempts: 3, CreatedAt: now,
	}
	testutil.RequireNoError(t, task.Validate(), "valid task")
	badTask := task
	badTask.Parameters = "[]"
	if err := badTask.Validate(); err == nil {
		t.Fatal("non-object task parameters accepted")
	}
	event := domain.TrafficUsageEvent{
		ID: domain.ID("0190f0e0-0000-7000-8000-000000000013"), TenantID: tenant.ID,
		UserID: domain.ID("0190f0e0-0000-7000-8000-000000000014"), InstanceID: domain.ID("0190f0e0-0000-7000-8000-000000000015"),
		ServerID: domain.ID("0190f0e0-0000-7000-8000-000000000016"), AgentID: domain.ID("0190f0e0-0000-7000-8000-000000000017"),
		AgentSequence: 1, EventID: "evt-1", TxBytes: 1, RxBytes: 2, PayloadHash: "hash-1",
		WindowStart: now, WindowEnd: now.Add(time.Second), ReceivedAt: now,
	}
	testutil.RequireNoError(t, event.Validate(), "valid usage event")
	badEvent := event
	badEvent.TxBytes = -1
	if err := badEvent.Validate(); err == nil {
		t.Fatal("negative usage event accepted")
	}
	if domain.CodeOf(errors.New("plain")) != "" || domain.CodeOf(nil) != "" {
		t.Fatal("CodeOf plain/nil should be empty")
	}
}

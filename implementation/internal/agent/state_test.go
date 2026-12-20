package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testStateDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "state")
	if err := prepareStateDir(dir); err != nil {
		t.Fatalf("prepare state dir: %v", err)
	}
	return dir
}

func validTestConfig(t *testing.T) Config {
	t.Helper()
	base := t.TempDir()
	cfg := DefaultConfig()
	cfg.ServerSocket = filepath.Join(base, "agent.sock")
	cfg.HelperSocket = filepath.Join(base, "helper.sock")
	cfg.StateDir = filepath.Join(base, "state")
	cfg.PollWaitSeconds = 0
	cfg.RequestTimeoutSeconds = 2
	cfg.HelperTimeoutSeconds = 2
	cfg.HeartbeatIntervalSeconds = 5
	cfg.MaxBackoffSeconds = 1
	return cfg
}

func TestConfigStrictValidationAndLoading(t *testing.T) {
	if err := DefaultConfig().Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	cfg := validTestConfig(t)
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	path := filepath.Join(t.TempDir(), "agent.json")
	data, _ := json.Marshal(cfg)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadConfig(path)
	if err != nil || loaded != cfg {
		t.Fatalf("load config: %+v err=%v", loaded, err)
	}

	rejectCases := []Config{
		func() Config { c := cfg; c.ServerSocket = "relative.sock"; return c }(),
		func() Config { c := cfg; c.HelperSocket = cfg.ServerSocket; return c }(),
		func() Config { c := cfg; c.StateDir = string(filepath.Separator); return c }(),
		func() Config { c := cfg; c.RequestTimeoutSeconds = 0; return c }(),
		func() Config { c := cfg; c.RequestTimeoutSeconds = 500; return c }(),
		func() Config { c := cfg; c.HelperTimeoutSeconds = 500; return c }(),
		func() Config { c := cfg; c.HeartbeatIntervalSeconds = 1; return c }(),
		func() Config { c := cfg; c.PollWaitSeconds = 26; return c }(),
		func() Config { c := cfg; c.PollWaitSeconds = -1; return c }(),
		func() Config { c := cfg; c.MaxBackoffSeconds = 0; return c }(),
		func() Config { c := cfg; c.LogLevel = "trace"; return c }(),
		func() Config { c := cfg; c.StateDir = cfg.StateDir + "/../x"; return c }(),
	}
	for i, bad := range rejectCases {
		if err := bad.Validate(); err == nil {
			t.Fatalf("invalid config case %d accepted: %+v", i, bad)
		}
	}
	rejectFiles := []string{
		`{}`,
		`{"server_socket":"` + strings.ReplaceAll(cfg.ServerSocket, `\`, `\\`) + `","unknown":true}`,
		strings.TrimSuffix(string(data), "}") + `,"log_level":"debug"}`,
		`{"server_socket":"` + strings.ReplaceAll(cfg.ServerSocket, `\`, `\\`) + `","server_socket":"/x"}`,
		strings.Repeat(" ", MaxConfigBytes+10),
	}
	for i, raw := range rejectFiles {
		badPath := filepath.Join(t.TempDir(), "bad.json")
		if err := os.WriteFile(badPath, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadConfig(badPath); err == nil {
			t.Fatalf("invalid config file case %d accepted", i)
		}
	}
	if _, err := LoadConfig(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("missing config accepted")
	}
	// Corrupt identity fails closed.
	if _, _, err := loadIdentityFrom(t.TempDir()); err == nil {
		t.Fatal("corrupt identity accepted")
	}
}

func loadIdentityFrom(dir string) (identityState, bool, error) {
	if err := os.WriteFile(filepath.Join(dir, "identity.json"), []byte("{bad"), 0o600); err != nil {
		return identityState{}, false, err
	}
	return loadIdentity(dir)
}

func TestIdentityRoundTripAndValidation(t *testing.T) {
	dir := testStateDir(t)
	if _, ok, err := loadIdentity(dir); err != nil || ok {
		t.Fatalf("missing identity: ok=%v err=%v", ok, err)
	}
	id := identityState{AgentID: "01a29353-a430-7bfd-a025-9b6112dd3dc3", ServerID: "01a29353-a430-7bfd-a025-9b6112dd3dc4", TenantID: "01a29353-a430-7bfd-a025-9b6112dd3dc5"}
	if err := saveIdentity(dir, id); err != nil {
		t.Fatal(err)
	}
	got, ok, err := loadIdentity(dir)
	if err != nil || !ok || got != id {
		t.Fatalf("identity roundtrip: %+v ok=%v err=%v", got, ok, err)
	}
	if err := saveIdentity(dir, identityState{AgentID: "bad"}); err == nil {
		t.Fatal("invalid identity saved")
	}
}

func TestJournalRecoveryReplayFailClosedAndPersistence(t *testing.T) {
	dir := testStateDir(t)
	fixed := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	now := func() time.Time { return fixed }
	j, err := OpenJournal(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	taskID := "01a29353-a430-7bfd-a025-9b6112dd3d01"
	entry := JournalEntry{TaskID: taskID, Attempt: 1, AssignmentID: "assignment-1", LeaseID: "lease-1", Type: "test.helper_ping"}
	if err := j.PutValidated(entry); err != nil {
		t.Fatal(err)
	}
	if got, ok := j.Lookup(taskID, 1); !ok || got.Status != JournalValidated {
		t.Fatalf("validated lookup: %+v ok=%v", got, ok)
	}
	if decision := j.InspectRecovery(taskID, 1); decision.Action != RecoveryExecute {
		t.Fatalf("validated recovery: %+v", decision)
	}
	if err := j.MarkExecuting(taskID, 1); err != nil {
		t.Fatal(err)
	}
	// Reopen simulates a crash mid-execution: must fail closed, never re-execute.
	reopened, err := OpenJournal(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	decision := reopened.InspectRecovery(taskID, 1)
	if decision.Action != RecoveryFailClosed || decision.Entry.Status != JournalExecuting {
		t.Fatalf("crash recovery not fail-closed: %+v", decision)
	}
	if d2 := reopened.InspectRecovery(taskID, 2); d2.Action != RecoveryFailClosed {
		t.Fatalf("later attempt crash recovery not fail-closed: %+v", d2)
	}
	outcome := failureOutcome("permanent", "journal_incomplete_execution", "execution interrupted; manual intervention required")
	if err := reopened.MarkCompleted(taskID, 1, nil, outcome.ErrorClass, outcome.ErrorCode, outcome.ErrorMessage); err != nil {
		t.Fatal(err)
	}
	if d := reopened.InspectRecovery(taskID, 1); d.Action != RecoveryReplay || d.Source.ErrorCode != "journal_incomplete_execution" {
		t.Fatalf("fail-closed completion not replayable: %+v", d)
	}
	if pending := reopened.PendingCompleted(); len(pending) != 1 || pending[0].Result != nil {
		t.Fatalf("pending completed: %+v", pending)
	}
	if err := reopened.MarkTaskReported(taskID); err != nil {
		t.Fatal(err)
	}
	if pending := reopened.PendingCompleted(); len(pending) != 0 {
		t.Fatalf("reported entry still pending: %+v", pending)
	}

	// Completed prior attempt replays a stored success for a redelivered attempt.
	task2 := "01a29353-a430-7bfd-a025-9b6112dd3d02"
	if err := reopened.PutValidated(JournalEntry{TaskID: task2, Attempt: 1, AssignmentID: "a", LeaseID: "l1"}); err != nil {
		t.Fatal(err)
	}
	if err := reopened.MarkExecuting(task2, 1); err != nil {
		t.Fatal(err)
	}
	if err := reopened.MarkCompleted(task2, 1, json.RawMessage(`{"echo":"stored"}`), "", "", ""); err != nil {
		t.Fatal(err)
	}
	d := reopened.InspectRecovery(task2, 2)
	if d.Action != RecoveryReplay || d.Source.Attempt != 1 || string(d.Source.Result) != `{"echo":"stored"}` {
		t.Fatalf("replay from prior attempt: %+v", d)
	}
	// A crash after persisting validated for attempt 2 but before storing its
	// replayed completion must still replay the prior stored result and never
	// re-execute the task.
	if err := reopened.PutValidated(JournalEntry{TaskID: task2, Attempt: 2, AssignmentID: "a2", LeaseID: "l2"}); err != nil {
		t.Fatal(err)
	}
	if d := reopened.InspectRecovery(task2, 2); d.Action != RecoveryReplay || d.Source.Attempt != 1 {
		t.Fatalf("validated attempt 2 with prior completion should replay: %+v", d)
	}
	task3 := "01a29353-a430-7bfd-a025-9b6112dd3d03"
	if err := reopened.PutValidated(JournalEntry{TaskID: task3, Attempt: 1, AssignmentID: "a3", LeaseID: "l3"}); err != nil {
		t.Fatal(err)
	}
	if d := reopened.InspectRecovery(task3, 1); d.Action != RecoveryExecute {
		t.Fatalf("fresh validated attempt should execute: %+v", d)
	}
	// Duplicate journal entries/corruption fail closed at load.
	if err := os.WriteFile(filepath.Join(dir, "journal.json"), []byte(`{"entries":[{"task_id":"bad"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenJournal(dir, now); err == nil {
		t.Fatal("corrupt journal accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, "journal.json"), []byte(`{"entries":[`+
		`{"task_id":"`+taskID+`","attempt":1,"status":"completed","updated_at":"2026-12-20T12:00:00Z"},`+
		`{"task_id":"`+taskID+`","attempt":1,"status":"completed","updated_at":"2026-12-20T12:00:00Z"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenJournal(dir, now); err == nil {
		t.Fatal("duplicate journal entries accepted")
	}
}

func TestJournalPrunesCompletedAndBoundsCapacity(t *testing.T) {
	dir := testStateDir(t)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	j, err := OpenJournal(dir, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	j.max = 2
	for i := 1; i <= 2; i++ {
		id := "01a29353-a430-7bfd-a025-9b6112dd3e0" + string(rune('0'+i))
		if err := j.PutValidated(JournalEntry{TaskID: id, Attempt: 1}); err != nil {
			t.Fatal(err)
		}
		if err := j.MarkCompleted(id, 1, nil, "", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	id3 := "01a29353-a430-7bfd-a025-9b6112dd3e03"
	if err := j.PutValidated(JournalEntry{TaskID: id3, Attempt: 1}); err != nil {
		t.Fatal(err)
	}
	if j.Len() != 2 {
		t.Fatalf("journal len=%d want 2", j.Len())
	}
	// Two active validated entries at cap cannot be pruned.
	if err := j.PutValidated(JournalEntry{TaskID: "01a29353-a430-7bfd-a025-9b6112dd3e04", Attempt: 1}); err != nil {
		// Only one active entry exists; it may prune the other completed entry.
		t.Fatal(err)
	}
	j.max = 1
	if err := j.PutValidated(JournalEntry{TaskID: "01a29353-a430-7bfd-a025-9b6112dd3e05", Attempt: 1}); err == nil {
		t.Fatal("journal capacity with only active entries not enforced")
	}
}

func TestAuditBufferBoundedPersistenceAndValidation(t *testing.T) {
	dir := testStateDir(t)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	buf, err := OpenAuditBuffer(dir, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxAuditEvents+10; i++ {
		taskID := ""
		if i%2 == 0 {
			taskID = "01a29353-a430-7bfd-a025-9b6112dd3f01"
		}
		if err := buf.Append(LocalAuditEvent{Event: "assignment.completed", TaskID: taskID, Attempt: 1, Outcome: "success", Code: "ok"}); err != nil {
			t.Fatal(err)
		}
	}
	if buf.PendingCount() != MaxAuditEvents {
		t.Fatalf("audit pending=%d want %d", buf.PendingCount(), MaxAuditEvents)
	}
	snap := buf.Snapshot()
	if len(snap) != MaxAuditEvents || snap[0].TS.IsZero() {
		t.Fatalf("unexpected snapshot len=%d", len(snap))
	}
	reopened, err := OpenAuditBuffer(dir, func() time.Time { return now })
	if err != nil || reopened.PendingCount() != MaxAuditEvents {
		t.Fatalf("audit reopen: count=%d err=%v", reopened.PendingCount(), err)
	}
	for _, bad := range []LocalAuditEvent{
		{Event: "Bad Event", Outcome: "success"},
		{Event: "x", Outcome: "other"},
		{Event: "x", Outcome: "success", TaskID: "bad"},
		{Event: "x", Outcome: "success", Code: "BAD CODE"},
	} {
		if err := reopened.Append(bad); err == nil {
			t.Fatalf("invalid audit event accepted: %+v", bad)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "audit-buffer.json"), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenAuditBuffer(dir, func() time.Time { return now }); err == nil {
		t.Fatal("corrupt audit buffer accepted")
	}
}

func TestStateCacheIntegrityBoundsAndPersistence(t *testing.T) {
	dir := testStateDir(t)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	cache, err := OpenStateCache(dir, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Get("instance-1"); err == nil {
		t.Fatal("missing cache entry returned no error")
	}
	state, err := cache.Put("instance-1", 3, json.RawMessage(`{"generation":3,"value":"x"}`))
	if err != nil || state.SHA256 == "" || state.Generation != 3 {
		t.Fatalf("cache put: %+v err=%v", state, err)
	}
	got, err := cache.Get("instance-1")
	if err != nil || string(got.Payload) != string(state.Payload) || got.SHA256 != state.SHA256 {
		t.Fatalf("cache get: %+v err=%v", got, err)
	}
	for _, bad := range []struct {
		id  string
		gen int64
		raw json.RawMessage
	}{
		{"../escape", 1, json.RawMessage(`{}`)},
		{"instance-1", -1, json.RawMessage(`{}`)},
		{"instance-1", 1, json.RawMessage(`[]`)},
		{"instance-1", 1, json.RawMessage(`not-json`)},
	} {
		if _, err := cache.Put(bad.id, bad.gen, bad.raw); err == nil {
			t.Fatalf("invalid cache put accepted: %+v", bad)
		}
	}
	big := json.RawMessage(`{"x":"` + strings.Repeat("a", MaxDesiredStateBytes) + `"}`)
	if _, err := cache.Put("instance-2", 1, big); err == nil {
		t.Fatal("oversized cache payload accepted")
	}
	// Tampering with the cached payload must fail integrity verification.
	path := filepath.Join(dir, "desired-state", "instance-1.json")
	raw, _ := os.ReadFile(path)
	tampered := strings.Replace(string(raw), `"value":"x"`, `"value":"y"`, 1)
	if tampered == string(raw) {
		t.Fatal("test tamper failed")
	}
	if err := os.WriteFile(path, []byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Get("instance-1"); err == nil {
		t.Fatal("tampered cache accepted")
	}
}

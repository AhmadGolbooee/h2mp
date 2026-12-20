package ops_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

type opsEnv struct {
	t     *testing.T
	st    *sqlite.Store
	eng   *ops.Engine
	clock *testutil.FixedClock
	scope domain.TenantScope
	agent domain.LocalAgent
	ctx   context.Context
}

func newOpsEnv(t *testing.T) *opsEnv {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	clock := testutil.NewFixedClock(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "ops.db"), store.Options{Clock: clock})
	testutil.RequireNoError(t, err, "open sqlite")
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	now := clock.Now().UTC()
	tenant := domain.Tenant{ID: mustID(t), Slug: "ops-tenant", Name: "Ops Tenant", Status: domain.TenantActive, Settings: "{}", CreatedAt: now, UpdatedAt: now}
	testutil.RequireNoError(t, st.Tenants().Create(ctx, tenant), "create tenant")
	scope, err := domain.NewTenantScope(tenant.ID)
	testutil.RequireNoError(t, err, "scope")
	eng, err := ops.New(ops.Options{Store: st, Clock: clock, LeaseDuration: 30 * time.Second, MaxPollWait: 100 * time.Millisecond, MaxPollItems: 4})
	testutil.RequireNoError(t, err, "engine")
	agent, err := eng.EnsureLocalAgent(ctx, "ops-tenant", "local", agentproto.ProtocolVersion, "0.4.0", "linux", "amd64", ops.Capabilities())
	testutil.RequireNoError(t, err, "ensure local agent")
	return &opsEnv{t: t, st: st, eng: eng, clock: clock, scope: scope, agent: agent, ctx: ctx}
}

func mustID(t *testing.T) domain.ID {
	t.Helper()
	id, err := domain.NewID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *opsEnv) enqueue(taskType, targetID string, params string, key *string, maxAttempts int, deadline *time.Time) domain.OperationTask {
	e.t.Helper()
	task, err := e.eng.Enqueue(e.ctx, e.scope, ops.EnqueueInput{
		Type: taskType, TargetType: "server", TargetID: targetID, ServerID: &e.agent.ServerID,
		Parameters: params, IdempotencyKey: key, MaxAttempts: maxAttempts, Deadline: deadline,
	})
	testutil.RequireNoError(e.t, err, "enqueue "+taskType)
	return task
}

func TestRegistryValidation(t *testing.T) {
	for _, tc := range []struct {
		typ, params, pre string
		ok               bool
	}{
		{ops.TaskTestHelperPing, `{}`, `{}`, true},
		{ops.TaskDiagnosticsCollect, `{"topic":"helper"}`, `{}`, true},
		{ops.TaskTestEcho, `{"message":"hello"}`, `{"expected_generation":0}`, true},
		{ops.TaskTestHelperPing, `{"extra":1}`, `{}`, false},
		{ops.TaskDiagnosticsCollect, `{"topic":"/etc/passwd"}`, `{}`, false},
		{ops.TaskTestEcho, `{"message":""}`, `{}`, false},
		{ops.TaskTestEcho, `{"message":"ok","x":1}`, `{}`, false},
		{"config.apply", `{}`, `{}`, false},
		{"exec", `{"argv":["/bin/sh"]}`, `{}`, false},
	} {
		_, err := ops.ValidateTaskParameters(tc.typ, tc.params)
		if (err == nil) != tc.ok {
			t.Fatalf("type=%s params=%s err=%v want ok=%v", tc.typ, tc.params, err, tc.ok)
		}
		if tc.ok {
			if _, err := ops.ValidatePreconditions(tc.pre); err != nil {
				t.Fatalf("preconditions %s rejected: %v", tc.pre, err)
			}
		}
	}
	if _, err := ops.ValidatePreconditions(`{"expected_generation":-1}`); err == nil {
		t.Fatal("negative generation accepted")
	}
	if _, err := ops.ValidatePreconditions(`{"unknown":true}`); err == nil {
		t.Fatal("unknown precondition accepted")
	}
	if err := ops.ValidateTarget("server", "target-1"); err != nil {
		t.Fatalf("valid target rejected: %v", err)
	}
	for _, bad := range []string{"../x", "a b", "", "x/../../y"} {
		if err := ops.ValidateTarget("server", bad); err == nil {
			t.Fatalf("invalid target %q accepted", bad)
		}
	}
	for _, badParams := range []string{"null", "[]", `{"message":"ok"} trailing`, `{"message":"ok","message":"x"}`} {
		if _, err := ops.ValidateTaskParameters(ops.TaskTestEcho, badParams); err == nil {
			t.Fatalf("invalid params %q accepted", badParams)
		}
	}
	canonical, err := ops.CanonicalResult(json.RawMessage(`{"b":2,"a":1}`), 1024)
	if err != nil || canonical != `{"a":1,"b":2}` {
		t.Fatalf("canonical result: %q err=%v", canonical, err)
	}
	for _, badResult := range []json.RawMessage{
		json.RawMessage(`null`), json.RawMessage(`[]`), json.RawMessage(`{"a":1} trailing`),
		json.RawMessage(`{"a":1,"a":2}`), json.RawMessage(`{"a":"` + strings.Repeat("x", 2048) + `"}`),
	} {
		if _, err := ops.CanonicalResult(badResult, 1024); err == nil {
			t.Fatalf("invalid result accepted: %.60s", badResult)
		}
	}
}

func TestEnqueueIdempotencyTargetLockAndAudit(t *testing.T) {
	e := newOpsEnv(t)
	key := "enqueue-idem-1"
	t1 := e.enqueue(ops.TaskTestHelperPing, string(e.agent.ServerID), `{}`, &key, 3, nil)
	t2, err := e.eng.Enqueue(e.ctx, e.scope, ops.EnqueueInput{
		Type: ops.TaskTestHelperPing, TargetType: "server", TargetID: string(e.agent.ServerID), ServerID: &e.agent.ServerID,
		Parameters: `{}`, IdempotencyKey: &key, MaxAttempts: 3,
	})
	testutil.RequireNoError(t, err, "idempotent enqueue")
	if t2.ID != t1.ID {
		t.Fatalf("idempotent enqueue returned different task: %s vs %s", t1.ID, t2.ID)
	}
	_, err = e.eng.Enqueue(e.ctx, e.scope, ops.EnqueueInput{
		Type: ops.TaskTestEcho, TargetType: "server", TargetID: string(e.agent.ServerID), ServerID: &e.agent.ServerID,
		Parameters: `{"message":"different"}`, IdempotencyKey: &key, MaxAttempts: 3,
	})
	if !domain.IsCode(err, domain.ProblemIdempotencyConflict) {
		t.Fatalf("same key different request: %v", err)
	}
	// Active-target lock rejects a second active task on the same target.
	_, err = e.eng.Enqueue(e.ctx, e.scope, ops.EnqueueInput{
		Type: ops.TaskTestEcho, TargetType: "server", TargetID: string(e.agent.ServerID), ServerID: &e.agent.ServerID,
		Parameters: `{"message":"busy"}`,
	})
	if !domain.IsCode(err, domain.ProblemConflict) {
		t.Fatalf("active target lock not enforced: %v", err)
	}
	// Different target is allowed.
	e.enqueue(ops.TaskTestEcho, "target-2", `{"message":"ok"}`, nil, 3, nil)
	// Invalid deadline and max attempts.
	past := e.clock.Now().Add(-time.Second)
	_, err = e.eng.Enqueue(e.ctx, e.scope, ops.EnqueueInput{
		Type: ops.TaskTestEcho, TargetType: "server", TargetID: "target-3", ServerID: &e.agent.ServerID,
		Parameters: `{"message":"ok"}`, Deadline: &past,
	})
	if !domain.IsCode(err, domain.ProblemValidationFailed) {
		t.Fatalf("past deadline accepted: %v", err)
	}
	_, err = e.eng.Enqueue(e.ctx, e.scope, ops.EnqueueInput{
		Type: ops.TaskTestEcho, TargetType: "server", TargetID: "target-3", ServerID: &e.agent.ServerID,
		Parameters: `{"message":"ok"}`, MaxAttempts: 99,
	})
	if !domain.IsCode(err, domain.ProblemValidationFailed) {
		t.Fatalf("oversized max attempts accepted: %v", err)
	}
	listed, err := e.eng.List(e.ctx, e.scope, 10)
	testutil.RequireNoError(t, err, "list")
	if len(listed) != 2 {
		t.Fatalf("list len=%d want 2", len(listed))
	}
	events, err := e.st.Audit().List(e.ctx, &e.scope, 100)
	testutil.RequireNoError(t, err, "list audit")
	found := false
	for _, ev := range events {
		if ev.Action == "operation.enqueued" && ev.ResourceID != nil && *ev.ResourceID == string(t1.ID) {
			found = true
		}
	}
	if !found {
		t.Fatal("operation.enqueued audit missing")
	}
}

func TestPollAckResultDuplicateConflictAndAudit(t *testing.T) {
	e := newOpsEnv(t)
	task := e.enqueue(ops.TaskTestHelperPing, string(e.agent.ServerID), `{}`, nil, 3, nil)
	assignments, err := e.eng.Poll(e.ctx, e.scope, e.agent, 0, 4)
	testutil.RequireNoError(t, err, "poll")
	if len(assignments) != 1 || assignments[0].TaskID != string(task.ID) || assignments[0].Attempt != 1 || assignments[0].LeaseID == "" {
		t.Fatalf("unexpected poll result: %+v", assignments)
	}
	got, err := e.eng.Get(e.ctx, e.scope, task.ID)
	testutil.RequireNoError(t, err, "get task")
	if got.Status != domain.TaskDispatched || got.Attempt != 1 || got.LeaseOwner == nil {
		t.Fatalf("unexpected dispatched task: %+v", got)
	}
	// Wrong agent / wrong lease rejected.
	other := e.agent
	other.AgentID = mustID(t)
	if _, err := e.eng.Ack(e.ctx, e.scope, other, task.ID, 1, assignments[0].LeaseID); !domain.IsCode(err, agentproto.ProblemLeaseMismatch) {
		t.Fatalf("wrong agent ack accepted: %v", err)
	}
	if _, err := e.eng.Ack(e.ctx, e.scope, e.agent, task.ID, 1, "wrong-lease"); !domain.IsCode(err, agentproto.ProblemLeaseMismatch) {
		t.Fatalf("wrong lease ack accepted: %v", err)
	}
	ack, err := e.eng.Ack(e.ctx, e.scope, e.agent, task.ID, 1, assignments[0].LeaseID)
	testutil.RequireNoError(t, err, "ack")
	if ack.Status != string(domain.TaskRunning) || ack.Stored {
		t.Fatalf("unexpected ack: %+v", ack)
	}
	ack2, err := e.eng.Ack(e.ctx, e.scope, e.agent, task.ID, 1, assignments[0].LeaseID)
	testutil.RequireNoError(t, err, "duplicate ack")
	if !ack2.Stored || ack2.Status != string(domain.TaskRunning) {
		t.Fatalf("duplicate ack not idempotent: %+v", ack2)
	}
	result := json.RawMessage(`{"pong":true,"protocol":1}`)
	res, err := e.eng.ReportResult(e.ctx, e.scope, e.agent, ops.ResultInput{TaskID: task.ID, Attempt: 1, LeaseID: assignments[0].LeaseID, Success: true, Result: result})
	testutil.RequireNoError(t, err, "result")
	if res.Status != string(domain.TaskSucceeded) || res.Stored {
		t.Fatalf("unexpected result ack: %+v", res)
	}
	dup, err := e.eng.ReportResult(e.ctx, e.scope, e.agent, ops.ResultInput{TaskID: task.ID, Attempt: 1, LeaseID: assignments[0].LeaseID, Success: true, Result: result})
	testutil.RequireNoError(t, err, "duplicate result")
	if !dup.Stored {
		t.Fatalf("duplicate result not stored: %+v", dup)
	}
	conflict, err := e.eng.ReportResult(e.ctx, e.scope, e.agent, ops.ResultInput{TaskID: task.ID, Attempt: 1, LeaseID: assignments[0].LeaseID, Success: true, Result: json.RawMessage(`{"pong":false}`)})
	if !domain.IsCode(err, agentproto.ProblemDuplicateResult) || conflict.Stored {
		t.Fatalf("conflicting result accepted: %+v err=%v", conflict, err)
	}
	// Duplicate ack after terminal is rejected.
	if _, err := e.eng.Ack(e.ctx, e.scope, e.agent, task.ID, 1, assignments[0].LeaseID); !domain.IsCode(err, agentproto.ProblemTaskTerminal) {
		t.Fatalf("ack after terminal: %v", err)
	}
	// Result without explicit ack is accepted via dispatched->running->succeeded.
	task2 := e.enqueue(ops.TaskTestEcho, "target-direct-result", `{"message":"direct"}`, nil, 3, nil)
	a2, err := e.eng.Poll(e.ctx, e.scope, e.agent, 0, 4)
	testutil.RequireNoError(t, err, "poll 2")
	if len(a2) != 1 || a2[0].TaskID != string(task2.ID) {
		t.Fatalf("poll 2 unexpected: %+v", a2)
	}
	if _, err := e.eng.ReportResult(e.ctx, e.scope, e.agent, ops.ResultInput{TaskID: task2.ID, Attempt: 1, LeaseID: a2[0].LeaseID, Success: true, Result: json.RawMessage(`{"echo":"direct"}`)}); err != nil {
		t.Fatalf("direct result failed: %v", err)
	}
	events, err := e.st.Audit().List(e.ctx, &e.scope, 200)
	testutil.RequireNoError(t, err, "audit list")
	actions := map[string]int{}
	for _, ev := range events {
		actions[ev.Action]++
	}
	for _, action := range []string{"operation.enqueued", "operation.dispatched", "operation.acked", "operation.completed"} {
		if actions[action] == 0 {
			t.Fatalf("missing audit action %s (%v)", action, actions)
		}
	}
	if err := e.st.Audit().VerifyChain(e.ctx, &e.scope); err != nil {
		t.Fatalf("audit chain invalid: %v", err)
	}
}

func TestLeaseExpiryReclaimRetryDeadlineCancelAndCrashRedelivery(t *testing.T) {
	e := newOpsEnv(t)
	// Lease expiry reclaim with attempt increment and old assignment expiry.
	task := e.enqueue(ops.TaskTestEcho, "target-lease", `{"message":"lease"}`, nil, 3, nil)
	first, err := e.eng.Poll(e.ctx, e.scope, e.agent, 0, 1)
	testutil.RequireNoError(t, err, "poll first")
	if len(first) != 1 {
		t.Fatalf("first poll empty")
	}
	e.clock.Advance(31 * time.Second)
	second, err := e.eng.Poll(e.ctx, e.scope, e.agent, 0, 1)
	testutil.RequireNoError(t, err, "poll reclaim")
	if len(second) != 1 || second[0].Attempt != 2 || second[0].TaskID != string(task.ID) || second[0].LeaseID == first[0].LeaseID {
		t.Fatalf("unexpected reclaim: %+v", second)
	}
	allAssignments, err := e.st.Assignments().ListByTask(e.ctx, e.scope, task.ID)
	testutil.RequireNoError(t, err, "assignments")
	if len(allAssignments) != 2 || allAssignments[0].Status != domain.AssignmentExpired || allAssignments[1].Status != domain.AssignmentDelivered {
		t.Fatalf("assignment expiry mismatch: %+v", allAssignments)
	}
	// Finish the reclaimed lease task permanently so later polls only see the
	// max-attempt task.
	if _, err := e.eng.ReportResult(e.ctx, e.scope, e.agent, ops.ResultInput{
		TaskID: task.ID, Attempt: 2, LeaseID: second[0].LeaseID, Success: false,
		ErrorClass: agentproto.ErrorClassPermanent, ErrorCode: "done", ErrorMessage: "done",
	}); err != nil {
		t.Fatalf("finish lease task: %v", err)
	}
	// Max attempts lease expiry fails closed.
	maxTask := e.enqueue(ops.TaskTestEcho, "target-max", `{"message":"max"}`, nil, 1, nil)
	if _, err := e.eng.Poll(e.ctx, e.scope, e.agent, 0, 1); err != nil {
		t.Fatalf("poll max: %v", err)
	}
	e.clock.Advance(31 * time.Second)
	if got, err := e.eng.Poll(e.ctx, e.scope, e.agent, 0, 1); err != nil || len(got) != 0 {
		t.Fatalf("expired max task redelivered: %+v err=%v", got, err)
	}
	maxState, _ := e.eng.Get(e.ctx, e.scope, maxTask.ID)
	if maxState.Status != domain.TaskFailed || maxState.ErrorCode == nil || *maxState.ErrorCode != "lease_expired" {
		t.Fatalf("max-attempt lease not failed: %+v", maxState)
	}

	// Transient failure retries with remaining attempts, bounded by max_attempts.
	retryKey := "retry-idem"
	transient := e.enqueue(ops.TaskTestHelperPing, "target-transient", `{}`, &retryKey, 3, nil)
	attemptAssignments, err := e.eng.Poll(e.ctx, e.scope, e.agent, 0, 1)
	testutil.RequireNoError(t, err, "poll transient")
	if len(attemptAssignments) != 1 || attemptAssignments[0].TaskID != string(transient.ID) {
		t.Fatalf("unexpected transient assignment: %+v", attemptAssignments)
	}
	// Ack then fail transient.
	if _, err := e.eng.Ack(e.ctx, e.scope, e.agent, transient.ID, 1, attemptAssignments[0].LeaseID); err != nil {
		t.Fatal(err)
	}
	failRes, err := e.eng.ReportResult(e.ctx, e.scope, e.agent, ops.ResultInput{
		TaskID: transient.ID, Attempt: 1, LeaseID: attemptAssignments[0].LeaseID, Success: false,
		ErrorClass: agentproto.ErrorClassTransient, ErrorCode: "helper_unavailable", ErrorMessage: "helper unavailable",
	})
	testutil.RequireNoError(t, err, "transient failure")
	if failRes.RetryTaskID == "" {
		t.Fatalf("transient failure did not create retry: %+v", failRes)
	}
	retryTask, err := e.eng.Get(e.ctx, e.scope, domain.ID(failRes.RetryTaskID))
	testutil.RequireNoError(t, err, "get retry task")
	if retryTask.Status != domain.TaskQueued || retryTask.MaxAttempts != 2 || retryTask.IdempotencyKey == nil {
		t.Fatalf("unexpected retry task: %+v", retryTask)
	}
	// Duplicate result returns stored ack including retry id.
	dupRes, err := e.eng.ReportResult(e.ctx, e.scope, e.agent, ops.ResultInput{
		TaskID: transient.ID, Attempt: 1, LeaseID: attemptAssignments[0].LeaseID, Success: false,
		ErrorClass: agentproto.ErrorClassTransient, ErrorCode: "helper_unavailable", ErrorMessage: "helper unavailable",
	})
	testutil.RequireNoError(t, err, "duplicate failure")
	if !dupRes.Stored || dupRes.RetryTaskID != failRes.RetryTaskID {
		t.Fatalf("duplicate failure mismatch: %+v", dupRes)
	}
	// Drain the remaining retries and ensure retry stops at max attempts.
	current := retryTask
	for i := 0; i < 3; i++ {
		got, err := e.eng.Poll(e.ctx, e.scope, e.agent, 0, 1)
		if err != nil {
			t.Fatalf("retry poll: %v", err)
		}
		if len(got) != 1 || got[0].TaskID != string(current.ID) {
			t.Fatalf("retry poll unexpected: %+v want %s", got, current.ID)
		}
		res, err := e.eng.ReportResult(e.ctx, e.scope, e.agent, ops.ResultInput{
			TaskID: current.ID, Attempt: got[0].Attempt, LeaseID: got[0].LeaseID, Success: false,
			ErrorClass: agentproto.ErrorClassTransient, ErrorCode: "helper_unavailable", ErrorMessage: "helper unavailable",
		})
		testutil.RequireNoError(t, err, "retry failure")
		if res.RetryTaskID == "" {
			final, _ := e.eng.Get(e.ctx, e.scope, current.ID)
			if final.Status != domain.TaskFailed {
				t.Fatalf("final retry not failed: %+v", final)
			}
			break
		}
		current, _ = e.eng.Get(e.ctx, e.scope, domain.ID(res.RetryTaskID))
		if i == 2 {
			t.Fatal("retry chain exceeded max attempts")
		}
	}

	// Deadline expiry cancels/fails queued tasks rather than executing late.
	deadline := e.clock.Now().Add(5 * time.Second)
	late := e.enqueue(ops.TaskTestEcho, "target-deadline", `{"message":"late"}`, nil, 3, &deadline)
	e.clock.Advance(6 * time.Second)
	if got, err := e.eng.Poll(e.ctx, e.scope, e.agent, 0, 1); err != nil || len(got) != 0 {
		t.Fatalf("expired deadline delivered: %+v err=%v", got, err)
	}
	lateState, _ := e.eng.Get(e.ctx, e.scope, late.ID)
	if lateState.Status != domain.TaskCancelled || lateState.ErrorCode == nil || *lateState.ErrorCode != "deadline_exceeded" {
		t.Fatalf("expired deadline task state: %+v", lateState)
	}

	// Cancellation semantics.
	queued := e.enqueue(ops.TaskTestEcho, "target-cancel-queued", `{"message":"cancel"}`, nil, 3, nil)
	cancelled, err := e.eng.Cancel(e.ctx, e.scope, queued.ID, ops.Actor{})
	testutil.RequireNoError(t, err, "cancel queued")
	if cancelled.Status != domain.TaskCancelled {
		t.Fatalf("cancel queued status: %+v", cancelled)
	}
	runningTask := e.enqueue(ops.TaskTestEcho, "target-running", `{"message":"running"}`, nil, 3, nil)
	aRun, err := e.eng.Poll(e.ctx, e.scope, e.agent, 0, 1)
	testutil.RequireNoError(t, err, "poll running")
	if len(aRun) != 1 || aRun[0].TaskID != string(runningTask.ID) {
		t.Fatalf("unexpected running assignment: %+v", aRun)
	}
	if _, err := e.eng.Ack(e.ctx, e.scope, e.agent, runningTask.ID, 1, aRun[0].LeaseID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.eng.Cancel(e.ctx, e.scope, runningTask.ID, ops.Actor{}); !domain.IsCode(err, domain.ProblemConflict) {
		t.Fatalf("running cancel accepted: %v", err)
	}
	// Crash after ack: lease expires; Poll redelivers same running assignment to same agent;
	// result is accepted without re-execution semantics at engine level.
	e.clock.Advance(31 * time.Second)
	redelivered, err := e.eng.Poll(e.ctx, e.scope, e.agent, 0, 1)
	testutil.RequireNoError(t, err, "poll redelivery")
	if len(redelivered) != 1 || redelivered[0].TaskID != string(runningTask.ID) || redelivered[0].Attempt != 1 {
		t.Fatalf("running task not redelivered: %+v", redelivered)
	}
	if _, err := e.eng.ReportResult(e.ctx, e.scope, e.agent, ops.ResultInput{
		TaskID: runningTask.ID, Attempt: 1, LeaseID: redelivered[0].LeaseID, Success: true, Result: json.RawMessage(`{"ok":true}`),
	}); err != nil {
		t.Fatalf("redelivered result rejected: %v", err)
	}
	// Manual retry of a failed task.
	failed := e.enqueue(ops.TaskTestEcho, "target-manual-retry", `{"message":"manual"}`, nil, 3, nil)
	aMan, _ := e.eng.Poll(e.ctx, e.scope, e.agent, 0, 1)
	if len(aMan) != 1 {
		t.Fatalf("manual poll: %+v", aMan)
	}
	if _, err := e.eng.ReportResult(e.ctx, e.scope, e.agent, ops.ResultInput{TaskID: failed.ID, Attempt: 1, LeaseID: aMan[0].LeaseID, Success: false, ErrorClass: agentproto.ErrorClassPermanent, ErrorCode: "bad_input", ErrorMessage: "bad"}); err != nil {
		t.Fatal(err)
	}
	retry, err := e.eng.Retry(e.ctx, e.scope, failed.ID, nil, ops.Actor{})
	testutil.RequireNoError(t, err, "manual retry")
	if retry.ID == failed.ID || retry.Status != domain.TaskQueued || retry.Type != failed.Type {
		t.Fatalf("unexpected manual retry: %+v", retry)
	}
}

func TestConcurrentPollClaimsEachTaskOnce(t *testing.T) {
	e := newOpsEnv(t)
	const count = 6
	for i := 0; i < count; i++ {
		e.enqueue(ops.TaskTestEcho, "concurrent-target-"+string(rune('a'+i)), `{"message":"x"}`, nil, 3, nil)
	}
	var mu sync.Mutex
	seen := map[string]bool{}
	duplicates := 0
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				got, err := e.eng.Poll(e.ctx, e.scope, e.agent, 0, 2)
				if err != nil {
					return
				}
				if len(got) == 0 {
					return
				}
				mu.Lock()
				for _, a := range got {
					if seen[a.TaskID] {
						duplicates++
					}
					seen[a.TaskID] = true
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if duplicates != 0 || len(seen) != count {
		t.Fatalf("concurrent poll claimed=%d duplicates=%d want %d", len(seen), duplicates, count)
	}
	_ = strings.TrimSpace
}

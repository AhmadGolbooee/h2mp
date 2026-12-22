package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/helper"
	"h2mp.local/h2mp/internal/logging"
	"h2mp.local/h2mp/internal/ops"
)

func testID(t *testing.T) string {
	t.Helper()
	id, err := domain.NewID()
	if err != nil {
		t.Fatal(err)
	}
	return string(id)
}

type fakeCP struct {
	mu          sync.Mutex
	agentID     string
	serverID    string
	tenantID    string
	hbCalls     int
	pollCalls   int
	heartbeats  []agentproto.HeartbeatRequest
	acks        []agentproto.AckRequest
	results     []agentproto.ResultRequest
	resultTasks []string
	pollQueue   [][]agentproto.Assignment
	hbFn        func(call int, agentID string, req agentproto.HeartbeatRequest) (agentproto.HeartbeatResponse, error)
	pollFn      func(call int, req agentproto.PollRequest) (agentproto.PollResponse, error)
	ackFn       func(call int, taskID string, req agentproto.AckRequest) (agentproto.AckResponse, error)
	resultFn    func(call int, taskID string, req agentproto.ResultRequest) (agentproto.ResultResponse, error)
	closed      bool
}

func newFakeCP(t *testing.T) *fakeCP {
	t.Helper()
	return &fakeCP{agentID: testID(t), serverID: testID(t), tenantID: testID(t)}
}

func (f *fakeCP) Heartbeat(ctx context.Context, agentID string, req agentproto.HeartbeatRequest) (agentproto.HeartbeatResponse, error) {
	f.mu.Lock()
	f.hbCalls++
	call := f.hbCalls
	f.heartbeats = append(f.heartbeats, req)
	fn := f.hbFn
	f.mu.Unlock()
	if fn != nil {
		return fn(call, agentID, req)
	}
	if agentID != "" && agentID != f.agentID {
		return agentproto.HeartbeatResponse{}, &APIError{Status: 401, Code: agentproto.ProblemAgentUnauthenticated}
	}
	return agentproto.HeartbeatResponse{
		ServerTime: time.Now().UTC(), NextHeartbeatSeconds: 15, ProtocolVersion: agentproto.ProtocolVersion,
		AgentID: f.agentID, ServerID: f.serverID, TenantID: f.tenantID,
		Config: &agentproto.RuntimeConfig{PollTimeoutSeconds: 0, MaxPollItems: 4},
	}, nil
}

func (f *fakeCP) Poll(ctx context.Context, agentID string, req agentproto.PollRequest) (agentproto.PollResponse, error) {
	f.mu.Lock()
	f.pollCalls++
	call := f.pollCalls
	fn := f.pollFn
	var batch []agentproto.Assignment
	if len(f.pollQueue) > 0 {
		batch = f.pollQueue[0]
		f.pollQueue = f.pollQueue[1:]
	}
	f.mu.Unlock()
	if fn != nil {
		return fn(call, req)
	}
	if batch == nil {
		batch = []agentproto.Assignment{}
	}
	return agentproto.PollResponse{Assignments: batch, ServerTime: time.Now().UTC()}, nil
}

func (f *fakeCP) Ack(ctx context.Context, agentID, taskID string, req agentproto.AckRequest) (agentproto.AckResponse, error) {
	f.mu.Lock()
	call := len(f.acks) + 1
	f.acks = append(f.acks, req)
	fn := f.ackFn
	f.mu.Unlock()
	if fn != nil {
		return fn(call, taskID, req)
	}
	return agentproto.AckResponse{TaskID: taskID, Attempt: req.Attempt, Status: string(domain.TaskRunning)}, nil
}

func (f *fakeCP) Result(ctx context.Context, agentID, taskID string, req agentproto.ResultRequest) (agentproto.ResultResponse, error) {
	f.mu.Lock()
	call := len(f.results) + 1
	f.results = append(f.results, req)
	f.resultTasks = append(f.resultTasks, taskID)
	fn := f.resultFn
	f.mu.Unlock()
	if fn != nil {
		return fn(call, taskID, req)
	}
	status := string(domain.TaskSucceeded)
	if !req.Success {
		status = string(domain.TaskFailed)
	}
	return agentproto.ResultResponse{TaskID: taskID, Attempt: req.Attempt, Status: status}, nil
}

func (f *fakeCP) Close() error {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	return nil
}

func (f *fakeCP) snapshotResults() []agentproto.ResultRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]agentproto.ResultRequest, len(f.results))
	copy(out, f.results)
	return out
}

type resultRecord struct {
	taskID string
	req    agentproto.ResultRequest
}

func (f *fakeCP) snapshotResultRecords() []resultRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]resultRecord, len(f.results))
	for i := range f.results {
		out[i] = resultRecord{taskID: f.resultTasks[i], req: f.results[i]}
	}
	return out
}

func (f *fakeCP) snapshotAcks() []agentproto.AckRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]agentproto.AckRequest, len(f.acks))
	copy(out, f.acks)
	return out
}

func (f *fakeCP) counts() (int, int, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hbCalls, f.pollCalls, f.closed
}

type helperCall struct {
	id     string
	op     string
	params any
}

type fakeHelper struct {
	mu    sync.Mutex
	calls []helperCall
	fn    func(ctx context.Context, id, op string, params any) (helper.Response, error)
}

func (f *fakeHelper) Call(ctx context.Context, id, op string, params any) (helper.Response, error) {
	f.mu.Lock()
	f.calls = append(f.calls, helperCall{id: id, op: op, params: params})
	fn := f.fn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, id, op, params)
	}
	switch op {
	case helper.OpPing:
		return helper.SuccessResponse(id, map[string]any{"pong": true, "protocol": helper.ProtocolVersion, "helper_version": "test"}), nil
	case helper.OpDiagnosticsRead:
		return helper.SuccessResponse(id, map[string]any{"helper_version": "test", "protocol": helper.ProtocolVersion, "max_frame": 1024}), nil
	default:
		return helper.ErrorResponse(id, helper.CodeUnknownOp, "operation not allowed"), nil
	}
}

func (f *fakeHelper) Close() error { return nil }

func (f *fakeHelper) snapshotCalls() []helperCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]helperCall, len(f.calls))
	copy(out, f.calls)
	return out
}

func makeAssignment(t *testing.T, serverID, taskID string, attempt int, taskType, params string) agentproto.Assignment {
	t.Helper()
	return agentproto.Assignment{
		AssignmentID: testID(t), TaskID: taskID, Attempt: attempt, LeaseID: testID(t),
		Type: taskType, TargetType: "server", TargetID: "target-1", ServerID: serverID,
		Parameters: json.RawMessage(params), Preconditions: json.RawMessage(`{}`),
		IssuedAt: time.Now().UTC(),
	}
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", msg)
}

func startTestRuntime(t *testing.T, cfg Config, cp CPClient, hf HelperFactory, logBuf *bytes.Buffer) (context.CancelFunc, <-chan error) {
	t.Helper()
	logger, err := logging.New(logBuf, logging.Options{Level: "debug", Service: "h2mp-agent", Version: Version})
	if err != nil {
		t.Fatal(err)
	}
	rt, err := NewRuntime(Options{
		Config: cfg, Logger: logger, Client: cp, HelperFactory: hf,
		BackoffBase: 5 * time.Millisecond, BackoffMax: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("new runtime: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- rt.Run(ctx) }()
	return cancel, done
}

func stopTestRuntime(t *testing.T, cancel context.CancelFunc, done <-chan error) {
	t.Helper()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runtime stopped with error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runtime did not stop in time")
	}
}

func TestRuntimeEchoEndToEndJournalAuditStatusAndNoSecretLeak(t *testing.T) {
	cfg := validTestConfig(t)
	cp := newFakeCP(t)
	const canary = "CANARY_ECHO_SECRET_123"
	taskID := testID(t)
	assignment := makeAssignment(t, cp.serverID, taskID, 1, ops.TaskTestEcho, `{"message":"`+canary+`"}`)
	cp.pollQueue = [][]agentproto.Assignment{{assignment}}
	fakeHelper := &fakeHelper{}
	var logs bytes.Buffer
	cancel, done := startTestRuntime(t, cfg, cp, func(string, time.Duration) (HelperCaller, error) { return fakeHelper, nil }, &logs)
	waitFor(t, 3*time.Second, func() bool { return len(cp.snapshotResults()) == 1 }, "echo result")
	stopTestRuntime(t, cancel, done)

	results := cp.snapshotResults()
	if len(results) != 1 || !results[0].Success || !strings.Contains(string(results[0].Result), canary) {
		t.Fatalf("unexpected echo result: %+v", results)
	}
	if acks := cp.snapshotAcks(); len(acks) != 1 || acks[0].Attempt != 1 {
		t.Fatalf("unexpected acks: %+v", acks)
	}
	if calls := fakeHelper.snapshotCalls(); len(calls) != 0 {
		t.Fatalf("echo touched helper: %+v", calls)
	}
	if _, _, closed := cp.counts(); !closed {
		t.Fatal("CP client not closed")
	}
	// Journal contains the completed/reported result (expected data), while
	// logs, local audit buffer and status must never contain the canary payload.
	journalData, err := os.ReadFile(filepath.Join(cfg.StateDir, "journal.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(journalData), `"status":"completed"`) || !strings.Contains(string(journalData), `"reported":true`) {
		t.Fatalf("journal not completed/reported: %s", journalData)
	}
	auditData, err := os.ReadFile(filepath.Join(cfg.StateDir, "audit-buffer.json"))
	if err != nil {
		t.Fatal(err)
	}
	statusData, err := os.ReadFile(filepath.Join(cfg.StateDir, "status.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logs.String(), canary) {
		t.Fatal("canary leaked to logs")
	}
	if strings.Contains(string(auditData), canary) {
		t.Fatal("canary leaked to audit buffer")
	}
	if strings.Contains(string(statusData), canary) {
		t.Fatal("canary leaked to status")
	}
	if !strings.Contains(logs.String(), "agent_started") || !strings.Contains(logs.String(), "agent_task_completed") {
		t.Fatalf("expected structured log events missing: %s", logs.String())
	}
	var audit struct {
		Events []LocalAuditEvent `json:"events"`
	}
	if err := json.Unmarshal(auditData, &audit); err != nil {
		t.Fatal(err)
	}
	events := map[string]bool{}
	for _, ev := range audit.Events {
		events[ev.Event] = true
	}
	for _, want := range []string{"agent.started", "assignment.acked", "assignment.completed", "agent.stopped"} {
		if !events[want] {
			t.Fatalf("audit event %s missing: %+v", want, audit.Events)
		}
	}
	var status statusFile
	if err := json.Unmarshal(statusData, &status); err != nil {
		t.Fatal(err)
	}
	if status.State != "stopped" || status.AgentID != cp.agentID || status.ServerID != cp.serverID {
		t.Fatalf("unexpected final status: %+v", status)
	}
}

func TestRuntimeHelperPingDiagnosticsAndUnauthorizedOps(t *testing.T) {
	cfg := validTestConfig(t)
	cp := newFakeCP(t)
	pingID, diagID := testID(t), testID(t)
	badTypeID, badTopicID, badParamsID := testID(t), testID(t), testID(t)
	batch := []agentproto.Assignment{
		makeAssignment(t, cp.serverID, pingID, 1, ops.TaskTestHelperPing, `{}`),
		makeAssignment(t, cp.serverID, diagID, 1, ops.TaskDiagnosticsCollect, `{"topic":"helper"}`),
		makeAssignment(t, cp.serverID, badTypeID, 1, "config.apply", `{}`),
		makeAssignment(t, cp.serverID, badTopicID, 1, ops.TaskDiagnosticsCollect, `{"topic":"/etc/passwd"}`),
		makeAssignment(t, cp.serverID, badParamsID, 1, ops.TaskTestEcho, `{"message":"x","extra":1}`),
	}
	cp.pollQueue = [][]agentproto.Assignment{batch[:4], batch[4:]}
	fakeHelper := &fakeHelper{}
	var logs bytes.Buffer
	cancel, done := startTestRuntime(t, cfg, cp, func(string, time.Duration) (HelperCaller, error) { return fakeHelper, nil }, &logs)
	waitFor(t, 3*time.Second, func() bool { return len(cp.snapshotResults()) == len(batch) }, "batch results")
	stopTestRuntime(t, cancel, done)

	calls := fakeHelper.snapshotCalls()
	if len(calls) != 2 || calls[0].op != helper.OpPing || calls[1].op != helper.OpDiagnosticsRead {
		t.Fatalf("unexpected helper calls: %+v", calls)
	}
	if calls[0].id != helperRequestID(pingID, 1) || calls[1].id != helperRequestID(diagID, 1) {
		t.Fatalf("unexpected helper request ids: %+v", calls)
	}
	results := cp.snapshotResults()
	if len(results) != 5 {
		t.Fatalf("result count=%d want 5", len(results))
	}
	if !results[0].Success || !strings.Contains(string(results[0].Result), `"pong":true`) {
		t.Fatalf("ping result: %+v", results[0])
	}
	if !results[1].Success || !strings.Contains(string(results[1].Result), `"helper_version":"test"`) {
		t.Fatalf("diagnostics result: %+v", results[1])
	}
	expectFailure := func(res agentproto.ResultRequest, code string) {
		t.Helper()
		if res.Success || res.ErrorClass != agentproto.ErrorClassValidation || res.ErrorCode != code {
			t.Fatalf("expected validation failure %s, got %+v", code, res)
		}
	}
	expectFailure(results[2], "unsupported_operation")
	expectFailure(results[3], "invalid_parameters")
	expectFailure(results[4], "invalid_parameters")
}

func TestRuntimeReportsHelperTimeout(t *testing.T) {
	cfg := validTestConfig(t)
	cp := newFakeCP(t)
	taskID := testID(t)
	cp.pollQueue = [][]agentproto.Assignment{{makeAssignment(t, cp.serverID, taskID, 1, ops.TaskTestHelperPing, `{}`)}}
	fakeHelper := &fakeHelper{fn: func(ctx context.Context, id, op string, params any) (helper.Response, error) {
		return helper.Response{}, context.DeadlineExceeded
	}}
	var logs bytes.Buffer
	cancel, done := startTestRuntime(t, cfg, cp, func(string, time.Duration) (HelperCaller, error) { return fakeHelper, nil }, &logs)
	waitFor(t, 3*time.Second, func() bool { return len(cp.snapshotResults()) == 1 }, "helper timeout result")
	stopTestRuntime(t, cancel, done)
	res := cp.snapshotResults()[0]
	if res.Success || res.ErrorClass != agentproto.ErrorClassTransient || res.ErrorCode != "helper_timeout" {
		t.Fatalf("unexpected helper timeout result: %+v", res)
	}
}

func TestRuntimeCrashRecoveryFailClosedAndCompletedReplay(t *testing.T) {
	cfg := validTestConfig(t)
	if err := prepareStateDir(cfg.StateDir); err != nil {
		t.Fatal(err)
	}
	journal, err := OpenJournal(cfg.StateDir, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	execTask, doneTask := testID(t), testID(t)
	if err := journal.PutValidated(JournalEntry{TaskID: execTask, Attempt: 1, AssignmentID: "old-assignment", LeaseID: "old-lease", Type: ops.TaskTestHelperPing}); err != nil {
		t.Fatal(err)
	}
	if err := journal.MarkExecuting(execTask, 1); err != nil {
		t.Fatal(err)
	}
	if err := journal.PutValidated(JournalEntry{TaskID: doneTask, Attempt: 1, AssignmentID: "done-assignment", LeaseID: "done-lease", Type: ops.TaskTestHelperPing}); err != nil {
		t.Fatal(err)
	}
	if err := journal.MarkExecuting(doneTask, 1); err != nil {
		t.Fatal(err)
	}
	if err := journal.MarkCompleted(doneTask, 1, json.RawMessage(`{"echo":"stored"}`), "", "", ""); err != nil {
		t.Fatal(err)
	}
	cp := newFakeCP(t)
	batch := []agentproto.Assignment{
		makeAssignment(t, cp.serverID, execTask, 1, ops.TaskTestHelperPing, `{}`),
		makeAssignment(t, cp.serverID, doneTask, 1, ops.TaskTestHelperPing, `{}`),
		makeAssignment(t, cp.serverID, doneTask, 2, ops.TaskTestHelperPing, `{}`),
	}
	cp.pollQueue = [][]agentproto.Assignment{batch}
	fakeHelper := &fakeHelper{}
	var logs bytes.Buffer
	cancel, done := startTestRuntime(t, cfg, cp, func(string, time.Duration) (HelperCaller, error) { return fakeHelper, nil }, &logs)
	waitFor(t, 3*time.Second, func() bool {
		_, polls, _ := cp.counts()
		return len(cp.snapshotResults()) >= 4 && polls >= 2
	}, "recovery results")
	stopTestRuntime(t, cancel, done)

	if calls := fakeHelper.snapshotCalls(); len(calls) != 0 {
		t.Fatalf("recovery executed helper unexpectedly: %+v", calls)
	}
	records := cp.snapshotResultRecords()
	var execSeen, doneReplaySeen int
	for _, rec := range records {
		switch rec.taskID {
		case execTask:
			if rec.req.Success || rec.req.ErrorClass != agentproto.ErrorClassPermanent || rec.req.ErrorCode != "journal_incomplete_execution" {
				t.Fatalf("executing crash not fail-closed: %+v", rec.req)
			}
			execSeen++
		case doneTask:
			if !rec.req.Success || string(rec.req.Result) != `{"echo":"stored"}` {
				t.Fatalf("stored replay result mismatch: %+v", rec.req)
			}
			doneReplaySeen++
		default:
			t.Fatalf("unexpected task result: %+v", rec)
		}
	}
	if execSeen != 1 || doneReplaySeen < 2 {
		t.Fatalf("unexpected recovery result coverage: exec=%d done=%d records=%+v", execSeen, doneReplaySeen, records)
	}
	// No helper call for fail-closed or replay.
	if acks := cp.snapshotAcks(); len(acks) != 0 {
		t.Fatalf("recovery acked unexpectedly: %+v", acks)
	}
}

func TestRuntimeCPBackoffMalformedResponseAndRecovery(t *testing.T) {
	cfg := validTestConfig(t)
	cp := newFakeCP(t)
	taskID := testID(t)
	valid := makeAssignment(t, cp.serverID, taskID, 1, ops.TaskTestEcho, `{"message":"after-recovery"}`)
	malformed := valid
	malformed.TaskID = "not-an-id"
	cp.hbFn = func(call int, agentID string, req agentproto.HeartbeatRequest) (agentproto.HeartbeatResponse, error) {
		switch call {
		case 1:
			return agentproto.HeartbeatResponse{ProtocolVersion: "1.0"}, nil
		case 2:
			return agentproto.HeartbeatResponse{}, &APIError{Status: 500, Code: "internal_error"}
		default:
			return agentproto.HeartbeatResponse{
				ServerTime: time.Now().UTC(), NextHeartbeatSeconds: 15, ProtocolVersion: "1.0",
				AgentID: cp.agentID, ServerID: cp.serverID, TenantID: cp.tenantID,
				Config: &agentproto.RuntimeConfig{PollTimeoutSeconds: 0, MaxPollItems: 4},
			}, nil
		}
	}
	cp.pollFn = func(call int, req agentproto.PollRequest) (agentproto.PollResponse, error) {
		if call == 1 {
			return agentproto.PollResponse{Assignments: []agentproto.Assignment{malformed}, ServerTime: time.Now().UTC()}, nil
		}
		if call == 2 {
			return agentproto.PollResponse{Assignments: []agentproto.Assignment{valid}, ServerTime: time.Now().UTC()}, nil
		}
		return agentproto.PollResponse{Assignments: []agentproto.Assignment{}, ServerTime: time.Now().UTC()}, nil
	}
	fakeHelper := &fakeHelper{}
	var logs bytes.Buffer
	cancel, done := startTestRuntime(t, cfg, cp, func(string, time.Duration) (HelperCaller, error) { return fakeHelper, nil }, &logs)
	waitFor(t, 3*time.Second, func() bool { return len(cp.snapshotResults()) == 1 }, "recovered result")
	stopTestRuntime(t, cancel, done)
	hbCalls, pollCalls, _ := cp.counts()
	if hbCalls < 3 || pollCalls < 2 {
		t.Fatalf("expected retries hb=%d poll=%d", hbCalls, pollCalls)
	}
	results := cp.snapshotResults()
	if !results[0].Success || string(results[0].Result) != `{"echo":"after-recovery"}` {
		t.Fatalf("unexpected recovered result: %+v", results[0])
	}
	auditData, err := os.ReadFile(filepath.Join(cfg.StateDir, "audit-buffer.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"cp.invalid_heartbeat", "cp.heartbeat_failed", "cp.malformed_response", "assignment.completed"} {
		if !strings.Contains(string(auditData), want) {
			t.Fatalf("audit missing %s: %s", want, auditData)
		}
	}
}

func TestRuntimeFallsBackToShortPollAfterTimeoutAndRecovers(t *testing.T) {
	cfg := validTestConfig(t)
	cfg.PollWaitSeconds = 2
	cp := newFakeCP(t)
	cp.hbFn = func(call int, agentID string, req agentproto.HeartbeatRequest) (agentproto.HeartbeatResponse, error) {
		return agentproto.HeartbeatResponse{
			ServerTime: time.Now().UTC(), NextHeartbeatSeconds: 15, ProtocolVersion: agentproto.ProtocolVersion,
			AgentID: cp.agentID, ServerID: cp.serverID, TenantID: cp.tenantID,
			Config: &agentproto.RuntimeConfig{PollTimeoutSeconds: 2, MaxPollItems: 4},
		}, nil
	}
	var mu sync.Mutex
	var waits []int
	cp.pollFn = func(call int, req agentproto.PollRequest) (agentproto.PollResponse, error) {
		mu.Lock()
		waits = append(waits, req.WaitSeconds)
		mu.Unlock()
		if call == 1 {
			return agentproto.PollResponse{}, context.DeadlineExceeded
		}
		return agentproto.PollResponse{Assignments: []agentproto.Assignment{}, ServerTime: time.Now().UTC()}, nil
	}
	cancel, done := startTestRuntime(t, cfg, cp, func(string, time.Duration) (HelperCaller, error) { return &fakeHelper{}, nil }, &bytes.Buffer{})
	waitFor(t, 3*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(waits) >= 3
	}, "long poll, short poll fallback and long poll recovery")
	stopTestRuntime(t, cancel, done)
	mu.Lock()
	got := append([]int(nil), waits...)
	mu.Unlock()
	if len(got) < 3 || got[0] != 2 || got[1] != 0 || got[2] != 2 {
		t.Fatalf("poll waits=%v want first long=2, fallback short=0, recovery long=2", got)
	}
	auditData, err := os.ReadFile(filepath.Join(cfg.StateDir, "audit-buffer.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"cp.poll_failed", "cp.poll_short_fallback"} {
		if !strings.Contains(string(auditData), want) {
			t.Fatalf("audit missing %s: %s", want, auditData)
		}
	}
}

func TestRuntimePreconditionAndDeadlineFailures(t *testing.T) {
	cfg := validTestConfig(t)
	cp := newFakeCP(t)
	staleID, deadlineID := testID(t), testID(t)
	stale := makeAssignment(t, cp.serverID, staleID, 1, ops.TaskTestHelperPing, `{}`)
	stale.Preconditions = json.RawMessage(`{"expected_generation":1}`)
	late := makeAssignment(t, cp.serverID, deadlineID, 1, ops.TaskTestHelperPing, `{}`)
	past := time.Now().Add(-time.Second).UTC()
	late.Deadline = &past
	cp.pollQueue = [][]agentproto.Assignment{{stale, late}}
	fakeHelper := &fakeHelper{}
	var logs bytes.Buffer
	cancel, done := startTestRuntime(t, cfg, cp, func(string, time.Duration) (HelperCaller, error) { return fakeHelper, nil }, &logs)
	waitFor(t, 3*time.Second, func() bool { return len(cp.snapshotResults()) == 2 }, "precondition failures")
	stopTestRuntime(t, cancel, done)
	if calls := fakeHelper.snapshotCalls(); len(calls) != 0 {
		t.Fatalf("precondition failures executed helper: %+v", calls)
	}
	if acks := cp.snapshotAcks(); len(acks) != 0 {
		t.Fatalf("precondition failures acked: %+v", acks)
	}
	records := cp.snapshotResultRecords()
	byTask := map[string]agentproto.ResultRequest{}
	for _, rec := range records {
		byTask[rec.taskID] = rec.req
	}
	if r := byTask[staleID]; r.Success || r.ErrorClass != agentproto.ErrorClassPrecondition || r.ErrorCode != "stale_generation" {
		t.Fatalf("stale generation outcome: %+v", r)
	}
	if r := byTask[deadlineID]; r.Success || r.ErrorClass != agentproto.ErrorClassPrecondition || r.ErrorCode != "deadline_exceeded" {
		t.Fatalf("deadline outcome: %+v", r)
	}
}

func TestRuntimeCorruptStateFailsClosedBeforeCP(t *testing.T) {
	cfg := validTestConfig(t)
	if err := prepareStateDir(cfg.StateDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.StateDir, "journal.json"), []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	cp := newFakeCP(t)
	var logs bytes.Buffer
	logger, _ := logging.New(&logs, logging.Options{Level: "debug", Service: "h2mp-agent", Version: Version})
	rt, err := NewRuntime(Options{Config: cfg, Logger: logger, Client: cp})
	if err != nil {
		t.Fatal(err)
	}
	err = rt.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "journal") {
		t.Fatalf("corrupt journal did not fail closed: %v", err)
	}
	if hbCalls, pollCalls, closed := cp.counts(); hbCalls != 0 || pollCalls != 0 || closed {
		t.Fatalf("CP contacted before state failure: hb=%d poll=%d closed=%v", hbCalls, pollCalls, closed)
	}
}

func TestExecuteTaskHelperFailureClassificationAndReconnect(t *testing.T) {
	taskID := testID(t)
	cases := []struct {
		name      string
		fn        func(ctx context.Context, id, op string, params any) (helper.Response, error)
		wantClass string
		wantCode  string
	}{
		{"timeout-error", func(ctx context.Context, id, op string, params any) (helper.Response, error) {
			return helper.Response{}, context.DeadlineExceeded
		}, agentproto.ErrorClassTransient, "helper_timeout"},
		{"unavailable", func(ctx context.Context, id, op string, params any) (helper.Response, error) {
			return helper.Response{}, &net.OpError{Op: "dial", Net: "unix", Err: errors.New("refused")}
		}, agentproto.ErrorClassTransient, "helper_unavailable"},
		{"rpc-timeout", func(ctx context.Context, id, op string, params any) (helper.Response, error) {
			return helper.ErrorResponse(id, helper.CodeTimeout, "timeout"), nil
		}, agentproto.ErrorClassTransient, "helper_timeout"},
		{"rpc-permission", func(ctx context.Context, id, op string, params any) (helper.Response, error) {
			return helper.ErrorResponse(id, helper.CodePermissionDenied, "denied"), nil
		}, agentproto.ErrorClassPermission, "helper_permission_denied"},
		{"rpc-invalid", func(ctx context.Context, id, op string, params any) (helper.Response, error) {
			return helper.ErrorResponse(id, helper.CodeInvalidParams, "invalid"), nil
		}, agentproto.ErrorClassValidation, "helper_invalid_params"},
		{"rpc-unknown", func(ctx context.Context, id, op string, params any) (helper.Response, error) {
			return helper.ErrorResponse(id, helper.CodeUnknownOp, "unknown"), nil
		}, agentproto.ErrorClassValidation, "helper_unknown_op"},
		{"malformed-id", func(ctx context.Context, id, op string, params any) (helper.Response, error) {
			return helper.SuccessResponse("wrong-id", map[string]any{"pong": true, "protocol": helper.ProtocolVersion, "helper_version": "test"}), nil
		}, agentproto.ErrorClassPermanent, "helper_protocol_error"},
		{"malformed-ok-error", func(ctx context.Context, id, op string, params any) (helper.Response, error) {
			return helper.Response{ID: id, OK: true, Error: &helper.RPCError{Code: helper.CodeUnavailable}}, nil
		}, agentproto.ErrorClassPermanent, "helper_protocol_error"},
		{"malformed-ping-result", func(ctx context.Context, id, op string, params any) (helper.Response, error) {
			return helper.SuccessResponse(id, map[string]any{"pong": false, "protocol": 1, "helper_version": "test"}), nil
		}, agentproto.ErrorClassPermanent, "helper_protocol_error"},
		{"malformed-diag-result", func(ctx context.Context, id, op string, params any) (helper.Response, error) {
			return helper.SuccessResponse(id, map[string]any{"unexpected": true}), nil
		}, agentproto.ErrorClassPermanent, "helper_protocol_error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeHelper{fn: tc.fn}
			session := newHelperSession("/tmp/unused.sock", time.Second, func(string, time.Duration) (HelperCaller, error) { return fake, nil })
			taskType := ops.TaskTestHelperPing
			params := "{}"
			if tc.name == "malformed-diag-result" {
				taskType = ops.TaskDiagnosticsCollect
				params = `{"topic":"helper"}`
			}
			outcome := executeTask(context.Background(), session, taskID, 1, taskType, params)
			if outcome.success() || outcome.ErrorClass != tc.wantClass || outcome.ErrorCode != tc.wantCode {
				t.Fatalf("outcome=%+v want class=%s code=%s", outcome, tc.wantClass, tc.wantCode)
			}
		})
	}

	// Transport errors close the connection and the next call reconnects.
	factoryCalls := 0
	failFirst := &fakeHelper{fn: func(ctx context.Context, id, op string, params any) (helper.Response, error) {
		return helper.Response{}, errors.New("connection reset")
	}}
	okSecond := &fakeHelper{}
	session := newHelperSession("/tmp/unused.sock", time.Second, func(string, time.Duration) (HelperCaller, error) {
		factoryCalls++
		if factoryCalls == 1 {
			return failFirst, nil
		}
		return okSecond, nil
	})
	if out := executeTask(context.Background(), session, taskID, 1, ops.TaskTestHelperPing, `{}`); out.ErrorCode != "helper_unavailable" {
		t.Fatalf("first call outcome: %+v", out)
	}
	if out := executeTask(context.Background(), session, taskID, 2, ops.TaskTestHelperPing, `{}`); !out.success() {
		t.Fatalf("reconnect call failed: %+v", out)
	}
	if factoryCalls != 2 {
		t.Fatalf("factory calls=%d want 2", factoryCalls)
	}
	// Dial failure is transient unavailable.
	badSession := newHelperSession("/tmp/unused.sock", time.Second, func(string, time.Duration) (HelperCaller, error) {
		return nil, errors.New("dial failed")
	})
	if out := executeTask(context.Background(), badSession, taskID, 1, ops.TaskTestHelperPing, `{}`); out.ErrorClass != agentproto.ErrorClassTransient || out.ErrorCode != "helper_unavailable" {
		t.Fatalf("dial failure outcome: %+v", out)
	}
}

func TestHelperSessionUsesFreshConnectionPerCall(t *testing.T) {
	factoryCalls := 0
	session := newHelperSession("/tmp/unused.sock", time.Second, func(string, time.Duration) (HelperCaller, error) {
		factoryCalls++
		return &fakeHelper{}, nil
	})
	for attempt := 1; attempt <= 2; attempt++ {
		if out := executeTask(context.Background(), session, testID(t), attempt, ops.TaskTestHelperPing, `{}`); !out.success() {
			t.Fatalf("call %d failed: %+v", attempt, out)
		}
	}
	// The helper server closes idle connections; a cached connection must not
	// be reused by a later task after the helper has already dropped it.
	if factoryCalls != 2 {
		t.Fatalf("factory calls=%d want 2 (fresh connection per helper call)", factoryCalls)
	}
}

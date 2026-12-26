package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/helper"
	"h2mp.local/h2mp/internal/ops"
)

type m5FakeCP struct {
	mu       sync.Mutex
	desired  map[int64]agentproto.DesiredStateResponse
	err      error
	requests []string
}

func (f *m5FakeCP) Heartbeat(context.Context, string, agentproto.HeartbeatRequest) (agentproto.HeartbeatResponse, error) {
	return agentproto.HeartbeatResponse{}, nil
}
func (f *m5FakeCP) Poll(context.Context, string, agentproto.PollRequest) (agentproto.PollResponse, error) {
	return agentproto.PollResponse{}, nil
}
func (f *m5FakeCP) Ack(context.Context, string, string, agentproto.AckRequest) (agentproto.AckResponse, error) {
	return agentproto.AckResponse{}, nil
}
func (f *m5FakeCP) Result(context.Context, string, string, agentproto.ResultRequest) (agentproto.ResultResponse, error) {
	return agentproto.ResultResponse{}, nil
}
func (f *m5FakeCP) Close() error { return nil }
func (f *m5FakeCP) DesiredState(_ context.Context, _ string, instanceID string, generation int64) (agentproto.DesiredStateResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, fmt.Sprintf("%s:%d", instanceID, generation))
	if f.err != nil {
		return agentproto.DesiredStateResponse{}, f.err
	}
	if resp, ok := f.desired[generation]; ok {
		return resp, nil
	}
	return agentproto.DesiredStateResponse{}, &APIError{Status: 404, Code: agentproto.ProblemNotFound}
}

type m5FakeHelper struct {
	mu            sync.Mutex
	calls         []string
	writes        []string
	failRestarts  int
	restartCalls  int
	statusState   string
	writeMismatch bool
}

func (f *m5FakeHelper) Close() error { return nil }
func (f *m5FakeHelper) Call(_ context.Context, id, op string, params any) (helper.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, op)
	p, _ := params.(map[string]any)
	switch op {
	case helper.OpCoreConfigWrite:
		content, _ := p["content"].(string)
		instance, _ := p["instance"].(string)
		written := "instances/" + instance + "/config.yaml"
		mode := "0640"
		if f.writeMismatch {
			mode = "0777"
		}
		return helper.SuccessResponse(id, map[string]any{"written": written, "mode": mode, "bytes": len(content)}), nil
	case helper.OpCoreCertWrite:
		content, _ := p["content"].(string)
		instance, _ := p["instance"].(string)
		name, _ := p["name"].(string)
		f.writes = append(f.writes, name)
		mode := "0640"
		if name == "privkey.pem" || name == "ech-keys.pem" {
			mode = "0600"
		}
		if f.writeMismatch {
			mode = "0777"
		}
		return helper.SuccessResponse(id, map[string]any{"written": "instances/" + instance + "/tls/" + name, "mode": mode, "bytes": len(content)}), nil
	case helper.OpServiceStatus:
		state := f.statusState
		if state == "" {
			state = "active"
		}
		return helper.SuccessResponse(id, map[string]any{"unit": "h2mp-instance@node-1.service", "active_state": state, "sub_state": "running", "unit_file_state": "enabled", "main_pid": 1234}), nil
	case helper.OpServiceRestart:
		f.restartCalls++
		if f.restartCalls <= f.failRestarts {
			return helper.ErrorResponse(id, helper.CodeOperationFailed, "systemd operation failed"), nil
		}
		return helper.SuccessResponse(id, map[string]any{"unit": "h2mp-instance@node-1.service", "action": "restart", "state": map[string]any{"active_state": "active", "sub_state": "running", "main_pid": 1234}}), nil
	case helper.OpServiceStart:
		return helper.SuccessResponse(id, map[string]any{"unit": "h2mp-instance@node-1.service", "action": "start", "state": map[string]any{"active_state": "active", "sub_state": "running", "main_pid": 1234}}), nil
	case helper.OpServiceStop:
		return helper.SuccessResponse(id, map[string]any{"unit": "h2mp-instance@node-1.service", "action": "stop", "state": map[string]any{"active_state": "inactive", "sub_state": "dead", "main_pid": 0}}), nil
	default:
		return helper.ErrorResponse(id, helper.CodeUnknownOp, "operation not allowed"), nil
	}
}

func buildM5Desired(t *testing.T, instanceID, name string, generation int64, listen string, statsPort int) agentproto.DesiredStateResponse {
	t.Helper()
	input := core.ConfigInput{
		Listen: listen, TLS: core.TLSInput{SNIGuard: "strict", SANs: []string{"localhost"}},
		Auth: core.AuthInput{Type: "password", Password: "strong-password-1"}, TrafficStatsPort: statsPort,
	}
	doc, err := core.GenerateConfigDocument(input, name, time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := core.DesiredStateFromDocument(instanceID, name, generation, doc, "h2mp-instance@"+name+".service")
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func newM5RuntimeForTest(t *testing.T, cp CPClient, hf HelperFactory) *Runtime {
	t.Helper()
	cfg := validTestConfig(t)
	if err := prepareStateDir(cfg.StateDir); err != nil {
		t.Fatal(err)
	}
	cache, err := OpenStateCache(cfg.StateDir, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	rt, err := NewRuntime(Options{Config: cfg, Client: cp, HelperFactory: hf, CoreHealthTimeout: 2 * time.Second, CoreHealthPoll: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	rt.cache = cache
	rt.identity = identityState{AgentID: testID(t), ServerID: testID(t), TenantID: testID(t)}
	return rt
}

func startStatsServer(t *testing.T, secret string) (int, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != secret || r.URL.Path != "/traffic" || r.URL.RawQuery != "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"user":{"tx":1,"rx":1}}`))
	})}
	go srv.Serve(ln)
	return port, func() { _ = srv.Close() }
}

func TestCoreConfigApplyPreconditionAndRollbackOutcomes(t *testing.T) {
	instanceID := testID(t)
	prevPort := freePortForAgentTest(t)
	prevDoc := buildM5Desired(t, instanceID, "node-1", 1, "127.0.0.1:24443", prevPort)
	_, prevSecret, _ := core.ExtractStatsEndpoint(prevDoc.ConfigYAML)
	// Stats server for prevDoc on its exact port.
	prevLn, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(prevPort))
	if err != nil {
		t.Skipf("stats test port unavailable: %v", err)
	}
	prevSrv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != prevSecret {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"user":{"tx":1,"rx":1}}`))
	})}
	go prevSrv.Serve(prevLn)
	defer prevSrv.Close()
	targetDoc := buildM5Desired(t, instanceID, "node-1", 2, "127.0.0.1:24444", freePortForAgentTest(t))

	params := ops.CoreConfigApplyParams{
		InstanceID: instanceID, Generation: 2, ConfigSHA256: targetDoc.ConfigSHA256,
		CertificateFingerprint: targetDoc.Certificate.FingerprintSHA256,
		PreviousGeneration:     1, PreviousConfigSHA256: prevDoc.ConfigSHA256,
		PreviousCertificateFingerprint: prevDoc.Certificate.FingerprintSHA256,
	}
	rawParams, _ := json.Marshal(params)
	canonical, err := ops.ValidateTaskParameters(ops.TaskCoreConfigApply, string(rawParams))
	if err != nil {
		t.Fatal(err)
	}

	// 1. Stale precondition fails before any helper call.
	cp := &m5FakeCP{desired: map[int64]agentproto.DesiredStateResponse{1: prevDoc, 2: targetDoc}}
	fh := &m5FakeHelper{}
	rt := newM5RuntimeForTest(t, cp, func(string, time.Duration) (HelperCaller, error) { return fh, nil })
	pre, _ := ops.ValidatePreconditions(`{"expected_generation":9}`)
	assignment := agentproto.Assignment{TaskID: testID(t), Attempt: 1, Type: ops.TaskCoreConfigApply, Preconditions: json.RawMessage(pre)}
	out := rt.executeCoreTask(context.Background(), assignment, canonical)
	if out.ErrorClass != agentproto.ErrorClassPrecondition || out.ErrorCode != "stale_generation" {
		t.Fatalf("stale precondition outcome: %+v", out)
	}
	if len(fh.calls) != 0 {
		t.Fatalf("stale precondition touched helper: %+v", fh.calls)
	}

	// 2. Rollback failure path.
	cp = &m5FakeCP{desired: map[int64]agentproto.DesiredStateResponse{1: prevDoc, 2: targetDoc}}
	fh = &m5FakeHelper{failRestarts: 100}
	rt = newM5RuntimeForTest(t, cp, func(string, time.Duration) (HelperCaller, error) { return fh, nil })
	pre, _ = ops.ValidatePreconditions(`{"expected_generation":1,"expected_config_sha256":"` + prevDoc.ConfigSHA256 + `"}`)
	assignment = agentproto.Assignment{TaskID: testID(t), Attempt: 1, Type: ops.TaskCoreConfigApply, Preconditions: json.RawMessage(pre)}
	out = rt.executeCoreTask(context.Background(), assignment, canonical)
	if out.ErrorClass != agentproto.ErrorClassRollbackFailed || out.ErrorCode != "core_rollback_failed" || !strings.Contains(string(out.Result), `"rolled_back":false`) {
		t.Fatalf("rollback failure outcome: %+v result=%s", out, out.Result)
	}

	// 3. Rollback success path: first restart (target) fails, rollback restart succeeds and prev health passes.
	cp = &m5FakeCP{desired: map[int64]agentproto.DesiredStateResponse{1: prevDoc, 2: targetDoc}}
	fh = &m5FakeHelper{failRestarts: 1}
	rt = newM5RuntimeForTest(t, cp, func(string, time.Duration) (HelperCaller, error) { return fh, nil })
	assignment = agentproto.Assignment{TaskID: testID(t), Attempt: 1, Type: ops.TaskCoreConfigApply, Preconditions: json.RawMessage(pre)}
	out = rt.executeCoreTask(context.Background(), assignment, canonical)
	if out.ErrorClass != agentproto.ErrorClassPermanent || out.ErrorCode != "core_startup_failed" || !strings.Contains(string(out.Result), `"rolled_back":true`) {
		t.Fatalf("rollback success outcome: %+v result=%s", out, out.Result)
	}

	// 4. Success path with matching loopback stats health check on target.
	targetPort := freePortForAgentTest(t)
	targetFresh := buildM5Desired(t, instanceID, "node-1", 2, "127.0.0.1:24445", targetPort)
	_, targetSecret, _ := core.ExtractStatsEndpoint(targetFresh.ConfigYAML)
	targetLn, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(targetPort))
	if err != nil {
		t.Skipf("target stats test port unavailable: %v", err)
	}
	targetSrv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != targetSecret {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"user":{"tx":1,"rx":1}}`))
	})}
	go targetSrv.Serve(targetLn)
	defer targetSrv.Close()
	paramsFresh := ops.CoreConfigApplyParams{
		InstanceID: instanceID, Generation: 2, ConfigSHA256: targetFresh.ConfigSHA256,
		CertificateFingerprint: targetFresh.Certificate.FingerprintSHA256,
		PreviousGeneration:     1, PreviousConfigSHA256: prevDoc.ConfigSHA256,
		PreviousCertificateFingerprint: prevDoc.Certificate.FingerprintSHA256,
	}
	rawFresh, _ := json.Marshal(paramsFresh)
	canonicalFresh, _ := ops.ValidateTaskParameters(ops.TaskCoreConfigApply, string(rawFresh))
	preFresh, _ := ops.ValidatePreconditions(`{"expected_generation":1,"expected_config_sha256":"` + prevDoc.ConfigSHA256 + `"}`)
	cp = &m5FakeCP{desired: map[int64]agentproto.DesiredStateResponse{1: prevDoc, 2: targetFresh}}
	fh = &m5FakeHelper{}
	rt = newM5RuntimeForTest(t, cp, func(string, time.Duration) (HelperCaller, error) { return fh, nil })
	assignment = agentproto.Assignment{TaskID: testID(t), Attempt: 1, Type: ops.TaskCoreConfigApply, Preconditions: json.RawMessage(preFresh)}
	out = rt.executeCoreTask(context.Background(), assignment, canonicalFresh)
	if !out.success() || !strings.Contains(string(out.Result), `"applied":true`) || !strings.Contains(string(out.Result), `"restarted":true`) {
		t.Fatalf("successful apply outcome: %+v result=%s", out, out.Result)
	}
}

func TestWriteDesiredFilesWritesECHKeyWithPrivateMode(t *testing.T) {
	input := core.ConfigInput{
		Listen: "127.0.0.1:24443",
		TLS:    core.TLSInput{SNIGuard: "strict", SANs: []string{"localhost"}, ECH: &core.ECHInput{Enabled: true, PublicName: "public.example.com"}},
		Auth:   core.AuthInput{Type: "password", Password: "strong-password-1"}, TrafficStatsPort: 19031,
	}
	doc, err := core.GenerateConfigDocument(input, "node-1", time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("generate ECH document: %v", err)
	}
	desired, err := core.DesiredStateFromDocument(testID(t), "node-1", 1, doc, "h2mp-instance@node-1.service")
	if err != nil {
		t.Fatal(err)
	}
	fh := &m5FakeHelper{}
	rt := newM5RuntimeForTest(t, &m5FakeCP{}, func(string, time.Duration) (HelperCaller, error) { return fh, nil })
	step := 0
	out := rt.writeDesiredFiles(context.Background(), "task-ech", 1, &step, desired, true)
	if !out.success() {
		t.Fatalf("write desired ECH files failed: %+v", out)
	}
	foundECH := false
	for _, name := range fh.writes {
		if name == "ech-keys.pem" {
			foundECH = true
		}
	}
	if !foundECH {
		t.Fatalf("ECH key file was not written: %v", fh.writes)
	}
	// Invalid ECH key material fails desired-state validation closed.
	desired.ECHKeyPEM = "not-an-ech-key"
	if err := rt.validateDesiredState(desired, desired.InstanceID, 1); err == nil {
		t.Fatal("invalid desired-state ECH key accepted")
	}
}

func freePortForAgentTest(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestCoreLifecycleStopStatusAndHelperProtocolMismatch(t *testing.T) {
	instanceID := testID(t)
	port := freePortForAgentTest(t)
	desired := buildM5Desired(t, instanceID, "node-1", 1, "127.0.0.1:24443", port)
	cp := &m5FakeCP{desired: map[int64]agentproto.DesiredStateResponse{0: desired, 1: desired}}
	// Stop requires no desired state and uses explicit instance name.
	fh := &m5FakeHelper{}
	rt := newM5RuntimeForTest(t, cp, func(string, time.Duration) (HelperCaller, error) { return fh, nil })
	rawParams, _ := json.Marshal(ops.CoreInstanceParams{InstanceID: instanceID, InstanceName: "node-1"})
	canonical, err := ops.ValidateTaskParameters(ops.TaskCoreInstanceStop, string(rawParams))
	if err != nil {
		t.Fatal(err)
	}
	assignment := agentproto.Assignment{TaskID: testID(t), Attempt: 1, Type: ops.TaskCoreInstanceStop, Preconditions: json.RawMessage(`{}`)}
	out := rt.executeCoreTask(context.Background(), assignment, canonical)
	if !out.success() || !strings.Contains(string(out.Result), `"unit_state":"inactive"`) {
		t.Fatalf("stop outcome: %+v result=%s", out, out.Result)
	}
	// Status on failed unit reports healthy=false as a successful observation.
	rawParams, _ = json.Marshal(ops.CoreInstanceParams{InstanceID: instanceID, InstanceName: "node-1"})
	canonical, _ = ops.ValidateTaskParameters(ops.TaskCoreInstanceStatus, string(rawParams))
	fh = &m5FakeHelper{statusState: "failed"}
	rt = newM5RuntimeForTest(t, cp, func(string, time.Duration) (HelperCaller, error) { return fh, nil })
	assignment = agentproto.Assignment{TaskID: testID(t), Attempt: 1, Type: ops.TaskCoreInstanceStatus, Preconditions: json.RawMessage(`{}`)}
	out = rt.executeCoreTask(context.Background(), assignment, canonical)
	if !out.success() || !strings.Contains(string(out.Result), `"healthy":false`) || !strings.Contains(string(out.Result), `"unit_state":"failed"`) {
		t.Fatalf("status failed outcome: %+v result=%s", out, out.Result)
	}
	// Helper write result mode mismatch fails closed as protocol error.
	rawApply, _ := json.Marshal(ops.CoreConfigApplyParams{
		InstanceID: instanceID, Generation: 1, ConfigSHA256: desired.ConfigSHA256,
		CertificateFingerprint: desired.Certificate.FingerprintSHA256,
	})
	canonicalApply, _ := ops.ValidateTaskParameters(ops.TaskCoreConfigApply, string(rawApply))
	cp = &m5FakeCP{desired: map[int64]agentproto.DesiredStateResponse{1: desired}}
	fh = &m5FakeHelper{writeMismatch: true}
	rt = newM5RuntimeForTest(t, cp, func(string, time.Duration) (HelperCaller, error) { return fh, nil })
	assignment = agentproto.Assignment{TaskID: testID(t), Attempt: 1, Type: ops.TaskCoreConfigApply, Preconditions: json.RawMessage(`{}`)}
	out = rt.executeCoreTask(context.Background(), assignment, canonicalApply)
	if out.success() || out.ErrorCode != "core_config_write_failed" || !strings.Contains(string(out.Result), `"rolled_back":false`) {
		t.Fatalf("helper protocol mismatch outcome: %+v result=%s", out, out.Result)
	}
}

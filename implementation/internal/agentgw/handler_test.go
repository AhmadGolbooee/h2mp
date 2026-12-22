package agentgw

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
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

type dummyConn struct{ net.Conn }

type testDesiredProvider struct {
	mu         sync.Mutex
	calls      []string
	instance   domain.ID
	generation int64
	err        error
}

func (p *testDesiredProvider) DesiredState(ctx context.Context, scope domain.TenantScope, instanceID domain.ID, generation int64) (agentproto.DesiredStateResponse, error) {
	p.mu.Lock()
	p.calls = append(p.calls, fmt.Sprintf("%s:%d", instanceID, generation))
	p.instance = instanceID
	p.generation = generation
	err := p.err
	p.mu.Unlock()
	if err != nil {
		return agentproto.DesiredStateResponse{}, err
	}
	return agentproto.DesiredStateResponse{
		InstanceID: string(instanceID), InstanceName: "node-1", Generation: 1, UnitName: "h2mp-instance@node-1.service",
		ConfigSHA256: strings.Repeat("a", 64), ConfigYAML: "listen: \":443\"\n", ClientCAPEM: "CA",
		Certificate: agentproto.DesiredCertificate{
			CertPEM: "CERT", KeyPEM: "KEY", FingerprintSHA256: strings.Repeat("b", 64),
		},
	}, nil
}

type adapterEnv struct {
	t          *testing.T
	srv        *Server
	eng        *ops.Engine
	st         *sqlite.Store
	clock      *testutil.FixedClock
	scope      domain.TenantScope
	tenantID   domain.ID
	peerUID    uint32
	agentID    string
	serverID   string
	reqCounter int
	desired    *testDesiredProvider
}

func newAdapterEnv(t *testing.T) *adapterEnv {
	t.Helper()
	return newAdapterEnvWithPollWait(t, time.Second)
}

func newAdapterEnvWithPollWait(t *testing.T, maxPollWait time.Duration) *adapterEnv {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	clock := testutil.NewFixedClock(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "agentgw.db"), store.Options{Clock: clock})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	now := clock.Now().UTC()
	tenant := domain.Tenant{ID: mustID(t), Slug: "default", Name: "Default", Status: domain.TenantActive, Settings: "{}", CreatedAt: now, UpdatedAt: now}
	if err := st.Tenants().Create(ctx, tenant); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	scope, err := domain.NewTenantScope(tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	eng, err := ops.New(ops.Options{Store: st, Clock: clock, LeaseDuration: 30 * time.Second, MaxPollWait: maxPollWait, MaxPollItems: 4})
	if err != nil {
		t.Fatal(err)
	}
	env := &adapterEnv{t: t, eng: eng, st: st, clock: clock, scope: scope, tenantID: tenant.ID, peerUID: 65534}
	desired := &testDesiredProvider{}
	env.desired = desired
	srv, err := NewServer(Config{
		SocketPath: filepath.Join(t.TempDir(), "agent.sock"), Store: st, Engine: eng, Clock: clock,
		AllowedUID: 65534, TenantSlug: "default", ServerName: "local",
		PeerCred:     func(net.Conn) (uint32, uint32, error) { return env.peerUID, 65534, nil },
		DesiredState: desired,
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	env.srv = srv
	return env
}

func mustID(t *testing.T) domain.ID {
	t.Helper()
	id, err := domain.NewID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *adapterEnv) nextReqID() string {
	e.reqCounter++
	return fmt.Sprintf("req-%08d", e.reqCounter)
}

type headers struct {
	reqID   string
	agentID string
	ts      string
	noTS    bool
	ct      string
}

func (e *adapterEnv) do(method, path string, body []byte, h headers) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), connContextKey{}, &dummyConn{}))
	if h.reqID != "" {
		req.Header.Set(agentproto.HeaderRequestID, h.reqID)
	}
	if h.agentID != "" {
		req.Header.Set(agentproto.HeaderAgentID, h.agentID)
	}
	if !h.noTS {
		ts := h.ts
		if ts == "" {
			ts = e.clock.Now().UTC().Format(time.RFC3339Nano)
		}
		req.Header.Set(agentproto.HeaderTimestamp, ts)
	}
	ct := h.ct
	if ct == "" {
		ct = "application/json"
	}
	if ct != "-" {
		req.Header.Set("Content-Type", ct)
	}
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	return rec
}

func (e *adapterEnv) jsonBody(v any) []byte {
	e.t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		e.t.Fatal(err)
	}
	return data
}

func (e *adapterEnv) bootstrap() agentproto.HeartbeatResponse {
	e.t.Helper()
	body := e.jsonBody(agentproto.HeartbeatRequest{
		Sequence: 1, AgentVersion: "0.4.0", ProtocolVersion: "1.0",
		Capabilities: ops.Capabilities(), Host: &agentproto.HostInfo{OS: "linux", Arch: "amd64"},
	})
	rec := e.do(http.MethodPost, "/agent/v1/heartbeat", body, headers{reqID: e.nextReqID()})
	if rec.Code != http.StatusOK {
		e.t.Fatalf("bootstrap heartbeat status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp agentproto.HeartbeatResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		e.t.Fatalf("decode heartbeat: %v", err)
	}
	if _, err := domain.ParseID(resp.AgentID); err != nil {
		e.t.Fatalf("invalid agent id: %v", err)
	}
	if resp.ProtocolVersion != "1.0" || resp.Config == nil || resp.Config.MaxPollItems <= 0 {
		e.t.Fatalf("unexpected heartbeat response: %+v", resp)
	}
	e.agentID = resp.AgentID
	e.serverID = resp.ServerID
	return resp
}

func decodeProblem(t *testing.T, rec *httptest.ResponseRecorder) agentproto.Problem {
	t.Helper()
	var p agentproto.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("decode problem: %v body=%s", err, rec.Body.String())
	}
	return p
}

func TestHeartbeatBootstrapAuthLimitsAndReplay(t *testing.T) {
	e := newAdapterEnv(t)
	hb := e.jsonBody(agentproto.HeartbeatRequest{Sequence: 1, AgentVersion: "0.4.0", ProtocolVersion: "1.0", Capabilities: ops.Capabilities()})

	// Peercred deny.
	e.peerUID = 1000
	rec := e.do(http.MethodPost, "/agent/v1/heartbeat", hb, headers{reqID: e.nextReqID()})
	if rec.Code != http.StatusForbidden || decodeProblem(t, rec).Code != agentproto.ProblemPermissionDenied {
		t.Fatalf("peer deny: status=%d body=%s", rec.Code, rec.Body.String())
	}
	e.peerUID = 65534

	// Missing/invalid request id, stale timestamp, wrong content type, method, path.
	if rec := e.do(http.MethodPost, "/agent/v1/heartbeat", hb, headers{}); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing request id: %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/agent/v1/heartbeat", hb, headers{reqID: "bad id!"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid request id accepted: %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/agent/v1/heartbeat", hb, headers{reqID: e.nextReqID(), ts: "not-a-timestamp"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid timestamp accepted: %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/agent/v1/heartbeat", hb, headers{reqID: e.nextReqID(), ts: e.clock.Now().Add(-6 * time.Minute).UTC().Format(time.RFC3339Nano)}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("skewed timestamp: %d body=%s", rec.Code, rec.Body.String())
	}
	if rec := e.do(http.MethodPost, "/agent/v1/heartbeat", hb, headers{reqID: e.nextReqID(), ct: "text/plain"}); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("bad content type: %d", rec.Code)
	}
	if rec := e.do(http.MethodGet, "/agent/v1/heartbeat", nil, headers{reqID: e.nextReqID()}); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("bad method: %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/agent/v1/unknown", hb, headers{reqID: e.nextReqID()}); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown path: %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/agent/v1/heartbeat", []byte(`{"sequence":1,"sequence":2}`), headers{reqID: e.nextReqID()}); rec.Code != http.StatusBadRequest || decodeProblem(t, rec).Code != agentproto.ProblemSchemaInvalid {
		t.Fatalf("duplicate key accepted: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(http.MethodPost, "/agent/v1/heartbeat", []byte(`{"sequence":1,"agent_version":"x","protocol_version":"1.0","unknown":true}`), headers{reqID: e.nextReqID()}); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field accepted: %d", rec.Code)
	}
	big := append([]byte(`{"sequence":1,"agent_version":"`), bytes.Repeat([]byte("a"), agentproto.MaxBodyBytes)...)
	big = append(big, []byte(`"}`)...)
	if rec := e.do(http.MethodPost, "/agent/v1/heartbeat", big, headers{reqID: e.nextReqID()}); rec.Code != http.StatusRequestEntityTooLarge || decodeProblem(t, rec).Code != agentproto.ProblemPayloadTooLarge {
		t.Fatalf("oversized body: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(http.MethodPost, "/agent/v1/heartbeat", e.jsonBody(agentproto.HeartbeatRequest{Sequence: 1, AgentVersion: "0.4.0", ProtocolVersion: "2.0"}), headers{reqID: e.nextReqID()}); rec.Code != http.StatusUpgradeRequired {
		t.Fatalf("bad protocol: %d %s", rec.Code, rec.Body.String())
	}

	// Valid bootstrap.
	reqID := e.nextReqID()
	rec = e.do(http.MethodPost, "/agent/v1/heartbeat", hb, headers{reqID: reqID})
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap: %d %s", rec.Code, rec.Body.String())
	}
	respBody := append([]byte(nil), rec.Body.Bytes()...)
	var resp agentproto.HeartbeatResponse
	if err := json.Unmarshal(respBody, &resp); err != nil {
		t.Fatal(err)
	}
	e.agentID, e.serverID = resp.AgentID, resp.ServerID

	// Exact replay returns stored response with header.
	rec = e.do(http.MethodPost, "/agent/v1/heartbeat", hb, headers{reqID: reqID})
	if rec.Code != http.StatusOK || rec.Header().Get("X-H2MP-Replayed") != "true" || !bytes.Equal(rec.Body.Bytes(), respBody) {
		t.Fatalf("replay mismatch: status=%d headers=%v body=%s", rec.Code, rec.Header(), rec.Body.String())
	}
	// Same request id with different body is rejected.
	other := e.jsonBody(agentproto.HeartbeatRequest{Sequence: 2, AgentVersion: "0.4.0", ProtocolVersion: "1.0", Capabilities: ops.Capabilities()})
	rec = e.do(http.MethodPost, "/agent/v1/heartbeat", other, headers{reqID: reqID})
	if rec.Code != http.StatusConflict || decodeProblem(t, rec).Code != agentproto.ProblemReplay {
		t.Fatalf("replay conflict: %d %s", rec.Code, rec.Body.String())
	}
	// Non-heartbeat endpoints require matching agent id.
	pollBody := e.jsonBody(agentproto.PollRequest{WaitSeconds: 0, MaxItems: 1})
	rec = e.do(http.MethodPost, "/agent/v1/channel/poll", pollBody, headers{reqID: e.nextReqID()})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("poll without agent id: %d %s", rec.Code, rec.Body.String())
	}
	rec = e.do(http.MethodPost, "/agent/v1/channel/poll", pollBody, headers{reqID: e.nextReqID(), agentID: string(mustID(t))})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("poll wrong agent id: %d %s", rec.Code, rec.Body.String())
	}
	rec = e.do(http.MethodPost, "/agent/v1/channel/poll", pollBody, headers{reqID: e.nextReqID(), agentID: e.agentID})
	if rec.Code != http.StatusOK {
		t.Fatalf("poll with identity: %d %s", rec.Code, rec.Body.String())
	}
	// Heartbeat with mismatched agent id header rejected.
	rec = e.do(http.MethodPost, "/agent/v1/heartbeat", other, headers{reqID: e.nextReqID(), agentID: string(mustID(t))})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("heartbeat wrong agent id: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPollAckResultFlowAndReplayConflict(t *testing.T) {
	e := newAdapterEnv(t)
	e.bootstrap()
	ctx := context.Background()
	key := "gw-idem-1"
	task, err := e.eng.Enqueue(ctx, e.scope, ops.EnqueueInput{
		Type: ops.TaskTestEcho, TargetType: "server", TargetID: e.serverID, ServerID: domainIDPtr(domain.ID(e.serverID)),
		Parameters: `{"message":"hello"}`, IdempotencyKey: &key, MaxAttempts: 2,
	})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	pollBody := e.jsonBody(agentproto.PollRequest{WaitSeconds: 0, MaxItems: 2})
	rec := e.do(http.MethodPost, "/agent/v1/channel/poll", pollBody, headers{reqID: e.nextReqID(), agentID: e.agentID})
	if rec.Code != http.StatusOK {
		t.Fatalf("poll: %d %s", rec.Code, rec.Body.String())
	}
	var pollResp agentproto.PollResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &pollResp); err != nil {
		t.Fatal(err)
	}
	if len(pollResp.Assignments) != 1 || pollResp.Assignments[0].TaskID != string(task.ID) || pollResp.Assignments[0].Attempt != 1 {
		t.Fatalf("unexpected assignments: %+v", pollResp)
	}
	a := pollResp.Assignments[0]
	// Out of range poll params.
	if rec := e.do(http.MethodPost, "/agent/v1/channel/poll", e.jsonBody(agentproto.PollRequest{WaitSeconds: 6, MaxItems: 1}), headers{reqID: e.nextReqID(), agentID: e.agentID}); rec.Code != http.StatusBadRequest {
		t.Fatalf("wait out of range: %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, "/agent/v1/channel/poll", e.jsonBody(agentproto.PollRequest{WaitSeconds: 0, MaxItems: 21}), headers{reqID: e.nextReqID(), agentID: e.agentID}); rec.Code != http.StatusBadRequest {
		t.Fatalf("max items out of range: %d", rec.Code)
	}
	ackPath := "/agent/v1/operations/" + a.TaskID + "/ack"
	resPath := "/agent/v1/operations/" + a.TaskID + "/result"
	// Wrong lease.
	if rec := e.do(http.MethodPost, ackPath, e.jsonBody(agentproto.AckRequest{Attempt: 1, LeaseID: "wrong-lease"}), headers{reqID: e.nextReqID(), agentID: e.agentID}); rec.Code != http.StatusConflict || decodeProblem(t, rec).Code != agentproto.ProblemLeaseMismatch {
		t.Fatalf("wrong lease ack: %d %s", rec.Code, rec.Body.String())
	}
	ackBody := e.jsonBody(agentproto.AckRequest{Attempt: a.Attempt, LeaseID: a.LeaseID})
	rec = e.do(http.MethodPost, ackPath, ackBody, headers{reqID: e.nextReqID(), agentID: e.agentID})
	if rec.Code != http.StatusOK {
		t.Fatalf("ack: %d %s", rec.Code, rec.Body.String())
	}
	var ack agentproto.AckResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &ack); err != nil || ack.Status != string(domain.TaskRunning) || ack.Stored {
		t.Fatalf("unexpected ack: %+v err=%v", ack, err)
	}
	// Duplicate ack with new request id is idempotent.
	rec = e.do(http.MethodPost, ackPath, ackBody, headers{reqID: e.nextReqID(), agentID: e.agentID})
	if rec.Code != http.StatusOK {
		t.Fatalf("duplicate ack: %d %s", rec.Code, rec.Body.String())
	}
	var ack2 agentproto.AckResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &ack2)
	if !ack2.Stored {
		t.Fatalf("duplicate ack not stored: %+v", ack2)
	}
	resultBody := e.jsonBody(agentproto.ResultRequest{Attempt: a.Attempt, LeaseID: a.LeaseID, Success: true, Result: json.RawMessage(`{"echo":"hello"}`)})
	rec = e.do(http.MethodPost, resPath, resultBody, headers{reqID: e.nextReqID(), agentID: e.agentID})
	if rec.Code != http.StatusOK {
		t.Fatalf("result: %d %s", rec.Code, rec.Body.String())
	}
	var res agentproto.ResultResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Status != string(domain.TaskSucceeded) || res.Stored {
		t.Fatalf("unexpected result: %+v err=%v", res, err)
	}
	// Duplicate result with new request id returns stored ack.
	rec = e.do(http.MethodPost, resPath, resultBody, headers{reqID: e.nextReqID(), agentID: e.agentID})
	if rec.Code != http.StatusOK {
		t.Fatalf("duplicate result: %d %s", rec.Code, rec.Body.String())
	}
	var dup agentproto.ResultResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &dup)
	if !dup.Stored || dup.Status != string(domain.TaskSucceeded) {
		t.Fatalf("duplicate result not stored: %+v", dup)
	}
	// Same request id + same body replays stored HTTP response.
	replayID := e.nextReqID()
	firstReplay := e.do(http.MethodPost, resPath, resultBody, headers{reqID: replayID, agentID: e.agentID})
	secondReplay := e.do(http.MethodPost, resPath, resultBody, headers{reqID: replayID, agentID: e.agentID})
	if firstReplay.Code != http.StatusOK || secondReplay.Code != http.StatusOK || secondReplay.Header().Get("X-H2MP-Replayed") != "true" || firstReplay.Body.String() != secondReplay.Body.String() {
		t.Fatalf("http replay mismatch: %d %d %s", firstReplay.Code, secondReplay.Code, secondReplay.Body.String())
	}
	// Conflicting result for terminal task.
	conflictBody := e.jsonBody(agentproto.ResultRequest{Attempt: a.Attempt, LeaseID: a.LeaseID, Success: true, Result: json.RawMessage(`{"echo":"tampered"}`)})
	rec = e.do(http.MethodPost, resPath, conflictBody, headers{reqID: e.nextReqID(), agentID: e.agentID})
	if rec.Code != http.StatusConflict || decodeProblem(t, rec).Code != agentproto.ProblemDuplicateResult {
		t.Fatalf("conflicting result: %d %s", rec.Code, rec.Body.String())
	}
	// Bad result field combinations.
	if rec := e.do(http.MethodPost, resPath, e.jsonBody(agentproto.ResultRequest{Attempt: 1, LeaseID: a.LeaseID, Success: true, ErrorClass: "transient"}), headers{reqID: e.nextReqID(), agentID: e.agentID}); rec.Code != http.StatusBadRequest {
		t.Fatalf("success with error fields accepted: %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, resPath, e.jsonBody(agentproto.ResultRequest{Attempt: 1, LeaseID: a.LeaseID, Success: false, ErrorClass: "bogus"}), headers{reqID: e.nextReqID(), agentID: e.agentID}); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad error class accepted: %d", rec.Code)
	}
	if err := e.st.Audit().VerifyChain(ctx, &e.scope); err != nil {
		t.Fatalf("audit chain: %v", err)
	}
}

func domainIDPtr(id domain.ID) *domain.ID { return &id }

func TestDesiredStateEndpointAuthBoundsAndNoReplayPersistence(t *testing.T) {
	e := newAdapterEnv(t)
	e.bootstrap()
	instanceID := mustID(t)
	path := "/agent/v1/desired-state/" + string(instanceID) + "?generation=1"
	rec := e.do(http.MethodGet, path, nil, headers{reqID: e.nextReqID(), agentID: e.agentID})
	if rec.Code != http.StatusOK {
		t.Fatalf("desired state: %d %s", rec.Code, rec.Body.String())
	}
	var out agentproto.DesiredStateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.InstanceID != string(instanceID) || out.InstanceName != "node-1" {
		t.Fatalf("unexpected desired state: %+v err=%v", out, err)
	}
	// Same request id is not replayed from persistent storage (secrets not stored).
	rec2 := e.do(http.MethodGet, path, nil, headers{reqID: e.nextReqID(), agentID: e.agentID})
	if rec2.Code != http.StatusOK || rec2.Header().Get("X-H2MP-Replayed") != "" {
		t.Fatalf("desired state unexpected replay: %d %v", rec2.Code, rec2.Header())
	}
	if e.desired.generation != 1 || e.desired.instance != instanceID {
		t.Fatalf("provider call mismatch: gen=%d id=%s", e.desired.generation, e.desired.instance)
	}
	// Wrong agent, missing headers, invalid query, wrong method rejected.
	if rec := e.do(http.MethodGet, path, nil, headers{reqID: e.nextReqID(), agentID: string(mustID(t))}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong agent desired state: %d", rec.Code)
	}
	if rec := e.do(http.MethodGet, "/agent/v1/desired-state/"+string(instanceID)+"?generation=x", nil, headers{reqID: e.nextReqID(), agentID: e.agentID}); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid generation: %d", rec.Code)
	}
	if rec := e.do(http.MethodGet, "/agent/v1/desired-state/"+string(instanceID)+"?other=1", nil, headers{reqID: e.nextReqID(), agentID: e.agentID}); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown query: %d", rec.Code)
	}
	if rec := e.do(http.MethodPost, path, []byte(`{}`), headers{reqID: e.nextReqID(), agentID: e.agentID}); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST desired state: %d", rec.Code)
	}
	// Provider error mapped safely.
	e.desired.mu.Lock()
	e.desired.err = domain.NotFoundError("missing config")
	e.desired.mu.Unlock()
	if rec := e.do(http.MethodGet, path, nil, headers{reqID: e.nextReqID(), agentID: e.agentID}); rec.Code != http.StatusNotFound || decodeProblem(t, rec).Code != "not_found" {
		t.Fatalf("provider error mapping: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPollConcurrencyLimit(t *testing.T) {
	e := newAdapterEnvWithPollWait(t, 10*time.Second)
	e.bootstrap()
	body := e.jsonBody(agentproto.PollRequest{WaitSeconds: 10, MaxItems: 1})
	reqIDs := []string{e.nextReqID(), e.nextReqID()}
	var wg sync.WaitGroup
	results := make(chan int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			rec := e.do(http.MethodPost, "/agent/v1/channel/poll", body, headers{reqID: id, agentID: e.agentID})
			results <- rec.Code
		}(reqIDs[i])
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		e.srv.pollMu.Lock()
		active := e.srv.activePoll[e.agentID]
		e.srv.pollMu.Unlock()
		if active == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("first two polls did not become active: active=%d", active)
		}
		time.Sleep(5 * time.Millisecond)
	}
	third := e.do(http.MethodPost, "/agent/v1/channel/poll", body, headers{reqID: e.nextReqID(), agentID: e.agentID})
	if third.Code != http.StatusTooManyRequests || decodeProblem(t, third).Code != agentproto.ProblemTooManyPolls {
		t.Fatalf("third poll not limited: %d %s", third.Code, third.Body.String())
	}
	wg.Wait()
	close(results)
	for code := range results {
		if code != http.StatusOK {
			t.Fatalf("concurrent poll failed: %d", code)
		}
	}
	if !strings.Contains(third.Body.String(), agentproto.ProblemTooManyPolls) {
		t.Fatalf("unexpected third body: %s", third.Body.String())
	}
}

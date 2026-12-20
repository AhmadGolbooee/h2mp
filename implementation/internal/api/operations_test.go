package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
)

func TestOperationsAPIAuthListGetCancelRetryAndConflicts(t *testing.T) {
	e := newAPIEnv(t, nil)
	unauth := e.newClient()
	resp, body := e.request(unauth, http.MethodGet, "/api/v1/operations", nil)
	expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")

	c, _ := e.loggedInOwner()
	scope, err := domain.NewTenantScope(e.boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	identity, err := e.svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "0.4.0", "linux", "amd64", ops.Capabilities())
	if err != nil {
		t.Fatalf("ensure local agent: %v", err)
	}
	serverID := identity.ServerID
	key := "api-op-1"
	task, err := e.svc.Ops().Enqueue(ctx, scope, ops.EnqueueInput{
		Type: ops.TaskTestHelperPing, TargetType: "server", TargetID: string(serverID), ServerID: &serverID,
		Parameters: "{}", IdempotencyKey: &key, MaxAttempts: 2,
	})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	resp, body = e.request(c, http.MethodGet, "/api/v1/operations", nil, withCSRF(e, c))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status=%d body=%s", resp.StatusCode, body)
	}
	var listed struct {
		Items []struct {
			ID         string          `json:"id"`
			Type       string          `json:"type"`
			Status     string          `json:"status"`
			Parameters json.RawMessage `json:"parameters"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Items) != 1 || listed.Items[0].ID != string(task.ID) || listed.Items[0].Type != ops.TaskTestHelperPing || listed.Items[0].Status != string(domain.TaskQueued) || string(listed.Items[0].Parameters) != "{}" {
		t.Fatalf("unexpected list: %s", body)
	}
	if resp, body = e.request(c, http.MethodGet, "/api/v1/operations?limit=0", nil); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid limit accepted: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(c, http.MethodGet, "/api/v1/operations/"+string(task.ID), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get status=%d body=%s", resp.StatusCode, body)
	}
	if resp, body = e.request(c, http.MethodGet, "/api/v1/operations/not-an-id", nil); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid id accepted: %d %s", resp.StatusCode, body)
	}
	if resp, body = e.request(c, http.MethodGet, "/api/v1/operations/01a29353-a430-7bfd-a025-9b6112dd9999", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing operation status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = e.request(c, http.MethodPost, "/api/v1/operations/"+string(task.ID)+"/cancel", nil, withCSRF(e, c))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cancel queued: %d %s", resp.StatusCode, body)
	}
	var cancelled struct {
		Status string `json:"status"`
	}
	_ = json.Unmarshal(body, &cancelled)
	if cancelled.Status != string(domain.TaskCancelled) {
		t.Fatalf("cancel status: %s", body)
	}
	// Terminal cancel conflict.
	resp, body = e.request(c, http.MethodPost, "/api/v1/operations/"+string(task.ID)+"/cancel", nil, withCSRF(e, c))
	expectProblem(t, resp, body, http.StatusConflict, "conflict")
	// Retry cancelled task with optional body.
	retryBody := map[string]string{"idempotency_key": "api-op-retry-1"}
	resp, body = e.request(c, http.MethodPost, "/api/v1/operations/"+string(task.ID)+"/retry", retryBody, withCSRF(e, c))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("retry status=%d body=%s", resp.StatusCode, body)
	}
	var retried struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Type   string `json:"type"`
	}
	_ = json.Unmarshal(body, &retried)
	if retried.ID == "" || retried.ID == string(task.ID) || retried.Status != string(domain.TaskQueued) || retried.Type != ops.TaskTestHelperPing {
		t.Fatalf("unexpected retry response: %s", body)
	}
	if loc := resp.Header.Get("Location"); loc != "/api/v1/operations/"+retried.ID {
		t.Fatalf("missing Location: %q", loc)
	}
	// Retry idempotency conflict with different body.
	resp, body = e.request(c, http.MethodPost, "/api/v1/operations/"+string(task.ID)+"/retry", map[string]string{"idempotency_key": "api-op-retry-1"}, withCSRF(e, c))
	if resp.StatusCode != http.StatusCreated || resp.Header.Get("Location") != "/api/v1/operations/"+retried.ID {
		t.Fatalf("idempotent retry mismatch: %d %s", resp.StatusCode, body)
	}
	// Walk the retried task to running and verify running cancel is rejected.
	assignments, err := e.svc.Ops().Poll(ctx, scope, identity, 0, 2)
	if err != nil || len(assignments) != 1 || assignments[0].TaskID != retried.ID {
		t.Fatalf("poll retry task: %+v err=%v", assignments, err)
	}
	if _, err := e.svc.Ops().Ack(ctx, scope, identity, domain.ID(retried.ID), 1, assignments[0].LeaseID); err != nil {
		t.Fatalf("ack: %v", err)
	}
	resp, body = e.request(c, http.MethodPost, "/api/v1/operations/"+retried.ID+"/cancel", nil, withCSRF(e, c))
	expectProblem(t, resp, body, http.StatusConflict, "conflict")
	// Retry while active conflict.
	resp, body = e.request(c, http.MethodPost, "/api/v1/operations/"+retried.ID+"/retry", nil, withCSRF(e, c))
	expectProblem(t, resp, body, http.StatusConflict, "conflict")
	// Audit transitions exist for the operator action.
	events, err := e.st.Audit().List(ctx, &scope, 200)
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]bool{}
	for _, ev := range events {
		actions[ev.Action] = true
	}
	for _, want := range []string{"operation.enqueued", "operation.cancelled", "operation.retry_enqueued"} {
		if !actions[want] {
			t.Fatalf("audit action %s missing", want)
		}
	}
	_ = time.Second
}

package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
)

func createM8Instance(t *testing.T, e *apiEnv, owner *http.Client, name string, statsPort int) string {
	t.Helper()
	cfg := map[string]any{
		"listen":             ":24443",
		"tls":                map[string]any{"sni_guard": "strict", "sans": []string{"localhost"}},
		"auth":               map[string]any{"type": "password", "password": "m8-instance-password-canary"},
		"traffic_stats_port": statsPort,
	}
	resp, body := e.request(owner, http.MethodPost, "/api/v1/instances", map[string]any{"name": name, "config": cfg}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create instance %s: %d %s", name, resp.StatusCode, body)
	}
	var out struct {
		Instance struct {
			ID string `json:"id"`
		} `json:"instance"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.Instance.ID == "" {
		t.Fatalf("instance response: %s", body)
	}
	return out.Instance.ID
}

func TestM8ConfigDiffRollbackRevisionsAndSafeDelete(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	ctx := context.Background()
	if _, err := e.svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "0.8.0-m8", "linux", "amd64", ops.Capabilities()); err != nil {
		t.Fatalf("ensure local agent: %v", err)
	}
	instanceID := createM8Instance(t, e, owner, "m8-diff-node", 29011)

	// Dry-run validate with diff against active revision.
	modified := map[string]any{
		"listen":             ":24443",
		"tls":                map[string]any{"sni_guard": "strict", "sans": []string{"localhost", "edge.example.com"}},
		"auth":               map[string]any{"type": "password", "password": "m8-instance-password-canary"},
		"traffic_stats_port": 29012,
	}
	resp, body := e.request(owner, http.MethodPost, "/api/v1/instances/"+instanceID+"/config/validate?against=active", modified, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("validate diff: %d %s", resp.StatusCode, body)
	}
	var validation struct {
		Valid          bool             `json:"valid"`
		BaseGeneration int64            `json:"base_generation"`
		Diff           []map[string]any `json:"diff"`
		Normalized     map[string]any   `json:"normalized_config"`
	}
	if err := json.Unmarshal(body, &validation); err != nil {
		t.Fatalf("validate diff body: %v %s", err, body)
	}
	if !validation.Valid || validation.BaseGeneration != 1 || len(validation.Diff) == 0 {
		t.Fatalf("unexpected validation diff: %s", body)
	}
	if strings.Contains(string(body), "m8-instance-password-canary") {
		t.Fatalf("validation leaked plaintext password: %s", body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/instances/"+instanceID+"/config/validate?against=99", modified, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/instances/"+instanceID+"/config/validate?bad=1", modified, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "invalid_query")

	// New revision 2, revisions alias lists history newest-first.
	resp, body = e.request(owner, http.MethodPut, "/api/v1/instances/"+instanceID+"/config", modified, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("put config rev2: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/instances/"+instanceID+"/config/revisions", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"generation":2`) || !strings.Contains(string(body), `"generation":1`) {
		t.Fatalf("config revisions: %d %s", resp.StatusCode, body)
	}

	// Rollback to generation 1 creates revision 3 and enqueues apply operation.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/instances/"+instanceID+"/config/rollback", map[string]any{"generation": 1}, withCSRF(e, owner), withHeader("Idempotency-Key", "m8-rollback-1"))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("rollback: %d %s", resp.StatusCode, body)
	}
	var rollbackTask struct {
		OperationID string `json:"operation_id"`
		Status      string `json:"status"`
	}
	if err := json.Unmarshal(body, &rollbackTask); err != nil || rollbackTask.OperationID == "" {
		t.Fatalf("rollback response: %s", body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/instances/"+instanceID+"/config", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"generation":3`) {
		t.Fatalf("config after rollback: %d %s", resp.StatusCode, body)
	}
	// Idempotency replay returns the same operation without a new revision.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/instances/"+instanceID+"/config/rollback", map[string]any{"generation": 1}, withCSRF(e, owner), withHeader("Idempotency-Key", "m8-rollback-1"))
	if resp.StatusCode != http.StatusAccepted || !strings.Contains(string(body), rollbackTask.OperationID) {
		t.Fatalf("rollback replay: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/instances/"+instanceID+"/config/rollback", map[string]any{"generation": 999}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/instances/"+instanceID+"/config/rollback", map[string]any{"generation": 0}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")

	// DELETE rejects an instance that is running/degraded/provisioning.
	scope, err := domain.NewTenantScope(e.boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	inst, err := e.st.Instances().Get(ctx, scope, domain.ID(instanceID))
	if err != nil {
		t.Fatal(err)
	}
	inst.Status = domain.InstanceRunning
	inst.UpdatedAt = e.clock.Now().UTC()
	if err := e.st.Instances().Update(ctx, scope, inst); err != nil {
		t.Fatalf("set running: %v", err)
	}
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/instances/"+instanceID, nil, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusConflict, "conflict")

	// Move to stopped via store (simulating lifecycle) and decommission synchronously.
	inst, err = e.st.Instances().Get(ctx, scope, domain.ID(instanceID))
	if err != nil {
		t.Fatal(err)
	}
	inst.Status = domain.InstanceStopped
	inst.UpdatedAt = e.clock.Now().UTC()
	if err := e.st.Instances().Update(ctx, scope, inst); err != nil {
		t.Fatalf("set stopped: %v", err)
	}
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/instances/"+instanceID, nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete stopped instance: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/instances/"+instanceID, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"decommissioned"`) || !strings.Contains(string(body), `"enabled":false`) {
		t.Fatalf("decommissioned instance: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/instances/"+instanceID, nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete idempotent: %d %s", resp.StatusCode, body)
	}
}

func TestM8PaginationServersAndSystemHealth(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	ctx := context.Background()
	local, err := e.svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "0.8.0-m8", "linux", "amd64", ops.Capabilities())
	if err != nil {
		t.Fatalf("ensure local agent: %v", err)
	}
	// Servers read-only local views.
	resp, body := e.request(owner, http.MethodGet, "/api/v1/servers", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), string(local.ServerID)) {
		t.Fatalf("list servers: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/servers/"+string(local.ServerID), nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"kind":"local"`) {
		t.Fatalf("get server: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/servers/"+string(local.ServerID)+"/health", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"server_id":"`+string(local.ServerID)+`"`) || !strings.Contains(string(body), `"agent":{`) {
		t.Fatalf("server health: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/servers/"+string(local.ServerID)+"/agent", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"agent_id":"`+string(local.AgentID)+`"`) {
		t.Fatalf("server agent: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/servers/not-an-id", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")

	// System health requires auth and returns redacted summary.
	resp, body = e.request(e.newClient(), http.MethodGet, "/api/v1/system/health", nil)
	expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")
	resp, body = e.request(owner, http.MethodGet, "/api/v1/system/health", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"database":"ok"`) || !strings.Contains(string(body), `"bootstrapped":true`) {
		t.Fatalf("system health: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), e.master.String()) || strings.Contains(string(body), "one_time_password") {
		t.Fatalf("system health leaked secrets: %s", body)
	}

	// Create profile and users for user pagination.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/access-profiles", map[string]any{
		"name": "Page Profile", "subscription_formats": []string{"uri"}, "is_default": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create profile: %d %s", resp.StatusCode, body)
	}
	profileID := decodeBody[struct {
		ID string `json:"id"`
	}](t, body).ID
	for _, name := range []string{"u1", "u2", "u3"} {
		resp, body = e.request(owner, http.MethodPost, "/api/v1/users", map[string]any{"username": name, "access_profile_id": profileID}, withCSRF(e, owner))
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create user %s: %d %s", name, resp.StatusCode, body)
		}
	}
	type page struct {
		Items      []map[string]any `json:"items"`
		NextCursor string           `json:"next_cursor"`
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users?limit=2", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("users page 1: %d %s", resp.StatusCode, body)
	}
	first := decodeBody[page](t, body)
	if len(first.Items) != 2 || first.NextCursor == "" {
		t.Fatalf("users page1 items=%d cursor=%q", len(first.Items), first.NextCursor)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users?limit=2&cursor="+first.NextCursor, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("users page 2: %d %s", resp.StatusCode, body)
	}
	second := decodeBody[page](t, body)
	if len(second.Items) != 1 || second.NextCursor != "" {
		t.Fatalf("users page2 items=%d cursor=%q", len(second.Items), second.NextCursor)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users?status=active&access_profile_id="+profileID, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"items"`) {
		t.Fatalf("users filter: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users?status=bogus", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users?unknown=1", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "invalid_query")
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users?cursor=tampered.cursor", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "invalid_cursor")

	// Instance pagination and filters.
	createM8Instance(t, e, owner, "page-node-1", 29021)
	createM8Instance(t, e, owner, "page-node-2", 29022)
	resp, body = e.request(owner, http.MethodGet, "/api/v1/instances?limit=1&enabled=true", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("instances page 1: %d %s", resp.StatusCode, body)
	}
	instPage := decodeBody[page](t, body)
	if len(instPage.Items) != 1 || instPage.NextCursor == "" {
		t.Fatalf("instances page1 items=%d cursor=%q", len(instPage.Items), instPage.NextCursor)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/instances?limit=1&enabled=true&cursor="+instPage.NextCursor, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("instances page 2: %d %s", resp.StatusCode, body)
	}
	instPage2 := decodeBody[page](t, body)
	if len(instPage2.Items) != 1 {
		t.Fatalf("instances page2 items=%d", len(instPage2.Items))
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/instances?enabled=maybe", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodGet, "/api/v1/instances?sort=name", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")

	// Operation list pagination/filter and unknown-query rejection.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/operations?limit=1", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("operations page: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/operations?unknown=1", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "invalid_query")
	resp, body = e.request(owner, http.MethodGet, "/api/v1/operations?status=bogus", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
}

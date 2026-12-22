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

func TestM12ClosureRemoteLifecycleAPIValidation(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	resp, body := e.request(owner, http.MethodPost, "/api/v1/servers", map[string]any{"name": "api-lifecycle-node"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create server: %d %s", resp.StatusCode, body)
	}
	created := decodeBody[struct {
		ServerID string `json:"server_id"`
	}](t, body)
	// No Agent enrolled yet: backup queue is refused rather than fabricating success.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/servers/"+created.ServerID+"/backups", map[string]any{}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("backup without agent: %d %s", resp.StatusCode, body)
	}
	tenants, err := e.st.Tenants().List(context.Background())
	if err != nil || len(tenants) != 1 {
		t.Fatalf("tenants: %+v err=%v", tenants, err)
	}
	scope, _ := domain.NewTenantScope(tenants[0].ID)
	serverID := domain.ID(created.ServerID)
	agentID, _ := domain.NewID()
	if _, err := e.st.AgentCredentials().CreateAgent(context.Background(), scope, serverID, agentID, agentproto.ProtocolVersion, "1.0.0-m12", "linux", "amd64", ops.Capabilities(), e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/servers/"+created.ServerID+"/backups", map[string]any{}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted || !strings.Contains(string(body), "operation_task_id") || strings.Contains(string(body), "key_hex") {
		t.Fatalf("queue node backup: %d %s", resp.StatusCode, body)
	}
	var queued struct {
		Backup struct {
			ID string `json:"id"`
		} `json:"backup"`
		OperationTaskID string `json:"operation_task_id"`
	}
	if err := json.Unmarshal(body, &queued); err != nil || queued.Backup.ID == "" || queued.OperationTaskID == "" {
		t.Fatalf("queued backup response: %s", body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/servers/"+created.ServerID+"/backups", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"scope":"server"`) {
		t.Fatalf("list node backups: %d %s", resp.StatusCode, body)
	}
	// Restore requires a completed backup and exact confirmation.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/backups/"+queued.Backup.ID+"/restore-remote", map[string]any{"confirmation": "wrong"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusUnprocessableEntity && resp.StatusCode != http.StatusConflict {
		t.Fatalf("restore validation: %d %s", resp.StatusCode, body)
	}
	// Invalid upload/plan payloads fail closed at the API boundary.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/updates/bundles", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"items"`) {
		t.Fatalf("list update bundles: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/updates/bundles", map[string]any{
		"public_key_hex": strings.Repeat("a", 64), "archive_base64": "not-base64!",
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid update upload: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/updates/plans", map[string]any{"artifact_id": "missing"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing artifact plan: %d %s", resp.StatusCode, body)
	}
}

package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/network"
	"h2mp.local/h2mp/internal/ops"
)

func completeM10Operation(t *testing.T, e *apiEnv, ctx context.Context, scope domain.TenantScope, identity domain.LocalAgent, taskID string, success bool, result map[string]any) {
	t.Helper()
	assignments, err := e.svc.Ops().Poll(ctx, scope, identity, 0, 5)
	if err != nil {
		t.Fatalf("poll %s: %v", taskID, err)
	}
	var assignment *agentproto.Assignment
	for i := range assignments {
		if assignments[i].TaskID == taskID {
			assignment = &assignments[i]
			break
		}
	}
	if assignment == nil {
		t.Fatalf("operation %s not assigned: %+v", taskID, assignments)
	}
	if _, err := e.svc.Ops().Ack(ctx, scope, identity, domain.ID(assignment.TaskID), assignment.Attempt, assignment.LeaseID); err != nil {
		t.Fatalf("ack %s: %v", taskID, err)
	}
	input := ops.ResultInput{TaskID: domain.ID(assignment.TaskID), Attempt: assignment.Attempt, LeaseID: assignment.LeaseID, Success: success}
	if success {
		raw, _ := json.Marshal(result)
		input.Result = raw
	} else {
		input.ErrorClass = agentproto.ErrorClassTransient
		input.ErrorCode = "helper_unavailable"
		input.ErrorMessage = "helper is unavailable in this simulated task"
	}
	if _, err := e.svc.Ops().ReportResult(ctx, scope, identity, input); err != nil {
		t.Fatalf("report %s: %v", taskID, err)
	}
}

type m10FirewallPlan struct {
	DesiredSHA256  string `json:"desired_sha256"`
	CompiledScript string `json:"compiled_script"`
	Drift          bool   `json:"drift"`
	ActualKnown    bool   `json:"actual_known"`
	Observed       struct {
		TablePresent  bool   `json:"table_present"`
		ActualSHA256  string `json:"actual_sha256"`
		DesiredSHA256 string `json:"desired_sha256"`
		Source        string `json:"source"`
		LastError     string `json:"last_error"`
	} `json:"observed"`
	Rules []struct {
		ID          string `json:"id"`
		AppliedHash string `json:"applied_hash"`
	} `json:"rules"`
}

func TestM10FirewallPortsAndHoppingOperationStateTransitions(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, owner, "m10state", []string{"uri"})
	ctx := context.Background()
	identity, err := e.svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "0.10.0-m10", "linux", "amd64", ops.Capabilities())
	if err != nil {
		t.Fatal(err)
	}
	scope, err := domain.NewTenantScope(e.boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	accepted := func(method, path string, payload any) string {
		t.Helper()
		resp, body := e.request(owner, method, path, payload, withCSRF(e, owner))
		if resp.StatusCode != http.StatusAccepted {
			t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, body)
		}
		return decodeBody[struct {
			OperationID string `json:"operation_id"`
		}](t, body).OperationID
	}
	plan := func() m10FirewallPlan {
		t.Helper()
		resp, body := e.request(owner, http.MethodGet, "/api/v1/firewall", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("firewall plan: %d %s", resp.StatusCode, body)
		}
		var view m10FirewallPlan
		if err := json.Unmarshal(body, &view); err != nil {
			t.Fatal(err)
		}
		return view
	}

	resp, body := e.request(owner, http.MethodPost, "/api/v1/firewall-rules", map[string]any{
		"rule_group": "state", "description": "core listener", "priority": 100, "family": "ipv4", "protocol": "udp",
		"port_start": 24443, "port_end": 24443, "action": "accept", "enabled": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create firewall rule: %d %s", resp.StatusCode, body)
	}
	_ = decodeBody[struct {
		ID string `json:"id"`
	}](t, body).ID
	initial := plan()
	if initial.ActualKnown || !initial.Drift || initial.DesiredSHA256 == "" || initial.Rules[0].AppliedHash != "" {
		t.Fatalf("initial plan: %+v", initial)
	}
	if !strings.Contains(initial.CompiledScript, "udp dport 24443 accept") {
		t.Fatalf("compiled plan: %s", initial.CompiledScript)
	}
	afterApply := strings.Repeat("a", 64)
	op := accepted(http.MethodPost, "/api/v1/firewall/apply", map[string]any{"confirm": true})
	completeM10Operation(t, e, ctx, scope, identity, op, true, map[string]any{
		"table": "inet h2mp", "plan_sha256": initial.DesiredSHA256, "chains": 1, "applied": true,
		"snapshot_id": strings.Repeat("b", 32), "present": true, "after_sha256": afterApply,
	})
	applied := plan()
	if !applied.ActualKnown || applied.Drift || applied.Observed.ActualSHA256 != afterApply || applied.Observed.DesiredSHA256 != initial.DesiredSHA256 || applied.Observed.Source != "apply" || applied.Rules[0].AppliedHash != afterApply {
		t.Fatalf("applied plan: %+v", applied)
	}

	// A new desired rule makes the applied state stale (drift) before apply.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/firewall-rules", map[string]any{
		"rule_group": "state", "description": "new listener", "priority": 100, "family": "ipv4", "protocol": "tcp",
		"port_start": 24444, "port_end": 24444, "action": "accept", "enabled": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create second rule: %d %s", resp.StatusCode, body)
	}
	if stale := plan(); !stale.Drift || stale.Observed.ActualSHA256 != afterApply {
		t.Fatalf("stale plan did not report drift: %+v", stale)
	}

	// Observation updates actual state without changing desired state.
	observedHash := strings.Repeat("c", 64)
	op = accepted(http.MethodPost, "/api/v1/firewall/observe", map[string]any{})
	completeM10Operation(t, e, ctx, scope, identity, op, true, map[string]any{"present": true, "sha256": observedHash, "observed_at": e.clock.Now().UTC()})
	observed := plan()
	if !observed.ActualKnown || observed.Observed.ActualSHA256 != observedHash || observed.Observed.Source != "observe" || !observed.Drift {
		t.Fatalf("observed plan: %+v", observed)
	}

	// Rollback records the verified restored digest instead of a guess.
	restoredHash := strings.Repeat("d", 64)
	snapshot := strings.Repeat("e", 32)
	op = accepted(http.MethodPost, "/api/v1/firewall/rollback", map[string]any{"snapshot_id": snapshot, "confirm": true})
	completeM10Operation(t, e, ctx, scope, identity, op, true, map[string]any{"snapshot_id": snapshot, "restored": true, "present": false, "sha256": restoredHash})
	rolledBack := plan()
	if rolledBack.Observed.ActualSHA256 != restoredHash || rolledBack.Observed.TablePresent || rolledBack.Observed.Source != "rollback" || !rolledBack.Drift {
		t.Fatalf("rolled back plan: %+v", rolledBack)
	}

	// Failed apply records an honest error and preserves the last observation.
	op = accepted(http.MethodPost, "/api/v1/firewall/apply", map[string]any{"confirm": true})
	completeM10Operation(t, e, ctx, scope, identity, op, false, nil)
	failed := plan()
	if failed.Observed.LastError == "" || failed.Observed.ActualSHA256 != restoredHash || failed.Observed.Source != "rollback" {
		t.Fatalf("failed apply state: %+v", failed)
	}

	// Port check results update the inventory; failures leave the status unknown.
	portsView := func() map[string]string {
		t.Helper()
		resp, body := e.request(owner, http.MethodGet, "/api/v1/ports?instance_id="+fx.instanceID, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("list ports: %d %s", resp.StatusCode, body)
		}
		parsed := decodeBody[struct {
			Items []struct {
				ID          string `json:"id"`
				CheckStatus string `json:"check_status"`
			} `json:"items"`
		}](t, body)
		out := map[string]string{}
		for _, item := range parsed.Items {
			out[item.ID] = item.CheckStatus
		}
		return out
	}
	allocate := func(start, end int) string {
		t.Helper()
		resp, body := e.request(owner, http.MethodPost, "/api/v1/ports", map[string]any{
			"instance_id": fx.instanceID, "protocol": "udp", "purpose": "core", "port_start": start, "port_end": end,
		}, withCSRF(e, owner))
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("allocate ports: %d %s", resp.StatusCode, body)
		}
		return decodeBody[struct {
			ID string `json:"id"`
		}](t, body).ID
	}
	freeID := allocate(34000, 34001)
	if got := portsView()[freeID]; got != "unknown" {
		t.Fatalf("new allocation check status=%q", got)
	}
	op = accepted(http.MethodPost, "/api/v1/ports/"+freeID+"/check", nil)
	completeM10Operation(t, e, ctx, scope, identity, op, true, map[string]any{
		"protocol": "udp", "results": []map[string]any{{"port": 34000, "state": "available"}, {"port": 34001, "state": "available"}},
	})
	if got := portsView()[freeID]; got != "available" {
		t.Fatalf("checked allocation status=%q", got)
	}
	busyID := allocate(34010, 34010)
	op = accepted(http.MethodPost, "/api/v1/ports/"+busyID+"/check", nil)
	completeM10Operation(t, e, ctx, scope, identity, op, true, map[string]any{
		"protocol": "udp", "results": []map[string]any{{"port": 34010, "state": "unavailable"}},
	})
	if got := portsView()[busyID]; got != "unavailable" {
		t.Fatalf("busy allocation status=%q", got)
	}
	failedID := allocate(34020, 34020)
	op = accepted(http.MethodPost, "/api/v1/ports/"+failedID+"/check", nil)
	completeM10Operation(t, e, ctx, scope, identity, op, false, nil)
	if got := portsView()[failedID]; got != "unknown" {
		t.Fatalf("failed check status=%q", got)
	}

	// Hopping apply, disable and rollback track profile state and snapshot ids.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/hopping-profiles", map[string]any{
		"name": "state hop", "instance_id": fx.instanceID, "port_start": 24000, "port_end": 24005,
		"interval_mode": "random", "min_interval_seconds": 15, "max_interval_seconds": 45, "enabled": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create hopping: %d %s", resp.StatusCode, body)
	}
	hopID := decodeBody[struct {
		ID string `json:"id"`
	}](t, body).ID
	hopSnapshot := strings.Repeat("f", 32)
	hopAfter := strings.Repeat("1", 64)
	op = accepted(http.MethodPost, "/api/v1/hopping-profiles/"+hopID+"/apply", map[string]any{"confirm": true})
	completeM10Operation(t, e, ctx, scope, identity, op, true, map[string]any{
		"table": "inet h2mp", "plan_sha256": strings.Repeat("2", 64), "chains": 2, "applied": true,
		"snapshot_id": hopSnapshot, "present": true, "after_sha256": hopAfter,
	})
	resp, body = e.request(owner, http.MethodGet, "/api/v1/hopping-profiles/"+hopID, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"active"`) || !strings.Contains(string(body), hopSnapshot) || !strings.Contains(string(body), `"applied_at"`) {
		t.Fatalf("active hopping: %d %s", resp.StatusCode, body)
	}
	emptyHash := network.HashScript("")
	op = accepted(http.MethodPost, "/api/v1/hopping-profiles/"+hopID+"/disable", map[string]any{"confirm": true})
	completeM10Operation(t, e, ctx, scope, identity, op, true, map[string]any{
		"table": "inet h2mp", "plan_sha256": emptyHash, "chains": 0, "applied": true,
		"snapshot_id": strings.Repeat("3", 32), "present": false, "after_sha256": emptyHash,
	})
	resp, body = e.request(owner, http.MethodGet, "/api/v1/hopping-profiles/"+hopID, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"disabled"`) {
		t.Fatalf("disabled hopping: %d %s", resp.StatusCode, body)
	}
	op = accepted(http.MethodPost, "/api/v1/hopping-profiles/"+hopID+"/rollback", map[string]any{"confirm": true})
	completeM10Operation(t, e, ctx, scope, identity, op, true, map[string]any{
		"snapshot_id": hopSnapshot, "restored": true, "present": true, "sha256": strings.Repeat("4", 64),
	})
	resp, body = e.request(owner, http.MethodGet, "/api/v1/operations/"+op, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"succeeded"`) {
		t.Fatalf("hopping rollback operation: %d %s", resp.StatusCode, body)
	}
}

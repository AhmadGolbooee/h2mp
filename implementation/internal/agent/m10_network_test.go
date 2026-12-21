package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/helper"
	"h2mp.local/h2mp/internal/network"
	"h2mp.local/h2mp/internal/ops"
)

type m10FakeHelper struct {
	calls    []string
	params   []any
	response any
	errCode  string
}

func (f *m10FakeHelper) Close() error { return nil }
func (f *m10FakeHelper) Call(_ context.Context, id, op string, params any) (helper.Response, error) {
	f.calls = append(f.calls, op)
	f.params = append(f.params, params)
	if f.errCode != "" {
		return helper.ErrorResponse(id, f.errCode, "helper failed"), nil
	}
	return helper.SuccessResponse(id, f.response), nil
}

func m10RuntimeWithHelper(t *testing.T, fh *m10FakeHelper) *Runtime {
	t.Helper()
	return newM5RuntimeForTest(t, &m5FakeCP{}, func(string, time.Duration) (HelperCaller, error) { return fh, nil })
}

func m10Assignment(taskType, params string) agentproto.Assignment {
	if params == "" {
		params = "{}"
	}
	return agentproto.Assignment{TaskID: "m10-task-1", Attempt: 1, Type: taskType, Parameters: json.RawMessage(params)}
}

func TestM10ExecuteNetworkTasksThroughTypedHelper(t *testing.T) {
	ctx := context.Background()
	hash := strings.Repeat("a", 64)

	// Observe.
	fh := &m10FakeHelper{response: map[string]any{"present": true, "sha256": hash, "observed_at": time.Now().UTC()}}
	rt := m10RuntimeWithHelper(t, fh)
	out := rt.executeNetworkTask(ctx, m10Assignment(ops.TaskFirewallObserve, "{}"), "{}")
	if !out.success() || fh.calls[0] != helper.OpFirewallObserve {
		t.Fatalf("observe outcome=%+v calls=%v", out, fh.calls)
	}
	if !strings.Contains(string(out.Result), hash) || !strings.Contains(string(out.Result), `"present":true`) {
		t.Fatalf("observe result=%s", out.Result)
	}
	// Malformed observe digest fails closed.
	fh = &m10FakeHelper{response: map[string]any{"present": true, "sha256": "short", "observed_at": time.Now().UTC()}}
	rt = m10RuntimeWithHelper(t, fh)
	if out := rt.executeNetworkTask(ctx, m10Assignment(ops.TaskFirewallObserve, "{}"), "{}"); out.success() || out.ErrorCode != "helper_protocol_error" {
		t.Fatalf("malformed observe outcome=%+v", out)
	}

	// Apply.
	params := ops.FirewallApplyParams{Rules: network.FirewallRules{Chains: []network.FirewallChain{{
		Name: "prerouting", Type: "nat", Hook: "prerouting", Priority: -100, Policy: "accept",
		Rules: []network.FirewallRule{{Protocol: "udp", DestinationPort: 20000, DestinationPortEnd: 20010, Action: "redirect", RedirectToPort: 24443}},
	}}}}
	raw, _ := json.Marshal(params)
	after := strings.Repeat("b", 64)
	fh = &m10FakeHelper{response: map[string]any{
		"table": "inet h2mp", "sha256": hash, "chains": 1, "applied": true,
		"snapshot_id": strings.Repeat("c", 32), "present": true, "after_sha256": after,
	}}
	rt = m10RuntimeWithHelper(t, fh)
	out = rt.executeNetworkTask(ctx, m10Assignment(ops.TaskFirewallApply, string(raw)), string(raw))
	if !out.success() || fh.calls[0] != helper.OpFirewallApply || !strings.Contains(string(out.Result), after) {
		t.Fatalf("apply outcome=%+v calls=%v", out, fh.calls)
	}
	for _, bad := range []map[string]any{
		{"table": "ip other", "sha256": hash, "applied": true, "snapshot_id": "x", "after_sha256": after},
		{"table": "inet h2mp", "sha256": hash, "applied": false, "snapshot_id": "x", "after_sha256": after},
		{"table": "inet h2mp", "sha256": hash, "applied": true, "snapshot_id": "", "after_sha256": after},
	} {
		fh = &m10FakeHelper{response: bad}
		rt = m10RuntimeWithHelper(t, fh)
		if out := rt.executeNetworkTask(ctx, m10Assignment(ops.TaskFirewallApply, string(raw)), string(raw)); out.success() {
			t.Fatalf("malformed apply result accepted: %+v", bad)
		}
	}

	// Rollback requires a verified restored digest.
	rbRaw, _ := json.Marshal(ops.FirewallRollbackParams{SnapshotID: strings.Repeat("d", 32)})
	fh = &m10FakeHelper{response: map[string]any{"snapshot_id": strings.Repeat("d", 32), "restored": true, "present": false, "sha256": strings.Repeat("e", 64)}}
	rt = m10RuntimeWithHelper(t, fh)
	out = rt.executeNetworkTask(ctx, m10Assignment(ops.TaskFirewallRollback, string(rbRaw)), string(rbRaw))
	if !out.success() || fh.calls[0] != helper.OpFirewallRollback {
		t.Fatalf("rollback outcome=%+v calls=%v", out, fh.calls)
	}
	fh = &m10FakeHelper{response: map[string]any{"snapshot_id": strings.Repeat("d", 32), "restored": true, "present": false}}
	rt = m10RuntimeWithHelper(t, fh)
	if out := rt.executeNetworkTask(ctx, m10Assignment(ops.TaskFirewallRollback, string(rbRaw)), string(rbRaw)); out.success() || out.ErrorCode != "helper_protocol_error" {
		t.Fatalf("rollback without restored digest accepted: %+v", out)
	}

	// Port check validates protocol and result cardinality.
	pcRaw, _ := json.Marshal(ops.PortCheckParams{Protocol: "udp", Ports: []int{20000, 20001}})
	fh = &m10FakeHelper{response: map[string]any{"protocol": "udp", "results": []map[string]any{{"port": 20000, "state": "available"}, {"port": 20001, "state": "unavailable"}}}}
	rt = m10RuntimeWithHelper(t, fh)
	out = rt.executeNetworkTask(ctx, m10Assignment(ops.TaskPortCheck, string(pcRaw)), string(pcRaw))
	if !out.success() || fh.calls[0] != helper.OpNetworkPortCheck || !strings.Contains(string(out.Result), `"unavailable"`) {
		t.Fatalf("port check outcome=%+v calls=%v", out, fh.calls)
	}
	fh = &m10FakeHelper{response: map[string]any{"protocol": "tcp", "results": []map[string]any{{"port": 20000, "state": "available"}}}}
	rt = m10RuntimeWithHelper(t, fh)
	if out := rt.executeNetworkTask(ctx, m10Assignment(ops.TaskPortCheck, string(pcRaw)), string(pcRaw)); out.success() || out.ErrorCode != "helper_protocol_error" {
		t.Fatalf("malformed port check accepted: %+v", out)
	}

	// Helper errors map to closed failure classes; never panic or leak raw helper text.
	fh = &m10FakeHelper{errCode: helper.CodeUnavailable}
	rt = m10RuntimeWithHelper(t, fh)
	out = rt.executeNetworkTask(ctx, m10Assignment(ops.TaskPortCheck, string(pcRaw)), string(pcRaw))
	if out.success() || out.ErrorCode == "" || out.ErrorClass == "" {
		t.Fatalf("helper error outcome=%+v", out)
	}
}

package agent

import (
	"context"
	"encoding/json"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/helper"
	"h2mp.local/h2mp/internal/network"
	"h2mp.local/h2mp/internal/ops"
)

// executeNetworkTask runs closed M10 network tasks strictly through the
// restricted Helper. Task parameters and results contain no secrets or raw
// nftables; the Helper owns all privileged host interaction.
func (rt *Runtime) executeNetworkTask(ctx context.Context, a agentproto.Assignment, canonical string) executionOutcome {
	step := 0
	switch a.Type {
	case ops.TaskFirewallObserve:
		var out struct {
			Present       bool                  `json:"present"`
			SHA256        string                `json:"sha256"`
			ObservedAt    time.Time             `json:"observed_at"`
			VerifiedRules []network.VerifiedRule `json:"verified_rules"`
		}
		oc := rt.callHelperStep(ctx, a.TaskID, a.Attempt, &step, helper.OpFirewallObserve, map[string]any{}, &out)
		if !oc.success() {
			return oc
		}
		if len(out.SHA256) != 64 {
			return failureOutcome(agentproto.ErrorClassPermanent, "helper_protocol_error", "malformed firewall observe result")
		}
		payload, _ := json.Marshal(map[string]any{
			"present": out.Present, "sha256": out.SHA256,
			"observed_at": out.ObservedAt.UTC().Format(time.RFC3339Nano),
			"verified_rules": out.VerifiedRules,
		})
		return executionOutcome{Result: payload}
	case ops.TaskFirewallApply:
		var p ops.FirewallApplyParams
		if err := agentproto.DecodeStrict([]byte(canonical), &p, 8); err != nil || len(p.Rules.Chains) > 16 {
			return failureOutcome(agentproto.ErrorClassValidation, "invalid_parameters", "invalid firewall parameters")
		}
		var out struct {
			Table         string                  `json:"table"`
			PlanSHA256    string                  `json:"sha256"`
			Chains        int                     `json:"chains"`
			Applied       bool                    `json:"applied"`
			SnapshotID    string                  `json:"snapshot_id"`
			Present       bool                    `json:"present"`
			AfterSHA256   string                  `json:"after_sha256"`
			VerifiedRules []network.VerifiedRule  `json:"verified_rules"`
		}
		oc := rt.callHelperStep(ctx, a.TaskID, a.Attempt, &step, helper.OpFirewallApply, map[string]any{"rules": p.Rules}, &out)
		if !oc.success() {
			return oc
		}
		if out.Table != "inet h2mp" || !out.Applied || out.PlanSHA256 == "" || out.SnapshotID == "" || out.AfterSHA256 == "" {
			return failureOutcome(agentproto.ErrorClassPermanent, "helper_protocol_error", "malformed firewall apply result")
		}
		payload, _ := json.Marshal(map[string]any{
			"table": out.Table, "plan_sha256": out.PlanSHA256, "chains": out.Chains,
			"applied": true, "snapshot_id": out.SnapshotID, "present": out.Present, "after_sha256": out.AfterSHA256,
			"verified_rules": out.VerifiedRules,
		})
		return executionOutcome{Result: payload}
	case ops.TaskFirewallRollback:
		var p ops.FirewallRollbackParams
		if err := agentproto.DecodeStrict([]byte(canonical), &p, 4); err != nil || p.SnapshotID == "" {
			return failureOutcome(agentproto.ErrorClassValidation, "invalid_parameters", "invalid firewall rollback parameters")
		}
		var out struct {
			SnapshotID string `json:"snapshot_id"`
			Restored   bool   `json:"restored"`
			Present    bool   `json:"present"`
			SHA256     string `json:"sha256"`
		}
		oc := rt.callHelperStep(ctx, a.TaskID, a.Attempt, &step, helper.OpFirewallRollback, map[string]any{"snapshot_id": p.SnapshotID}, &out)
		if !oc.success() {
			return oc
		}
		if !out.Restored || out.SnapshotID != p.SnapshotID || len(out.SHA256) != 64 {
			return failureOutcome(agentproto.ErrorClassPermanent, "helper_protocol_error", "malformed firewall rollback result")
		}
		payload, _ := json.Marshal(map[string]any{"snapshot_id": out.SnapshotID, "restored": true, "present": out.Present, "sha256": out.SHA256})
		return executionOutcome{Result: payload}
	case ops.TaskPortCheck:
		var p ops.PortCheckParams
		if err := agentproto.DecodeStrict([]byte(canonical), &p, 4); err != nil {
			return failureOutcome(agentproto.ErrorClassValidation, "invalid_parameters", "invalid port check parameters")
		}
		var out struct {
			Protocol string `json:"protocol"`
			Results  []struct {
				Port  int    `json:"port"`
				State string `json:"state"`
			} `json:"results"`
		}
		oc := rt.callHelperStep(ctx, a.TaskID, a.Attempt, &step, helper.OpNetworkPortCheck, map[string]any{"protocol": p.Protocol, "ports": p.Ports}, &out)
		if !oc.success() {
			return oc
		}
		if out.Protocol != p.Protocol || len(out.Results) != len(p.Ports) {
			return failureOutcome(agentproto.ErrorClassPermanent, "helper_protocol_error", "malformed port check result")
		}
		payload, _ := json.Marshal(map[string]any{"protocol": out.Protocol, "results": out.Results})
		return executionOutcome{Result: payload}
	default:
		return failureOutcome(agentproto.ErrorClassValidation, "unsupported_operation", "unsupported operation type")
	}
}

package app

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/network"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
)

// FirewallRuleInput is the validated API input for managed rules.
type FirewallRuleInput struct {
	ServerID       *string  `json:"server_id,omitempty"`
	InstanceID     *string  `json:"instance_id,omitempty"`
	RuleGroup      string   `json:"rule_group"`
	Description    string   `json:"description"`
	Priority       int      `json:"priority"`
	Family         string   `json:"family"`
	Protocol       string   `json:"protocol"`
	PortStart      int      `json:"port_start"`
	PortEnd        int      `json:"port_end"`
	Action         string   `json:"action"`
	SourceCIDRs    []string `json:"source_cidrs"`
	RedirectToPort *int     `json:"redirect_to_port,omitempty"`
	Enabled        *bool    `json:"enabled,omitempty"`
}

// FirewallPlanView is the non-mutating desired/observed comparison.
type FirewallPlanView struct {
	ServerID       domain.ID             `json:"server_id"`
	DesiredSHA256  string                `json:"desired_sha256"`
	DesiredChains  int                   `json:"desired_chains"`
	DesiredRules   int                   `json:"desired_rules"`
	CompiledScript string                `json:"compiled_script,omitempty"`
	Drift          bool                  `json:"drift"`
	ActualKnown    bool                  `json:"actual_known"`
	AppliedSHA256  string                `json:"applied_sha256,omitempty"`
	Observed       domain.FirewallState  `json:"observed"`
	Warnings       []string              `json:"warnings"`
	Rules          []domain.FirewallRule `json:"rules"`
	OperationHint  string                `json:"operation_hint"`
}

func (s *Service) localAgent(ctx context.Context, scope domain.TenantScope) (domain.LocalAgent, error) {
	agent, err := s.store.LocalAgents().GetLocalAgent(ctx, scope)
	if err != nil {
		return domain.LocalAgent{}, domain.ConflictError("local server/agent identity is not established")
	}
	return agent, nil
}

// resolveFirewallServer returns the target server for firewall/hopping
// operations. Nil selects the local server (legacy behavior); remote servers
// are addressed explicitly so automation is applied and verified on the
// responsible node, never only recorded in the Control Plane database.
func (s *Service) resolveFirewallServer(ctx context.Context, scope domain.TenantScope, serverID *domain.ID) (domain.Server, error) {
	if serverID != nil && *serverID != "" {
		srv, err := s.store.Servers().Get(ctx, scope, *serverID)
		if err != nil {
			return domain.Server{}, err
		}
		if srv.Status == domain.ServerRevoked || srv.RevokedAt != nil || srv.DecommissionedAt != nil {
			return domain.Server{}, domain.ConflictError("server is revoked or decommissioned")
		}
		return srv, nil
	}
	if agent, err := s.store.LocalAgents().GetLocalAgent(ctx, scope); err == nil {
		if srv, getErr := s.store.Servers().Get(ctx, scope, agent.ServerID); getErr == nil {
			return srv, nil
		}
	}
	servers, err := s.store.Servers().List(ctx, scope, 1000)
	if err != nil {
		return domain.Server{}, err
	}
	for _, srv := range servers {
		if srv.Kind == domain.ServerKindLocal && srv.Status != domain.ServerRevoked && srv.RevokedAt == nil && srv.DecommissionedAt == nil {
			return srv, nil
		}
	}
	return domain.Server{}, domain.ConflictError("local server identity is not established")
}

func (s *Service) serverAgentAvailable(ctx context.Context, scope domain.TenantScope, serverID domain.ID) bool {
	_, err := s.store.LocalAgents().GetAgentByServerID(ctx, scope, serverID)
	return err == nil
}

func firewallRuleInputToDomain(input FirewallRuleInput, base domain.FirewallRule, scope domain.TenantScope, serverID domain.ID, now time.Time) (domain.FirewallRule, error) {
	rule := base
	rule.TenantID = scope.TenantID
	rule.ServerID = serverID
	rule.RuleGroup = input.RuleGroup
	rule.Description = input.Description
	rule.Priority = input.Priority
	rule.Family = input.Family
	rule.Protocol = input.Protocol
	rule.PortStart = input.PortStart
	rule.PortEnd = input.PortEnd
	rule.Action = input.Action
	rule.SourceCIDRs = append([]string(nil), input.SourceCIDRs...)
	rule.RedirectToPort = input.RedirectToPort
	rule.OwnerTag = "h2mp"
	if input.Enabled != nil {
		rule.Enabled = *input.Enabled
	}
	if input.InstanceID != nil && strings.TrimSpace(*input.InstanceID) != "" {
		id, err := domain.ParseID(*input.InstanceID)
		if err != nil {
			return rule, domain.ValidationError("instance_id", "invalid instance id")
		}
		rule.InstanceID = &id
	} else {
		rule.InstanceID = nil
	}
	if rule.Enabled == false && input.Enabled == nil && base.ID == "" {
		rule.Enabled = true
	}
	if err := domain.ValidateFirewallRule(&rule); err != nil {
		return rule, err
	}
	return rule, nil
}

func (s *Service) validateRuleInstance(ctx context.Context, scope domain.TenantScope, rule domain.FirewallRule) error {
	if rule.InstanceID == nil {
		return nil
	}
	instance, err := s.store.Instances().Get(ctx, scope, *rule.InstanceID)
	if err != nil {
		return err
	}
	if instance.ServerID != rule.ServerID {
		return domain.ValidationError("instance_id", "instance belongs to a different server")
	}
	return nil
}

// ListFirewallRules returns desired rules for the local server.
func (s *Service) ListFirewallRules(ctx context.Context, principal *Principal, limit int) ([]domain.FirewallRule, error) {
	return s.ListFirewallRulesForServer(ctx, principal, nil, limit)
}

// ListFirewallRulesForServer returns desired rules for the selected server.
func (s *Service) ListFirewallRulesForServer(ctx context.Context, principal *Principal, serverID *domain.ID, limit int) ([]domain.FirewallRule, error) {
	if err := s.Authorize(ctx, principal, "firewall:read"); err != nil {
		return nil, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return nil, err
	}
	srv, err := s.resolveFirewallServer(ctx, scope, serverID)
	if err != nil {
		return nil, err
	}
	return s.store.Firewall().ListRules(ctx, scope, &srv.ID, limit)
}

// CreateFirewallRule adds a validated H2MP-owned desired rule.
func (s *Service) CreateFirewallRule(ctx context.Context, principal *Principal, input FirewallRuleInput) (domain.FirewallRule, error) {
	if err := s.Authorize(ctx, principal, "firewall:write"); err != nil {
		return domain.FirewallRule{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return domain.FirewallRule{}, err
	}
	var requestedServer *domain.ID
	if input.ServerID != nil && strings.TrimSpace(*input.ServerID) != "" {
		parsed, parseErr := domain.ParseID(strings.TrimSpace(*input.ServerID))
		if parseErr != nil {
			return domain.FirewallRule{}, domain.ValidationError("server_id", "invalid server id")
		}
		requestedServer = &parsed
	}
	if requestedServer == nil && input.InstanceID != nil && strings.TrimSpace(*input.InstanceID) != "" {
		instID, parseErr := domain.ParseID(strings.TrimSpace(*input.InstanceID))
		if parseErr != nil {
			return domain.FirewallRule{}, domain.ValidationError("instance_id", "invalid instance id")
		}
		inst, getErr := s.store.Instances().Get(ctx, scope, instID)
		if getErr != nil {
			return domain.FirewallRule{}, getErr
		}
		sid := inst.ServerID
		requestedServer = &sid
	}
	srv, err := s.resolveFirewallServer(ctx, scope, requestedServer)
	if err != nil {
		return domain.FirewallRule{}, err
	}
	now := s.now()
	rule, err := firewallRuleInputToDomain(input, domain.FirewallRule{}, scope, srv.ID, now)
	if err != nil {
		return domain.FirewallRule{}, err
	}
	rule.ID, err = s.nextID()
	if err != nil {
		return domain.FirewallRule{}, err
	}
	if err := s.validateRuleInstance(ctx, scope, rule); err != nil {
		return domain.FirewallRule{}, err
	}
	gen, err := s.store.Firewall().NextRuleGeneration(ctx, scope, srv.ID)
	if err != nil {
		return domain.FirewallRule{}, err
	}
	rule.RuleSetGeneration = gen
	rule.CreatedAt = now
	rule.UpdatedAt = now
	if err := s.store.Firewall().CreateRule(ctx, scope, rule); err != nil {
		return domain.FirewallRule{}, err
	}
	_ = s.firewallAudit(ctx, principal, "firewall.rule.created", rule, domain.AuditSuccess, nil)
	return rule, nil
}

// UpdateFirewallRule updates a desired rule.
func (s *Service) UpdateFirewallRule(ctx context.Context, principal *Principal, id domain.ID, input FirewallRuleInput) (domain.FirewallRule, error) {
	if err := s.Authorize(ctx, principal, "firewall:write"); err != nil {
		return domain.FirewallRule{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return domain.FirewallRule{}, err
	}
	existing, err := s.store.Firewall().GetRule(ctx, scope, id)
	if err != nil {
		return domain.FirewallRule{}, err
	}
	rule, err := firewallRuleInputToDomain(input, existing, scope, existing.ServerID, s.now())
	if err != nil {
		return domain.FirewallRule{}, err
	}
	if err := s.validateRuleInstance(ctx, scope, rule); err != nil {
		return domain.FirewallRule{}, err
	}
	rule.UpdatedAt = s.now()
	rule.AppliedHash = ""
	if err := s.store.Firewall().UpdateRule(ctx, scope, rule); err != nil {
		return domain.FirewallRule{}, err
	}
	_ = s.firewallAudit(ctx, principal, "firewall.rule.updated", rule, domain.AuditSuccess, nil)
	return rule, nil
}

// DeleteFirewallRule removes one desired rule.
func (s *Service) DeleteFirewallRule(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "firewall:write"); err != nil {
		return err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return err
	}
	rule, err := s.store.Firewall().GetRule(ctx, scope, id)
	if err != nil {
		return err
	}
	if err := s.store.Firewall().DeleteRule(ctx, scope, id); err != nil {
		return err
	}
	_ = s.firewallAudit(ctx, principal, "firewall.rule.deleted", rule, domain.AuditSuccess, nil)
	return nil
}

func (s *Service) firewallAudit(ctx context.Context, principal *Principal, action string, rule domain.FirewallRule, outcome domain.AuditOutcome, extra map[string]any) error {
	meta := map[string]any{
		"rule_group": rule.RuleGroup, "family": rule.Family, "protocol": rule.Protocol,
		"port_start": rule.PortStart, "port_end": rule.PortEnd, "action": rule.Action,
		"priority": rule.Priority, "owner_tag": rule.OwnerTag, "enabled": rule.Enabled,
	}
	if rule.InstanceID != nil {
		meta["instance_id"] = string(*rule.InstanceID)
	}
	for k, v := range extra {
		meta[k] = v
	}
	scopeID := principal.TenantID
	_, err := s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scopeID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: action, ResourceType: "firewall_rule", ResourceID: stringPtr(string(rule.ID)),
		Outcome: outcome, Metadata: profileAuditMetadata(meta),
	})
	return err
}

// compileDesiredFirewall translates stored desired rows into the shared typed
// Helper model. Family metadata is represented through source prefixes; rules
// with no source prefix apply to both IPv4 and IPv6 in the inet table.
func (s *Service) compileDesiredFirewall(ctx context.Context, scope domain.TenantScope, serverID domain.ID) (network.FirewallRules, string, int, error) {
	rows, err := s.store.Firewall().ListRules(ctx, scope, &serverID, 500)
	if err != nil {
		return network.FirewallRules{}, "", 0, err
	}
	var inputRules []network.FirewallRule
	var natRules []network.FirewallRule
	count := 0
	for _, rule := range rows {
		if !rule.Enabled {
			continue
		}
		sources := rule.SourceCIDRs
		if len(sources) == 0 {
			sources = []string{""}
		}
		for _, source := range sources {
			nr := network.FirewallRule{
				Protocol: rule.Protocol, DestinationPort: rule.PortStart, DestinationPortEnd: rule.PortEnd,
				SourcePrefix: source,
			}
			if rule.Action == "redirect" {
				if rule.RedirectToPort == nil {
					return network.FirewallRules{}, "", 0, domain.ValidationError("redirect_to_port", "redirect rule has no target port")
				}
				nr.Action = "redirect"
				nr.RedirectToPort = *rule.RedirectToPort
				natRules = append(natRules, nr)
			} else {
				nr.Action = "accept"
				inputRules = append(inputRules, nr)
			}
			count++
		}
	}
	var result network.FirewallRules
	if len(inputRules) > 0 {
		result.Chains = append(result.Chains, network.FirewallChain{
			Name: "input", Type: "filter", Hook: "input", Priority: 0, Policy: "accept", Rules: inputRules,
		})
	}
	if len(natRules) > 0 {
		result.Chains = append(result.Chains, network.FirewallChain{
			Name: "prerouting", Type: "nat", Hook: "prerouting", Priority: -100, Policy: "accept", Rules: natRules,
		})
	}
	script, err := network.Compile(result)
	if err != nil {
		return network.FirewallRules{}, "", 0, domain.ValidationError("firewall_rules", "%s", err.Error())
	}
	return result, network.HashScript(script), count, nil
}

// PlanFirewall returns the deterministic desired plan and desired-vs-observed
// drift information for the local server. It never mutates host state.
func (s *Service) PlanFirewall(ctx context.Context, principal *Principal) (FirewallPlanView, error) {
	return s.PlanFirewallForServer(ctx, principal, nil)
}

// PlanFirewallForServer returns the deterministic plan for the selected server.
func (s *Service) PlanFirewallForServer(ctx context.Context, principal *Principal, serverID *domain.ID) (FirewallPlanView, error) {
	if err := s.Authorize(ctx, principal, "firewall:read"); err != nil {
		return FirewallPlanView{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return FirewallPlanView{}, err
	}
	srv, err := s.resolveFirewallServer(ctx, scope, serverID)
	if err != nil {
		return FirewallPlanView{}, err
	}
	rows, err := s.store.Firewall().ListRules(ctx, scope, &srv.ID, 500)
	if err != nil {
		return FirewallPlanView{}, err
	}
	compiled, scriptHash, ruleCount, err := s.compileDesiredFirewall(ctx, scope, srv.ID)
	if err != nil {
		return FirewallPlanView{}, err
	}
	script, _ := network.Compile(compiled)
	state, stateErr := s.store.FirewallStates().Get(ctx, scope, srv.ID)
	if stateErr != nil && !domain.IsCode(stateErr, domain.ProblemNotFound) {
		return FirewallPlanView{}, stateErr
	}
	view := FirewallPlanView{
		ServerID: srv.ID, DesiredSHA256: scriptHash, DesiredChains: len(compiled.Chains),
		DesiredRules: ruleCount, CompiledScript: script, Observed: state, Rules: rows, Warnings: []string{},
		OperationHint: "Preview only. Apply requires explicit confirmation; unrelated firewall tables are never modified.",
	}
	view.ActualKnown = state.ObservedAt != nil
	if len(rows) > 0 {
		view.AppliedSHA256 = rows[0].AppliedHash
	}
	if !view.ActualKnown {
		view.Warnings = append(view.Warnings, "actual inet h2mp state has not been observed yet; run observation before relying on drift")
	} else {
		expectedPresent := len(compiled.Chains) > 0
		if state.TablePresent != expectedPresent {
			view.Drift = true
			view.Warnings = append(view.Warnings, "observed inet h2mp table presence differs from the desired rule set")
		}
		if state.TablePresent && state.ActualSHA256 == "" {
			view.Drift = true
			view.Warnings = append(view.Warnings, "observed inet h2mp table has no verifiable digest")
		}
	}
	for _, r := range rows {
		if r.Enabled && (r.AppliedHash == "" || (state.ObservedAt != nil && r.AppliedHash != state.ActualSHA256)) {
			view.Drift = true
		}
	}
	view.Warnings = append(view.Warnings, "Managed rules are restricted to accept/redirect on inet h2mp; drop rules are not offered to avoid administrator lockout.")
	return view, nil
}

func (s *Service) enqueueServerTask(ctx context.Context, principal *Principal, taskType, serverID string, params any, idempotencyKey *string) (domain.OperationTask, error) {
	scope, err := s.certificateScope(principal)
	if err != nil {
		return domain.OperationTask{}, err
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return domain.OperationTask{}, err
	}
	srvID := domain.ID(serverID)
	actor := ops.Actor{Type: principal.ActorType, ID: principal.ActorID()}
	targetType := "network"
	switch taskType {
	case ops.TaskFirewallObserve:
		targetType = "network_observe"
	case ops.TaskPortCheck:
		targetType = "network_probe"
	}
	return s.opsEngine.Enqueue(ctx, scope, ops.EnqueueInput{
		Type: taskType, TargetType: targetType, TargetID: serverID, ServerID: &srvID,
		Parameters: string(raw), IdempotencyKey: idempotencyKey, MaxAttempts: 1,
		CreatedBy: principalAdministratorID(principal), Actor: actor,
	})
}

// ApplyFirewall enqueues a typed firewall.apply operation through the Agent.
func (s *Service) ApplyFirewall(ctx context.Context, principal *Principal, profileID *domain.ID, idempotencyKey *string) (domain.OperationTask, error) {
	return s.ApplyFirewallForServer(ctx, principal, nil, profileID, idempotencyKey)
}

// ApplyFirewallForServer enqueues a typed firewall.apply for the selected
// server. The task is leased only to that server's Agent and is not reported
// as applied from Control Plane state alone.
func (s *Service) ApplyFirewallForServer(ctx context.Context, principal *Principal, serverID *domain.ID, profileID *domain.ID, idempotencyKey *string) (domain.OperationTask, error) {
	if err := s.Authorize(ctx, principal, "firewall:write"); err != nil {
		return domain.OperationTask{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return domain.OperationTask{}, err
	}
	srv, err := s.resolveFirewallServer(ctx, scope, serverID)
	if err != nil {
		return domain.OperationTask{}, err
	}
	compiled, _, _, err := s.compileDesiredFirewall(ctx, scope, srv.ID)
	if err != nil {
		return domain.OperationTask{}, err
	}
	params := ops.FirewallApplyParams{Rules: compiled}
	if profileID != nil {
		params.ProfileID = string(*profileID)
	}
	scopeID := scope.TenantID
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scopeID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "firewall.apply.requested", ResourceType: "firewall_rule_set", ResourceID: stringPtr(string(srv.ID)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"chains": len(compiled.Chains), "server_id": string(srv.ID)}),
	})
	return s.enqueueServerTask(ctx, principal, ops.TaskFirewallApply, string(srv.ID), params, idempotencyKey)
}

// ObserveFirewall enqueues a bounded read-only observation through the Agent/Helper.
func (s *Service) ObserveFirewall(ctx context.Context, principal *Principal) (domain.OperationTask, error) {
	return s.ObserveFirewallForServer(ctx, principal, nil)
}

// ObserveFirewallForServer observes the selected server's inet h2mp table.
func (s *Service) ObserveFirewallForServer(ctx context.Context, principal *Principal, serverID *domain.ID) (domain.OperationTask, error) {
	if err := s.Authorize(ctx, principal, "firewall:read"); err != nil {
		return domain.OperationTask{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return domain.OperationTask{}, err
	}
	srv, err := s.resolveFirewallServer(ctx, scope, serverID)
	if err != nil {
		return domain.OperationTask{}, err
	}
	return s.enqueueServerTask(ctx, principal, ops.TaskFirewallObserve, string(srv.ID), struct{}{}, nil)
}

// RollbackFirewall enqueues restoration of an exact prior inet h2mp snapshot.
func (s *Service) RollbackFirewall(ctx context.Context, principal *Principal, snapshotID string) (domain.OperationTask, error) {
	return s.RollbackFirewallForServer(ctx, principal, nil, snapshotID)
}

// RollbackFirewallForServer restores an exact prior snapshot on the selected server.
func (s *Service) RollbackFirewallForServer(ctx context.Context, principal *Principal, serverID *domain.ID, snapshotID string) (domain.OperationTask, error) {
	if err := s.Authorize(ctx, principal, "firewall:write"); err != nil {
		return domain.OperationTask{}, err
	}
	snapshotID = strings.TrimSpace(snapshotID)
	if len(snapshotID) < 16 || len(snapshotID) > 64 {
		return domain.OperationTask{}, domain.ValidationError("snapshot_id", "invalid snapshot id")
	}
	for _, ch := range snapshotID {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return domain.OperationTask{}, domain.ValidationError("snapshot_id", "invalid snapshot id")
		}
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return domain.OperationTask{}, err
	}
	srv, err := s.resolveFirewallServer(ctx, scope, serverID)
	if err != nil {
		return domain.OperationTask{}, err
	}
	scopeID := scope.TenantID
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scopeID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "firewall.rollback.requested", ResourceType: "firewall_rule_set", ResourceID: stringPtr(snapshotID),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"snapshot_id": snapshotID, "server_id": string(srv.ID)}),
	})
	return s.enqueueServerTask(ctx, principal, ops.TaskFirewallRollback, string(srv.ID), ops.FirewallRollbackParams{SnapshotID: snapshotID}, nil)
}

// onTerminalNetworkTask persists observed/applied network results and profile
// state atomically with operation completion. It never stores secrets.
func (s *Service) onTerminalNetworkTask(ctx context.Context, tx store.Store, scope domain.TenantScope, task domain.OperationTask, now time.Time) error {
	ok := task.Status == domain.TaskSucceeded
	scopeID := scope.TenantID
	switch task.Type {
	case ops.TaskFirewallObserve:
		if !ok {
			return nil
		}
		var res struct {
			Present       bool                          `json:"present"`
			SHA256        string                        `json:"sha256"`
			ObservedAt    time.Time                     `json:"observed_at"`
			VerifiedRules []domain.FirewallVerifiedRule `json:"verified_rules"`
		}
		if task.Result == nil || json.Unmarshal([]byte(*task.Result), &res) != nil {
			return nil
		}
		existing, err := tx.FirewallStates().Get(ctx, scope, mustTaskServerID(task))
		if err != nil && !domain.IsCode(err, domain.ProblemNotFound) {
			return err
		}
		state := domain.FirewallState{
			ServerID: mustTaskServerID(task), TenantID: scopeID, TablePresent: res.Present,
			ActualSHA256: res.SHA256, DesiredSHA256: existing.DesiredSHA256, Source: "observe",
			Verification: res.VerifiedRules,
		}
		if !res.ObservedAt.IsZero() {
			t := res.ObservedAt.UTC()
			state.ObservedAt = &t
		} else {
			state.ObservedAt = &now
		}
		return tx.FirewallStates().Upsert(ctx, scope, state)
	case ops.TaskFirewallApply:
		params, err := decodeFirewallApplyParams(task.Parameters)
		if err != nil {
			return nil
		}
		var res struct {
			Applied       bool                          `json:"applied"`
			SnapshotID    string                        `json:"snapshot_id"`
			PlanSHA256    string                        `json:"plan_sha256"`
			AfterSHA256   string                        `json:"after_sha256"`
			Present       bool                          `json:"present"`
			VerifiedRules []domain.FirewallVerifiedRule `json:"verified_rules"`
		}
		if task.Result != nil {
			_ = json.Unmarshal([]byte(*task.Result), &res)
		}
		serverID := mustTaskServerID(task)
		existing, _ := tx.FirewallStates().Get(ctx, scope, serverID)
		if ok && res.Applied {
			state := domain.FirewallState{
				ServerID: serverID, TenantID: scopeID, TablePresent: res.Present,
				ActualSHA256: res.AfterSHA256, DesiredSHA256: res.PlanSHA256, ObservedAt: &now, Source: "apply",
				Verification: res.VerifiedRules,
			}
			if err := tx.FirewallStates().Upsert(ctx, scope, state); err != nil {
				return err
			}
			if gen, genErr := tx.Firewall().NextRuleGeneration(ctx, scope, serverID); genErr == nil {
				_ = tx.Firewall().MarkRulesApplied(ctx, scope, serverID, gen, res.AfterSHA256)
			}
			if params.ProfileID != "" {
				if pid, parseErr := domain.ParseID(params.ProfileID); parseErr == nil {
					if profile, getErr := tx.Hopping().Get(ctx, scope, pid); getErr == nil {
						profile.Status = "active"
						profile.Enabled = true
						profile.LastError = ""
						profile.AppliedAt = &now
						profile.LastSnapshotID = res.SnapshotID
						profile.UpdatedAt = now
						return tx.Hopping().Update(ctx, scope, profile)
					}
				}
			}
			return nil
		}
		// Failed apply: record honest error while preserving the last source.
		state := existing
		state.ServerID = serverID
		state.TenantID = scopeID
		if state.Source == "" {
			state.Source = "apply_failed"
		}
		state.LastError = derefString(task.ErrorCode)
		if state.ObservedAt == nil {
			state.ObservedAt = &now
		}
		if err := tx.FirewallStates().Upsert(ctx, scope, state); err != nil {
			return err
		}
		if params.ProfileID != "" {
			if pid, parseErr := domain.ParseID(params.ProfileID); parseErr == nil {
				if profile, getErr := tx.Hopping().Get(ctx, scope, pid); getErr == nil {
					profile.Status = "failed"
					profile.LastError = derefString(task.ErrorCode)
					profile.UpdatedAt = now
					return tx.Hopping().Update(ctx, scope, profile)
				}
			}
		}
		return nil
	case ops.TaskFirewallRollback:
		if !ok || task.Result == nil {
			return nil
		}
		var res struct {
			Restored bool   `json:"restored"`
			Present  bool   `json:"present"`
			SHA256   string `json:"sha256"`
		}
		if json.Unmarshal([]byte(*task.Result), &res) != nil || !res.Restored || len(res.SHA256) != 64 {
			return nil
		}
		serverID := mustTaskServerID(task)
		existing, _ := tx.FirewallStates().Get(ctx, scope, serverID)
		state := domain.FirewallState{
			ServerID: serverID, TenantID: scopeID, TablePresent: res.Present,
			ActualSHA256: res.SHA256, DesiredSHA256: existing.DesiredSHA256, ObservedAt: &now, Source: "rollback",
		}
		return tx.FirewallStates().Upsert(ctx, scope, state)
	case ops.TaskPortCheck:
		if task.Result == nil {
			return nil
		}
		var res struct {
			Protocol string `json:"protocol"`
			Results  []struct {
				Port  int    `json:"port"`
				State string `json:"state"`
			} `json:"results"`
		}
		if json.Unmarshal([]byte(*task.Result), &res) != nil {
			return nil
		}
		var params ops.PortCheckParams
		if json.Unmarshal([]byte(task.Parameters), &params) != nil {
			return nil
		}
		if params.AllocationID == "" {
			return nil
		}
		allocID, parseErr := domain.ParseID(params.AllocationID)
		if parseErr != nil {
			return nil
		}
		status := "available"
		for _, r := range res.Results {
			if r.State != "available" {
				status = "unavailable"
			}
		}
		_ = tx.PortInventory().UpdateCheckStatus(ctx, scope, allocID, status, now)
		return nil
	default:
		return nil
	}
}

func mustTaskServerID(task domain.OperationTask) domain.ID {
	if task.ServerID != nil {
		return *task.ServerID
	}
	return ""
}

func decodeFirewallApplyParams(raw string) (ops.FirewallApplyParams, error) {
	var p ops.FirewallApplyParams
	err := json.Unmarshal([]byte(raw), &p)
	return p, err
}

func compileRulesFromParams(p ops.FirewallApplyParams) (network.FirewallRules, string, int, error) {
	script, err := network.Compile(p.Rules)
	return p.Rules, network.HashScript(script), len(p.Rules.Chains), err
}

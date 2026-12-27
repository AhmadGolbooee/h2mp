package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/network"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
)

const (
	firewallGroupWizard    = "wizard-web"
	firewallGroupInterface = "interface"
	firewallGroupHopping   = "hopping"
)

// FirewallReconcileInput asks H2MP to reconcile managed firewall rules from
// the actual generated configuration and report every required port. Panel
// ports are only supplied by the installer (they describe the local panel
// listener); remote nodes never inherit panel ports.
type FirewallReconcileInput struct {
	ServerID         string
	PanelHTTPPort    int
	PanelHTTPSPort   int
	AgentGatewayPort int
	IncludePanel     bool
}

// FirewallReconcileResult is the non-secret outcome of a reconcile request.
type FirewallReconcileResult struct {
	Report    FirewallPortReport    `json:"report"`
	Task      *domain.OperationTask `json:"task,omitempty"`
	Conflicts []string              `json:"conflicts"`
}

// FirewallRequiredPort is one individually reported required port and its
// layer-by-layer verification status.
type FirewallRequiredPort struct {
	ServerID               string `json:"server_id"`
	ServerName             string `json:"server_name,omitempty"`
	ServerKind             string `json:"server_kind,omitempty"`
	Role                   string `json:"role"`
	Protocol               string `json:"protocol"`
	Port                   int    `json:"port"`
	PortEnd                int    `json:"port_end,omitempty"`
	InstanceID             string `json:"instance_id,omitempty"`
	InstanceName           string `json:"instance_name,omitempty"`
	Purpose                string `json:"purpose"`
	ManagedRuleID          string `json:"managed_rule_id,omitempty"`
	RuleGroup              string `json:"rule_group,omitempty"`
	Action                 string `json:"action"`
	RedirectToPort         int    `json:"redirect_to_port,omitempty"`
	LocalRuleStatus        string `json:"local_rule_status"`        // pass | fail | not_verified | blocked
	LocalListenerStatus    string `json:"local_listener_status"`    // pass | fail | not_verified | blocked
	ProviderFirewallStatus string `json:"provider_firewall_status"` // blocked
	OverallStatus          string `json:"overall_status"`           // pass | fail | blocked | not_verified
	Detail                 string `json:"detail,omitempty"`
}

// FirewallPortReport is the per-port, mode-aware reconciliation report.
type FirewallPortReport struct {
	ServerID                  string                 `json:"server_id"`
	ServerName                string                 `json:"server_name,omitempty"`
	ServerKind                string                 `json:"server_kind,omitempty"`
	GeneratedAt               time.Time              `json:"generated_at"`
	ProviderFirewallSupported bool                   `json:"provider_firewall_supported"`
	ProviderFirewallDetail    string                 `json:"provider_firewall_detail"`
	Ports                     []FirewallRequiredPort `json:"ports"`
	Conflicts                 []string               `json:"conflicts"`
	DesiredSHA256             string                 `json:"desired_sha256"`
	ActualSHA256              string                 `json:"actual_sha256,omitempty"`
	ActualKnown               bool                   `json:"actual_known"`
	TablePresent              bool                   `json:"table_present"`
	AppliedSHA256             string                 `json:"applied_sha256,omitempty"`
	Drift                     bool                   `json:"drift"`
	Warnings                  []string               `json:"warnings"`
}

type firewallSpec struct {
	Role           string
	Protocol       string
	PortStart      int
	PortEnd        int
	Action         string
	RedirectToPort int
	RuleGroup      string
	Description    string
	Purpose        string
	InstanceID     *domain.ID
	InstanceName   string
	Priority       int
}

func (sp firewallSpec) key() string {
	inst := ""
	if sp.InstanceID != nil {
		inst = string(*sp.InstanceID)
	}
	return strings.Join([]string{
		sp.RuleGroup, sp.Description, inst, sp.Protocol,
		strconv.Itoa(sp.PortStart), strconv.Itoa(sp.PortEnd),
		sp.Action, strconv.Itoa(sp.RedirectToPort),
	}, "|")
}

func (sp firewallSpec) toRule(id domain.ID, scope domain.TenantScope, serverID domain.ID, gen int64, now time.Time) domain.FirewallRule {
	priority := sp.Priority
	if priority == 0 {
		priority = 100
	}
	rule := domain.FirewallRule{
		ID: id, TenantID: scope.TenantID, ServerID: serverID, InstanceID: sp.InstanceID,
		RuleSetGeneration: gen, RuleGroup: sp.RuleGroup, Description: sp.Description,
		Priority: priority, Family: "ipv4", Protocol: sp.Protocol,
		PortStart: sp.PortStart, PortEnd: sp.PortEnd, Action: sp.Action,
		OwnerTag: "h2mp", Enabled: true, CreatedAt: now, UpdatedAt: now,
	}
	if sp.Action == "redirect" {
		target := sp.RedirectToPort
		rule.RedirectToPort = &target
	}
	return rule
}

func firewallSpecFromRule(r domain.FirewallRule) firewallSpec {
	redirect := 0
	if r.RedirectToPort != nil {
		redirect = *r.RedirectToPort
	}
	role := r.RuleGroup
	switch r.RuleGroup {
	case firewallGroupInterface:
		role = "interface-udp"
	case firewallGroupHopping:
		role = "hopping"
	case firewallGroupWizard:
		switch {
		case strings.Contains(r.Description, "agent gateway"):
			role = "agent-gateway"
		case strings.Contains(r.Description, "HTTPS"):
			role = "panel-https"
		default:
			role = "panel-http"
		}
	}
	return firewallSpec{
		Role: role, Protocol: r.Protocol, PortStart: r.PortStart, PortEnd: r.PortEnd,
		Action: r.Action, RedirectToPort: redirect, RuleGroup: r.RuleGroup,
		Description: r.Description, InstanceID: r.InstanceID, Priority: r.Priority,
	}
}

func isManagedFirewallGroup(group string) bool {
	return group == firewallGroupWizard || group == firewallGroupInterface || group == firewallGroupHopping
}

func (s *Service) instanceListenPortFromDoc(doc core.ConfigDocument) (int, bool) {
	_, portRaw, err := net.SplitHostPort(strings.TrimSpace(doc.Input.Listen))
	if err != nil {
		return 0, false
	}
	port, err := strconv.Atoi(portRaw)
	if err != nil || port < 1 || port > 65535 {
		return 0, false
	}
	return port, true
}

func (s *Service) instanceActiveDocTx(ctx context.Context, scope domain.TenantScope, st store.Store, inst domain.HysteriaInstance) (core.ConfigDocument, bool) {
	var cfg *domain.ServerConfiguration
	if inst.ActiveConfigID != nil {
		if c, err := st.Configurations().Get(ctx, scope, *inst.ActiveConfigID); err == nil {
			cfg = &c
		}
	}
	if cfg == nil {
		revs, err := st.Configurations().ListByInstance(ctx, scope, inst.ID)
		if err == nil && len(revs) > 0 {
			cfg = &revs[0]
		}
	}
	if cfg == nil {
		return core.ConfigDocument{}, false
	}
	doc, err := s.decryptConfigDocument(ctx, scope, *cfg)
	if err != nil {
		return core.ConfigDocument{}, false
	}
	return doc, true
}

func panelSpecsFromInput(input *FirewallReconcileInput) []firewallSpec {
	if input == nil || (!input.IncludePanel && input.PanelHTTPPort == 0 && input.PanelHTTPSPort == 0 && input.AgentGatewayPort == 0) {
		return nil
	}
	httpPort := input.PanelHTTPPort
	if httpPort == 0 {
		httpPort = 80
	}
	httpsPort := input.PanelHTTPSPort
	if httpsPort == 0 {
		httpsPort = 443
	}
	agentPort := input.AgentGatewayPort
	if agentPort == 0 {
		agentPort = 8443
	}
	specs := []firewallSpec{}
	add := func(port int, role, description, purpose string) {
		if port < 1 || port > 65535 {
			return
		}
		specs = append(specs, firewallSpec{
			Role: role, Protocol: "tcp", PortStart: port, PortEnd: port, Action: "accept",
			RuleGroup: firewallGroupWizard, Description: description, Purpose: purpose, Priority: 100,
		})
	}
	add(httpPort, "panel-http", fmt.Sprintf("wizard: panel HTTP/ACME redirect tcp %d", httpPort),
		"Panel plain-HTTP listener and HTTP->HTTPS redirect (also ACME HTTP-01 if used)")
	add(httpsPort, "panel-https", fmt.Sprintf("wizard: panel HTTPS tcp %d", httpsPort),
		"Panel HTTPS UI/API and public subscription delivery")
	add(agentPort, "agent-gateway", fmt.Sprintf("wizard: agent gateway tcp %d", agentPort),
		"Remote Agent mTLS gateway for node enrollment and management")
	return specs
}

// deriveFirewallSpecs computes interface and hopping rules from the actual
// active/generated configuration of Interfaces on the selected server.
func (s *Service) deriveFirewallSpecs(ctx context.Context, st store.Store, scope domain.TenantScope, serverID domain.ID, panel *FirewallReconcileInput) ([]firewallSpec, []string, error) {
	var specs []firewallSpec
	var conflicts []string
	instances, err := st.Instances().List(ctx, scope, 1000)
	if err != nil {
		return nil, nil, err
	}
	instanceByName := map[domain.ID]string{}
	interfacePorts := map[int]string{}
	for _, inst := range instances {
		if inst.ServerID != serverID || inst.Status == domain.InstanceDecommissioned || !inst.Enabled {
			continue
		}
		instanceByName[inst.ID] = inst.Name
		doc, ok := s.instanceActiveDocTx(ctx, scope, st, inst)
		if !ok {
			continue
		}
		port, ok := s.instanceListenPortFromDoc(doc)
		if !ok {
			continue
		}
		if prev, dup := interfacePorts[port]; dup {
			conflicts = append(conflicts, fmt.Sprintf("UDP port %d is configured by multiple Interfaces (%s and %s)", port, prev, inst.Name))
		} else {
			interfacePorts[port] = inst.Name
		}
		instID := inst.ID
		specs = append(specs, firewallSpec{
			Role: "interface-udp", Protocol: "udp", PortStart: port, PortEnd: port, Action: "accept",
			RuleGroup: firewallGroupInterface, Description: fmt.Sprintf("interface:%s:udp:%d", inst.Name, port),
			Purpose:    fmt.Sprintf("Hysteria2 Interface %s inbound UDP listener", inst.Name),
			InstanceID: &instID, InstanceName: inst.Name, Priority: 100,
		})
	}
	profiles, err := st.Hopping().List(ctx, scope, nil, false, 500)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range profiles {
		if p.ServerID != serverID || !p.Enabled || p.DeletedAt != nil || (p.Status != "active" && p.Status != "pending") {
			continue
		}
		inst, getErr := st.Instances().Get(ctx, scope, p.InstanceID)
		if getErr != nil || inst.Status == domain.InstanceDecommissioned || !inst.Enabled {
			continue
		}
		doc, ok := s.instanceActiveDocTx(ctx, scope, st, inst)
		if !ok {
			continue
		}
		basePort, ok := s.instanceListenPortFromDoc(doc)
		if !ok {
			continue
		}
		intervals, parseErr := hoppingIntervals(p)
		if parseErr != nil {
			conflicts = append(conflicts, fmt.Sprintf("hopping profile %s has an invalid port set", p.Name))
			continue
		}
		redirects := domain.SubtractPort(intervals, basePort)
		instID := p.InstanceID
		for _, interval := range redirects {
			if interval.Start <= basePort && basePort <= interval.End {
				conflicts = append(conflicts, fmt.Sprintf("hopping profile %s redirects its own base port %d", p.Name, basePort))
			}
			specs = append(specs, firewallSpec{
				Role: "hopping", Protocol: "udp", PortStart: interval.Start, PortEnd: interval.End,
				Action: "redirect", RedirectToPort: basePort, RuleGroup: firewallGroupHopping,
				Description: "hopping:" + string(p.ID) + ":" + domain.FormatPortSet([]domain.PortInterval{interval}),
				Purpose:     fmt.Sprintf("Port Hopping redirect for Interface %s (UDP %s -> :%d, interval %s)", inst.Name, domain.FormatPortSet([]domain.PortInterval{interval}), basePort, hoppingIntervalLabel(p)),
				InstanceID:  &instID, InstanceName: inst.Name, Priority: 100,
			})
		}
	}
	if panel != nil {
		specs = append(specs, panelSpecsFromInput(panel)...)
	}
	sort.SliceStable(specs, func(i, j int) bool {
		if specs[i].Protocol != specs[j].Protocol {
			return specs[i].Protocol < specs[j].Protocol
		}
		if specs[i].PortStart != specs[j].PortStart {
			return specs[i].PortStart < specs[j].PortStart
		}
		return specs[i].key() < specs[j].key()
	})
	return specs, conflicts, nil
}

func hoppingIntervalLabel(p domain.HoppingProfile) string {
	if p.IntervalMode == "random" && p.MinIntervalSeconds != nil && p.MaxIntervalSeconds != nil {
		return fmt.Sprintf("%d-%ds", *p.MinIntervalSeconds, *p.MaxIntervalSeconds)
	}
	if p.IntervalSeconds != nil {
		return fmt.Sprintf("%ds", *p.IntervalSeconds)
	}
	return "unknown"
}

func specOverlaps(aStart, aEnd, bStart, bEnd int) bool {
	if aEnd == 0 {
		aEnd = aStart
	}
	if bEnd == 0 {
		bEnd = bStart
	}
	return aStart <= bEnd && bStart <= aEnd
}

func detectFirewallSpecConflicts(finalRules []domain.FirewallRule, specs []firewallSpec) []string {
	seen := map[string]bool{}
	var conflicts []string
	add := func(msg string) {
		if !seen[msg] {
			seen[msg] = true
			conflicts = append(conflicts, msg)
		}
	}
	// Two required specs overlapping on the same protocol/port are ambiguous
	// even when they request the same action; flag them before compile/apply.
	for i := range specs {
		for j := i + 1; j < len(specs); j++ {
			if specs[i].Protocol != specs[j].Protocol || !specOverlaps(specs[i].PortStart, specs[i].PortEnd, specs[j].PortStart, specs[j].PortEnd) {
				continue
			}
			if specs[i].key() == specs[j].key() {
				continue
			}
			add(fmt.Sprintf("conflict: %s %d-%d (%s) overlaps required %s %d-%d (%s)",
				specs[i].Protocol, specs[i].PortStart, specs[i].PortEnd, specs[i].Description,
				specs[j].Protocol, specs[j].PortStart, specs[j].PortEnd, specs[j].Description))
		}
	}
	for i := range specs {
		for j := range finalRules {
			rule := finalRules[j]
			if !rule.Enabled || rule.Protocol != specs[i].Protocol || !specOverlaps(specs[i].PortStart, specs[i].PortEnd, rule.PortStart, rule.PortEnd) {
				continue
			}
			// Ignore the exact managed rule that represents this spec.
			if isManagedFirewallGroup(rule.RuleGroup) && firewallSpecFromRule(rule).key() == specs[i].key() {
				continue
			}
			redirect := 0
			if rule.RedirectToPort != nil {
				redirect = *rule.RedirectToPort
			}
			if rule.Action != specs[i].Action || (specs[i].Action == "redirect" && redirect != specs[i].RedirectToPort) {
				add(fmt.Sprintf("conflict: %s %d-%d (%s) overlaps existing %s rule %s (%s %d-%d -> %s)",
					specs[i].Protocol, specs[i].PortStart, specs[i].PortEnd, specs[i].Description,
					rule.RuleGroup, rule.ID, rule.Action, rule.PortStart, rule.PortEnd, rule.Description))
			}
		}
	}
	return conflicts
}

// syncManagedFirewallRulesTx reconciles only H2MP-generated rule groups
// (wizard-web, interface, hopping) and preserves every unrelated desired rule.
func (s *Service) syncManagedFirewallRulesTx(ctx context.Context, st store.Store, scope domain.TenantScope, serverID domain.ID, panel *FirewallReconcileInput, now time.Time) ([]firewallSpec, []string, bool, error) {
	specs, conflicts, err := s.deriveFirewallSpecs(ctx, st, scope, serverID, panel)
	if err != nil {
		return nil, nil, false, err
	}
	existing, err := st.Firewall().ListRules(ctx, scope, &serverID, 500)
	if err != nil {
		return nil, nil, false, err
	}
	// Preserve existing wizard/panel rules when the caller did not supply new
	// panel ports (for example automatic reconciliation after config changes).
	panelSupplied := panel != nil && (panel.IncludePanel || panel.PanelHTTPPort != 0 || panel.PanelHTTPSPort != 0 || panel.AgentGatewayPort != 0)
	desiredByKey := map[string]firewallSpec{}
	for _, sp := range specs {
		desiredByKey[sp.key()] = sp
	}
	existingManaged := map[string]domain.FirewallRule{}
	var toDelete []domain.FirewallRule
	var finalRules []domain.FirewallRule
	for _, rule := range existing {
		if !isManagedFirewallGroup(rule.RuleGroup) {
			finalRules = append(finalRules, rule)
			continue
		}
		if rule.RuleGroup == firewallGroupWizard && !panelSupplied {
			finalRules = append(finalRules, rule)
			if rule.Enabled {
				sp := firewallSpecFromRule(rule)
				sp.Purpose = panelRulePurpose(sp.Description)
				specs = append(specs, sp)
				desiredByKey[sp.key()] = sp
				existingManaged[sp.key()] = rule
			}
			continue
		}
		key := firewallSpecFromRule(rule).key()
		if _, ok := desiredByKey[key]; ok {
			existingManaged[key] = rule
			finalRules = append(finalRules, rule)
		} else {
			toDelete = append(toDelete, rule)
		}
	}
	// Include desired specs that are not present yet.
	var toCreate []firewallSpec
	for key, sp := range desiredByKey {
		if _, ok := existingManaged[key]; ok {
			continue
		}
		toCreate = append(toCreate, sp)
	}
	// Add placeholder desired rows to finalRules for conflict detection.
	for _, sp := range toCreate {
		finalRules = append(finalRules, sp.toRule("", scope, serverID, 0, now))
	}
	conflicts = append(conflicts, detectFirewallSpecConflicts(finalRules, specs)...)
	// Also catch duplicate managed desired specs with identical port/action.
	if len(conflicts) > 0 {
		return specs, conflicts, false, nil
	}
	if len(toDelete) == 0 && len(toCreate) == 0 {
		return specs, nil, false, nil
	}
	gen, err := st.Firewall().NextRuleGeneration(ctx, scope, serverID)
	if err != nil {
		return nil, nil, false, err
	}
	for _, rule := range toDelete {
		if err := st.Firewall().DeleteRule(ctx, scope, rule.ID); err != nil {
			return nil, nil, false, err
		}
	}
	for _, sp := range toCreate {
		rule := sp.toRule("", scope, serverID, gen, now)
		id, idErr := s.nextID()
		if idErr != nil {
			return nil, nil, false, idErr
		}
		rule.ID = id
		if err := domain.ValidateFirewallRule(&rule); err != nil {
			return nil, nil, false, err
		}
		if err := st.Firewall().CreateRule(ctx, scope, rule); err != nil {
			return nil, nil, false, err
		}
	}
	return specs, nil, true, nil
}

func panelRulePurpose(description string) string {
	switch {
	case strings.Contains(description, "agent gateway"):
		return "Remote Agent mTLS gateway for node enrollment and management"
	case strings.Contains(description, "HTTPS"):
		return "Panel HTTPS UI/API and public subscription delivery"
	default:
		return "Panel plain-HTTP listener and HTTP->HTTPS redirect (also ACME HTTP-01 if used)"
	}
}

// ReconcileFirewall derives managed rules from actual generated configs,
// updates desired state, applies through the responsible server Agent when
// possible, and returns a per-port report. It never claims provider firewall
// or external reachability from a created local rule.
func (s *Service) ReconcileFirewall(ctx context.Context, principal *Principal, input FirewallReconcileInput, idempotencyKey *string) (FirewallReconcileResult, error) {
	var result FirewallReconcileResult
	if err := s.Authorize(ctx, principal, "firewall:write"); err != nil {
		return result, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return result, err
	}
	var requested *domain.ID
	if raw := strings.TrimSpace(input.ServerID); raw != "" {
		id, parseErr := domain.ParseID(raw)
		if parseErr != nil {
			return result, domain.ValidationError("server_id", "invalid server id")
		}
		requested = &id
	}
	srv, err := s.resolveFirewallServer(ctx, scope, requested)
	if err != nil {
		return result, err
	}
	now := s.now().UTC()
	var conflicts []string
	var changed bool
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		_, c, ch, syncErr := s.syncManagedFirewallRulesTx(ctx, tx, scope, srv.ID, &input, now)
		if syncErr != nil {
			return syncErr
		}
		conflicts = c
		changed = ch
		return nil
	})
	if err != nil {
		return result, err
	}
	result.Conflicts = conflicts
	if len(conflicts) > 0 {
		report, repErr := s.FirewallPortReportForServer(ctx, principal, &srv.ID)
		if repErr == nil {
			result.Report = report
		}
		return result, nil
	}
	agentAvailable := s.serverAgentAvailable(ctx, scope, srv.ID)
	if agentAvailable {
		if changed {
			task, applyErr := s.ApplyFirewallForServer(ctx, principal, &srv.ID, nil, idempotencyKey)
			if applyErr != nil {
				return result, applyErr
			}
			result.Task = &task
		} else {
			state, stateErr := s.store.FirewallStates().Get(ctx, scope, srv.ID)
			plan, planErr := s.PlanFirewallForServer(ctx, principal, &srv.ID)
			if planErr == nil {
				lastApplyFailed := stateErr == nil && (state.Source == "apply_failed" || state.LastError != "")
				switch {
				case lastApplyFailed:
					// Reconcile is the recovery path after a failed apply:
					// retry the typed apply on the responsible Agent. The
					// failed attempt does not update DesiredSHA256, so compare
					// against the current desired plan rather than stale state.
					task, applyErr := s.ApplyFirewallForServer(ctx, principal, &srv.ID, nil, idempotencyKey)
					if applyErr != nil {
						return result, applyErr
					}
					result.Task = &task
				case stateErr != nil || !state.TablePresent || state.DesiredSHA256 != plan.DesiredSHA256:
					task, obsErr := s.ObserveFirewallForServer(ctx, principal, &srv.ID)
					if obsErr == nil {
						result.Task = &task
					}
				}
			}
		}
	}
	report, err := s.FirewallPortReportForServer(ctx, principal, &srv.ID)
	if err != nil {
		return result, err
	}
	result.Report = report
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "firewall.reconciled", ResourceType: "firewall_rule_set", ResourceID: stringPtr(string(srv.ID)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
			"server_id": string(srv.ID), "changed": changed, "conflicts": len(conflicts),
			"required_ports": len(report.Ports), "agent_available": agentAvailable,
		}),
	})
	return result, nil
}

// FirewallPortReportForServer builds the per-port report from desired rules,
// actual generated configs and live Helper verification evidence.
func (s *Service) FirewallPortReportForServer(ctx context.Context, principal *Principal, serverID *domain.ID) (FirewallPortReport, error) {
	var report FirewallPortReport
	if err := s.Authorize(ctx, principal, "firewall:read"); err != nil {
		return report, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return report, err
	}
	srv, err := s.resolveFirewallServer(ctx, scope, serverID)
	if err != nil {
		return report, err
	}
	plan, err := s.PlanFirewallForServer(ctx, principal, &srv.ID)
	if err != nil {
		return report, err
	}
	specs, conflicts, err := s.deriveFirewallSpecs(ctx, s.store, scope, srv.ID, nil)
	if err != nil {
		return report, err
	}
	// Include existing wizard/panel rules in the report as required panel ports.
	for _, rule := range plan.Rules {
		if rule.RuleGroup == firewallGroupWizard && rule.Enabled {
			sp := firewallSpecFromRule(rule)
			sp.Purpose = panelRulePurpose(sp.Description)
			specs = append(specs, sp)
		}
	}
	// Detect overlaps against all desired rules.
	conflicts = append(conflicts, detectFirewallSpecConflicts(plan.Rules, specs)...)
	report = FirewallPortReport{
		ServerID: string(srv.ID), ServerName: srv.Name, ServerKind: string(srv.Kind),
		GeneratedAt: s.now().UTC(), ProviderFirewallSupported: false,
		ProviderFirewallDetail: "No supported VPS/network provider firewall API is integrated. H2MP can verify only its local inet h2mp rule table; inbound provider/network firewall rules and external reachability must be verified from the provider or an external client.",
		Conflicts:              uniqueStrings(conflicts),
		DesiredSHA256:          plan.DesiredSHA256,
		ActualSHA256:           plan.Observed.ActualSHA256,
		ActualKnown:            plan.ActualKnown,
		TablePresent:           plan.Observed.TablePresent,
		AppliedSHA256:          plan.AppliedSHA256,
		Drift:                  plan.Drift,
		Warnings: []string{
			"Local inet h2mp rule verification is not proof that a provider/network firewall or external network path allows the port.",
			"Only H2MP-managed inet h2mp rules are inspected; unrelated host firewall tables are never modified or assumed open.",
		},
	}
	if !s.serverAgentAvailable(ctx, scope, srv.ID) {
		report.Warnings = append(report.Warnings, "No Agent is enrolled/available for this server; local H2MP firewall apply/verification is BLOCKED on the responsible node.")
	}
	ruleByKey := map[string]domain.FirewallRule{}
	for _, rule := range plan.Rules {
		if rule.Enabled && isManagedFirewallGroup(rule.RuleGroup) {
			ruleByKey[firewallSpecFromRule(rule).key()] = rule
		}
	}
	for _, sp := range specs {
		rule, hasRule := ruleByKey[sp.key()]
		// Expand hopping ranges into individual ports so every port is reported.
		start, end := sp.PortStart, sp.PortEnd
		if start < 1 {
			start = 1
		}
		if end < start || end > 65535 {
			end = start
		}
		if end-start > 8191 {
			end = start + 8191
		}
		for port := start; port <= end; port++ {
			item := FirewallRequiredPort{
				ServerID: string(srv.ID), ServerName: srv.Name, ServerKind: string(srv.Kind),
				Role: sp.Role, Protocol: sp.Protocol, Port: port, PortEnd: sp.PortEnd,
				Purpose: sp.Purpose, RuleGroup: sp.RuleGroup, Action: sp.Action, RedirectToPort: sp.RedirectToPort,
				ProviderFirewallStatus: "blocked",
			}
			if sp.InstanceID != nil {
				item.InstanceID = string(*sp.InstanceID)
				item.InstanceName = sp.InstanceName
			}
			if hasRule {
				item.ManagedRuleID = string(rule.ID)
			}
			// Local firewall layer status from actual live Helper verification.
			if len(report.Conflicts) > 0 {
				item.LocalRuleStatus = "fail"
				item.Detail = "conflict detected: " + strings.Join(report.Conflicts, "; ")
			} else if !hasRule {
				item.LocalRuleStatus = "fail"
				item.Detail = "no H2MP-managed desired rule covers this port"
			} else if !plan.ActualKnown {
				item.LocalRuleStatus = "not_verified"
				item.Detail = "actual inet h2mp state has not been observed from the responsible node"
			} else if plan.Observed.Source == "apply_failed" || plan.Observed.LastError != "" {
				// A failed apply must never be reported as verified based on
				// stale verification evidence from an earlier successful apply.
				item.LocalRuleStatus = "fail"
				item.Detail = "last firewall operation failed: " + plan.Observed.LastError
			} else if plan.Observed.DesiredSHA256 != "" && plan.Observed.DesiredSHA256 != plan.DesiredSHA256 {
				item.LocalRuleStatus = "fail"
				item.Detail = "desired firewall rules changed since last apply; apply/reconcile required"
			} else if verifiedRuleCovers(plan.Observed.Verification, sp.Protocol, port, sp.Action, sp.RedirectToPort) {
				item.LocalRuleStatus = "pass"
			} else {
				item.LocalRuleStatus = "fail"
				item.Detail = "live inet h2mp table does not contain the expected rule for this port"
			}
			item.LocalListenerStatus, item.Detail = s.localListenerStatus(srv, sp, port, item.Detail)
			item.OverallStatus = overallPortStatus(item.LocalRuleStatus, item.LocalListenerStatus, report.Conflicts)
			if item.Detail == "" {
				item.Detail = sp.Purpose
			}
			report.Ports = append(report.Ports, item)
		}
	}
	sort.SliceStable(report.Ports, func(i, j int) bool {
		if report.Ports[i].Protocol != report.Ports[j].Protocol {
			return report.Ports[i].Protocol < report.Ports[j].Protocol
		}
		if report.Ports[i].Port != report.Ports[j].Port {
			return report.Ports[i].Port < report.Ports[j].Port
		}
		return report.Ports[i].Role < report.Ports[j].Role
	})
	return report, nil
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func verifiedRuleCovers(rules []domain.FirewallVerifiedRule, protocol string, port int, action string, redirectTo int) bool {
	for _, rule := range rules {
		if rule.Protocol != protocol || rule.Action != action || port < rule.PortStart || port > rule.PortEnd {
			continue
		}
		if action == "redirect" && rule.RedirectToPort != redirectTo {
			continue
		}
		return true
	}
	return false
}

func (s *Service) localListenerStatus(srv domain.Server, sp firewallSpec, port int, detail string) (string, string) {
	if srv.Kind != domain.ServerKindLocal {
		return "not_verified", appendDetail(detail, "listener/reachability on the remote node is not verified from the Control Plane")
	}
	switch sp.Role {
	case "panel-http", "panel-https", "agent-gateway":
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 300*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return "pass", detail
		}
		return "fail", appendDetail(detail, fmt.Sprintf("local TCP listener 127.0.0.1:%d did not accept a connection", port))
	case "interface-udp":
		pc, err := net.ListenPacket("udp", ":"+strconv.Itoa(port))
		if err != nil {
			return "pass", detail
		}
		_ = pc.Close()
		return "fail", appendDetail(detail, fmt.Sprintf("no local UDP listener appears bound on port %d", port))
	case "hopping":
		return "not_verified", appendDetail(detail, "hopping port reachability requires multi-port client testing; local redirect rule alone is not proof")
	default:
		return "not_verified", detail
	}
}

func appendDetail(existing, extra string) string {
	if existing == "" {
		return extra
	}
	return existing + "; " + extra
}

func overallPortStatus(localRule, localListener string, conflicts []string) string {
	if len(conflicts) > 0 || localRule == "fail" || localListener == "fail" {
		return "fail"
	}
	if localRule == "not_verified" || localListener == "not_verified" {
		return "not_verified"
	}
	// Local rule/listener verified, but provider/network firewall and external
	// reachability are unverified by design.
	return "blocked"
}

// autoReconcileFirewallAfterConfigApplyTx keeps managed interface/hopping
// rules synchronized with the actual generated config and queues an apply on
// the responsible server. It never fails the core config apply itself; any
// firewall issue remains visible in the reconciliation report/audit.
func (s *Service) autoReconcileFirewallAfterConfigApplyTx(ctx context.Context, tx store.Store, scope domain.TenantScope, serverID domain.ID, now time.Time) {
	before, _ := tx.Firewall().ListRules(ctx, scope, &serverID, 500)
	hadManaged := false
	for _, rule := range before {
		if rule.Enabled && isManagedFirewallGroup(rule.RuleGroup) {
			hadManaged = true
			break
		}
	}
	specs, conflicts, changed, err := s.syncManagedFirewallRulesTx(ctx, tx, scope, serverID, nil, now)
	if err != nil || len(conflicts) > 0 || !changed {
		_, _ = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("firewall-reconcile"),
			Action: "firewall.auto_reconcile", ResourceType: "firewall_rule_set", ResourceID: stringPtr(string(serverID)),
			Outcome: domain.AuditFailure, Metadata: profileAuditMetadata(map[string]any{
				"server_id": string(serverID), "changed": changed, "conflicts": conflicts, "required_specs": len(specs),
				"error": safeCoreError(err),
			}),
		})
		return
	}
	if !hadManaged {
		// No H2MP-managed firewall layer exists yet (for example a unit test
		// or a fresh install before the installer reconciliation stage). Keep
		// desired rows synchronized; apply will happen through the installer/
		// onboarding reconcile flow instead of injecting an unexpected task.
		_, _ = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("firewall-reconcile"),
			Action: "firewall.auto_reconcile", ResourceType: "firewall_rule_set", ResourceID: stringPtr(string(serverID)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
				"server_id": string(serverID), "changed": changed, "applied": false, "required_specs": len(specs),
			}),
		})
		return
	}
	compiled, _, _, compileErr := s.compileDesiredFirewallStore(ctx, tx, scope, serverID)
	if compileErr != nil {
		return
	}
	params := ops.FirewallApplyParams{Rules: compiled}
	raw, _ := json.Marshal(params)
	actor := ops.Actor{Type: domain.ActorSystem, ID: stringPtr("firewall-reconcile")}
	_, _ = s.opsEngine.EnqueueOn(ctx, tx, scope, ops.EnqueueInput{
		Type: ops.TaskFirewallApply, TargetType: "network", TargetID: string(serverID), ServerID: &serverID,
		Parameters: string(raw), Preconditions: "{}", MaxAttempts: 1, Actor: actor,
	})
}

func (s *Service) compileDesiredFirewallStore(ctx context.Context, st store.Store, scope domain.TenantScope, serverID domain.ID) (network.FirewallRules, string, int, error) {
	rows, err := st.Firewall().ListRules(ctx, scope, &serverID, 500)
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

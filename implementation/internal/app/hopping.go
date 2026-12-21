package app

import (
	"context"
	"net"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// HoppingProfileInput creates/updates a hopping profile.
type HoppingProfileInput struct {
	Name               string `json:"name"`
	InstanceID         string `json:"instance_id"`
	PortStart          int    `json:"port_start"`
	PortEnd            int    `json:"port_end"`
	IntervalMode       string `json:"interval_mode"`
	IntervalSeconds    *int   `json:"interval_seconds,omitempty"`
	MinIntervalSeconds *int   `json:"min_interval_seconds,omitempty"`
	MaxIntervalSeconds *int   `json:"max_interval_seconds,omitempty"`
	Enabled            *bool  `json:"enabled,omitempty"`
}

// HoppingPreviewView is the non-mutating preview of a profile.
type HoppingPreviewView struct {
	ProfileID       domain.ID `json:"profile_id"`
	InstanceID      domain.ID `json:"instance_id"`
	InstanceName    string    `json:"instance_name"`
	BasePort        int       `json:"base_port"`
	PortRange       string    `json:"port_range"`
	Interval        string    `json:"interval"`
	Allocation      string    `json:"allocation"`
	FirewallAction  string    `json:"firewall_action"`
	Compatible      bool      `json:"compatible"`
	Warnings        []string  `json:"warnings"`
	ClientBehavior  string    `json:"client_behavior"`
	URIIntervalNote string    `json:"uri_interval_note"`
}

func hoppingInputToDomain(input HoppingProfileInput, base domain.HoppingProfile, scope domain.TenantScope, serverID domain.ID, now time.Time) (domain.HoppingProfile, error) {
	p := base
	p.TenantID = scope.TenantID
	p.ServerID = serverID
	p.Name = input.Name
	p.Protocol = "udp"
	p.PortStart = input.PortStart
	p.PortEnd = input.PortEnd
	p.IntervalMode = input.IntervalMode
	p.IntervalSeconds = input.IntervalSeconds
	p.MinIntervalSeconds = input.MinIntervalSeconds
	p.MaxIntervalSeconds = input.MaxIntervalSeconds
	if input.InstanceID != "" {
		id, err := domain.ParseID(input.InstanceID)
		if err != nil {
			return p, domain.ValidationError("instance_id", "invalid instance id")
		}
		p.InstanceID = id
	}
	if base.ID == "" {
		p.Enabled = true
		p.Status = "pending"
		p.Version = 1
		p.CreatedAt = now
	}
	if input.Enabled != nil {
		p.Enabled = *input.Enabled
	}
	if !p.Enabled {
		p.Status = "disabled"
	} else if base.ID != "" && base.Status != "active" {
		p.Status = "pending"
	}
	if err := domain.ValidateHoppingProfile(&p); err != nil {
		return p, err
	}
	p.UpdatedAt = now
	return p, nil
}

// ListHoppingProfiles returns profiles for the tenant (optionally filtered).
func (s *Service) ListHoppingProfiles(ctx context.Context, principal *Principal, instanceID *domain.ID, includeDeleted bool, limit int) ([]domain.HoppingProfile, error) {
	if err := s.Authorize(ctx, principal, "firewall:read"); err != nil {
		return nil, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return nil, err
	}
	return s.store.Hopping().List(ctx, scope, instanceID, includeDeleted, limit)
}

// GetHoppingProfile returns one profile.
func (s *Service) GetHoppingProfile(ctx context.Context, principal *Principal, id domain.ID) (domain.HoppingProfile, error) {
	if err := s.Authorize(ctx, principal, "firewall:read"); err != nil {
		return domain.HoppingProfile{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return domain.HoppingProfile{}, err
	}
	return s.store.Hopping().Get(ctx, scope, id)
}

func (s *Service) validateHoppingInstance(ctx context.Context, scope domain.TenantScope, serverID, instanceID domain.ID) (domain.HysteriaInstance, error) {
	instance, err := s.store.Instances().Get(ctx, scope, instanceID)
	if err != nil {
		return domain.HysteriaInstance{}, err
	}
	if instance.ServerID != serverID {
		return domain.HysteriaInstance{}, domain.ValidationError("instance_id", "instance belongs to a different server")
	}
	if instance.Status == domain.InstanceDecommissioned || !instance.Enabled {
		return domain.HysteriaInstance{}, domain.ConflictError("instance is not enabled")
	}
	return instance, nil
}

func (s *Service) instanceBasePort(ctx context.Context, scope domain.TenantScope, instance domain.HysteriaInstance) (int, string, error) {
	doc, _, _, err := s.instanceConfigForAssignment(ctx, scope, instance)
	if err != nil {
		return 0, "", err
	}
	_, portStr, err := net.SplitHostPort(doc.Input.Listen)
	if err != nil {
		return 0, "", domain.ConflictError("instance listen address is not a single host:port")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return 0, "", domain.ConflictError("instance listen port is invalid")
	}
	return port, doc.ConfigSHA256, nil
}

// CreateHoppingProfile validates and stores a profile (pending apply).
func (s *Service) CreateHoppingProfile(ctx context.Context, principal *Principal, input HoppingProfileInput) (domain.HoppingProfile, error) {
	if err := s.authorizePortWrite(principal); err != nil {
		return domain.HoppingProfile{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return domain.HoppingProfile{}, err
	}
	agent, err := s.localAgent(ctx, scope)
	if err != nil {
		return domain.HoppingProfile{}, err
	}
	now := s.now()
	profile, err := hoppingInputToDomain(input, domain.HoppingProfile{}, scope, agent.ServerID, now)
	if err != nil {
		return domain.HoppingProfile{}, err
	}
	if _, err := s.validateHoppingInstance(ctx, scope, agent.ServerID, profile.InstanceID); err != nil {
		return domain.HoppingProfile{}, err
	}
	id, err := s.nextID()
	if err != nil {
		return domain.HoppingProfile{}, err
	}
	profile.ID = id
	if err := s.store.Hopping().Create(ctx, scope, profile); err != nil {
		if domain.IsCode(err, domain.ProblemConstraintViolation) || domain.IsCode(err, domain.ProblemConflict) {
			return domain.HoppingProfile{}, domain.ConflictError("an active hopping profile already exists for this instance or name")
		}
		return domain.HoppingProfile{}, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "hopping.profile.created", ResourceType: "hopping_profile", ResourceID: stringPtr(string(id)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
			"name": profile.Name, "instance_id": string(profile.InstanceID), "port_start": profile.PortStart,
			"port_end": profile.PortEnd, "interval_mode": profile.IntervalMode,
		}),
	})
	return profile, nil
}

// UpdateHoppingProfile updates a profile; active changes require re-apply.
func (s *Service) UpdateHoppingProfile(ctx context.Context, principal *Principal, id domain.ID, input HoppingProfileInput) (domain.HoppingProfile, error) {
	if err := s.authorizePortWrite(principal); err != nil {
		return domain.HoppingProfile{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return domain.HoppingProfile{}, err
	}
	existing, err := s.store.Hopping().Get(ctx, scope, id)
	if err != nil {
		return domain.HoppingProfile{}, err
	}
	if existing.DeletedAt != nil {
		return domain.HoppingProfile{}, domain.ConflictError("hopping profile is deleted")
	}
	if input.InstanceID == "" {
		input.InstanceID = string(existing.InstanceID)
	}
	now := s.now()
	updated, err := hoppingInputToDomain(input, existing, scope, existing.ServerID, now)
	if err != nil {
		return domain.HoppingProfile{}, err
	}
	if _, err := s.validateHoppingInstance(ctx, scope, existing.ServerID, updated.InstanceID); err != nil {
		return domain.HoppingProfile{}, err
	}
	updated.Version++
	updated.Status = "pending"
	if !updated.Enabled {
		updated.Status = "disabled"
	}
	if err := s.store.Hopping().Update(ctx, scope, updated); err != nil {
		if domain.IsCode(err, domain.ProblemConstraintViolation) || domain.IsCode(err, domain.ProblemConflict) {
			return domain.HoppingProfile{}, domain.ConflictError("an active hopping profile already exists for this instance")
		}
		return domain.HoppingProfile{}, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "hopping.profile.updated", ResourceType: "hopping_profile", ResourceID: stringPtr(string(id)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
			"name": updated.Name, "port_start": updated.PortStart, "port_end": updated.PortEnd,
			"interval_mode": updated.IntervalMode, "enabled": updated.Enabled,
		}),
	})
	return updated, nil
}

// PreviewHoppingProfile validates allocation/firewall compatibility without mutation.
func (s *Service) PreviewHoppingProfile(ctx context.Context, principal *Principal, id domain.ID) (HoppingPreviewView, error) {
	if err := s.Authorize(ctx, principal, "firewall:read"); err != nil {
		return HoppingPreviewView{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return HoppingPreviewView{}, err
	}
	p, err := s.store.Hopping().Get(ctx, scope, id)
	if err != nil {
		return HoppingPreviewView{}, err
	}
	instance, err := s.store.Instances().Get(ctx, scope, p.InstanceID)
	if err != nil {
		return HoppingPreviewView{}, err
	}
	basePort, _, err := s.instanceBasePort(ctx, scope, instance)
	if err != nil {
		return HoppingPreviewView{}, err
	}
	out := HoppingPreviewView{
		ProfileID: p.ID, InstanceID: p.InstanceID, InstanceName: instance.Name, BasePort: basePort,
		PortRange:  strconv.Itoa(p.PortStart) + "-" + strconv.Itoa(p.PortEnd),
		Allocation: "requires new UDP allocation", FirewallAction: "redirect UDP " + strconv.Itoa(p.PortStart) + "-" + strconv.Itoa(p.PortEnd) + " to :" + strconv.Itoa(basePort),
		Warnings:        []string{},
		ClientBehavior:  "Client selects a random port in the range and switches every hop interval using official Hysteria 2 client semantics.",
		URIIntervalNote: "Official Hysteria 2 URI can encode a port range in host:port but cannot encode a hop interval; use Clash/sing-box/JSON config for custom intervals.",
	}
	if p.IntervalMode == "fixed" && p.IntervalSeconds != nil {
		out.Interval = strconv.Itoa(*p.IntervalSeconds) + "s"
	} else if p.IntervalMode == "random" && p.MinIntervalSeconds != nil && p.MaxIntervalSeconds != nil {
		out.Interval = strconv.Itoa(*p.MinIntervalSeconds) + "-" + strconv.Itoa(*p.MaxIntervalSeconds) + "s"
	}
	if p.PortStart <= basePort && basePort <= p.PortEnd {
		out.Warnings = append(out.Warnings, "hopping range contains the Core base listen port; choose a range outside the base port")
	}
	allocs, _ := s.store.PortInventory().ListAllocations(ctx, scope, store.PortAllocationFilter{ServerID: &p.ServerID, Purpose: "hopping", Status: "active", Limit: 200})
	allocFree := true
	for _, a := range allocs {
		if a.InstanceID != nil && *a.InstanceID == p.InstanceID && a.PortStart == p.PortStart && a.PortEnd == p.PortEnd {
			out.Allocation = "existing allocation"
			allocFree = false
			break
		}
		if a.PortStart <= p.PortEnd && a.PortEnd >= p.PortStart {
			out.Warnings = append(out.Warnings, "range overlaps an existing port allocation")
			allocFree = false
		}
	}
	if allocFree {
		hasOverlap, _ := s.store.PortInventory().HasOverlap(ctx, scope, p.ServerID, "udp", p.PortStart, p.PortEnd, nil)
		if hasOverlap {
			out.Warnings = append(out.Warnings, "range overlaps an active UDP allocation")
		}
	}
	out.Compatible = len(out.Warnings) == 0
	return out, nil
}

func (s *Service) deleteHoppingRules(ctx context.Context, scope domain.TenantScope, instanceID domain.ID) error {
	rules, err := s.store.Firewall().ListRules(ctx, scope, nil, 500)
	if err != nil {
		return err
	}
	for _, rule := range rules {
		if rule.InstanceID != nil && *rule.InstanceID == instanceID && rule.RuleGroup == "hopping" {
			if err := s.store.Firewall().DeleteRule(ctx, scope, rule.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// ApplyHoppingProfile ensures the UDP allocation and helper-managed redirect
// rule, then enqueues the existing typed firewall.apply operation through the Agent.
func (s *Service) ApplyHoppingProfile(ctx context.Context, principal *Principal, id domain.ID, idempotencyKey *string) (domain.OperationTask, error) {
	if err := s.authorizePortWrite(principal); err != nil {
		return domain.OperationTask{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return domain.OperationTask{}, err
	}
	p, err := s.store.Hopping().Get(ctx, scope, id)
	if err != nil {
		return domain.OperationTask{}, err
	}
	if p.DeletedAt != nil {
		return domain.OperationTask{}, domain.ConflictError("hopping profile is deleted")
	}
	if !p.Enabled {
		return domain.OperationTask{}, domain.ConflictError("enable the hopping profile before applying")
	}
	instance, err := s.validateHoppingInstance(ctx, scope, p.ServerID, p.InstanceID)
	if err != nil {
		return domain.OperationTask{}, err
	}
	basePort, _, err := s.instanceBasePort(ctx, scope, instance)
	if err != nil {
		return domain.OperationTask{}, err
	}
	if p.PortStart <= basePort && basePort <= p.PortEnd {
		return domain.OperationTask{}, domain.ValidationError("port_range", "hopping range must not contain the Core base listen port")
	}
	now := s.now()
	// Ensure allocation (same range is idempotent; different active hopping allocation conflicts).
	allocs, err := s.store.PortInventory().ListAllocations(ctx, scope, store.PortAllocationFilter{ServerID: &p.ServerID, InstanceID: &p.InstanceID, Purpose: "hopping", Status: "active", Limit: 50})
	if err != nil {
		return domain.OperationTask{}, err
	}
	foundSame := false
	for _, a := range allocs {
		if a.Protocol == "udp" && a.PortStart == p.PortStart && a.PortEnd == p.PortEnd {
			foundSame = true
			break
		}
	}
	if !foundSame {
		if len(allocs) > 0 {
			return domain.OperationTask{}, domain.ConflictError("instance already has a different hopping port allocation; disable it first")
		}
		if _, err := s.store.PortInventory().ReserveRange(ctx, scope, p.ServerID, &p.InstanceID, "udp", "hopping", p.PortStart, p.PortEnd, now); err != nil {
			return domain.OperationTask{}, err
		}
	}
	// Replace the instance's managed hopping redirect rule.
	if err := s.deleteHoppingRules(ctx, scope, p.InstanceID); err != nil {
		return domain.OperationTask{}, err
	}
	gen, err := s.store.Firewall().NextRuleGeneration(ctx, scope, p.ServerID)
	if err != nil {
		return domain.OperationTask{}, err
	}
	redirectPort := basePort
	rule := domain.FirewallRule{
		ID: mustNewID(s), TenantID: scope.TenantID, ServerID: p.ServerID, InstanceID: &p.InstanceID,
		RuleSetGeneration: gen, RuleGroup: "hopping", Description: "hopping:" + string(p.ID),
		Priority: 100, Family: "ipv4", Protocol: "udp", PortStart: p.PortStart, PortEnd: p.PortEnd,
		Action: "redirect", RedirectToPort: &redirectPort, OwnerTag: "h2mp", Enabled: true,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := domain.ValidateFirewallRule(&rule); err != nil {
		return domain.OperationTask{}, err
	}
	if err := s.store.Firewall().CreateRule(ctx, scope, rule); err != nil {
		return domain.OperationTask{}, err
	}
	p.Status = "pending"
	p.LastError = ""
	p.UpdatedAt = now
	if err := s.store.Hopping().Update(ctx, scope, p); err != nil {
		return domain.OperationTask{}, err
	}
	task, err := s.ApplyFirewall(ctx, principal, &p.ID, idempotencyKey)
	if err != nil {
		return domain.OperationTask{}, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "hopping.profile.apply.requested", ResourceType: "hopping_profile", ResourceID: stringPtr(string(p.ID)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
			"instance_id": string(p.InstanceID), "port_start": p.PortStart, "port_end": p.PortEnd,
			"base_port": basePort, "operation_id": string(task.ID),
		}),
	})
	return task, nil
}

func mustNewID(s *Service) domain.ID {
	id, _ := s.nextID()
	return id
}

// DisableHoppingProfile disables the profile, releases its hopping UDP
// allocation and removes the managed redirect rule before enqueueing apply.
func (s *Service) DisableHoppingProfile(ctx context.Context, principal *Principal, id domain.ID, idempotencyKey *string) (domain.OperationTask, error) {
	if err := s.authorizePortWrite(principal); err != nil {
		return domain.OperationTask{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return domain.OperationTask{}, err
	}
	p, err := s.store.Hopping().Get(ctx, scope, id)
	if err != nil {
		return domain.OperationTask{}, err
	}
	now := s.now()
	if err := s.deleteHoppingRules(ctx, scope, p.InstanceID); err != nil {
		return domain.OperationTask{}, err
	}
	if err := s.store.PortInventory().ReleaseByInstanceAndPurpose(ctx, scope, p.InstanceID, "hopping", now); err != nil {
		return domain.OperationTask{}, err
	}
	p.Enabled = false
	p.Status = "disabled"
	p.UpdatedAt = now
	p.Version++
	if err := s.store.Hopping().Update(ctx, scope, p); err != nil {
		return domain.OperationTask{}, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "hopping.profile.disabled", ResourceType: "hopping_profile", ResourceID: stringPtr(string(p.ID)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"instance_id": string(p.InstanceID), "port_start": p.PortStart, "port_end": p.PortEnd}),
	})
	return s.ApplyFirewall(ctx, principal, nil, idempotencyKey)
}

// DeleteHoppingProfile soft-deletes a profile after detaching its rule/allocation.
func (s *Service) DeleteHoppingProfile(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.authorizePortWrite(principal); err != nil {
		return err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return err
	}
	p, err := s.store.Hopping().Get(ctx, scope, id)
	if err != nil {
		return err
	}
	now := s.now()
	if err := s.deleteHoppingRules(ctx, scope, p.InstanceID); err != nil {
		return err
	}
	_ = s.store.PortInventory().ReleaseByInstanceAndPurpose(ctx, scope, p.InstanceID, "hopping", now)
	p.Enabled = false
	p.Status = "disabled"
	p.DeletedAt = &now
	p.UpdatedAt = now
	p.Version++
	if err := s.store.Hopping().Update(ctx, scope, p); err != nil {
		return err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "hopping.profile.deleted", ResourceType: "hopping_profile", ResourceID: stringPtr(string(id)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"instance_id": string(p.InstanceID)}),
	})
	return nil
}

// RollbackHoppingProfile restores the last applied inet h2mp snapshot for this profile.
func (s *Service) RollbackHoppingProfile(ctx context.Context, principal *Principal, id domain.ID) (domain.OperationTask, error) {
	if err := s.Authorize(ctx, principal, "firewall:write"); err != nil {
		return domain.OperationTask{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return domain.OperationTask{}, err
	}
	p, err := s.store.Hopping().Get(ctx, scope, id)
	if err != nil {
		return domain.OperationTask{}, err
	}
	if strings.TrimSpace(p.LastSnapshotID) == "" {
		return domain.OperationTask{}, domain.ConflictError("hopping profile has no applied snapshot to roll back")
	}
	return s.RollbackFirewall(ctx, principal, p.LastSnapshotID)
}

package app

import (
	"context"
	"encoding/json"
	"strings"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
)

// PortAllocationInput creates/reserves a port or range.
type PortAllocationInput struct {
	InstanceID *string `json:"instance_id,omitempty"`
	Protocol   string  `json:"protocol"`
	Purpose    string  `json:"purpose"`
	PoolStart  int     `json:"pool_start,omitempty"`
	PoolEnd    int     `json:"pool_end,omitempty"`
	Count      int     `json:"count,omitempty"`
	PortStart  int     `json:"port_start,omitempty"`
	PortEnd    int     `json:"port_end,omitempty"`
}

// PortInventoryView augments an allocation with config/firewall context.
type PortInventoryView struct {
	domain.PortAllocation
	InstanceName   string `json:"instance_name,omitempty"`
	ConfigStatus   string `json:"config_status"`
	FirewallStatus string `json:"firewall_status"`
	ConflictStatus string `json:"conflict_status"`
	ConfigSource   string `json:"config_source,omitempty"`
}

func (s *Service) authorizePortWrite(principal *Principal) error {
	if principal == nil {
		return domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	if principal.HasPermission("firewall:write") || principal.HasPermission("instance:config:write") {
		return nil
	}
	return domain.NewError(domain.ProblemForbidden, "forbidden")
}

func (s *Service) portInstanceName(ctx context.Context, scope domain.TenantScope, id *domain.ID) string {
	if id == nil {
		return ""
	}
	instance, err := s.store.Instances().Get(ctx, scope, *id)
	if err != nil {
		return ""
	}
	return instance.Name
}

// ListPorts returns the port inventory for the tenant/local server.
func (s *Service) ListPorts(ctx context.Context, principal *Principal, filter store.PortAllocationFilter) ([]PortInventoryView, error) {
	if err := s.Authorize(ctx, principal, "firewall:read"); err != nil {
		return nil, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return nil, err
	}
	if filter.ServerID == nil {
		if agent, err := s.localAgent(ctx, scope); err == nil {
			filter.ServerID = &agent.ServerID
		}
	}
	allocs, err := s.store.PortInventory().ListAllocations(ctx, scope, filter)
	if err != nil {
		return nil, err
	}
	rules, _ := s.store.Firewall().ListRules(ctx, scope, filter.ServerID, 500)
	out := make([]PortInventoryView, 0, len(allocs))
	for _, a := range allocs {
		v := PortInventoryView{
			PortAllocation: a, InstanceName: s.portInstanceName(ctx, scope, a.InstanceID),
			ConfigStatus: "not_applicable", FirewallStatus: "none", ConflictStatus: "unknown",
		}
		if a.Status == "released" {
			v.ConfigStatus = "released"
			v.FirewallStatus = "none"
		} else if a.Purpose == "core" || a.Purpose == "hopping" || a.Purpose == "masquerade" || a.Purpose == "panel" {
			v.ConfigStatus = "tracked"
		} else if a.Purpose == "adapter" {
			v.ConfigStatus = "allocated"
		}
		for _, r := range rules {
			if !r.Enabled || r.Protocol != a.Protocol {
				continue
			}
			if r.PortStart <= a.PortEnd && r.PortEnd >= a.PortStart && (r.InstanceID == nil || a.InstanceID == nil || *r.InstanceID == *a.InstanceID) {
				v.FirewallStatus = "rule_present"
				if r.AppliedHash == "" {
					v.FirewallStatus = "pending_apply"
				}
				break
			}
		}
		v.ConflictStatus = "ok"
		if a.CheckStatus == "unavailable" {
			v.ConflictStatus = "unavailable"
		} else if a.CheckStatus == "available" {
			v.ConflictStatus = "available"
		} else {
			v.ConflictStatus = "unknown"
		}
		out = append(out, v)
	}
	return out, nil
}

// CreatePortAllocation reserves an explicit range or auto-allocates from a pool.
func (s *Service) CreatePortAllocation(ctx context.Context, principal *Principal, input PortAllocationInput) (domain.PortAllocation, error) {
	if err := s.authorizePortWrite(principal); err != nil {
		return domain.PortAllocation{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return domain.PortAllocation{}, err
	}
	agent, err := s.localAgent(ctx, scope)
	if err != nil {
		return domain.PortAllocation{}, err
	}
	var instanceID *domain.ID
	if input.InstanceID != nil && strings.TrimSpace(*input.InstanceID) != "" {
		id, parseErr := domain.ParseID(*input.InstanceID)
		if parseErr != nil {
			return domain.PortAllocation{}, domain.ValidationError("instance_id", "invalid instance id")
		}
		instance, getErr := s.store.Instances().Get(ctx, scope, id)
		if getErr != nil {
			return domain.PortAllocation{}, getErr
		}
		if instance.ServerID != agent.ServerID {
			return domain.PortAllocation{}, domain.ValidationError("instance_id", "instance belongs to a different server")
		}
		instanceID = &id
	}
	protocol := strings.ToLower(strings.TrimSpace(input.Protocol))
	if protocol == "" {
		protocol = "udp"
	}
	purpose := strings.ToLower(strings.TrimSpace(input.Purpose))
	if purpose == "" {
		purpose = "core"
	}
	now := s.now()
	var alloc domain.PortAllocation
	if input.Count > 0 {
		start, end := input.PoolStart, input.PoolEnd
		if start == 0 && end == 0 {
			return domain.PortAllocation{}, domain.ValidationError("pool_start", "automatic allocation requires pool_start/pool_end")
		}
		if err := domain.ValidatePortRange("pool_range", start, end); err != nil {
			return domain.PortAllocation{}, err
		}
		if input.Count > 1024 {
			return domain.PortAllocation{}, domain.ValidationError("count", "count must be <= 1024")
		}
		alloc, err = s.store.PortInventory().AllocateRange(ctx, scope, agent.ServerID, instanceID, protocol, purpose, start, end, input.Count, now)
	} else {
		start, end := input.PortStart, input.PortEnd
		if end == 0 {
			end = start
		}
		if err := domain.ValidatePortRange("port_range", start, end); err != nil {
			return domain.PortAllocation{}, err
		}
		alloc, err = s.store.PortInventory().ReserveRange(ctx, scope, agent.ServerID, instanceID, protocol, purpose, start, end, now)
	}
	if err != nil {
		return domain.PortAllocation{}, err
	}
	s.appendPortAudit(ctx, principal, "port.allocated", alloc, domain.AuditSuccess, nil)
	return alloc, nil
}

func (s *Service) appendPortAudit(ctx context.Context, principal *Principal, action string, alloc domain.PortAllocation, outcome domain.AuditOutcome, extra map[string]any) {
	meta := map[string]any{
		"protocol": alloc.Protocol, "port_start": alloc.PortStart, "port_end": alloc.PortEnd,
		"purpose": alloc.Purpose, "status": alloc.Status,
	}
	if alloc.InstanceID != nil {
		meta["instance_id"] = string(*alloc.InstanceID)
	}
	for k, v := range extra {
		meta[k] = v
	}
	scopeID := principal.TenantID
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scopeID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: action, ResourceType: "port_allocation", ResourceID: stringPtr(string(alloc.ID)),
		Outcome: outcome, Metadata: profileAuditMetadata(meta),
	})
}

// ReleasePort releases one active/reserved allocation.
func (s *Service) ReleasePort(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.authorizePortWrite(principal); err != nil {
		return err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return err
	}
	alloc, err := s.store.PortInventory().GetAllocation(ctx, scope, id)
	if err != nil {
		return err
	}
	if err := s.store.PortInventory().ReleaseAllocation(ctx, scope, id, s.now()); err != nil {
		return err
	}
	alloc.Status = "released"
	s.appendPortAudit(ctx, principal, "port.released", alloc, domain.AuditSuccess, nil)
	return nil
}

// CheckPortAvailability enqueues a bounded Helper bind probe for an allocation.
// If the Helper is unavailable the check stays unknown, never "available".
func (s *Service) CheckPortAvailability(ctx context.Context, principal *Principal, id domain.ID) (domain.OperationTask, error) {
	if err := s.Authorize(ctx, principal, "firewall:read"); err != nil {
		return domain.OperationTask{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return domain.OperationTask{}, err
	}
	alloc, err := s.store.PortInventory().GetAllocation(ctx, scope, id)
	if err != nil {
		return domain.OperationTask{}, err
	}
	if alloc.Status == "released" {
		return domain.OperationTask{}, domain.ConflictError("allocation is released")
	}
	count := alloc.PortEnd - alloc.PortStart + 1
	if count > 64 {
		return domain.OperationTask{}, domain.ValidationError("port_range", "range exceeds the 64-port check limit; split the allocation")
	}
	ports := make([]int, 0, count)
	for p := alloc.PortStart; p <= alloc.PortEnd; p++ {
		ports = append(ports, p)
	}
	params := ops.PortCheckParams{Protocol: alloc.Protocol, Ports: ports, AllocationID: string(alloc.ID)}
	if _, err := ops.ValidateTaskParameters(ops.TaskPortCheck, mustJSON(params)); err != nil {
		return domain.OperationTask{}, err
	}
	return s.enqueueServerTask(ctx, principal, ops.TaskPortCheck, string(alloc.ServerID), params, nil)
}

func mustJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

// PortHistory returns recent port-related operation tasks (audit also records
// each mutating port action).
func (s *Service) PortHistory(ctx context.Context, principal *Principal, limit int) ([]domain.OperationTask, error) {
	if err := s.Authorize(ctx, principal, "firewall:read"); err != nil {
		return nil, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return nil, err
	}
	tasks, err := s.store.Tasks().List(ctx, scope, limit)
	if err != nil {
		return nil, err
	}
	out := make([]domain.OperationTask, 0)
	for _, task := range tasks {
		if task.Type == ops.TaskPortCheck || strings.HasPrefix(task.TargetType, "port") {
			out = append(out, task)
		}
	}
	return out, nil
}

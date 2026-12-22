package app

import (
	"context"
	"sort"
	"time"

	"h2mp.local/h2mp/internal/domain"
)

type LocalServerView struct {
	ServerID    string   `json:"server_id"`
	TenantID    string   `json:"tenant_id"`
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`
	Status      string   `json:"status"`
	AgentID     string   `json:"agent_id,omitempty"`
	InstanceIDs []string `json:"instance_ids"`
}

type LocalAgentView struct {
	AgentID          string   `json:"agent_id"`
	ServerID         string   `json:"server_id"`
	Status           string   `json:"status"`
	ProtocolVersion  string   `json:"protocol_version"`
	AgentVersion     string   `json:"agent_version"`
	Capabilities     []string `json:"capabilities"`
	OS               string   `json:"os,omitempty"`
	Arch             string   `json:"arch,omitempty"`
	BufferDepthBytes int64    `json:"buffer_depth_bytes"`
	LastHeartbeatAt  string   `json:"last_heartbeat_at,omitempty"`
}

type LocalServerHealth struct {
	ServerID      string          `json:"server_id"`
	Status        string          `json:"status"`
	Agent         *LocalAgentView `json:"agent,omitempty"`
	InstanceCount int             `json:"instance_count"`
	RunningCount  int             `json:"running_count"`
}

type SystemHealthView struct {
	Status        string            `json:"status"`
	Version       string            `json:"version"`
	Bootstrapped  bool              `json:"bootstrapped"`
	SchemaVersion int               `json:"schema_version,omitempty"`
	Database      string            `json:"database"`
	LocalServer   *LocalServerView  `json:"local_server,omitempty"`
	Dependencies  map[string]string `json:"dependencies,omitempty"`
}

func localAgentView(a domain.LocalAgent) LocalAgentView {
	view := LocalAgentView{
		AgentID: string(a.AgentID), ServerID: string(a.ServerID), Status: a.Status,
		ProtocolVersion: a.ProtocolVersion, AgentVersion: a.AgentVersion,
		Capabilities: append([]string(nil), a.Capabilities...), OS: a.OS, Arch: a.Arch,
		BufferDepthBytes: a.BufferDepthBytes,
	}
	if a.LastHeartbeatAt != nil {
		view.LastHeartbeatAt = a.LastHeartbeatAt.UTC().Format("2006-01-02T15:04:05.000000000Z")
	}
	if view.Capabilities == nil {
		view.Capabilities = []string{}
	}
	return view
}

func (s *Service) ListLocalServers(ctx context.Context, principal *Principal) ([]LocalServerView, error) {
	if err := s.Authorize(ctx, principal, "server:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	local, err := s.store.LocalAgents().GetLocalAgent(ctx, scope)
	if err != nil {
		if domain.IsCode(err, domain.ProblemNotFound) {
			return []LocalServerView{}, nil
		}
		return nil, err
	}
	instances, err := s.store.Instances().List(ctx, scope, 1000)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(instances))
	for _, inst := range instances {
		if inst.ServerID == local.ServerID && inst.Status != domain.InstanceDecommissioned {
			ids = append(ids, string(inst.ID))
		}
	}
	sort.Strings(ids)
	return []LocalServerView{{
		ServerID: string(local.ServerID), TenantID: string(local.TenantID), Name: local.ServerName,
		Kind: "local", Status: local.Status, AgentID: string(local.AgentID), InstanceIDs: ids,
	}}, nil
}

func (s *Service) GetLocalServer(ctx context.Context, principal *Principal, id domain.ID) (LocalServerView, error) {
	if err := s.Authorize(ctx, principal, "server:read"); err != nil {
		return LocalServerView{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return LocalServerView{}, err
	}
	local, err := s.store.LocalAgents().GetLocalAgent(ctx, scope)
	if err != nil {
		return LocalServerView{}, err
	}
	if local.ServerID != id {
		return LocalServerView{}, domain.NotFoundError("server not found")
	}
	instances, err := s.store.Instances().List(ctx, scope, 1000)
	if err != nil {
		return LocalServerView{}, err
	}
	ids := make([]string, 0, len(instances))
	for _, inst := range instances {
		if inst.ServerID == local.ServerID && inst.Status != domain.InstanceDecommissioned {
			ids = append(ids, string(inst.ID))
		}
	}
	sort.Strings(ids)
	return LocalServerView{
		ServerID: string(local.ServerID), TenantID: string(local.TenantID), Name: local.ServerName,
		Kind: "local", Status: local.Status, AgentID: string(local.AgentID), InstanceIDs: ids,
	}, nil
}

func (s *Service) GetLocalServerHealth(ctx context.Context, principal *Principal, id domain.ID) (LocalServerHealth, error) {
	if err := s.Authorize(ctx, principal, "server:read"); err != nil {
		return LocalServerHealth{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return LocalServerHealth{}, err
	}
	local, err := s.store.LocalAgents().GetLocalAgent(ctx, scope)
	if err != nil {
		return LocalServerHealth{}, err
	}
	if local.ServerID != id {
		return LocalServerHealth{}, domain.NotFoundError("server not found")
	}
	instances, err := s.store.Instances().List(ctx, scope, 1000)
	if err != nil {
		return LocalServerHealth{}, err
	}
	health := LocalServerHealth{ServerID: string(local.ServerID), Status: local.Status}
	for _, inst := range instances {
		if inst.ServerID != local.ServerID || inst.Status == domain.InstanceDecommissioned {
			continue
		}
		health.InstanceCount++
		if inst.Status == domain.InstanceRunning || inst.Status == domain.InstanceDegraded {
			health.RunningCount++
		}
	}
	agent := localAgentView(local)
	health.Agent = &agent
	return health, nil
}

func (s *Service) GetLocalServerAgent(ctx context.Context, principal *Principal, id domain.ID) (LocalAgentView, error) {
	if err := s.Authorize(ctx, principal, "server:read"); err != nil {
		return LocalAgentView{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return LocalAgentView{}, err
	}
	local, err := s.store.LocalAgents().GetLocalAgent(ctx, scope)
	if err != nil {
		return LocalAgentView{}, err
	}
	if local.ServerID != id {
		return LocalAgentView{}, domain.NotFoundError("server not found")
	}
	return localAgentView(local), nil
}

func (s *Service) SystemHealth(ctx context.Context, principal *Principal) (SystemHealthView, error) {
	if principal == nil {
		return SystemHealthView{}, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	view := SystemHealthView{Status: "ok", Version: s.version, Database: "ok"}
	if err := s.store.Ping(ctx); err != nil {
		view.Status = "degraded"
		view.Database = "unavailable"
	}
	if _, err := s.store.Installation().Get(ctx); err == nil {
		view.Bootstrapped = true
		if v, err := s.store.SchemaVersion(ctx); err == nil {
			view.SchemaVersion = v
		}
	}
	deps := map[string]string{"database": view.Database}
	if s.authdCoord != nil {
		status := s.authdStatus()
		deps["authd"] = status
		if status == "unavailable" {
			view.Status = "degraded"
		}
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err == nil {
		if local, err := s.store.LocalAgents().GetLocalAgent(ctx, scope); err == nil {
			view.LocalServer = &LocalServerView{
				ServerID: string(local.ServerID), TenantID: string(local.TenantID), Name: local.ServerName,
				Kind: "local", Status: local.Status, AgentID: string(local.AgentID), InstanceIDs: []string{},
			}
			agentStatus := local.Status
			if local.LastHeartbeatAt != nil && s.now().Sub(*local.LastHeartbeatAt) > 90*time.Second {
				agentStatus = "stale"
			}
			if local.LastHeartbeatAt == nil && local.Status == "offline" {
				// Not yet heartbeated (e.g. just provisioned): report honestly but
				// do not break existing bootstrap-only health semantics.
				deps["local_agent"] = "not_heartbeated"
			} else {
				deps["local_agent"] = agentStatus
				if agentStatus == "offline" || agentStatus == "stale" {
					view.Status = "degraded"
				}
			}
		} else {
			deps["local_agent"] = "not_initialized"
		}
	}
	view.Dependencies = deps
	return view, nil
}

func (s *Service) authdStatus() string {
	if s.authdCoord == nil {
		return "not_configured"
	}
	if provider, ok := s.authdCoord.(interface{ Status() string }); ok {
		return provider.Status()
	}
	return "configured"
}

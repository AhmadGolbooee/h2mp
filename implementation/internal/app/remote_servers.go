package app

import (
	"context"
	"sort"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

const (
	DefaultEnrollmentTokenTTL = 15 * time.Minute
	MaxEnrollmentTokenTTL     = 24 * time.Hour
	DefaultAgentOfflineAfter  = 90 * time.Second
)

// ServerView is the tenant-scoped node summary used by the M12 API/UI.
type ServerView struct {
	ServerID           string          `json:"server_id"`
	ID                 string          `json:"id"`
	TenantID           string          `json:"tenant_id"`
	Name               string          `json:"name"`
	Location           string          `json:"location,omitempty"`
	Tags               []string        `json:"tags,omitempty"`
	Kind               string          `json:"kind"`
	Status             string          `json:"status"`
	AgentID            string          `json:"agent_id,omitempty"`
	InstanceIDs        []string        `json:"instance_ids"`
	CoreAgentVersion   string          `json:"core_agent_version,omitempty"`
	DesiredGeneration  int64           `json:"desired_generation"`
	ObservedGeneration int64           `json:"observed_generation"`
	LastSeenAt         *string         `json:"last_seen_at,omitempty"`
	RevokedAt          *string         `json:"revoked_at,omitempty"`
	RevokedReason      *string         `json:"revoked_reason,omitempty"`
	DecommissionedAt   *string         `json:"decommissioned_at,omitempty"`
	CreatedAt          string          `json:"created_at"`
	UpdatedAt          string          `json:"updated_at"`
	Version            int64           `json:"version"`
	Agent              *LocalAgentView `json:"agent,omitempty"`
}

type CreateRemoteServerInput struct {
	Name     string   `json:"name"`
	Location string   `json:"location,omitempty"`
	Tags     []string `json:"tags,omitempty"`
}

type EnrollmentTokenView struct {
	ServerID   string    `json:"server_id"`
	Token      string    `json:"token"`
	ExpiresAt  time.Time `json:"expires_at"`
	TTLSeconds int       `json:"ttl_seconds"`
}

type RevokeServerInput struct {
	Reason string `json:"reason,omitempty"`
}

func (s *Service) effectiveServerStatus(server domain.Server) string {
	status := string(server.Status)
	if server.Kind == domain.ServerKindRemote && status == string(domain.ServerOnline) {
		if server.LastSeenAt == nil || s.now().Sub(*server.LastSeenAt) > DefaultAgentOfflineAfter {
			status = string(domain.ServerOffline)
		}
	}
	return status
}

func formatOptionalTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	v := t.UTC().Format(time.RFC3339Nano)
	return &v
}

func (s *Service) serverView(ctx context.Context, scope domain.TenantScope, server domain.Server, instances []domain.HysteriaInstance) ServerView {
	view := ServerView{
		ServerID: string(server.ID), ID: string(server.ID), TenantID: string(server.TenantID),
		Name: server.Name, Location: server.Location, Tags: append([]string(nil), server.Tags...),
		Kind: string(server.Kind), Status: s.effectiveServerStatus(server),
		CoreAgentVersion: server.CoreAgentVersion, DesiredGeneration: server.DesiredGeneration,
		ObservedGeneration: server.ObservedGeneration, LastSeenAt: formatOptionalTime(server.LastSeenAt),
		RevokedAt: formatOptionalTime(server.RevokedAt), RevokedReason: server.RevokedReason,
		DecommissionedAt: formatOptionalTime(server.DecommissionedAt),
		CreatedAt:        server.CreatedAt.UTC().Format(time.RFC3339Nano), UpdatedAt: server.UpdatedAt.UTC().Format(time.RFC3339Nano),
		Version: server.Version, InstanceIDs: []string{},
	}
	if view.Tags == nil {
		view.Tags = []string{}
	}
	for _, inst := range instances {
		if inst.ServerID == server.ID && inst.Status != domain.InstanceDecommissioned {
			view.InstanceIDs = append(view.InstanceIDs, string(inst.ID))
		}
	}
	sort.Strings(view.InstanceIDs)
	if agent, err := s.store.LocalAgents().GetAgentByServerID(ctx, scope, server.ID); err == nil {
		view.AgentID = string(agent.AgentID)
		av := localAgentView(agent)
		view.Agent = &av
	}
	return view
}

func (s *Service) loadServerViews(ctx context.Context, principal *Principal) (domain.TenantScope, []domain.Server, []domain.HysteriaInstance, error) {
	if err := s.Authorize(ctx, principal, "server:read"); err != nil {
		return domain.TenantScope{}, nil, nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return scope, nil, nil, err
	}
	servers, err := s.store.Servers().List(ctx, scope, 1000)
	if err != nil {
		return scope, nil, nil, err
	}
	instances, err := s.store.Instances().List(ctx, scope, 1000)
	if err != nil {
		return scope, nil, nil, err
	}
	return scope, servers, instances, nil
}

// ListServers lists local and remote nodes for the caller's tenant.
func (s *Service) ListServers(ctx context.Context, principal *Principal) ([]ServerView, error) {
	scope, servers, instances, err := s.loadServerViews(ctx, principal)
	if err != nil {
		return nil, err
	}
	out := make([]ServerView, 0, len(servers))
	for _, srv := range servers {
		out = append(out, s.serverView(ctx, scope, srv, instances))
	}
	return out, nil
}

// GetServer returns one node in the caller's tenant or 404 for cross-tenant ids.
func (s *Service) GetServer(ctx context.Context, principal *Principal, id domain.ID) (ServerView, error) {
	scope, servers, instances, err := s.loadServerViews(ctx, principal)
	if err != nil {
		return ServerView{}, err
	}
	for _, srv := range servers {
		if srv.ID == id {
			return s.serverView(ctx, scope, srv, instances), nil
		}
	}
	return ServerView{}, domain.NotFoundError("server not found")
}

func (s *Service) GetServerHealth(ctx context.Context, principal *Principal, id domain.ID) (LocalServerHealth, error) {
	scope, servers, instances, err := s.loadServerViews(ctx, principal)
	if err != nil {
		return LocalServerHealth{}, err
	}
	for _, srv := range servers {
		if srv.ID != id {
			continue
		}
		view := s.serverView(ctx, scope, srv, instances)
		health := LocalServerHealth{ServerID: view.ServerID, Status: view.Status, Agent: view.Agent}
		for _, inst := range instances {
			if inst.ServerID != srv.ID || inst.Status == domain.InstanceDecommissioned {
				continue
			}
			health.InstanceCount++
			if inst.Status == domain.InstanceRunning || inst.Status == domain.InstanceDegraded {
				health.RunningCount++
			}
		}
		return health, nil
	}
	return LocalServerHealth{}, domain.NotFoundError("server not found")
}

func (s *Service) GetServerAgent(ctx context.Context, principal *Principal, id domain.ID) (LocalAgentView, error) {
	if err := s.Authorize(ctx, principal, "server:read"); err != nil {
		return LocalAgentView{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return LocalAgentView{}, err
	}
	if _, err := s.store.Servers().Get(ctx, scope, id); err != nil {
		return LocalAgentView{}, err
	}
	agent, err := s.store.LocalAgents().GetAgentByServerID(ctx, scope, id)
	if err != nil {
		return LocalAgentView{}, domain.NotFoundError("server agent not enrolled")
	}
	return localAgentView(agent), nil
}

// CreateRemoteServer creates a pending remote node record; it cannot be used
// until an Agent completes one-time enrollment.
func (s *Service) CreateRemoteServer(ctx context.Context, principal *Principal, input CreateRemoteServerInput) (ServerView, error) {
	if err := s.Authorize(ctx, principal, "server:write"); err != nil {
		return ServerView{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return ServerView{}, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 128 || strings.ContainsAny(name, "\x00\r\n") {
		return ServerView{}, domain.ValidationError("name", "must be non-empty up to 128 characters")
	}
	if existing, err := s.store.Servers().GetByName(ctx, scope, name); err == nil && existing.ID != "" {
		return ServerView{}, domain.ConflictError("server name already exists")
	} else if err != nil && !domain.IsCode(err, domain.ProblemNotFound) {
		return ServerView{}, err
	}
	id, err := s.nextID()
	if err != nil {
		return ServerView{}, err
	}
	now := s.now()
	tags := input.Tags
	if tags == nil {
		tags = []string{}
	}
	srv := domain.Server{
		ID: id, TenantID: scope.TenantID, Name: name, Location: strings.TrimSpace(input.Location),
		Tags: tags, Kind: domain.ServerKindRemote, Status: domain.ServerPending,
		Labels: "{}", CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	if err := s.store.Servers().Create(ctx, scope, srv); err != nil {
		return ServerView{}, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "server.created", ResourceType: "server", ResourceID: stringPtr(string(id)),
		Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"kind": "remote", "name": name}),
	})
	return s.serverView(ctx, scope, srv, nil), nil
}

// CreateEnrollmentToken creates a CSPRNG single-use enrollment credential,
// stores only its keyed hash and returns the plaintext once.
func (s *Service) CreateEnrollmentToken(ctx context.Context, principal *Principal, serverID domain.ID, ttl time.Duration) (EnrollmentTokenView, error) {
	var out EnrollmentTokenView
	if err := s.Authorize(ctx, principal, "enrollment:create"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	server, err := s.store.Servers().Get(ctx, scope, serverID)
	if err != nil {
		return out, err
	}
	if server.Kind != domain.ServerKindRemote {
		return out, domain.ValidationError("server_id", "enrollment tokens are only valid for remote servers")
	}
	if server.Status == domain.ServerRevoked || server.RevokedAt != nil || server.DecommissionedAt != nil {
		return out, domain.ConflictError("server is revoked or decommissioned")
	}
	if _, agentErr := s.store.LocalAgents().GetAgentByServerID(ctx, scope, serverID); agentErr == nil {
		return out, domain.ConflictError("server already has an enrolled agent")
	} else if !domain.IsCode(agentErr, domain.ProblemNotFound) {
		return out, agentErr
	}
	if ttl <= 0 {
		ttl = DefaultEnrollmentTokenTTL
	}
	if ttl < time.Minute || ttl > MaxEnrollmentTokenTTL {
		return out, domain.ValidationError("ttl_seconds", "must be between 60 and 86400")
	}
	token, err := crypto.GenerateToken(32)
	if err != nil {
		return out, domain.NewError(domain.ProblemInternalError, "enrollment token generation failed")
	}
	id, err := s.nextID()
	if err != nil {
		return out, err
	}
	now := s.now()
	expires := now.Add(ttl)
	hash := s.hashToken(token)
	issuedBy := "administrator"
	if principal.AdministratorID != nil {
		issuedBy = string(*principal.AdministratorID)
	}
	cred := domain.ServerCredential{
		ID: id, TenantID: scope.TenantID, ServerID: serverID, Kind: domain.ServerCredentialEnrollment,
		TokenHash: &hash, ExpiresAt: &expires, IssuedBy: &issuedBy, CreatedAt: now,
	}
	if err := s.store.AgentCredentials().CreateEnrollmentToken(ctx, scope, cred); err != nil {
		return out, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "server.enrollment_token_created", ResourceType: "server", ResourceID: stringPtr(string(serverID)),
		Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"ttl_seconds": int(ttl / time.Second), "expires_at": expires.UTC().Format(time.RFC3339)}),
	})
	out = EnrollmentTokenView{ServerID: string(serverID), Token: token, ExpiresAt: expires, TTLSeconds: int(ttl / time.Second)}
	return out, nil
}

func validateRevokeReason(raw string) (string, error) {
	reason := strings.TrimSpace(strings.ToLower(raw))
	if reason == "" {
		reason = "admin_revoked"
	}
	if len(reason) > 64 {
		return "", domain.ValidationError("reason", "too long")
	}
	for _, ch := range reason {
		if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-') {
			return "", domain.ValidationError("reason", "invalid reason token")
		}
	}
	return reason, nil
}

// RevokeServerAgent revokes all Agent credentials immediately while preserving
// the node, instances, audit and accounting history.
func (s *Service) RevokeServerAgent(ctx context.Context, principal *Principal, serverID domain.ID, reason string) (ServerView, error) {
	if err := s.Authorize(ctx, principal, "server:write"); err != nil {
		return ServerView{}, err
	}
	reason, err := validateRevokeReason(reason)
	if err != nil {
		return ServerView{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return ServerView{}, err
	}
	server, err := s.store.Servers().Get(ctx, scope, serverID)
	if err != nil {
		return ServerView{}, err
	}
	if server.Kind != domain.ServerKindRemote {
		return ServerView{}, domain.ConflictError("local server credentials are managed by the local host")
	}
	now := s.now()
	var updated domain.Server
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		current, getErr := tx.Servers().Get(ctx, scope, serverID)
		if getErr != nil {
			return getErr
		}
		if _, revokeErr := tx.AgentCredentials().RevokeAllForServer(ctx, scope, serverID, now, reason); revokeErr != nil {
			return revokeErr
		}
		current.Status = domain.ServerRevoked
		current.RevokedAt = &now
		current.RevokedReason = &reason
		current.UpdatedAt = now
		if err := tx.Servers().Update(ctx, scope, current); err != nil {
			return err
		}
		current.Version++
		updated = current
		_, auditErr := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "server.agent_revoked", ResourceType: "server", ResourceID: stringPtr(string(serverID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"reason": reason}),
		})
		return auditErr
	})
	if err != nil {
		return ServerView{}, err
	}
	return s.serverView(ctx, scope, updated, nil), nil
}

// DecommissionServer revokes credentials and marks the node decommissioned
// without deleting historical audit, usage or operation records.
func (s *Service) DecommissionServer(ctx context.Context, principal *Principal, serverID domain.ID, reason string) (ServerView, error) {
	if err := s.Authorize(ctx, principal, "server:delete"); err != nil {
		return ServerView{}, err
	}
	reason, err := validateRevokeReason(reason)
	if err != nil {
		return ServerView{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return ServerView{}, err
	}
	server, err := s.store.Servers().Get(ctx, scope, serverID)
	if err != nil {
		return ServerView{}, err
	}
	if server.Kind != domain.ServerKindRemote {
		return ServerView{}, domain.ConflictError("local server cannot be decommissioned")
	}
	now := s.now()
	var updated domain.Server
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		current, getErr := tx.Servers().Get(ctx, scope, serverID)
		if getErr != nil {
			return getErr
		}
		if _, revokeErr := tx.AgentCredentials().RevokeAllForServer(ctx, scope, serverID, now, reason); revokeErr != nil {
			return revokeErr
		}
		current.Status = domain.ServerRevoked
		current.RevokedAt = &now
		current.RevokedReason = &reason
		current.DecommissionedAt = &now
		current.UpdatedAt = now
		if err := tx.Servers().Update(ctx, scope, current); err != nil {
			return err
		}
		current.Version++
		updated = current
		_, auditErr := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "server.decommissioned", ResourceType: "server", ResourceID: stringPtr(string(serverID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"reason": reason}),
		})
		return auditErr
	})
	if err != nil {
		return ServerView{}, err
	}
	return s.serverView(ctx, scope, updated, nil), nil
}

// ListServerOperations returns operation history scoped to one node.
func (s *Service) ListServerOperations(ctx context.Context, principal *Principal, serverID domain.ID, limit int) ([]domain.OperationTask, error) {
	if err := s.Authorize(ctx, principal, "server:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.Servers().Get(ctx, scope, serverID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	return s.store.Tasks().Query(ctx, scope, store.OperationTaskFilter{ServerID: &serverID, Limit: limit})
}

// HashEnrollmentToken exposes the same keyed token hash used by admin token
// issuance to the remote enrollment gateway. It never returns token material.
func (s *Service) HashEnrollmentToken(token string) string { return s.hashToken(token) }

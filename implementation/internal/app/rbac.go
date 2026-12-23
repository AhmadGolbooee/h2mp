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

// Principal is an authenticated caller (administrator session or API key).
type Principal struct {
	TenantID           domain.ID
	ActorType          domain.AuditActorType
	AdministratorID    *domain.ID
	APIKeyID           *domain.ID
	SessionID          *domain.ID
	StepUpExpiresAt    *time.Time
	Username           string
	DisplayName        string
	MustChangePassword bool
	Permissions        map[string]struct{}
}

// HasPermission reports whether the resolved principal holds a permission.
func (p *Principal) HasPermission(permission string) bool {
	if p == nil {
		return false
	}
	_, ok := p.Permissions[permission]
	return ok
}

// ActorID returns the string actor id for audit records.
func (p *Principal) ActorID() *string {
	if p == nil {
		return nil
	}
	if p.APIKeyID != nil {
		v := string(*p.APIKeyID)
		return &v
	}
	if p.AdministratorID != nil {
		v := string(*p.AdministratorID)
		return &v
	}
	return nil
}

// IsSession reports whether the principal came from an interactive session.
func (p *Principal) IsSession() bool {
	return p != nil && p.SessionID != nil && p.AdministratorID != nil
}

// HasValidStepUp reports whether the session currently holds an unexpired
// step-up re-authentication grant.
func (p *Principal) HasValidStepUp(now time.Time) bool {
	return p != nil && p.IsSession() && p.StepUpExpiresAt != nil && now.UTC().Before(*p.StepUpExpiresAt)
}

type permissionDef struct {
	Code        string
	Description string
	Category    string
}

var permissionDefs = []permissionDef{
	{"admin:list", "List administrators", "admin"},
	{"admin:write", "Create/update/disable administrators and reset passwords", "admin"},
	{"role:read", "Read roles and permission catalogue", "role"},
	{"role:write", "Create/update/delete custom roles", "role"},
	{"apikey:write", "Manage own API keys", "apikey"},
	{"apikey:admin", "Manage all tenant API keys", "apikey"},
	{"audit:read", "Query audit events", "audit"},
	{"settings:write", "Change installation/security settings", "settings"},
	{"migration:run", "Run database migrations", "settings"},
	{"server:read", "Read servers", "server"},
	{"server:write", "Create/update servers", "server"},
	{"server:delete", "Delete/decommission servers", "server"},
	{"enrollment:create", "Create enrollment tokens", "server"},
	{"instance:read", "Read instances/config history", "instance"},
	{"instance:config:write", "Edit instance configuration", "instance"},
	{"instance:operate", "Start/stop/restart instances", "instance"},
	{"instance:delete", "Delete instances", "instance"},
	{"session:read", "View online sessions", "session"},
	{"session:kick", "Disconnect sessions", "session"},
	{"user:read", "Read client users", "user"},
	{"user:write", "Create/update client users", "user"},
	{"user:delete", "Delete client users", "user"},
	{"quota:write", "Manage quotas", "user"},
	{"profile:read", "Read access profiles", "profile"},
	{"profile:write", "Manage access profiles", "profile"},
	{"policy:read", "Read authentication policies", "policy"},
	{"policy:write", "Manage authentication policies", "policy"},
	{"subscription:read", "Read subscriptions", "subscription"},
	{"subscription:write", "Manage subscriptions", "subscription"},
	{"usage:read", "Read usage", "usage"},
	{"certificate:read", "Read certificates", "certificate"},
	{"certificate:write", "Manage certificates", "certificate"},
	{"domain:write", "Manage domains", "certificate"},
	{"dnsprovider:write", "Manage DNS providers", "certificate"},
	{"firewall:read", "Read firewall rules", "firewall"},
	{"firewall:write", "Manage firewall rules", "firewall"},
	{"backup:read", "Read backups", "backup"},
	{"backup:create", "Create backups", "backup"},
	{"backup:restore", "Restore backups", "backup"},
	{"backup:delete", "Delete backups", "backup"},
	{"monitoring:read", "Read monitoring", "monitoring"},
	{"alert:write", "Acknowledge/silence alerts", "monitoring"},
	{"diagnostics:read", "Read diagnostics", "monitoring"},
	{"job:read", "Read scheduled jobs", "job"},
	{"job:write", "Manage scheduled jobs", "job"},
	{"update:read", "Read updates", "update"},
	{"update:apply", "Apply updates", "update"},
	{"operations:read", "Read operations", "operations"},
	{"operations:write", "Create/cancel/retry operations", "operations"},
}

var builtinRoleOrder = []string{"Owner", "Admin", "Operator", "Viewer", "Auditor"}

var builtinRolePermissions = map[string][]string{
	"Owner": nil, // all permissions filled at seed time
	"Admin": {
		"admin:list", "role:read", "apikey:write", "server:read", "server:write", "server:delete",
		"enrollment:create", "instance:read", "instance:config:write", "instance:operate", "instance:delete",
		"session:read", "session:kick", "user:read", "user:write", "user:delete", "quota:write",
		"profile:read", "profile:write", "policy:read", "policy:write", "subscription:read", "subscription:write",
		"usage:read", "certificate:read", "certificate:write", "domain:write", "dnsprovider:write",
		"firewall:read", "firewall:write", "backup:read", "backup:create", "backup:delete",
		"monitoring:read", "alert:write", "diagnostics:read", "job:read", "job:write", "update:read",
		"update:apply", "operations:read", "operations:write",
	},
	"Operator": {
		"server:read", "instance:read", "instance:config:write", "instance:operate", "session:read",
		"session:kick", "user:read", "user:write", "quota:write", "profile:read", "policy:read",
		"subscription:read", "subscription:write", "usage:read", "certificate:read", "firewall:read",
		"backup:read", "backup:create", "monitoring:read", "alert:write", "diagnostics:read",
		"operations:read", "operations:write", "job:read",
	},
	"Viewer": {
		"server:read", "instance:read", "session:read", "user:read", "profile:read", "policy:read",
		"subscription:read", "usage:read", "certificate:read", "firewall:read", "backup:read",
		"monitoring:read", "operations:read",
	},
	"Auditor": {
		"audit:read", "operations:read", "instance:read", "server:read", "monitoring:read", "certificate:read",
		"backup:read",
	},
}

// AllPermissionCodes returns the static permission catalogue codes.
func AllPermissionCodes() []string {
	out := make([]string, 0, len(permissionDefs))
	for _, d := range permissionDefs {
		out = append(out, d.Code)
	}
	sort.Strings(out)
	return out
}

// IsKnownPermission reports whether code is in the static catalogue.
func IsKnownPermission(code string) bool {
	for _, d := range permissionDefs {
		if d.Code == code {
			return true
		}
	}
	return false
}

func rolePermissions(roleName string) []string {
	if roleName == "Owner" {
		return AllPermissionCodes()
	}
	codes := append([]string(nil), builtinRolePermissions[roleName]...)
	sort.Strings(codes)
	return codes
}

// EnsurePermissions creates missing static permission rows.
func (s *Service) ensurePermissionsTx(ctx context.Context, tx store.Store) (map[string]domain.Permission, error) {
	existing, err := tx.Roles().ListPermissions(ctx)
	if err != nil {
		return nil, err
	}
	byCode := make(map[string]domain.Permission, len(existing))
	for _, p := range existing {
		byCode[p.Code] = p
	}
	for _, def := range permissionDefs {
		if _, ok := byCode[def.Code]; ok {
			continue
		}
		id, err := txIDs(tx, s)
		if err != nil {
			return nil, err
		}
		permission := domain.Permission{ID: id, Code: def.Code, Description: def.Description, Category: def.Category}
		if err := tx.Roles().CreatePermission(ctx, permission); err != nil {
			return nil, err
		}
		byCode[def.Code] = permission
	}
	return byCode, nil
}

// txIDs uses the service ID generator (transaction-independent) for seeding IDs.
func txIDs(_ store.Store, s *Service) (domain.ID, error) { return s.nextID() }

func (s *Service) seedTenantRolesTx(ctx context.Context, tx store.Store, scope domain.TenantScope, perms map[string]domain.Permission) error {
	existingRoles, err := tx.Roles().ListRoles(ctx, &scope)
	if err != nil {
		return err
	}
	byName := make(map[string]domain.Role, len(existingRoles))
	for _, role := range existingRoles {
		byName[role.Name] = role
	}
	now := s.now()
	for _, name := range builtinRoleOrder {
		role, ok := byName[name]
		if !ok {
			id, err := s.nextID()
			if err != nil {
				return err
			}
			tenantID := scope.TenantID
			role = domain.Role{ID: id, TenantID: &tenantID, Name: name, Description: "Built-in " + name + " role", IsBuiltin: true}
			if err := tx.Roles().CreateRole(ctx, role); err != nil {
				return err
			}
			byName[name] = role
		}
		existingCodes, err := tx.Roles().ListRolePermissionCodes(ctx, role.ID)
		if err != nil {
			return err
		}
		have := make(map[string]bool, len(existingCodes))
		for _, code := range existingCodes {
			have[code] = true
		}
		for _, code := range rolePermissions(name) {
			permission, ok := perms[code]
			if !ok {
				continue
			}
			if have[code] {
				continue
			}
			if err := tx.Roles().GrantPermission(ctx, role.ID, permission.ID, now); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) loadAdminPermissions(ctx context.Context, st store.Store, scope domain.TenantScope, adminID domain.ID) (map[string]struct{}, error) {
	codes, err := st.Roles().ListAdministratorPermissions(ctx, scope, adminID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]struct{}, len(codes))
	for _, code := range codes {
		out[code] = struct{}{}
	}
	return out, nil
}

func (s *Service) loadAdminPermissionsForPrincipal(ctx context.Context, principal *Principal) (map[string]struct{}, error) {
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	return s.loadAdminPermissions(ctx, s.store, scope, *principal.AdministratorID)
}

// AuthenticateSession resolves an opaque session token into a Principal.
func (s *Service) AuthenticateSession(ctx context.Context, rawToken string) (*Principal, error) {
	if strings.TrimSpace(rawToken) == "" {
		return nil, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	hash := s.hashToken(rawToken)
	session, err := s.store.Sessions().GetByTokenHash(ctx, hash)
	if err != nil {
		return nil, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	now := s.now()
	if session.RevokedAt != nil || !now.Before(session.ExpiresAt) || !now.Before(session.IdleExpiresAt) {
		return nil, domain.NewError(domain.ProblemUnauthenticated, "session expired or revoked")
	}
	scope, err := domain.NewTenantScope(session.TenantID)
	if err != nil {
		return nil, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	admin, err := s.store.Administrators().Get(ctx, scope, session.AdministratorID)
	if err != nil || admin.Status != domain.AdministratorActive || admin.DeletedAt != nil {
		return nil, domain.NewError(domain.ProblemUnauthenticated, "account unavailable")
	}
	perms, err := s.loadAdminPermissions(ctx, s.store, scope, admin.ID)
	if err != nil {
		return nil, err
	}
	newIdle := now.Add(s.cfg.SessionIdleTimeout)
	if newIdle.After(session.ExpiresAt) {
		newIdle = session.ExpiresAt
	}
	if err := s.store.Sessions().UpdateLastUsed(ctx, scope, session.ID, now, newIdle); err != nil {
		return nil, err
	}
	adminID := admin.ID
	sessionID := session.ID
	return &Principal{
		TenantID: admin.TenantID, ActorType: domain.ActorAdmin, AdministratorID: &adminID,
		SessionID: &sessionID, StepUpExpiresAt: session.StepUpExpiresAt, Username: admin.Username, DisplayName: admin.DisplayName,
		MustChangePassword: admin.MustChangePassword, Permissions: perms,
	}, nil
}

// AuthenticateAPIKey resolves a Bearer h2mp_<prefix>_<secret> key into a Principal.
func (s *Service) AuthenticateAPIKey(ctx context.Context, fullKey string, ipHash *string) (*Principal, error) {
	prefix, secret, err := crypto.ParseAPIKey(fullKey)
	if err != nil {
		return nil, domain.NewError(domain.ProblemUnauthenticated, "invalid API key")
	}
	key, err := s.store.APIKeys().GetByPrefix(ctx, prefix)
	if err != nil || !s.verifyTokenHash(secret, key.KeyHash) {
		return nil, domain.NewError(domain.ProblemUnauthenticated, "invalid API key")
	}
	now := s.now()
	if key.RevokedAt != nil || (key.ExpiresAt != nil && !now.Before(*key.ExpiresAt)) {
		return nil, domain.NewError(domain.ProblemUnauthenticated, "API key expired or revoked")
	}
	scope, err := domain.NewTenantScope(key.TenantID)
	if err != nil {
		return nil, domain.NewError(domain.ProblemUnauthenticated, "invalid API key")
	}
	owner, err := s.store.Administrators().Get(ctx, scope, key.AdministratorID)
	if err != nil || owner.Status != domain.AdministratorActive || owner.DeletedAt != nil || owner.MustChangePassword {
		return nil, domain.NewError(domain.ProblemUnauthenticated, "API key owner unavailable")
	}
	ownerPerms, err := s.loadAdminPermissions(ctx, s.store, scope, owner.ID)
	if err != nil {
		return nil, err
	}
	perms := make(map[string]struct{})
	for _, scopeCode := range key.Scopes {
		if _, ok := ownerPerms[scopeCode]; ok {
			perms[scopeCode] = struct{}{}
		}
	}
	var storedIPHash *string
	if ipHash != nil && strings.TrimSpace(*ipHash) != "" {
		hashed := s.hashSecret(strings.TrimSpace(*ipHash))
		storedIPHash = &hashed
	}
	if err := s.store.APIKeys().MarkUsed(ctx, scope, key.ID, now, storedIPHash); err != nil {
		return nil, err
	}
	adminID := owner.ID
	keyID := key.ID
	return &Principal{
		TenantID: key.TenantID, ActorType: domain.ActorAPIKey, AdministratorID: &adminID,
		APIKeyID: &keyID, Username: owner.Username, DisplayName: owner.DisplayName, Permissions: perms,
	}, nil
}

// Authorize enforces service-layer permission checks with deny-by-default and
// current-state reload (disabled admins / revoked API keys fail immediately).
func (s *Service) Authorize(ctx context.Context, principal *Principal, permission string) error {
	if principal == nil {
		return domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	if !IsKnownPermission(permission) {
		return domain.NewError(domain.ProblemForbidden, "permission denied")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	switch principal.ActorType {
	case domain.ActorAdmin:
		if principal.AdministratorID == nil {
			return domain.NewError(domain.ProblemUnauthenticated, "authentication required")
		}
		admin, err := s.store.Administrators().Get(ctx, scope, *principal.AdministratorID)
		if err != nil || admin.Status != domain.AdministratorActive || admin.DeletedAt != nil {
			return domain.NewError(domain.ProblemUnauthenticated, "account unavailable")
		}
		perms, err := s.loadAdminPermissions(ctx, s.store, scope, admin.ID)
		if err != nil {
			return err
		}
		if _, ok := perms[permission]; !ok {
			return domain.NewError(domain.ProblemForbidden, "permission denied")
		}
		return nil
	case domain.ActorAPIKey:
		if principal.APIKeyID == nil || principal.AdministratorID == nil {
			return domain.NewError(domain.ProblemUnauthenticated, "authentication required")
		}
		key, err := s.store.APIKeys().Get(ctx, scope, *principal.APIKeyID)
		now := s.now()
		if err != nil || key.RevokedAt != nil || (key.ExpiresAt != nil && !now.Before(*key.ExpiresAt)) {
			return domain.NewError(domain.ProblemUnauthenticated, "API key expired or revoked")
		}
		owner, err := s.store.Administrators().Get(ctx, scope, key.AdministratorID)
		if err != nil || owner.Status != domain.AdministratorActive || owner.DeletedAt != nil || owner.MustChangePassword {
			return domain.NewError(domain.ProblemUnauthenticated, "API key owner unavailable")
		}
		scopeAllowed := false
		for _, code := range key.Scopes {
			if code == permission {
				scopeAllowed = true
				break
			}
		}
		if !scopeAllowed {
			return domain.NewError(domain.ProblemForbidden, "permission denied")
		}
		ownerPerms, err := s.loadAdminPermissions(ctx, s.store, scope, owner.ID)
		if err != nil {
			return err
		}
		if _, ok := ownerPerms[permission]; !ok {
			return domain.NewError(domain.ProblemForbidden, "permission denied")
		}
		return nil
	default:
		return domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
}

// EffectivePermissions returns the current effective permission set for principal.
func (s *Service) EffectivePermissions(ctx context.Context, principal *Principal) (map[string]struct{}, error) {
	if principal == nil {
		return nil, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	adminID := principal.AdministratorID
	if adminID == nil {
		return nil, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	ownerPerms, err := s.loadAdminPermissions(ctx, s.store, scope, *adminID)
	if err != nil {
		return nil, err
	}
	if principal.ActorType == domain.ActorAPIKey && principal.APIKeyID != nil {
		key, err := s.store.APIKeys().Get(ctx, scope, *principal.APIKeyID)
		if err != nil {
			return nil, err
		}
		out := make(map[string]struct{})
		for _, code := range key.Scopes {
			if _, ok := ownerPerms[code]; ok {
				out[code] = struct{}{}
			}
		}
		return out, nil
	}
	return ownerPerms, nil
}

// SeedTenantRBAC is used by bootstrap/tests to ensure permissions and built-in roles exist.
func (s *Service) SeedTenantRBAC(ctx context.Context, scope domain.TenantScope) error {
	return s.store.WithTx(ctx, func(tx store.Store) error {
		perms, err := s.ensurePermissionsTx(ctx, tx)
		if err != nil {
			return err
		}
		return s.seedTenantRolesTx(ctx, tx, scope, perms)
	})
}

// OwnerRole returns the tenant's built-in Owner role.
func (s *Service) OwnerRole(ctx context.Context, scope domain.TenantScope) (domain.Role, error) {
	roles, err := s.store.Roles().ListRoles(ctx, &scope)
	if err != nil {
		return domain.Role{}, err
	}
	for _, role := range roles {
		if role.Name == "Owner" {
			return role, nil
		}
	}
	return domain.Role{}, domain.NotFoundError("owner role not found")
}

// Ensure last-owner protection: count active Owner role holders.
func (s *Service) ensureNotLastOwner(ctx context.Context, tx store.Store, scope domain.TenantScope, targetAdminID domain.ID) error {
	return s.ensureOwnerRetained(ctx, tx, scope, targetAdminID, nil)
}

// ensureOwnerRetained blocks removing the Owner role from the last active Owner.
// newRoleIDs == nil means the administrator is being disabled/deleted/removed.
func (s *Service) ensureOwnerRetained(ctx context.Context, tx store.Store, scope domain.TenantScope, targetAdminID domain.ID, newRoleIDs []domain.ID) error {
	if err := tx.Roles().LockTenantRoles(ctx, scope); err != nil {
		return err
	}
	roles, err := tx.Roles().ListRoles(ctx, &scope)
	if err != nil {
		return err
	}
	var ownerRole *domain.Role
	for i := range roles {
		if roles[i].Name == "Owner" {
			ownerRole = &roles[i]
			break
		}
	}
	if ownerRole == nil {
		return nil
	}
	current, err := tx.Roles().ListAdministratorRoleIDs(ctx, scope, targetAdminID)
	if err != nil {
		return err
	}
	hasOwner := false
	for _, id := range current {
		if id == ownerRole.ID {
			hasOwner = true
			break
		}
	}
	if !hasOwner {
		return nil
	}
	if newRoleIDs != nil {
		retains := false
		for _, id := range newRoleIDs {
			if id == ownerRole.ID {
				retains = true
				break
			}
		}
		if retains {
			return nil
		}
	}
	count, err := tx.Roles().CountRoleHolders(ctx, scope, ownerRole.ID)
	if err != nil {
		return err
	}
	if count <= 1 {
		return domain.ConflictError("cannot disable or remove the last Owner")
	}
	return nil
}

package app

import (
	"context"
	"strings"

	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// AdminDetail is an administrator with tenant role IDs.
type AdminDetail struct {
	Administrator domain.Administrator `json:"administrator"`
	Roles         []domain.Role        `json:"roles"`
}

// CreateAdminInput describes a new administrator account.
type CreateAdminInput struct {
	Username    string
	DisplayName string
	Email       string
	RoleIDs     []domain.ID
}

// UpdateAdminInput describes mutable administrator profile fields.
type UpdateAdminInput struct {
	DisplayName     *string
	Email           *string
	Locale          *string
	RoleIDs         *[]domain.ID
	ExpectedVersion *domain.Version
}

// ListAdminsWithRoles lists administrators with their bound role IDs.
func (s *Service) ListAdminsWithRoles(ctx context.Context, principal *Principal) ([]AdminDetail, error) {
	admins, err := s.ListAdmins(ctx, principal)
	if err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	out := make([]AdminDetail, 0, len(admins))
	for _, admin := range admins {
		roles, err := s.adminRoles(ctx, s.store, scope, admin.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, AdminDetail{Administrator: admin, Roles: roles})
	}
	return out, nil
}

// GetAdminWithRoles returns one administrator with bound roles.
func (s *Service) GetAdminWithRoles(ctx context.Context, principal *Principal, id domain.ID) (AdminDetail, error) {
	var zero AdminDetail
	admin, err := s.GetAdmin(ctx, principal, id)
	if err != nil {
		return zero, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return zero, err
	}
	roles, err := s.adminRoles(ctx, s.store, scope, admin.ID)
	if err != nil {
		return zero, err
	}
	return AdminDetail{Administrator: admin, Roles: roles}, nil
}

func (s *Service) adminRoles(ctx context.Context, st store.Store, scope domain.TenantScope, adminID domain.ID) ([]domain.Role, error) {
	roleIDs, err := st.Roles().ListAdministratorRoleIDs(ctx, scope, adminID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Role, 0, len(roleIDs))
	for _, roleID := range roleIDs {
		role, err := s.tenantRoleByID(ctx, st, scope, roleID)
		if err != nil {
			if domain.IsCode(err, domain.ProblemNotFound) {
				continue
			}
			return nil, err
		}
		out = append(out, role)
	}
	return out, nil
}

// ListAdmins lists tenant administrators (requires admin:list).
func (s *Service) ListAdmins(ctx context.Context, principal *Principal) ([]domain.Administrator, error) {
	if err := s.Authorize(ctx, principal, "admin:list"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	return s.store.Administrators().List(ctx, scope)
}

// GetAdmin returns one administrator in the caller tenant (cross-tenant is not found).
func (s *Service) GetAdmin(ctx context.Context, principal *Principal, id domain.ID) (domain.Administrator, error) {
	if err := s.Authorize(ctx, principal, "admin:list"); err != nil {
		return domain.Administrator{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.Administrator{}, err
	}
	return s.store.Administrators().Get(ctx, scope, id)
}

func (s *Service) tenantRoleByID(ctx context.Context, st store.Store, scope domain.TenantScope, roleID domain.ID) (domain.Role, error) {
	role, err := st.Roles().GetRole(ctx, roleID)
	if err != nil {
		return domain.Role{}, err
	}
	if role.TenantID == nil || *role.TenantID != scope.TenantID {
		return domain.Role{}, domain.NotFoundError("role not found")
	}
	return role, nil
}

func (s *Service) defaultViewerRole(ctx context.Context, st store.Store, scope domain.TenantScope) (domain.Role, error) {
	roles, err := st.Roles().ListRoles(ctx, &scope)
	if err != nil {
		return domain.Role{}, err
	}
	for _, role := range roles {
		if role.Name == "Viewer" {
			return role, nil
		}
	}
	return domain.Role{}, domain.NotFoundError("viewer role not found")
}

// CreateAdmin creates an administrator with a random one-time password and role bindings.
func (s *Service) CreateAdmin(ctx context.Context, principal *Principal, input CreateAdminInput) (domain.Administrator, string, error) {
	var zero domain.Administrator
	if err := s.Authorize(ctx, principal, "admin:write"); err != nil {
		return zero, "", err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return zero, "", err
	}
	callerPerms, err := s.EffectivePermissions(ctx, principal)
	if err != nil {
		return zero, "", err
	}
	username := strings.TrimSpace(input.Username)
	if err := domain.ValidateUsername("username", username); err != nil {
		return zero, "", err
	}
	display := strings.TrimSpace(input.DisplayName)
	if display == "" {
		display = username
	}
	if len(display) > 200 {
		return zero, "", domain.ValidationError("display_name", "must be at most 200 characters")
	}
	var email *string
	if strings.TrimSpace(input.Email) != "" {
		v := strings.TrimSpace(input.Email)
		email = &v
	}
	password, err := crypto.GenerateToken(24)
	if err != nil {
		return zero, "", err
	}
	hash, err := crypto.HashPassword(password, s.cfg.PasswordParams)
	if err != nil {
		return zero, "", err
	}
	now := s.now()
	expires := now.Add(s.cfg.BootstrapTTL)
	id, err := s.nextID()
	if err != nil {
		return zero, "", err
	}
	admin := domain.Administrator{
		ID: id, TenantID: principal.TenantID, Username: username, Email: email, DisplayName: display,
		PasswordHash: hash, Status: domain.AdministratorActive, Locale: "en",
		MustChangePassword: true, BootstrapExpiresAt: &expires,
		CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	if err := admin.Validate(); err != nil {
		return zero, "", err
	}
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		roleIDs := input.RoleIDs
		if len(roleIDs) == 0 {
			viewer, err := s.defaultViewerRole(ctx, tx, scope)
			if err != nil {
				return err
			}
			roleIDs = []domain.ID{viewer.ID}
		}
		roles := make([]domain.Role, 0, len(roleIDs))
		for _, roleID := range roleIDs {
			role, err := s.tenantRoleByID(ctx, tx, scope, roleID)
			if err != nil {
				return err
			}
			codes, err := tx.Roles().ListRolePermissionCodes(ctx, role.ID)
			if err != nil {
				return err
			}
			if err := ensureDelegablePermissions(codes, callerPerms); err != nil {
				return err
			}
			roles = append(roles, role)
		}
		if err := tx.Administrators().Create(ctx, scope, admin); err != nil {
			return err
		}
		for _, role := range roles {
			bindingID, err := s.nextID()
			if err != nil {
				return err
			}
			binding := domain.RoleBinding{ID: bindingID, TenantID: principal.TenantID, AdministratorID: admin.ID, RoleID: role.ID, CreatedAt: now}
			if err := tx.Roles().AssignRole(ctx, scope, binding); err != nil {
				return err
			}
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "admin.create", ResourceType: "administrator", ResourceID: stringPtr(string(admin.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"roles": len(roles)}),
		})
		return err
	})
	if err != nil {
		return zero, "", err
	}
	return admin, password, nil
}

func sameRoleSet(a, b []domain.ID) bool {
	setA := make(map[domain.ID]bool, len(a))
	for _, id := range a {
		setA[id] = true
	}
	setB := make(map[domain.ID]bool, len(b))
	for _, id := range b {
		setB[id] = true
	}
	if len(setA) != len(setB) {
		return false
	}
	for id := range setA {
		if !setB[id] {
			return false
		}
	}
	return true
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// UpdateAdmin updates profile fields with optimistic version check.
func (s *Service) UpdateAdmin(ctx context.Context, principal *Principal, id domain.ID, input UpdateAdminInput) (domain.Administrator, error) {
	if err := s.Authorize(ctx, principal, "admin:write"); err != nil {
		return domain.Administrator{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.Administrator{}, err
	}
	var callerPerms map[string]struct{}
	if input.RoleIDs != nil {
		callerPerms, err = s.EffectivePermissions(ctx, principal)
		if err != nil {
			return domain.Administrator{}, err
		}
	}
	admin, err := s.store.Administrators().Get(ctx, scope, id)
	if err != nil {
		return domain.Administrator{}, err
	}
	if input.ExpectedVersion != nil && admin.Version != *input.ExpectedVersion {
		return domain.Administrator{}, domain.NewError(domain.ProblemPreconditionFailed, "administrator version conflict")
	}
	if input.DisplayName != nil {
		display := strings.TrimSpace(*input.DisplayName)
		if display == "" || len(display) > 200 {
			return domain.Administrator{}, domain.ValidationError("display_name", "must be non-empty up to 200 characters")
		}
		admin.DisplayName = display
	}
	if input.Email != nil {
		email := strings.TrimSpace(*input.Email)
		if email == "" {
			admin.Email = nil
		} else {
			admin.Email = &email
		}
	}
	if input.Locale != nil {
		locale := strings.TrimSpace(*input.Locale)
		if locale == "" || len(locale) > 16 {
			return domain.Administrator{}, domain.ValidationError("locale", "invalid locale")
		}
		admin.Locale = locale
	}
	now := s.now()
	admin.UpdatedAt = now
	admin.Version++
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if input.RoleIDs != nil {
			for _, roleID := range *input.RoleIDs {
				if err := s.ensureDelegableRole(ctx, tx, scope, roleID, callerPerms); err != nil {
					return err
				}
			}
			if err := s.ensureOwnerRetained(ctx, tx, scope, admin.ID, *input.RoleIDs); err != nil {
				return err
			}
		}
		if err := tx.Administrators().Update(ctx, scope, admin); err != nil {
			return err
		}
		if input.RoleIDs != nil {
			currentIDs, err := tx.Roles().ListAdministratorRoleIDs(ctx, scope, admin.ID)
			if err != nil {
				return err
			}
			roleSetChanged := !sameRoleSet(currentIDs, *input.RoleIDs)
			var createdBy *domain.ID
			if principal.AdministratorID != nil {
				createdBy = principal.AdministratorID
			}
			if err := tx.Roles().ReplaceAdministratorRoles(ctx, scope, admin.ID, *input.RoleIDs, now, createdBy); err != nil {
				return err
			}
			if roleSetChanged {
				// Privilege changes revoke existing sessions so stale authorization
				// state cannot persist in a browser session.
				if _, err := tx.Sessions().RevokeAllForAdministrator(ctx, scope, admin.ID, now, nil); err != nil {
					return err
				}
			}
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "admin.update", ResourceType: "administrator", ResourceID: stringPtr(string(admin.ID)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
	return admin, err
}

// DisableAdmin disables an administrator, revokes sessions, and protects the last Owner.
func (s *Service) DisableAdmin(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "admin:write"); err != nil {
		return err
	}
	if principal.AdministratorID != nil && *principal.AdministratorID == id {
		return domain.ConflictError("cannot disable the current administrator")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	now := s.now()
	return s.store.WithTx(ctx, func(tx store.Store) error {
		admin, err := tx.Administrators().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		if admin.Status == domain.AdministratorDisabled {
			return nil
		}
		if err := s.ensureNotLastOwner(ctx, tx, scope, id); err != nil {
			return err
		}
		admin.Status = domain.AdministratorDisabled
		admin.UpdatedAt = now
		admin.Version++
		if err := tx.Administrators().Update(ctx, scope, admin); err != nil {
			return err
		}
		if _, err := tx.Sessions().RevokeAllForAdministrator(ctx, scope, id, now, nil); err != nil {
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "admin.disable", ResourceType: "administrator", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
}

// ResetAdminPassword sets a new random one-time password, forces change, and revokes all sessions.
func (s *Service) ResetAdminPassword(ctx context.Context, principal *Principal, id domain.ID) (string, error) {
	if err := s.Authorize(ctx, principal, "admin:write"); err != nil {
		return "", err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return "", err
	}
	password, err := crypto.GenerateToken(24)
	if err != nil {
		return "", err
	}
	hash, err := crypto.HashPassword(password, s.cfg.PasswordParams)
	if err != nil {
		return "", err
	}
	now := s.now()
	expires := now.Add(s.cfg.BootstrapTTL)
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		admin, err := tx.Administrators().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		admin.PasswordHash = hash
		admin.PasswordChangedAt = nil
		admin.MustChangePassword = true
		admin.BootstrapExpiresAt = &expires
		admin.FailedLoginCount = 0
		admin.LockedUntil = nil
		admin.UpdatedAt = now
		admin.Version++
		if err := tx.Administrators().Update(ctx, scope, admin); err != nil {
			return err
		}
		if _, err := tx.Sessions().RevokeAllForAdministrator(ctx, scope, id, now, nil); err != nil {
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "admin.reset_password", ResourceType: "administrator", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
	if err != nil {
		return "", err
	}
	return password, nil
}

// DeleteAdmin soft-deletes an administrator (protects last Owner, revokes sessions).
func (s *Service) DeleteAdmin(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "admin:write"); err != nil {
		return err
	}
	if principal.AdministratorID != nil && *principal.AdministratorID == id {
		return domain.ConflictError("cannot delete the current administrator")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	now := s.now()
	return s.store.WithTx(ctx, func(tx store.Store) error {
		admin, err := tx.Administrators().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		if err := s.ensureNotLastOwner(ctx, tx, scope, id); err != nil {
			return err
		}
		admin.Status = domain.AdministratorDisabled
		admin.DeletedAt = &now
		admin.UpdatedAt = now
		admin.Version++
		if err := tx.Administrators().Update(ctx, scope, admin); err != nil {
			return err
		}
		if _, err := tx.Sessions().RevokeAllForAdministrator(ctx, scope, id, now, nil); err != nil {
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "admin.delete", ResourceType: "administrator", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
}

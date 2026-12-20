package app

import (
	"context"
	"strings"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// RoleWithPermissions is a role and its permission codes.
type RoleWithPermissions struct {
	Role        domain.Role
	Permissions []string
}

// CreateRoleInput defines a custom tenant role.
type CreateRoleInput struct {
	Name        string
	Description string
	Permissions []string
}

// UpdateRoleInput defines mutable role fields.
type UpdateRoleInput struct {
	Name        *string
	Description *string
	Permissions *[]string
}

func permissionSet(codes []string) map[string]struct{} {
	out := make(map[string]struct{}, len(codes))
	for _, code := range codes {
		out[code] = struct{}{}
	}
	return out
}

func ensureDelegablePermissions(codes []string, caller map[string]struct{}) error {
	for _, code := range codes {
		if _, ok := caller[code]; !ok {
			return domain.NewError(domain.ProblemForbidden, "cannot delegate permission the caller does not hold")
		}
	}
	return nil
}

func (s *Service) ensureDelegableRole(ctx context.Context, st store.Store, scope domain.TenantScope, roleID domain.ID, caller map[string]struct{}) error {
	role, err := s.tenantRoleByID(ctx, st, scope, roleID)
	if err != nil {
		return err
	}
	codes, err := st.Roles().ListRolePermissionCodes(ctx, role.ID)
	if err != nil {
		return err
	}
	return ensureDelegablePermissions(codes, caller)
}

func validatePermissionList(codes []string) error {
	if len(codes) == 0 {
		return domain.ValidationError("permissions", "at least one permission is required")
	}
	seen := make(map[string]bool, len(codes))
	for _, code := range codes {
		if !IsKnownPermission(code) {
			return domain.ValidationError("permissions", "unknown permission %q", code)
		}
		if seen[code] {
			return domain.ValidationError("permissions", "duplicate permission %q", code)
		}
		seen[code] = true
	}
	return nil
}

func (s *Service) permissionIDs(tx store.Store, ctx context.Context, codes []string) ([]domain.ID, error) {
	perms, err := tx.Roles().ListPermissions(ctx)
	if err != nil {
		return nil, err
	}
	byCode := make(map[string]domain.ID, len(perms))
	for _, p := range perms {
		byCode[p.Code] = p.ID
	}
	ids := make([]domain.ID, 0, len(codes))
	for _, code := range codes {
		id, ok := byCode[code]
		if !ok {
			return nil, domain.ValidationError("permissions", "unknown permission %q", code)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// ListPermissions returns the static permission catalogue.
func (s *Service) ListPermissions(ctx context.Context, principal *Principal) ([]domain.Permission, error) {
	if principal == nil {
		return nil, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	return s.store.Roles().ListPermissions(ctx)
}

// ListRoles lists tenant roles with their permission codes.
func (s *Service) ListRoles(ctx context.Context, principal *Principal) ([]RoleWithPermissions, error) {
	if err := s.Authorize(ctx, principal, "role:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	roles, err := s.store.Roles().ListRoles(ctx, &scope)
	if err != nil {
		return nil, err
	}
	out := make([]RoleWithPermissions, 0, len(roles))
	for _, role := range roles {
		codes, err := s.store.Roles().ListRolePermissionCodes(ctx, role.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, RoleWithPermissions{Role: role, Permissions: codes})
	}
	return out, nil
}

// GetRole returns a tenant role with permissions.
func (s *Service) GetRole(ctx context.Context, principal *Principal, id domain.ID) (RoleWithPermissions, error) {
	var zero RoleWithPermissions
	if err := s.Authorize(ctx, principal, "role:read"); err != nil {
		return zero, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return zero, err
	}
	role, err := s.tenantRoleByID(ctx, s.store, scope, id)
	if err != nil {
		return zero, err
	}
	codes, err := s.store.Roles().ListRolePermissionCodes(ctx, role.ID)
	if err != nil {
		return zero, err
	}
	return RoleWithPermissions{Role: role, Permissions: codes}, nil
}

// CreateRole creates a custom tenant role with permissions.
func (s *Service) CreateRole(ctx context.Context, principal *Principal, input CreateRoleInput) (RoleWithPermissions, error) {
	var zero RoleWithPermissions
	if err := s.Authorize(ctx, principal, "role:write"); err != nil {
		return zero, err
	}
	if _, err := domain.NewTenantScope(principal.TenantID); err != nil {
		return zero, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 100 {
		return zero, domain.ValidationError("name", "must be non-empty up to 100 characters")
	}
	if len(input.Description) > 500 {
		return zero, domain.ValidationError("description", "must be at most 500 characters")
	}
	if err := validatePermissionList(input.Permissions); err != nil {
		return zero, err
	}
	callerPerms, err := s.EffectivePermissions(ctx, principal)
	if err != nil {
		return zero, err
	}
	if err := ensureDelegablePermissions(input.Permissions, callerPerms); err != nil {
		return zero, err
	}
	id, err := s.nextID()
	if err != nil {
		return zero, err
	}
	tenantID := principal.TenantID
	role := domain.Role{ID: id, TenantID: &tenantID, Name: name, Description: strings.TrimSpace(input.Description), IsBuiltin: false}
	if err := role.Validate(); err != nil {
		return zero, err
	}
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Roles().CreateRole(ctx, role); err != nil {
			return err
		}
		ids, err := s.permissionIDs(tx, ctx, input.Permissions)
		if err != nil {
			return err
		}
		for _, permID := range ids {
			if err := tx.Roles().GrantPermission(ctx, role.ID, permID, s.now()); err != nil {
				return err
			}
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "role.create", ResourceType: "role", ResourceID: stringPtr(string(role.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"name": name}),
		})
		return err
	})
	if err != nil {
		return zero, err
	}
	codes, err := s.store.Roles().ListRolePermissionCodes(ctx, role.ID)
	if err != nil {
		return zero, err
	}
	return RoleWithPermissions{Role: role, Permissions: codes}, nil
}

// UpdateRole updates a custom role's name/description/permissions; built-in roles are immutable.
func (s *Service) UpdateRole(ctx context.Context, principal *Principal, id domain.ID, input UpdateRoleInput) (RoleWithPermissions, error) {
	var zero RoleWithPermissions
	if err := s.Authorize(ctx, principal, "role:write"); err != nil {
		return zero, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return zero, err
	}
	callerPerms, err := s.EffectivePermissions(ctx, principal)
	if err != nil {
		return zero, err
	}
	var out RoleWithPermissions
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		role, err := s.tenantRoleByID(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		if role.IsBuiltin {
			return domain.ConflictError("built-in roles are immutable")
		}
		currentCodes, err := tx.Roles().ListRolePermissionCodes(ctx, role.ID)
		if err != nil {
			return err
		}
		if err := ensureDelegablePermissions(currentCodes, callerPerms); err != nil {
			return err
		}
		if input.Name != nil {
			name := strings.TrimSpace(*input.Name)
			if name == "" || len(name) > 100 {
				return domain.ValidationError("name", "must be non-empty up to 100 characters")
			}
			role.Name = name
		}
		if input.Description != nil {
			if len(*input.Description) > 500 {
				return domain.ValidationError("description", "must be at most 500 characters")
			}
			role.Description = strings.TrimSpace(*input.Description)
		}
		if err := role.Validate(); err != nil {
			return err
		}
		if err := tx.Roles().UpdateRole(ctx, role); err != nil {
			return err
		}
		if input.Permissions != nil {
			if err := validatePermissionList(*input.Permissions); err != nil {
				return err
			}
			if err := ensureDelegablePermissions(*input.Permissions, callerPerms); err != nil {
				return err
			}
			if err := tx.Roles().ClearRolePermissions(ctx, role.ID); err != nil {
				return err
			}
			ids, err := s.permissionIDs(tx, ctx, *input.Permissions)
			if err != nil {
				return err
			}
			for _, permID := range ids {
				if err := tx.Roles().GrantPermission(ctx, role.ID, permID, s.now()); err != nil {
					return err
				}
			}
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "role.update", ResourceType: "role", ResourceID: stringPtr(string(role.ID)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		if err != nil {
			return err
		}
		codes, err := tx.Roles().ListRolePermissionCodes(ctx, role.ID)
		if err != nil {
			return err
		}
		out = RoleWithPermissions{Role: role, Permissions: codes}
		return nil
	})
	return out, err
}

// DeleteRole deletes a custom tenant role that is not assigned to any administrator.
func (s *Service) DeleteRole(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "role:write"); err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	callerPerms, err := s.EffectivePermissions(ctx, principal)
	if err != nil {
		return err
	}
	return s.store.WithTx(ctx, func(tx store.Store) error {
		role, err := s.tenantRoleByID(ctx, tx, scope, id)
		if err != nil {
			return err
		}
		if role.IsBuiltin {
			return domain.ConflictError("built-in roles cannot be deleted")
		}
		currentCodes, err := tx.Roles().ListRolePermissionCodes(ctx, role.ID)
		if err != nil {
			return err
		}
		if err := ensureDelegablePermissions(currentCodes, callerPerms); err != nil {
			return err
		}
		bindings, err := tx.Roles().CountRoleBindings(ctx, scope, role.ID)
		if err != nil {
			return err
		}
		if bindings > 0 {
			return domain.ConflictError("role is assigned to administrators")
		}
		if err := tx.Roles().DeleteRole(ctx, role.ID); err != nil {
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "role.delete", ResourceType: "role", ResourceID: stringPtr(string(role.ID)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
}

package api

import (
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
)

type tenantDTO struct {
	ID     string `json:"id"`
	Slug   string `json:"slug"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

func newTenantDTO(t domain.Tenant) tenantDTO {
	return tenantDTO{ID: string(t.ID), Slug: t.Slug, Name: t.Name, Status: string(t.Status)}
}

type adminDTO struct {
	ID                 string     `json:"id"`
	TenantID           string     `json:"tenant_id"`
	Username           string     `json:"username"`
	Email              *string    `json:"email,omitempty"`
	DisplayName        string     `json:"display_name"`
	Status             string     `json:"status"`
	TOTPEnabled        bool       `json:"totp_enabled"`
	MustChangePassword bool       `json:"must_change_password"`
	Locale             string     `json:"locale"`
	PasswordChangedAt  *time.Time `json:"password_changed_at,omitempty"`
	LastLoginAt        *time.Time `json:"last_login_at,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	Version            uint64     `json:"version"`
}

func newAdminDTO(a domain.Administrator) adminDTO {
	return adminDTO{
		ID: string(a.ID), TenantID: string(a.TenantID), Username: a.Username, Email: a.Email,
		DisplayName: a.DisplayName, Status: string(a.Status), TOTPEnabled: a.TOTPEnabled,
		MustChangePassword: a.MustChangePassword, Locale: a.Locale, PasswordChangedAt: a.PasswordChangedAt,
		LastLoginAt: a.LastLoginAt, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt, Version: uint64(a.Version),
	}
}

type roleRefDTO struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	IsBuiltin   bool   `json:"is_builtin"`
}

func newRoleRefDTO(r domain.Role) roleRefDTO {
	return roleRefDTO{ID: string(r.ID), Name: r.Name, Description: r.Description, IsBuiltin: r.IsBuiltin}
}

type roleDTO struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	IsBuiltin   bool     `json:"is_builtin"`
	Permissions []string `json:"permissions"`
}

func newRoleDTO(r app.RoleWithPermissions) roleDTO {
	permissions := r.Permissions
	if permissions == nil {
		permissions = []string{}
	}
	return roleDTO{
		ID: string(r.Role.ID), Name: r.Role.Name, Description: r.Role.Description,
		IsBuiltin: r.Role.IsBuiltin, Permissions: permissions,
	}
}

type adminDetailDTO struct {
	adminDTO
	Roles []roleRefDTO `json:"roles"`
}

func newAdminDetailDTO(d app.AdminDetail) adminDetailDTO {
	roles := make([]roleRefDTO, 0, len(d.Roles))
	for _, role := range d.Roles {
		roles = append(roles, newRoleRefDTO(role))
	}
	return adminDetailDTO{adminDTO: newAdminDTO(d.Administrator), Roles: roles}
}

type sessionDTO struct {
	ID            string     `json:"id"`
	CreatedAt     time.Time  `json:"created_at"`
	LastUsedAt    time.Time  `json:"last_used_at"`
	ExpiresAt     time.Time  `json:"expires_at"`
	IdleExpiresAt time.Time  `json:"idle_expires_at"`
	RevokedAt     *time.Time `json:"revoked_at,omitempty"`
	UserAgent     string     `json:"user_agent"`
	AuthMethod    string     `json:"auth_method"`
	Current       bool       `json:"current"`
}

func newSessionDTO(s domain.AdminSession, currentID *domain.ID) sessionDTO {
	current := currentID != nil && s.ID == *currentID
	return sessionDTO{
		ID: string(s.ID), CreatedAt: s.CreatedAt, LastUsedAt: s.LastUsedAt, ExpiresAt: s.ExpiresAt,
		IdleExpiresAt: s.IdleExpiresAt, RevokedAt: s.RevokedAt, UserAgent: s.UserAgent,
		AuthMethod: string(s.AuthMethod), Current: current,
	}
}

type apiKeyDTO struct {
	ID            string     `json:"id"`
	Administrator string     `json:"administrator_id"`
	Name          string     `json:"name"`
	Prefix        string     `json:"prefix"`
	Scopes        []string   `json:"scopes"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	LastUsedAt    *time.Time `json:"last_used_at,omitempty"`
	RevokedAt     *time.Time `json:"revoked_at,omitempty"`
	RevokedReason *string    `json:"revoked_reason,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

func newAPIKeyDTO(k domain.APIKey) apiKeyDTO {
	scopes := k.Scopes
	if scopes == nil {
		scopes = []string{}
	}
	return apiKeyDTO{
		ID: string(k.ID), Administrator: string(k.AdministratorID), Name: k.Name, Prefix: k.Prefix,
		Scopes: scopes, ExpiresAt: k.ExpiresAt, LastUsedAt: k.LastUsedAt, RevokedAt: k.RevokedAt,
		RevokedReason: k.RevokedReason, CreatedAt: k.CreatedAt,
	}
}

type listResponse[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
}

func listOf[T any](items []T) listResponse[T] {
	if items == nil {
		items = []T{}
	}
	return listResponse[T]{Items: items}
}

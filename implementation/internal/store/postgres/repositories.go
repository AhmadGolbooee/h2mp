package postgres

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// --- helpers ---

func pgNullStringPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	v := ns.String
	return &v
}

func pgNullTimePtr(nt sql.NullTime) *time.Time {
	if !nt.Valid {
		return nil
	}
	v := nt.Time.UTC()
	return &v
}

func pgNullIDPtr(ns sql.NullString) *domain.ID {
	if !ns.Valid || ns.String == "" {
		return nil
	}
	v := domain.ID(ns.String)
	return &v
}

func pgTimePtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC()
}

func pgStringPtr(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

func pgIDPtr(id *domain.ID) any {
	if id == nil {
		return nil
	}
	return string(*id)
}

func pgID(id domain.ID) any {
	if id == "" {
		return nil
	}
	return string(id)
}

func pgBytes(v []byte) any {
	if v == nil {
		return nil
	}
	return v
}

func requireAffected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.NotFoundError("resource not found")
	}
	return nil
}

// --- installation ---

type installationRepo struct{ s *Store }

func (s *Store) Installation() store.InstallationRepository { return installationRepo{s: s} }

func (r installationRepo) Create(ctx context.Context, installation domain.Installation) error {
	if err := installation.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO installation
		(id, singleton_key, profile, instance_name, product_version, schema_version, timezone, settings, bootstrap_completed_at, created_at, updated_at)
		VALUES ($1, 1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9, $10)`,
		string(installation.ID), string(installation.Profile), installation.InstanceName, installation.ProductVersion,
		installation.SchemaVersion, installation.Timezone, installation.Settings, pgTimePtr(installation.BootstrapCompletedAt),
		installation.CreatedAt.UTC(), installation.UpdatedAt.UTC())
	return store.MapError(err)
}

func (r installationRepo) Get(ctx context.Context) (domain.Installation, error) {
	var out domain.Installation
	var profile string
	var bootstrap sql.NullTime
	err := r.s.q().QueryRowContext(ctx, `SELECT id, profile, instance_name, product_version, schema_version, timezone, settings,
		bootstrap_completed_at, created_at, updated_at FROM installation WHERE singleton_key = 1`).Scan(
		&out.ID, &profile, &out.InstanceName, &out.ProductVersion, &out.SchemaVersion, &out.Timezone, &out.Settings,
		&bootstrap, &out.CreatedAt, &out.UpdatedAt)
	if err != nil {
		return out, store.MapError(err)
	}
	out.SingletonKey = 1
	out.Profile = domain.InstallationProfile(profile)
	out.BootstrapCompletedAt = pgNullTimePtr(bootstrap)
	return out, nil
}

func (r installationRepo) Update(ctx context.Context, installation domain.Installation) error {
	if err := installation.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE installation SET profile=$1, instance_name=$2, product_version=$3, schema_version=$4,
		timezone=$5, settings=$6::jsonb, bootstrap_completed_at=$7, updated_at=$8 WHERE id=$9`,
		string(installation.Profile), installation.InstanceName, installation.ProductVersion, installation.SchemaVersion,
		installation.Timezone, installation.Settings, pgTimePtr(installation.BootstrapCompletedAt),
		installation.UpdatedAt.UTC(), string(installation.ID))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

// --- tenants ---

type tenantRepo struct{ s *Store }

func (s *Store) Tenants() store.TenantRepository { return tenantRepo{s: s} }

func (r tenantRepo) Create(ctx context.Context, tenant domain.Tenant) error {
	if err := tenant.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO tenants (id, slug, name, status, settings, created_at, updated_at, deleted_at)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $8)`,
		string(tenant.ID), tenant.Slug, tenant.Name, string(tenant.Status), tenant.Settings,
		tenant.CreatedAt.UTC(), tenant.UpdatedAt.UTC(), pgTimePtr(tenant.DeletedAt))
	return store.MapError(err)
}

func (r tenantRepo) scan(row interface{ Scan(...any) error }) (domain.Tenant, error) {
	var out domain.Tenant
	var status string
	var deleted sql.NullTime
	if err := row.Scan(&out.ID, &out.Slug, &out.Name, &status, &out.Settings, &out.CreatedAt, &out.UpdatedAt, &deleted); err != nil {
		return out, store.MapError(err)
	}
	out.Status = domain.TenantStatus(status)
	out.DeletedAt = pgNullTimePtr(deleted)
	return out, nil
}

func (r tenantRepo) Get(ctx context.Context, id domain.ID) (domain.Tenant, error) {
	row := r.s.q().QueryRowContext(ctx, `SELECT id, slug, name, status, settings, created_at, updated_at, deleted_at FROM tenants WHERE id = $1`, string(id))
	return r.scan(row)
}

func (r tenantRepo) GetBySlug(ctx context.Context, slug string) (domain.Tenant, error) {
	row := r.s.q().QueryRowContext(ctx, `SELECT id, slug, name, status, settings, created_at, updated_at, deleted_at FROM tenants WHERE slug = $1`, slug)
	return r.scan(row)
}

func (r tenantRepo) Update(ctx context.Context, tenant domain.Tenant) error {
	if err := tenant.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE tenants SET slug=$1, name=$2, status=$3, settings=$4::jsonb, updated_at=$5, deleted_at=$6 WHERE id=$7`,
		tenant.Slug, tenant.Name, string(tenant.Status), tenant.Settings, tenant.UpdatedAt.UTC(), pgTimePtr(tenant.DeletedAt), string(tenant.ID))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

// --- administrators ---

type administratorRepo struct{ s *Store }

func (s *Store) Administrators() store.AdministratorRepository { return administratorRepo{s: s} }

func (r administratorRepo) Create(ctx context.Context, scope domain.TenantScope, admin domain.Administrator) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if admin.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "administrator tenant does not match scope")
	}
	if err := admin.Validate(); err != nil {
		return err
	}
	var counter any
	if admin.TOTPLastCounter != nil {
		counter = *admin.TOTPLastCounter
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO administrators
		(id, tenant_id, username, email, display_name, password_hash, password_changed_at, status, totp_enabled,
		 totp_secret_ciphertext, totp_last_counter, failed_login_count, locked_until, last_login_at, locale,
		 created_at, updated_at, deleted_at, version)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)`,
		string(admin.ID), string(admin.TenantID), admin.Username, pgStringPtr(admin.Email), admin.DisplayName,
		admin.PasswordHash, pgTimePtr(admin.PasswordChangedAt), string(admin.Status), admin.TOTPEnabled,
		pgBytes(admin.TOTPSecretCiphertext), counter, admin.FailedLoginCount,
		pgTimePtr(admin.LockedUntil), pgTimePtr(admin.LastLoginAt), admin.Locale,
		admin.CreatedAt.UTC(), admin.UpdatedAt.UTC(), pgTimePtr(admin.DeletedAt), int64(admin.Version))
	return store.MapError(err)
}

func scanAdministrator(row interface{ Scan(...any) error }) (domain.Administrator, error) {
	var out domain.Administrator
	var passwordChanged, lockedUntil, lastLogin, deleted sql.NullTime
	var emailStr sql.NullString
	var status, locale string
	var totpCounter sql.NullInt64
	var version int64
	if err := row.Scan(&out.ID, &out.TenantID, &out.Username, &emailStr, &out.DisplayName, &out.PasswordHash,
		&passwordChanged, &status, &out.TOTPEnabled, &out.TOTPSecretCiphertext, &totpCounter,
		&out.FailedLoginCount, &lockedUntil, &lastLogin, &locale, &out.CreatedAt, &out.UpdatedAt, &deleted, &version); err != nil {
		return out, store.MapError(err)
	}
	out.Email = pgNullStringPtr(emailStr)
	out.Status = domain.AdministratorStatus(status)
	if totpCounter.Valid {
		v := totpCounter.Int64
		out.TOTPLastCounter = &v
	}
	out.Locale = locale
	out.Version = domain.Version(version)
	out.PasswordChangedAt = pgNullTimePtr(passwordChanged)
	out.LockedUntil = pgNullTimePtr(lockedUntil)
	out.LastLoginAt = pgNullTimePtr(lastLogin)
	out.DeletedAt = pgNullTimePtr(deleted)
	return out, nil
}

const administratorColumns = `id, tenant_id, username, email, display_name, password_hash, password_changed_at, status, totp_enabled,
 totp_secret_ciphertext, totp_last_counter, failed_login_count, locked_until, last_login_at, locale, created_at, updated_at, deleted_at, version`

func (r administratorRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.Administrator, error) {
	if err := scope.Validate(); err != nil {
		return domain.Administrator{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+administratorColumns+` FROM administrators WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(id))
	return scanAdministrator(row)
}

func (r administratorRepo) GetByUsername(ctx context.Context, scope domain.TenantScope, username string) (domain.Administrator, error) {
	if err := scope.Validate(); err != nil {
		return domain.Administrator{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+administratorColumns+` FROM administrators WHERE tenant_id = $1 AND username = $2`, string(scope.TenantID), username)
	return scanAdministrator(row)
}

// --- roles, permissions, bindings ---

type roleRepo struct{ s *Store }

func (s *Store) Roles() store.RoleRepository { return roleRepo{s: s} }

func (r roleRepo) CreateRole(ctx context.Context, role domain.Role) error {
	if err := role.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO roles (id, tenant_id, name, description, is_builtin) VALUES ($1,$2,$3,$4,$5)`,
		string(role.ID), pgIDPtr(role.TenantID), role.Name, role.Description, role.IsBuiltin)
	return store.MapError(err)
}

func (r roleRepo) GetRole(ctx context.Context, roleID domain.ID) (domain.Role, error) {
	var out domain.Role
	var tenant sql.NullString
	err := r.s.q().QueryRowContext(ctx, `SELECT id, tenant_id, name, description, is_builtin FROM roles WHERE id = $1`, string(roleID)).Scan(
		&out.ID, &tenant, &out.Name, &out.Description, &out.IsBuiltin)
	if err != nil {
		return out, store.MapError(err)
	}
	out.TenantID = pgNullIDPtr(tenant)
	return out, nil
}

func (r roleRepo) CreatePermission(ctx context.Context, permission domain.Permission) error {
	if err := permission.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO permissions (id, code, description, category) VALUES ($1,$2,$3,$4)`,
		string(permission.ID), permission.Code, permission.Description, permission.Category)
	return store.MapError(err)
}

func (r roleRepo) GetPermissionByCode(ctx context.Context, code string) (domain.Permission, error) {
	var out domain.Permission
	err := r.s.q().QueryRowContext(ctx, `SELECT id, code, description, category FROM permissions WHERE code = $1`, code).Scan(
		&out.ID, &out.Code, &out.Description, &out.Category)
	if err != nil {
		return out, store.MapError(err)
	}
	return out, nil
}

func (r roleRepo) GrantPermission(ctx context.Context, roleID, permissionID domain.ID, createdAt time.Time) error {
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO role_permissions (role_id, permission_id, created_at) VALUES ($1,$2,$3)`,
		string(roleID), string(permissionID), createdAt.UTC())
	return store.MapError(err)
}

func (r roleRepo) AssignRole(ctx context.Context, scope domain.TenantScope, binding domain.RoleBinding) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if binding.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "role binding tenant does not match scope")
	}
	if err := binding.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO role_bindings (id, tenant_id, administrator_id, role_id, created_at, created_by) VALUES ($1,$2,$3,$4,$5,$6)`,
		string(binding.ID), string(binding.TenantID), string(binding.AdministratorID), string(binding.RoleID), binding.CreatedAt.UTC(), pgIDPtr(binding.CreatedBy))
	return store.MapError(err)
}

// --- admin sessions ---

type sessionRepo struct{ s *Store }

func (s *Store) Sessions() store.AdminSessionRepository { return sessionRepo{s: s} }

func (r sessionRepo) Create(ctx context.Context, scope domain.TenantScope, session domain.AdminSession) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if session.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "session tenant does not match scope")
	}
	if err := session.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO admin_sessions
		(id, tenant_id, administrator_id, token_hash, csrf_secret_hash, created_at, last_used_at, expires_at, idle_expires_at, revoked_at, ip_hash, user_agent, auth_method, ip)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		string(session.ID), string(session.TenantID), string(session.AdministratorID), session.TokenHash,
		pgStringPtr(session.CSRFSecretHash), session.CreatedAt.UTC(), session.LastUsedAt.UTC(),
		session.ExpiresAt.UTC(), session.IdleExpiresAt.UTC(), pgTimePtr(session.RevokedAt),
		pgStringPtr(session.IPHash), session.UserAgent, string(session.AuthMethod), pgStringPtr(session.IP))
	return store.MapError(err)
}

func (r sessionRepo) GetByTokenHash(ctx context.Context, tokenHash string) (domain.AdminSession, error) {
	var out domain.AdminSession
	var csrfHash, ipHash, ip sql.NullString
	var revoked sql.NullTime
	var authMethod string
	err := r.s.q().QueryRowContext(ctx, `SELECT id, tenant_id, administrator_id, token_hash, csrf_secret_hash, created_at, last_used_at,
		expires_at, idle_expires_at, revoked_at, ip_hash, user_agent, auth_method, ip FROM admin_sessions WHERE token_hash = $1`, tokenHash).Scan(
		&out.ID, &out.TenantID, &out.AdministratorID, &out.TokenHash, &csrfHash, &out.CreatedAt, &out.LastUsedAt, &out.ExpiresAt, &out.IdleExpiresAt,
		&revoked, &ipHash, &out.UserAgent, &authMethod, &ip)
	if err != nil {
		return out, store.MapError(err)
	}
	out.CSRFSecretHash = pgNullStringPtr(csrfHash)
	out.IPHash = pgNullStringPtr(ipHash)
	out.IP = pgNullStringPtr(ip)
	out.AuthMethod = domain.SessionAuthMethod(authMethod)
	out.RevokedAt = pgNullTimePtr(revoked)
	return out, nil
}

func (r sessionRepo) Revoke(ctx context.Context, scope domain.TenantScope, id domain.ID, revokedAt time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE admin_sessions SET revoked_at = $1 WHERE tenant_id = $2 AND id = $3 AND revoked_at IS NULL`,
		revokedAt.UTC(), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

// --- API keys ---

type apiKeyRepo struct{ s *Store }

func (s *Store) APIKeys() store.APIKeyRepository { return apiKeyRepo{s: s} }

func (r apiKeyRepo) Create(ctx context.Context, scope domain.TenantScope, key domain.APIKey) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if key.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "api key tenant does not match scope")
	}
	if err := key.Validate(); err != nil {
		return err
	}
	scopes, err := json.Marshal(key.Scopes)
	if err != nil {
		return domain.ValidationError("scopes", "invalid scopes: %v", err)
	}
	_, err = r.s.q().ExecContext(ctx, `INSERT INTO api_keys
		(id, tenant_id, administrator_id, name, prefix, key_hash, scopes, expires_at, last_used_at, last_used_ip_hash, revoked_at, revoked_reason, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9,$10,$11,$12,$13)`,
		string(key.ID), string(key.TenantID), string(key.AdministratorID), key.Name, key.Prefix, key.KeyHash,
		string(scopes), pgTimePtr(key.ExpiresAt), pgTimePtr(key.LastUsedAt), pgStringPtr(key.LastUsedIPHash),
		pgTimePtr(key.RevokedAt), pgStringPtr(key.RevokedReason), key.CreatedAt.UTC())
	return store.MapError(err)
}

func scanAPIKey(row interface{ Scan(...any) error }) (domain.APIKey, error) {
	var out domain.APIKey
	var scopes string
	var expires, lastUsed, revoked sql.NullTime
	var lastIP, revokedReason sql.NullString
	if err := row.Scan(&out.ID, &out.TenantID, &out.AdministratorID, &out.Name, &out.Prefix, &out.KeyHash, &scopes,
		&expires, &lastUsed, &lastIP, &revoked, &revokedReason, &out.CreatedAt); err != nil {
		return out, store.MapError(err)
	}
	if err := json.Unmarshal([]byte(scopes), &out.Scopes); err != nil {
		return out, fmt.Errorf("decode api key scopes: %w", err)
	}
	out.ExpiresAt = pgNullTimePtr(expires)
	out.LastUsedAt = pgNullTimePtr(lastUsed)
	out.LastUsedIPHash = pgNullStringPtr(lastIP)
	out.RevokedAt = pgNullTimePtr(revoked)
	out.RevokedReason = pgNullStringPtr(revokedReason)
	return out, nil
}

const apiKeyColumns = `id, tenant_id, administrator_id, name, prefix, key_hash, scopes, expires_at, last_used_at, last_used_ip_hash, revoked_at, revoked_reason, created_at`

func (r apiKeyRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.APIKey, error) {
	if err := scope.Validate(); err != nil {
		return domain.APIKey{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+apiKeyColumns+` FROM api_keys WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(id))
	return scanAPIKey(row)
}

func (r apiKeyRepo) GetByPrefix(ctx context.Context, prefix string) (domain.APIKey, error) {
	row := r.s.q().QueryRowContext(ctx, `SELECT `+apiKeyColumns+` FROM api_keys WHERE prefix = $1`, prefix)
	return scanAPIKey(row)
}

func (r apiKeyRepo) Revoke(ctx context.Context, scope domain.TenantScope, id domain.ID, revokedAt time.Time, reason *string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE api_keys SET revoked_at = $1, revoked_reason = $2 WHERE tenant_id = $3 AND id = $4 AND revoked_at IS NULL`,
		revokedAt.UTC(), pgStringPtr(reason), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

// --- idempotency ---

type idempotencyRepo struct{ s *Store }

func (s *Store) Idempotency() store.IdempotencyRepository { return idempotencyRepo{s: s} }

func (r idempotencyRepo) Get(ctx context.Context, scope domain.TenantScope, principalID, endpointScope, key string) (domain.IdempotencyRecord, error) {
	if err := scope.Validate(); err != nil {
		return domain.IdempotencyRecord{}, err
	}
	var out domain.IdempotencyRecord
	var status sql.NullInt64
	var body []byte
	var resource sql.NullString
	err := r.s.q().QueryRowContext(ctx, `SELECT id, tenant_id, principal_id, endpoint_scope, key, request_hash, response_status, response_body, resource_id, created_at, expires_at
		FROM idempotency_keys WHERE tenant_id = $1 AND principal_id = $2 AND endpoint_scope = $3 AND key = $4`,
		string(scope.TenantID), principalID, endpointScope, key).Scan(
		&out.ID, &out.TenantID, &out.PrincipalID, &out.EndpointScope, &out.Key, &out.RequestHash, &status, &body, &resource, &out.CreatedAt, &out.ExpiresAt)
	if err != nil {
		return out, store.MapError(err)
	}
	if status.Valid {
		v := int(status.Int64)
		out.ResponseStatus = &v
	}
	out.ResponseBody = body
	out.ResourceID = pgNullIDPtr(resource)
	return out, nil
}

func (r idempotencyRepo) Insert(ctx context.Context, record domain.IdempotencyRecord) error {
	if err := record.Validate(); err != nil {
		return err
	}
	var status any
	if record.ResponseStatus != nil {
		status = *record.ResponseStatus
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO idempotency_keys
		(id, tenant_id, principal_id, endpoint_scope, key, request_hash, response_status, response_body, resource_id, created_at, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		string(record.ID), string(record.TenantID), record.PrincipalID, record.EndpointScope, record.Key, record.RequestHash,
		status, pgBytes(record.ResponseBody), pgIDPtr(record.ResourceID), record.CreatedAt.UTC(), record.ExpiresAt.UTC())
	return store.MapError(err)
}

// --- audit ---

type auditRepo struct{ s *Store }

func (s *Store) Audit() store.AuditRepository { return auditRepo{s: s} }

func auditLockKey(tenantID *domain.ID) int64 {
	key := "audit:"
	if tenantID != nil {
		key += string(*tenantID)
	}
	sum := sha256.Sum256([]byte(key))
	return int64(binary.BigEndian.Uint64(sum[:8]))
}

func (r auditRepo) Append(ctx context.Context, input domain.AuditAppend) (domain.AuditEvent, error) {
	var out domain.AuditEvent
	err := r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		if _, err := tx.q().ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", auditLockKey(input.TenantID)); err != nil {
			return store.MapError(err)
		}
		ts := input.TS
		if ts.IsZero() {
			ts = tx.now()
		} else {
			ts = ts.UTC()
		}
		id := input.ID
		if id == "" {
			var err error
			id, err = tx.nextID()
			if err != nil {
				return err
			}
		}
		metadata := input.Metadata
		if strings.TrimSpace(metadata) == "" {
			metadata = "{}"
		}
		var prevHash string
		var query string
		var args []any
		if input.TenantID == nil {
			query = `SELECT event_hash FROM audit_events WHERE tenant_id IS NULL ORDER BY ts DESC, id DESC LIMIT 1`
		} else {
			query = `SELECT event_hash FROM audit_events WHERE tenant_id = $1 ORDER BY ts DESC, id DESC LIMIT 1`
			args = []any{string(*input.TenantID)}
		}
		err := tx.q().QueryRowContext(ctx, query, args...).Scan(&prevHash)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return store.MapError(err)
		}
		event := domain.AuditEvent{
			ID: id, TenantID: input.TenantID, TS: ts, ActorType: input.ActorType, ActorID: input.ActorID,
			Action: input.Action, ResourceType: input.ResourceType, ResourceID: input.ResourceID,
			Outcome: input.Outcome, IP: input.IP, UserAgent: input.UserAgent, RequestID: input.RequestID,
			TaskID: input.TaskID, BeforeHash: input.BeforeHash, AfterHash: input.AfterHash,
			Metadata: metadata, PrevHash: prevHash,
		}
		hash, err := domain.ComputeAuditEventHash(event)
		if err != nil {
			return err
		}
		event.EventHash = hash
		if err := event.Validate(); err != nil {
			return err
		}
		_, err = tx.q().ExecContext(ctx, `INSERT INTO audit_events
			(id, tenant_id, ts, actor_type, actor_id, action, resource_type, resource_id, outcome, ip, user_agent, request_id, task_id, before_hash, after_hash, metadata, prev_hash, event_hash)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16::jsonb,$17,$18)`,
			string(event.ID), pgIDPtr(event.TenantID), event.TS.UTC(), string(event.ActorType), pgStringPtr(event.ActorID),
			event.Action, event.ResourceType, pgStringPtr(event.ResourceID), string(event.Outcome), pgStringPtr(event.IP),
			event.UserAgent, pgStringPtr(event.RequestID), pgIDPtr(event.TaskID), pgStringPtr(event.BeforeHash),
			pgStringPtr(event.AfterHash), event.Metadata, event.PrevHash, event.EventHash)
		if err != nil {
			return store.MapError(err)
		}
		out = event
		return nil
	})
	return out, err
}

const auditColumns = `id, tenant_id, ts, actor_type, actor_id, action, resource_type, resource_id, outcome, ip, user_agent, request_id, task_id, before_hash, after_hash, metadata, prev_hash, event_hash`

func scanAuditEvent(row interface{ Scan(...any) error }) (domain.AuditEvent, error) {
	var out domain.AuditEvent
	var tenant, actorID, resourceID, ip, requestID, taskID, beforeHash, afterHash sql.NullString
	var actorType, outcome, action, resourceType, userAgent, metadata, prevHash, eventHash string
	if err := row.Scan(&out.ID, &tenant, &out.TS, &actorType, &actorID, &action, &resourceType, &resourceID, &outcome, &ip,
		&userAgent, &requestID, &taskID, &beforeHash, &afterHash, &metadata, &prevHash, &eventHash); err != nil {
		return out, store.MapError(err)
	}
	out.TenantID = pgNullIDPtr(tenant)
	out.ActorType = domain.AuditActorType(actorType)
	out.Action = action
	out.ResourceType = resourceType
	out.ActorID = pgNullStringPtr(actorID)
	out.ResourceID = pgNullStringPtr(resourceID)
	out.Outcome = domain.AuditOutcome(outcome)
	out.IP = pgNullStringPtr(ip)
	out.RequestID = pgNullStringPtr(requestID)
	out.TaskID = pgNullIDPtr(taskID)
	out.BeforeHash = pgNullStringPtr(beforeHash)
	out.AfterHash = pgNullStringPtr(afterHash)
	out.UserAgent = userAgent
	out.Metadata = metadata
	out.PrevHash = prevHash
	out.EventHash = eventHash
	return out, nil
}

func (r auditRepo) List(ctx context.Context, scope *domain.TenantScope, limit int) ([]domain.AuditEvent, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	var rows *sql.Rows
	var err error
	if scope == nil {
		rows, err = r.s.q().QueryContext(ctx, `SELECT `+auditColumns+` FROM audit_events WHERE tenant_id IS NULL ORDER BY ts DESC, id DESC LIMIT $1`, limit)
	} else {
		if err := scope.Validate(); err != nil {
			return nil, err
		}
		rows, err = r.s.q().QueryContext(ctx, `SELECT `+auditColumns+` FROM audit_events WHERE tenant_id = $1 ORDER BY ts DESC, id DESC LIMIT $2`, string(scope.TenantID), limit)
	}
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var events []domain.AuditEvent
	for rows.Next() {
		event, scanErr := scanAuditEvent(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (r auditRepo) VerifyChain(ctx context.Context, scope *domain.TenantScope) error {
	var rows *sql.Rows
	var err error
	if scope == nil {
		rows, err = r.s.q().QueryContext(ctx, `SELECT `+auditColumns+` FROM audit_events WHERE tenant_id IS NULL ORDER BY ts ASC, id ASC`)
	} else {
		if err := scope.Validate(); err != nil {
			return err
		}
		rows, err = r.s.q().QueryContext(ctx, `SELECT `+auditColumns+` FROM audit_events WHERE tenant_id = $1 ORDER BY ts ASC, id ASC`, string(scope.TenantID))
	}
	if err != nil {
		return store.MapError(err)
	}
	defer rows.Close()
	expectedPrev := ""
	for rows.Next() {
		event, scanErr := scanAuditEvent(rows)
		if scanErr != nil {
			return scanErr
		}
		if event.PrevHash != expectedPrev {
			return domain.NewErrorf(domain.ProblemChecksumMismatch, "audit chain prev_hash mismatch at event %s", event.ID)
		}
		hash, hashErr := domain.ComputeAuditEventHash(event)
		if hashErr != nil {
			return hashErr
		}
		if hash != event.EventHash {
			return domain.NewErrorf(domain.ProblemChecksumMismatch, "audit chain event_hash mismatch at event %s", event.ID)
		}
		expectedPrev = event.EventHash
	}
	return rows.Err()
}

// --- operation tasks ---

type taskRepo struct{ s *Store }

func (s *Store) Tasks() store.OperationTaskRepository { return taskRepo{s: s} }

func (r taskRepo) Create(ctx context.Context, scope domain.TenantScope, task domain.OperationTask) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if task.TenantID == "" {
		task.TenantID = scope.TenantID
	}
	if task.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "task tenant does not match scope")
	}
	if task.ID == "" {
		id, err := r.s.nextID()
		if err != nil {
			return err
		}
		task.ID = id
	}
	if task.CreatedAt.IsZero() {
		task.CreatedAt = r.s.now()
	}
	if task.Status == "" {
		task.Status = domain.TaskQueued
	}
	if task.MaxAttempts == 0 {
		task.MaxAttempts = 3
	}
	if strings.TrimSpace(task.Parameters) == "" {
		task.Parameters = "{}"
	}
	if strings.TrimSpace(task.Preconditions) == "" {
		task.Preconditions = "{}"
	}
	if err := task.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO operation_tasks
		(id, tenant_id, type, target_type, target_id, server_id, parameters, idempotency_key, status, attempt, max_attempts,
		 lease_owner, lease_expires_at, deadline, preconditions, result, error_code, error_message, rollback_of, created_by, created_at, started_at, completed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9,$10,$11,$12,$13,$14,$15::jsonb,$16::jsonb,$17,$18,$19,$20,$21,$22,$23)`,
		string(task.ID), string(task.TenantID), task.Type, task.TargetType, task.TargetID, pgIDPtr(task.ServerID),
		task.Parameters, pgStringPtr(task.IdempotencyKey), string(task.Status), task.Attempt, task.MaxAttempts,
		pgStringPtr(task.LeaseOwner), pgTimePtr(task.LeaseExpiresAt), pgTimePtr(task.Deadline),
		task.Preconditions, pgStringPtr(task.Result), pgStringPtr(task.ErrorCode), pgStringPtr(task.ErrorMessage),
		pgIDPtr(task.RollbackOf), pgIDPtr(task.CreatedBy), task.CreatedAt.UTC(), pgTimePtr(task.StartedAt), pgTimePtr(task.CompletedAt))
	return store.MapError(err)
}

const taskColumns = `id, tenant_id, type, target_type, target_id, server_id, parameters, idempotency_key, status, attempt, max_attempts,
 lease_owner, lease_expires_at, deadline, preconditions, result, error_code, error_message, rollback_of, created_by, created_at, started_at, completed_at`

func scanTask(row interface{ Scan(...any) error }) (domain.OperationTask, error) {
	var out domain.OperationTask
	var serverID, idempotencyKey, leaseOwner, result, errorCode, errorMessage, rollbackOf, createdBy sql.NullString
	var leaseExpires, deadline, startedAt, completedAt sql.NullTime
	var status, params, preconditions string
	if err := row.Scan(&out.ID, &out.TenantID, &out.Type, &out.TargetType, &out.TargetID, &serverID, &params,
		&idempotencyKey, &status, &out.Attempt, &out.MaxAttempts, &leaseOwner, &leaseExpires, &deadline, &preconditions,
		&result, &errorCode, &errorMessage, &rollbackOf, &createdBy, &out.CreatedAt, &startedAt, &completedAt); err != nil {
		return out, store.MapError(err)
	}
	out.ServerID = pgNullIDPtr(serverID)
	out.Parameters = params
	out.IdempotencyKey = pgNullStringPtr(idempotencyKey)
	out.Status = domain.OperationTaskStatus(status)
	out.LeaseOwner = pgNullStringPtr(leaseOwner)
	out.LeaseExpiresAt = pgNullTimePtr(leaseExpires)
	out.Deadline = pgNullTimePtr(deadline)
	out.Preconditions = preconditions
	out.Result = pgNullStringPtr(result)
	out.ErrorCode = pgNullStringPtr(errorCode)
	out.ErrorMessage = pgNullStringPtr(errorMessage)
	out.RollbackOf = pgNullIDPtr(rollbackOf)
	out.CreatedBy = pgNullIDPtr(createdBy)
	out.StartedAt = pgNullTimePtr(startedAt)
	out.CompletedAt = pgNullTimePtr(completedAt)
	return out, nil
}

func (r taskRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.OperationTask, error) {
	if err := scope.Validate(); err != nil {
		return domain.OperationTask{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+taskColumns+` FROM operation_tasks WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(id))
	return scanTask(row)
}

func (r taskRepo) Claim(ctx context.Context, worker string, limit int, leaseDuration time.Duration) ([]domain.OperationTask, error) {
	if strings.TrimSpace(worker) == "" {
		return nil, domain.ValidationError("worker", "must not be empty")
	}
	if limit <= 0 {
		limit = 1
	}
	if leaseDuration <= 0 {
		return nil, domain.ValidationError("lease_duration", "must be positive")
	}
	now := r.s.now()
	leaseUntil := now.Add(leaseDuration)
	rows, err := r.s.q().QueryContext(ctx, `WITH candidates AS (
			SELECT id FROM operation_tasks
			WHERE (status = 'queued' OR (status IN ('leased', 'dispatched') AND lease_expires_at IS NOT NULL AND lease_expires_at < $4))
			  AND attempt < max_attempts
			ORDER BY created_at ASC, id ASC
			FOR UPDATE SKIP LOCKED
			LIMIT $5
		)
		UPDATE operation_tasks t
		SET status = 'leased', lease_owner = $1, lease_expires_at = $2, attempt = t.attempt + 1, started_at = COALESCE(t.started_at, $3)
		FROM candidates c WHERE t.id = c.id
		RETURNING `+prefixedColumns("t", taskColumns),
		worker, leaseUntil.UTC(), now, now, limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var claimed []domain.OperationTask
	for rows.Next() {
		task, scanErr := scanTask(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		claimed = append(claimed, task)
	}
	return claimed, rows.Err()
}

func prefixedColumns(alias, columns string) string {
	parts := strings.Split(columns, ",")
	for i, part := range parts {
		parts[i] = alias + "." + strings.TrimSpace(part)
	}
	return strings.Join(parts, ", ")
}

func (r taskRepo) SetStatus(ctx context.Context, scope domain.TenantScope, id domain.ID, status domain.OperationTaskStatus) (domain.OperationTask, error) {
	return r.transition(ctx, scope, id, status, nil, nil, nil, false)
}

func (r taskRepo) Finish(ctx context.Context, scope domain.TenantScope, id domain.ID, status domain.OperationTaskStatus, result *string, errorCode, errorMessage *string) (domain.OperationTask, error) {
	return r.transition(ctx, scope, id, status, result, errorCode, errorMessage, true)
}

func (r taskRepo) transition(ctx context.Context, scope domain.TenantScope, id domain.ID, target domain.OperationTaskStatus, result *string, errorCode, errorMessage *string, finish bool) (domain.OperationTask, error) {
	if err := scope.Validate(); err != nil {
		return domain.OperationTask{}, err
	}
	var out domain.OperationTask
	err := r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		row := tx.q().QueryRowContext(ctx, `SELECT `+taskColumns+` FROM operation_tasks WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, string(scope.TenantID), string(id))
		task, err := scanTask(row)
		if err != nil {
			return err
		}
		if err := domain.ValidateOperationTaskTransition(task.Status, target); err != nil {
			return err
		}
		now := tx.now()
		var completedAt any
		if target.IsTerminal() {
			completedAt = now
		}
		var startedAt any
		if task.StartedAt == nil && target == domain.TaskRunning {
			startedAt = now
		} else {
			startedAt = pgTimePtr(task.StartedAt)
		}
		if finish {
			res, err := tx.q().ExecContext(ctx, `UPDATE operation_tasks SET status = $1, result = $2::jsonb, error_code = $3, error_message = $4, started_at = $5, completed_at = $6
				WHERE tenant_id = $7 AND id = $8 AND status = $9`,
				string(target), pgStringPtr(result), pgStringPtr(errorCode), pgStringPtr(errorMessage),
				startedAt, completedAt, string(scope.TenantID), string(id), string(task.Status))
			if err != nil {
				return store.MapError(err)
			}
			if err := requireAffected(res); err != nil {
				return err
			}
		} else {
			res, err := tx.q().ExecContext(ctx, `UPDATE operation_tasks SET status = $1, started_at = $2 WHERE tenant_id = $3 AND id = $4 AND status = $5`,
				string(target), startedAt, string(scope.TenantID), string(id), string(task.Status))
			if err != nil {
				return store.MapError(err)
			}
			if err := requireAffected(res); err != nil {
				return err
			}
		}
		updatedRow := tx.q().QueryRowContext(ctx, `SELECT `+taskColumns+` FROM operation_tasks WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(id))
		out, err = scanTask(updatedRow)
		return err
	})
	return out, err
}

// --- agent assignments ---

type assignmentRepo struct{ s *Store }

func (s *Store) Assignments() store.AgentAssignmentRepository { return assignmentRepo{s: s} }

func (r assignmentRepo) Create(ctx context.Context, scope domain.TenantScope, assignment domain.AgentAssignment) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if assignment.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "assignment tenant does not match scope")
	}
	if err := assignment.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO agent_assignments
		(id, tenant_id, server_id, agent_id, operation_task_id, status, attempt, delivered_at, lease_expires_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		string(assignment.ID), string(assignment.TenantID), string(assignment.ServerID), string(assignment.AgentID),
		string(assignment.OperationTaskID), string(assignment.Status), assignment.Attempt,
		pgTimePtr(assignment.DeliveredAt), pgTimePtr(assignment.LeaseExpiresAt), assignment.CreatedAt.UTC())
	return store.MapError(err)
}

func (r assignmentRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.AgentAssignment, error) {
	if err := scope.Validate(); err != nil {
		return domain.AgentAssignment{}, err
	}
	var out domain.AgentAssignment
	var status string
	var delivered, leaseExpires sql.NullTime
	err := r.s.q().QueryRowContext(ctx, `SELECT id, tenant_id, server_id, agent_id, operation_task_id, status, attempt, delivered_at, lease_expires_at, created_at
		FROM agent_assignments WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(id)).Scan(
		&out.ID, &out.TenantID, &out.ServerID, &out.AgentID, &out.OperationTaskID, &status, &out.Attempt, &delivered, &leaseExpires, &out.CreatedAt)
	if err != nil {
		return out, store.MapError(err)
	}
	out.Status = domain.AgentAssignmentStatus(status)
	out.DeliveredAt = pgNullTimePtr(delivered)
	out.LeaseExpiresAt = pgNullTimePtr(leaseExpires)
	return out, nil
}

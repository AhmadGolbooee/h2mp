package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// --- helpers ---

func nullStringPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	v := ns.String
	return &v
}

func nullTimePtr(ns sql.NullString) (*time.Time, error) {
	if !ns.Valid || ns.String == "" {
		return nil, nil
	}
	t, err := parseTS(ns.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func nullIDPtr(ns sql.NullString) *domain.ID {
	if !ns.Valid || ns.String == "" {
		return nil
	}
	v := domain.ID(ns.String)
	return &v
}

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullableID(id domain.ID) any {
	if id == "" {
		return nil
	}
	return string(id)
}

func nullableIDPtr(id *domain.ID) any {
	if id == nil || *id == "" {
		return nil
	}
	return string(*id)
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
		VALUES (?, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(installation.ID), string(installation.Profile), installation.InstanceName, installation.ProductVersion,
		installation.SchemaVersion, installation.Timezone, installation.Settings, formatNullableTS(installation.BootstrapCompletedAt),
		formatTS(installation.CreatedAt), formatTS(installation.UpdatedAt))
	return store.MapError(err)
}

func (r installationRepo) Get(ctx context.Context) (domain.Installation, error) {
	var out domain.Installation
	var profile, created, updated string
	var bootstrap sql.NullString
	err := r.s.q().QueryRowContext(ctx, `SELECT id, profile, instance_name, product_version, schema_version, timezone, settings,
		bootstrap_completed_at, created_at, updated_at FROM installation WHERE singleton_key = 1`).Scan(
		&out.ID, &profile, &out.InstanceName, &out.ProductVersion, &out.SchemaVersion, &out.Timezone, &out.Settings,
		&bootstrap, &created, &updated)
	if err != nil {
		return out, store.MapError(err)
	}
	out.SingletonKey = 1
	out.Profile = domain.InstallationProfile(profile)
	out.BootstrapCompletedAt, err = nullTimePtr(bootstrap)
	if err != nil {
		return out, err
	}
	if out.CreatedAt, err = parseTS(created); err != nil {
		return out, err
	}
	if out.UpdatedAt, err = parseTS(updated); err != nil {
		return out, err
	}
	return out, nil
}

func (r installationRepo) Update(ctx context.Context, installation domain.Installation) error {
	if err := installation.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE installation SET profile=?, instance_name=?, product_version=?, schema_version=?,
		timezone=?, settings=?, bootstrap_completed_at=?, updated_at=? WHERE id=?`,
		string(installation.Profile), installation.InstanceName, installation.ProductVersion, installation.SchemaVersion,
		installation.Timezone, installation.Settings, formatNullableTS(installation.BootstrapCompletedAt),
		formatTS(installation.UpdatedAt), string(installation.ID))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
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

// --- tenants ---

type tenantRepo struct{ s *Store }

func (s *Store) Tenants() store.TenantRepository { return tenantRepo{s: s} }

func (r tenantRepo) Create(ctx context.Context, tenant domain.Tenant) error {
	if err := tenant.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO tenants (id, slug, name, status, settings, created_at, updated_at, deleted_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		string(tenant.ID), tenant.Slug, tenant.Name, string(tenant.Status), tenant.Settings,
		formatTS(tenant.CreatedAt), formatTS(tenant.UpdatedAt), formatNullableTS(tenant.DeletedAt))
	return store.MapError(err)
}

func (r tenantRepo) scan(row interface{ Scan(...any) error }) (domain.Tenant, error) {
	var out domain.Tenant
	var status, created, updated string
	var deleted sql.NullString
	if err := row.Scan(&out.ID, &out.Slug, &out.Name, &status, &out.Settings, &created, &updated, &deleted); err != nil {
		return out, store.MapError(err)
	}
	out.Status = domain.TenantStatus(status)
	var err error
	if out.CreatedAt, err = parseTS(created); err != nil {
		return out, err
	}
	if out.UpdatedAt, err = parseTS(updated); err != nil {
		return out, err
	}
	if out.DeletedAt, err = nullTimePtr(deleted); err != nil {
		return out, err
	}
	return out, nil
}

func (r tenantRepo) Get(ctx context.Context, id domain.ID) (domain.Tenant, error) {
	row := r.s.q().QueryRowContext(ctx, `SELECT id, slug, name, status, settings, created_at, updated_at, deleted_at FROM tenants WHERE id = ?`, string(id))
	return r.scan(row)
}

func (r tenantRepo) GetBySlug(ctx context.Context, slug string) (domain.Tenant, error) {
	row := r.s.q().QueryRowContext(ctx, `SELECT id, slug, name, status, settings, created_at, updated_at, deleted_at FROM tenants WHERE slug = ?`, slug)
	return r.scan(row)
}

func (r tenantRepo) List(ctx context.Context) ([]domain.Tenant, error) {
	rows, err := r.s.q().QueryContext(ctx, `SELECT id, slug, name, status, settings, created_at, updated_at, deleted_at FROM tenants ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.Tenant
	for rows.Next() {
		item, scanErr := r.scan(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r tenantRepo) Update(ctx context.Context, tenant domain.Tenant) error {
	if err := tenant.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE tenants SET slug=?, name=?, status=?, settings=?, updated_at=?, deleted_at=? WHERE id=?`,
		tenant.Slug, tenant.Name, string(tenant.Status), tenant.Settings, formatTS(tenant.UpdatedAt), formatNullableTS(tenant.DeletedAt), string(tenant.ID))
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
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO administrators
		(id, tenant_id, username, email, display_name, password_hash, password_changed_at, status, totp_enabled,
		 totp_secret_ciphertext, totp_last_counter, failed_login_count, locked_until, last_login_at, locale,
		 must_change_password, bootstrap_expires_at, created_at, updated_at, deleted_at, version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(admin.ID), string(admin.TenantID), admin.Username, nullableStringPtr(admin.Email), admin.DisplayName,
		admin.PasswordHash, formatNullableTS(admin.PasswordChangedAt), string(admin.Status), boolToInt(admin.TOTPEnabled),
		nullableBytes(admin.TOTPSecretCiphertext), nullableInt64Ptr(admin.TOTPLastCounter), admin.FailedLoginCount,
		formatNullableTS(admin.LockedUntil), formatNullableTS(admin.LastLoginAt), admin.Locale,
		boolToInt(admin.MustChangePassword), formatNullableTS(admin.BootstrapExpiresAt),
		formatTS(admin.CreatedAt), formatTS(admin.UpdatedAt), formatNullableTS(admin.DeletedAt), int64(admin.Version))
	return store.MapError(err)
}

func nullableStringPtr(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableInt64Ptr(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableBytes(value []byte) any {
	if value == nil {
		return nil
	}
	return value
}

func scanAdministrator(row interface{ Scan(...any) error }) (domain.Administrator, error) {
	var out domain.Administrator
	var email, passwordChanged, lockedUntil, lastLogin, deleted, bootstrapExpires sql.NullString
	var status, locale, created, updated string
	var totpEnabled, mustChange int
	var totpCounter sql.NullInt64
	var version int64
	if err := row.Scan(&out.ID, &out.TenantID, &out.Username, &email, &out.DisplayName, &out.PasswordHash,
		&passwordChanged, &status, &totpEnabled, &out.TOTPSecretCiphertext, &totpCounter,
		&out.FailedLoginCount, &lockedUntil, &lastLogin, &locale, &mustChange, &bootstrapExpires,
		&created, &updated, &deleted, &version); err != nil {
		return out, store.MapError(err)
	}
	out.Email = nullStringPtr(email)
	out.Status = domain.AdministratorStatus(status)
	out.TOTPEnabled = totpEnabled != 0
	out.MustChangePassword = mustChange != 0
	if totpCounter.Valid {
		v := totpCounter.Int64
		out.TOTPLastCounter = &v
	}
	out.Locale = locale
	out.Version = domain.Version(version)
	var err error
	if out.PasswordChangedAt, err = nullTimePtr(passwordChanged); err != nil {
		return out, err
	}
	if out.LockedUntil, err = nullTimePtr(lockedUntil); err != nil {
		return out, err
	}
	if out.LastLoginAt, err = nullTimePtr(lastLogin); err != nil {
		return out, err
	}
	if out.BootstrapExpiresAt, err = nullTimePtr(bootstrapExpires); err != nil {
		return out, err
	}
	if out.DeletedAt, err = nullTimePtr(deleted); err != nil {
		return out, err
	}
	if out.CreatedAt, err = parseTS(created); err != nil {
		return out, err
	}
	if out.UpdatedAt, err = parseTS(updated); err != nil {
		return out, err
	}
	return out, nil
}

const administratorColumns = `id, tenant_id, username, email, display_name, password_hash, password_changed_at, status, totp_enabled,
 totp_secret_ciphertext, totp_last_counter, failed_login_count, locked_until, last_login_at, locale, must_change_password, bootstrap_expires_at, created_at, updated_at, deleted_at, version`

func (r administratorRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.Administrator, error) {
	if err := scope.Validate(); err != nil {
		return domain.Administrator{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+administratorColumns+` FROM administrators WHERE tenant_id = ? AND id = ?`, string(scope.TenantID), string(id))
	return scanAdministrator(row)
}

func (r administratorRepo) GetByUsername(ctx context.Context, scope domain.TenantScope, username string) (domain.Administrator, error) {
	if err := scope.Validate(); err != nil {
		return domain.Administrator{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+administratorColumns+` FROM administrators WHERE tenant_id = ? AND username = ?`, string(scope.TenantID), username)
	return scanAdministrator(row)
}

func (r administratorRepo) Update(ctx context.Context, scope domain.TenantScope, admin domain.Administrator) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if admin.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "administrator tenant does not match scope")
	}
	if err := admin.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE administrators SET
		username=?, email=?, display_name=?, password_hash=?, password_changed_at=?, status=?, totp_enabled=?,
		totp_secret_ciphertext=?, totp_last_counter=?, failed_login_count=?, locked_until=?, last_login_at=?, locale=?,
		must_change_password=?, bootstrap_expires_at=?, updated_at=?, deleted_at=?, version=?
		WHERE tenant_id = ? AND id = ? AND version = ?`,
		admin.Username, nullableStringPtr(admin.Email), admin.DisplayName, admin.PasswordHash,
		formatNullableTS(admin.PasswordChangedAt), string(admin.Status), boolToInt(admin.TOTPEnabled),
		nullableBytes(admin.TOTPSecretCiphertext), nullableInt64Ptr(admin.TOTPLastCounter), admin.FailedLoginCount,
		formatNullableTS(admin.LockedUntil), formatNullableTS(admin.LastLoginAt), admin.Locale,
		boolToInt(admin.MustChangePassword), formatNullableTS(admin.BootstrapExpiresAt),
		formatTS(admin.UpdatedAt), formatNullableTS(admin.DeletedAt), int64(admin.Version),
		string(scope.TenantID), string(admin.ID), int64(admin.Version-1))
	if err != nil {
		return store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		// Distinguish missing from version conflict.
		var existing int64
		err := r.s.q().QueryRowContext(ctx, `SELECT version FROM administrators WHERE tenant_id = ? AND id = ?`, string(scope.TenantID), string(admin.ID)).Scan(&existing)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NotFoundError("administrator not found")
		}
		if err != nil {
			return store.MapError(err)
		}
		return domain.ConflictError("administrator version conflict")
	}
	return nil
}

func (r administratorRepo) List(ctx context.Context, scope domain.TenantScope) ([]domain.Administrator, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+administratorColumns+` FROM administrators WHERE tenant_id = ? ORDER BY created_at DESC, id DESC`, string(scope.TenantID))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.Administrator
	for rows.Next() {
		admin, scanErr := scanAdministrator(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, admin)
	}
	return out, rows.Err()
}

func (r administratorRepo) ReplaceRecoveryCodes(ctx context.Context, scope domain.TenantScope, adminID domain.ID, codeHashes []string, createdAt time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	return r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		if _, err := tx.q().ExecContext(ctx, `DELETE FROM admin_recovery_codes WHERE tenant_id = ? AND administrator_id = ?`, string(scope.TenantID), string(adminID)); err != nil {
			return store.MapError(err)
		}
		for _, hash := range codeHashes {
			id, err := tx.nextID()
			if err != nil {
				return err
			}
			if _, err := tx.q().ExecContext(ctx, `INSERT INTO admin_recovery_codes (id, tenant_id, administrator_id, code_hash, created_at) VALUES (?, ?, ?, ?, ?)`,
				string(id), string(scope.TenantID), string(adminID), hash, formatTS(createdAt)); err != nil {
				return store.MapError(err)
			}
		}
		return nil
	})
}

func (r administratorRepo) ConsumeRecoveryCode(ctx context.Context, scope domain.TenantScope, adminID domain.ID, codeHash string, usedAt time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE admin_recovery_codes SET used_at = ? WHERE tenant_id = ? AND administrator_id = ? AND code_hash = ? AND used_at IS NULL`,
		formatTS(usedAt), string(scope.TenantID), string(adminID), codeHash)
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r administratorRepo) DeleteRecoveryCodes(ctx context.Context, scope domain.TenantScope, adminID domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `DELETE FROM admin_recovery_codes WHERE tenant_id = ? AND administrator_id = ?`, string(scope.TenantID), string(adminID))
	return store.MapError(err)
}

func (r administratorRepo) CountUnusedRecoveryCodes(ctx context.Context, scope domain.TenantScope, adminID domain.ID) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	var count int
	if err := r.s.q().QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_recovery_codes WHERE tenant_id = ? AND administrator_id = ? AND used_at IS NULL`, string(scope.TenantID), string(adminID)).Scan(&count); err != nil {
		return 0, store.MapError(err)
	}
	return count, nil
}

// --- roles, permissions, bindings ---

type roleRepo struct{ s *Store }

func (s *Store) Roles() store.RoleRepository { return roleRepo{s: s} }

func (r roleRepo) CreateRole(ctx context.Context, role domain.Role) error {
	if err := role.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO roles (id, tenant_id, name, description, is_builtin) VALUES (?, ?, ?, ?, ?)`,
		string(role.ID), nullIDValue(role.TenantID), role.Name, role.Description, boolToInt(role.IsBuiltin))
	return store.MapError(err)
}

func (r roleRepo) GetRole(ctx context.Context, roleID domain.ID) (domain.Role, error) {
	var out domain.Role
	var tenant sql.NullString
	var builtin int
	err := r.s.q().QueryRowContext(ctx, `SELECT id, tenant_id, name, description, is_builtin FROM roles WHERE id = ?`, string(roleID)).Scan(
		&out.ID, &tenant, &out.Name, &out.Description, &builtin)
	if err != nil {
		return out, store.MapError(err)
	}
	out.TenantID = nullIDPtr(tenant)
	out.IsBuiltin = builtin != 0
	return out, nil
}

func (r roleRepo) CreatePermission(ctx context.Context, permission domain.Permission) error {
	if err := permission.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO permissions (id, code, description, category) VALUES (?, ?, ?, ?)`,
		string(permission.ID), permission.Code, permission.Description, permission.Category)
	return store.MapError(err)
}

func (r roleRepo) GetPermissionByCode(ctx context.Context, code string) (domain.Permission, error) {
	var out domain.Permission
	err := r.s.q().QueryRowContext(ctx, `SELECT id, code, description, category FROM permissions WHERE code = ?`, code).Scan(
		&out.ID, &out.Code, &out.Description, &out.Category)
	if err != nil {
		return out, store.MapError(err)
	}
	return out, nil
}

func (r roleRepo) GrantPermission(ctx context.Context, roleID, permissionID domain.ID, createdAt time.Time) error {
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO role_permissions (role_id, permission_id, created_at) VALUES (?, ?, ?)`,
		string(roleID), string(permissionID), formatTS(createdAt))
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
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO role_bindings (id, tenant_id, administrator_id, role_id, created_at, created_by) VALUES (?, ?, ?, ?, ?, ?)`,
		string(binding.ID), string(binding.TenantID), string(binding.AdministratorID), string(binding.RoleID), formatTS(binding.CreatedAt), nullIDValue(binding.CreatedBy))
	return store.MapError(err)
}

func (r roleRepo) UpdateRole(ctx context.Context, role domain.Role) error {
	if err := role.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE roles SET name = ?, description = ? WHERE id = ?`,
		role.Name, role.Description, string(role.ID))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r roleRepo) DeleteRole(ctx context.Context, roleID domain.ID) error {
	res, err := r.s.q().ExecContext(ctx, `DELETE FROM roles WHERE id = ?`, string(roleID))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r roleRepo) ListRoles(ctx context.Context, scope *domain.TenantScope) ([]domain.Role, error) {
	var rows *sql.Rows
	var err error
	if scope == nil {
		rows, err = r.s.q().QueryContext(ctx, `SELECT id, tenant_id, name, description, is_builtin FROM roles WHERE tenant_id IS NULL ORDER BY name`)
	} else {
		if err := scope.Validate(); err != nil {
			return nil, err
		}
		rows, err = r.s.q().QueryContext(ctx, `SELECT id, tenant_id, name, description, is_builtin FROM roles WHERE tenant_id = ? ORDER BY name`, string(scope.TenantID))
	}
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.Role
	for rows.Next() {
		var role domain.Role
		var tenant sql.NullString
		var builtin int
		if err := rows.Scan(&role.ID, &tenant, &role.Name, &role.Description, &builtin); err != nil {
			return nil, store.MapError(err)
		}
		role.TenantID = nullIDPtr(tenant)
		role.IsBuiltin = builtin != 0
		out = append(out, role)
	}
	return out, rows.Err()
}

func (r roleRepo) ListPermissions(ctx context.Context) ([]domain.Permission, error) {
	rows, err := r.s.q().QueryContext(ctx, `SELECT id, code, description, category FROM permissions ORDER BY code`)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.Permission
	for rows.Next() {
		var p domain.Permission
		if err := rows.Scan(&p.ID, &p.Code, &p.Description, &p.Category); err != nil {
			return nil, store.MapError(err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r roleRepo) ClearRolePermissions(ctx context.Context, roleID domain.ID) error {
	_, err := r.s.q().ExecContext(ctx, `DELETE FROM role_permissions WHERE role_id = ?`, string(roleID))
	return store.MapError(err)
}

func (r roleRepo) ListRolePermissionCodes(ctx context.Context, roleID domain.ID) ([]string, error) {
	rows, err := r.s.q().QueryContext(ctx, `SELECT p.code FROM role_permissions rp JOIN permissions p ON p.id = rp.permission_id WHERE rp.role_id = ? ORDER BY p.code`, string(roleID))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, store.MapError(err)
		}
		out = append(out, code)
	}
	return out, rows.Err()
}

func (r roleRepo) ListAdministratorPermissions(ctx context.Context, scope domain.TenantScope, adminID domain.ID) ([]string, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT DISTINCT p.code
		FROM role_bindings rb
		JOIN role_permissions rp ON rp.role_id = rb.role_id
		JOIN permissions p ON p.id = rp.permission_id
		WHERE rb.tenant_id = ? AND rb.administrator_id = ?
		ORDER BY p.code`, string(scope.TenantID), string(adminID))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, store.MapError(err)
		}
		out = append(out, code)
	}
	return out, rows.Err()
}

func (r roleRepo) LockTenantRoles(ctx context.Context, scope domain.TenantScope) error {
	// SQLite write transactions use BEGIN IMMEDIATE and are serialized within
	// the single control-plane process; no additional lock is required.
	return scope.Validate()
}

func (r roleRepo) ListAdministratorRoleIDs(ctx context.Context, scope domain.TenantScope, adminID domain.ID) ([]domain.ID, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT role_id FROM role_bindings WHERE tenant_id = ? AND administrator_id = ? ORDER BY role_id`,
		string(scope.TenantID), string(adminID))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.ID
	for rows.Next() {
		var id domain.ID
		if err := rows.Scan(&id); err != nil {
			return nil, store.MapError(err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (r roleRepo) ReplaceAdministratorRoles(ctx context.Context, scope domain.TenantScope, adminID domain.ID, roleIDs []domain.ID, now time.Time, createdBy *domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	return r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		if _, err := tx.q().ExecContext(ctx, `DELETE FROM role_bindings WHERE tenant_id = ? AND administrator_id = ?`,
			string(scope.TenantID), string(adminID)); err != nil {
			return store.MapError(err)
		}
		seen := make(map[domain.ID]bool, len(roleIDs))
		for _, roleID := range roleIDs {
			if seen[roleID] {
				continue
			}
			seen[roleID] = true
			id, err := tx.nextID()
			if err != nil {
				return err
			}
			if _, err := tx.q().ExecContext(ctx, `INSERT INTO role_bindings (id, tenant_id, administrator_id, role_id, created_at, created_by) VALUES (?, ?, ?, ?, ?, ?)`,
				string(id), string(scope.TenantID), string(adminID), string(roleID), formatTS(now.UTC()), nullIDValue(createdBy)); err != nil {
				return store.MapError(err)
			}
		}
		return nil
	})
}

func (r roleRepo) CountRoleHolders(ctx context.Context, scope domain.TenantScope, roleID domain.ID) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	var count int
	err := r.s.q().QueryRowContext(ctx, `SELECT COUNT(*)
		FROM role_bindings rb
		JOIN administrators a ON a.id = rb.administrator_id AND a.tenant_id = rb.tenant_id
		WHERE rb.tenant_id = ? AND rb.role_id = ? AND a.status = 'active' AND a.deleted_at IS NULL`,
		string(scope.TenantID), string(roleID)).Scan(&count)
	if err != nil {
		return 0, store.MapError(err)
	}
	return count, nil
}

func (r roleRepo) CountRoleBindings(ctx context.Context, scope domain.TenantScope, roleID domain.ID) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	var count int
	err := r.s.q().QueryRowContext(ctx, `SELECT COUNT(*) FROM role_bindings WHERE tenant_id = ? AND role_id = ?`,
		string(scope.TenantID), string(roleID)).Scan(&count)
	if err != nil {
		return 0, store.MapError(err)
	}
	return count, nil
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
		(id, tenant_id, administrator_id, token_hash, csrf_secret_hash, created_at, last_used_at, expires_at, idle_expires_at, revoked_at, ip_hash, user_agent, auth_method, ip, step_up_expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(session.ID), string(session.TenantID), string(session.AdministratorID), session.TokenHash,
		nullableStringPtr(session.CSRFSecretHash), formatTS(session.CreatedAt), formatTS(session.LastUsedAt),
		formatTS(session.ExpiresAt), formatTS(session.IdleExpiresAt), formatNullableTS(session.RevokedAt),
		nullableStringPtr(session.IPHash), session.UserAgent, string(session.AuthMethod), nullableStringPtr(session.IP),
		formatNullableTS(session.StepUpExpiresAt))
	return store.MapError(err)
}

const sessionColumns = `id, tenant_id, administrator_id, token_hash, csrf_secret_hash, created_at, last_used_at,
 expires_at, idle_expires_at, revoked_at, ip_hash, user_agent, auth_method, ip, step_up_expires_at`

func scanSession(row interface{ Scan(...any) error }) (domain.AdminSession, error) {
	var out domain.AdminSession
	var csrfHash, ipHash, ip, stepUp sql.NullString
	var created, lastUsed, expires, idleExpires string
	var revoked sql.NullString
	var authMethod string
	err := row.Scan(&out.ID, &out.TenantID, &out.AdministratorID, &out.TokenHash, &csrfHash, &created, &lastUsed, &expires, &idleExpires,
		&revoked, &ipHash, &out.UserAgent, &authMethod, &ip, &stepUp)
	if err != nil {
		return out, store.MapError(err)
	}
	out.CSRFSecretHash = nullStringPtr(csrfHash)
	out.IPHash = nullStringPtr(ipHash)
	if out.StepUpExpiresAt, err = nullTimePtr(stepUp); err != nil {
		return out, err
	}
	out.IP = nullStringPtr(ip)
	out.AuthMethod = domain.SessionAuthMethod(authMethod)
	if out.CreatedAt, err = parseTS(created); err != nil {
		return out, err
	}
	if out.LastUsedAt, err = parseTS(lastUsed); err != nil {
		return out, err
	}
	if out.ExpiresAt, err = parseTS(expires); err != nil {
		return out, err
	}
	if out.IdleExpiresAt, err = parseTS(idleExpires); err != nil {
		return out, err
	}
	if out.RevokedAt, err = nullTimePtr(revoked); err != nil {
		return out, err
	}
	return out, nil
}

func (r sessionRepo) GetByTokenHash(ctx context.Context, tokenHash string) (domain.AdminSession, error) {
	row := r.s.q().QueryRowContext(ctx, `SELECT `+sessionColumns+` FROM admin_sessions WHERE token_hash = ?`, tokenHash)
	return scanSession(row)
}

func (r sessionRepo) GetByID(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.AdminSession, error) {
	if err := scope.Validate(); err != nil {
		return domain.AdminSession{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+sessionColumns+` FROM admin_sessions WHERE tenant_id = ? AND id = ?`, string(scope.TenantID), string(id))
	return scanSession(row)
}

func (r sessionRepo) ListByAdministrator(ctx context.Context, scope domain.TenantScope, adminID domain.ID) ([]domain.AdminSession, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+sessionColumns+` FROM admin_sessions WHERE tenant_id = ? AND administrator_id = ? ORDER BY created_at DESC, id DESC`,
		string(scope.TenantID), string(adminID))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.AdminSession
	for rows.Next() {
		session, scanErr := scanSession(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, session)
	}
	return out, rows.Err()
}

func (r sessionRepo) UpdateLastUsed(ctx context.Context, scope domain.TenantScope, id domain.ID, lastUsed, idleExpiresAt time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE admin_sessions SET last_used_at = ?, idle_expires_at = ? WHERE tenant_id = ? AND id = ? AND revoked_at IS NULL`,
		formatTS(lastUsed), formatTS(idleExpiresAt), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r sessionRepo) Revoke(ctx context.Context, scope domain.TenantScope, id domain.ID, revokedAt time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE admin_sessions SET revoked_at = ?, step_up_expires_at = NULL WHERE tenant_id = ? AND id = ? AND revoked_at IS NULL`,
		formatTS(revokedAt), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r sessionRepo) RevokeAllForAdministrator(ctx context.Context, scope domain.TenantScope, adminID domain.ID, revokedAt time.Time, exceptID *domain.ID) (int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	var res sql.Result
	var err error
	if exceptID != nil {
		res, err = r.s.q().ExecContext(ctx, `UPDATE admin_sessions SET revoked_at = ?, step_up_expires_at = NULL WHERE tenant_id = ? AND administrator_id = ? AND revoked_at IS NULL AND id <> ?`,
			formatTS(revokedAt), string(scope.TenantID), string(adminID), string(*exceptID))
	} else {
		res, err = r.s.q().ExecContext(ctx, `UPDATE admin_sessions SET revoked_at = ?, step_up_expires_at = NULL WHERE tenant_id = ? AND administrator_id = ? AND revoked_at IS NULL`,
			formatTS(revokedAt), string(scope.TenantID), string(adminID))
	}
	if err != nil {
		return 0, store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, nil
}

func (r sessionRepo) RotateToken(ctx context.Context, scope domain.TenantScope, id domain.ID, newTokenHash, newCSRFSecretHash string, now, expiresAt, idleExpiresAt time.Time) (domain.AdminSession, error) {
	if err := scope.Validate(); err != nil {
		return domain.AdminSession{}, err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE admin_sessions SET token_hash = ?, csrf_secret_hash = ?, last_used_at = ?, expires_at = ?, idle_expires_at = ?, step_up_expires_at = NULL
		WHERE tenant_id = ? AND id = ? AND revoked_at IS NULL`,
		newTokenHash, newCSRFSecretHash, formatTS(now), formatTS(expiresAt), formatTS(idleExpiresAt), string(scope.TenantID), string(id))
	if err != nil {
		return domain.AdminSession{}, store.MapError(err)
	}
	if err := requireAffected(res); err != nil {
		return domain.AdminSession{}, err
	}
	return r.GetByID(ctx, scope, id)
}

func (r sessionRepo) SetStepUpExpiresAt(ctx context.Context, scope domain.TenantScope, id domain.ID, expiresAt *time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE admin_sessions SET step_up_expires_at = ? WHERE tenant_id = ? AND id = ? AND revoked_at IS NULL`,
		formatNullableTS(expiresAt), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

// --- TOTP challenges ---

type challengeRepo struct{ s *Store }

func (s *Store) Challenges() store.ChallengeRepository { return challengeRepo{s: s} }

func (r challengeRepo) Create(ctx context.Context, scope domain.TenantScope, challenge domain.TOTPChallenge) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if challenge.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "challenge tenant does not match scope")
	}
	if err := challenge.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO admin_totp_challenges
		(id, tenant_id, administrator_id, challenge_hash, expires_at, attempts_remaining, consumed_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		string(challenge.ID), string(challenge.TenantID), string(challenge.AdministratorID), challenge.ChallengeHash,
		formatTS(challenge.ExpiresAt), challenge.AttemptsRemaining, formatNullableTS(challenge.ConsumedAt), formatTS(challenge.CreatedAt))
	return store.MapError(err)
}

func scanChallenge(row interface{ Scan(...any) error }) (domain.TOTPChallenge, error) {
	var out domain.TOTPChallenge
	var expires, created string
	var consumed sql.NullString
	if err := row.Scan(&out.ID, &out.TenantID, &out.AdministratorID, &out.ChallengeHash, &expires, &out.AttemptsRemaining, &consumed, &created); err != nil {
		return out, store.MapError(err)
	}
	var err error
	if out.ExpiresAt, err = parseTS(expires); err != nil {
		return out, err
	}
	if out.CreatedAt, err = parseTS(created); err != nil {
		return out, err
	}
	if out.ConsumedAt, err = nullTimePtr(consumed); err != nil {
		return out, err
	}
	return out, nil
}

func (r challengeRepo) GetByHash(ctx context.Context, challengeHash string) (domain.TOTPChallenge, error) {
	row := r.s.q().QueryRowContext(ctx, `SELECT id, tenant_id, administrator_id, challenge_hash, expires_at, attempts_remaining, consumed_at, created_at
		FROM admin_totp_challenges WHERE challenge_hash = ?`, challengeHash)
	return scanChallenge(row)
}

func (r challengeRepo) Consume(ctx context.Context, scope domain.TenantScope, id domain.ID, consumedAt time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE admin_totp_challenges SET consumed_at = ? WHERE tenant_id = ? AND id = ? AND consumed_at IS NULL`,
		formatTS(consumedAt), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r challengeRepo) DecrementAttempts(ctx context.Context, scope domain.TenantScope, id domain.ID) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	var remaining int
	err := r.s.q().QueryRowContext(ctx, `UPDATE admin_totp_challenges SET attempts_remaining = attempts_remaining - 1
		WHERE tenant_id = ? AND id = ? AND attempts_remaining > 0 AND consumed_at IS NULL
		RETURNING attempts_remaining`, string(scope.TenantID), string(id)).Scan(&remaining)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, store.MapError(err)
	}
	return remaining, nil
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
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(key.ID), string(key.TenantID), string(key.AdministratorID), key.Name, key.Prefix, key.KeyHash,
		string(scopes), formatNullableTS(key.ExpiresAt), formatNullableTS(key.LastUsedAt), nullableStringPtr(key.LastUsedIPHash),
		formatNullableTS(key.RevokedAt), nullableStringPtr(key.RevokedReason), formatTS(key.CreatedAt))
	return store.MapError(err)
}

func scanAPIKey(row interface{ Scan(...any) error }) (domain.APIKey, error) {
	var out domain.APIKey
	var scopes string
	var expires, lastUsed, revoked sql.NullString
	var lastIP, revokedReason sql.NullString
	var created string
	if err := row.Scan(&out.ID, &out.TenantID, &out.AdministratorID, &out.Name, &out.Prefix, &out.KeyHash, &scopes,
		&expires, &lastUsed, &lastIP, &revoked, &revokedReason, &created); err != nil {
		return out, store.MapError(err)
	}
	if err := json.Unmarshal([]byte(scopes), &out.Scopes); err != nil {
		return out, fmt.Errorf("decode api key scopes: %w", err)
	}
	out.LastUsedIPHash = nullStringPtr(lastIP)
	out.RevokedReason = nullStringPtr(revokedReason)
	var err error
	if out.ExpiresAt, err = nullTimePtr(expires); err != nil {
		return out, err
	}
	if out.LastUsedAt, err = nullTimePtr(lastUsed); err != nil {
		return out, err
	}
	if out.RevokedAt, err = nullTimePtr(revoked); err != nil {
		return out, err
	}
	if out.CreatedAt, err = parseTS(created); err != nil {
		return out, err
	}
	return out, nil
}

const apiKeyColumns = `id, tenant_id, administrator_id, name, prefix, key_hash, scopes, expires_at, last_used_at, last_used_ip_hash, revoked_at, revoked_reason, created_at`

func (r apiKeyRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.APIKey, error) {
	if err := scope.Validate(); err != nil {
		return domain.APIKey{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+apiKeyColumns+` FROM api_keys WHERE tenant_id = ? AND id = ?`, string(scope.TenantID), string(id))
	return scanAPIKey(row)
}

func (r apiKeyRepo) GetByPrefix(ctx context.Context, prefix string) (domain.APIKey, error) {
	row := r.s.q().QueryRowContext(ctx, `SELECT `+apiKeyColumns+` FROM api_keys WHERE prefix = ?`, prefix)
	return scanAPIKey(row)
}

func (r apiKeyRepo) List(ctx context.Context, scope domain.TenantScope, administratorID *domain.ID) ([]domain.APIKey, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	var rows *sql.Rows
	var err error
	if administratorID != nil {
		rows, err = r.s.q().QueryContext(ctx, `SELECT `+apiKeyColumns+` FROM api_keys WHERE tenant_id = ? AND administrator_id = ? ORDER BY created_at DESC, id DESC`, string(scope.TenantID), string(*administratorID))
	} else {
		rows, err = r.s.q().QueryContext(ctx, `SELECT `+apiKeyColumns+` FROM api_keys WHERE tenant_id = ? ORDER BY created_at DESC, id DESC`, string(scope.TenantID))
	}
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.APIKey
	for rows.Next() {
		key, scanErr := scanAPIKey(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, key)
	}
	return out, rows.Err()
}

func (r apiKeyRepo) MarkUsed(ctx context.Context, scope domain.TenantScope, id domain.ID, usedAt time.Time, ipHash *string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE api_keys SET last_used_at = ?, last_used_ip_hash = ? WHERE tenant_id = ? AND id = ?`,
		formatTS(usedAt), nullableStringPtr(ipHash), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r apiKeyRepo) Revoke(ctx context.Context, scope domain.TenantScope, id domain.ID, revokedAt time.Time, reason *string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE api_keys SET revoked_at = ?, revoked_reason = ? WHERE tenant_id = ? AND id = ? AND revoked_at IS NULL`,
		formatTS(revokedAt), nullableStringPtr(reason), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func scanAssignment(row interface{ Scan(...any) error }) (domain.AgentAssignment, error) {
	var out domain.AgentAssignment
	var status, created string
	var delivered, leaseExpires sql.NullString
	if err := row.Scan(&out.ID, &out.TenantID, &out.ServerID, &out.AgentID, &out.OperationTaskID, &status, &out.Attempt, &delivered, &leaseExpires, &created); err != nil {
		return out, store.MapError(err)
	}
	out.Status = domain.AgentAssignmentStatus(status)
	var err error
	if out.DeliveredAt, err = nullTimePtr(delivered); err != nil {
		return out, err
	}
	if out.LeaseExpiresAt, err = nullTimePtr(leaseExpires); err != nil {
		return out, err
	}
	if out.CreatedAt, err = parseTS(created); err != nil {
		return out, err
	}
	return out, nil
}

func (r assignmentRepo) GetByTaskAttempt(ctx context.Context, scope domain.TenantScope, taskID domain.ID, attempt int) (domain.AgentAssignment, error) {
	if err := scope.Validate(); err != nil {
		return domain.AgentAssignment{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT id, tenant_id, server_id, agent_id, operation_task_id, status, attempt, delivered_at, lease_expires_at, created_at
		FROM agent_assignments WHERE tenant_id = ? AND operation_task_id = ? AND attempt = ?`, string(scope.TenantID), string(taskID), attempt)
	return scanAssignment(row)
}

func (r assignmentRepo) UpdateStatus(ctx context.Context, scope domain.TenantScope, id domain.ID, status domain.AgentAssignmentStatus, deliveredAt, leaseExpiresAt *time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if !status.Valid() {
		return domain.ValidationError("status", "invalid assignment status")
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE agent_assignments SET status = ?, delivered_at = ?, lease_expires_at = ?
		WHERE tenant_id = ? AND id = ?`, string(status), formatNullableTS(deliveredAt), formatNullableTS(leaseExpiresAt), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r assignmentRepo) ListByTask(ctx context.Context, scope domain.TenantScope, taskID domain.ID) ([]domain.AgentAssignment, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT id, tenant_id, server_id, agent_id, operation_task_id, status, attempt, delivered_at, lease_expires_at, created_at
		FROM agent_assignments WHERE tenant_id = ? AND operation_task_id = ? ORDER BY attempt ASC, created_at ASC`, string(scope.TenantID), string(taskID))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.AgentAssignment
	for rows.Next() {
		assignment, scanErr := scanAssignment(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, assignment)
	}
	return out, rows.Err()
}

// --- local Mode A agent identity ---

type localAgentRepo struct{ s *Store }

func (s *Store) LocalAgents() store.LocalAgentRepository { return localAgentRepo{s: s} }

const localAgentColumns = `a.tenant_id, s.id, a.id, s.name, a.status, a.protocol_version, a.agent_version, a.capabilities, a.os, a.arch, a.clock_offset_ms, a.buffer_depth_bytes, a.last_heartbeat_at, s.created_at, a.updated_at`

func scanLocalAgent(row interface{ Scan(...any) error }) (domain.LocalAgent, error) {
	var out domain.LocalAgent
	var caps string
	var clock sql.NullInt64
	var lastHeartbeat sql.NullString
	var created, updated string
	if err := row.Scan(&out.TenantID, &out.ServerID, &out.AgentID, &out.ServerName, &out.Status, &out.ProtocolVersion,
		&out.AgentVersion, &caps, &out.OS, &out.Arch, &clock, &out.BufferDepthBytes, &lastHeartbeat, &created, &updated); err != nil {
		return out, store.MapError(err)
	}
	if err := json.Unmarshal([]byte(caps), &out.Capabilities); err != nil {
		return out, fmt.Errorf("decode agent capabilities: %w", err)
	}
	if clock.Valid {
		v := clock.Int64
		out.ClockOffsetMS = &v
	}
	var err error
	if out.LastHeartbeatAt, err = nullTimePtr(lastHeartbeat); err != nil {
		return out, err
	}
	if out.CreatedAt, err = parseTS(created); err != nil {
		return out, err
	}
	if out.UpdatedAt, err = parseTS(updated); err != nil {
		return out, err
	}
	return out, nil
}

func decodeCapabilitiesJSON(raw []byte) []string {
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func (r localAgentRepo) EnsureLocalAgent(ctx context.Context, scope domain.TenantScope, serverName, protocolVersion, agentVersion, osName, arch string, capabilities []string) (domain.LocalAgent, error) {
	if err := scope.Validate(); err != nil {
		return domain.LocalAgent{}, err
	}
	if strings.TrimSpace(serverName) == "" || len(serverName) > 128 {
		return domain.LocalAgent{}, domain.ValidationError("server_name", "must be non-empty up to 128 characters")
	}
	if strings.TrimSpace(protocolVersion) == "" || strings.TrimSpace(agentVersion) == "" {
		return domain.LocalAgent{}, domain.ValidationError("version", "protocol and agent versions are required")
	}
	if capabilities == nil {
		capabilities = []string{}
	}
	capsBytes, err := json.Marshal(capabilities)
	if err != nil {
		return domain.LocalAgent{}, domain.ValidationError("capabilities", "invalid capabilities")
	}
	var out domain.LocalAgent
	err = r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		now := tx.now()
		var serverID domain.ID
		var kind string
		err := tx.q().QueryRowContext(ctx, `SELECT id, kind FROM servers WHERE tenant_id = ? AND name = ?`, string(scope.TenantID), serverName).Scan(&serverID, &kind)
		if errors.Is(err, sql.ErrNoRows) {
			serverID, err = tx.nextID()
			if err != nil {
				return err
			}
			if _, err := tx.q().ExecContext(ctx, `INSERT INTO servers
				(id, tenant_id, name, location, tags, kind, status, desired_generation, observed_generation, last_seen_at, labels, created_at, updated_at, version)
				VALUES (?, ?, ?, '', '[]', 'local', 'offline', 0, 0, NULL, '{}', ?, ?, 1)`,
				string(serverID), string(scope.TenantID), serverName, formatTS(now), formatTS(now)); err != nil {
				return store.MapError(err)
			}
		} else if err != nil {
			return store.MapError(err)
		} else if kind != "local" {
			return domain.ValidationError("server_name", "server exists and is not a local server")
		}
		var agentID domain.ID
		err = tx.q().QueryRowContext(ctx, `SELECT id FROM server_agents WHERE tenant_id = ? AND server_id = ?`, string(scope.TenantID), string(serverID)).Scan(&agentID)
		if errors.Is(err, sql.ErrNoRows) {
			agentID, err = tx.nextID()
			if err != nil {
				return err
			}
			if _, err := tx.q().ExecContext(ctx, `INSERT INTO server_agents
				(id, tenant_id, server_id, status, protocol_version, agent_version, capabilities, last_heartbeat_at, clock_offset_ms, buffer_depth_bytes, os, arch, created_at, updated_at)
				VALUES (?, ?, ?, 'offline', ?, ?, ?, NULL, NULL, 0, ?, ?, ?, ?)`,
				string(agentID), string(scope.TenantID), string(serverID), protocolVersion, agentVersion, string(capsBytes), osName, arch, formatTS(now), formatTS(now)); err != nil {
				return store.MapError(err)
			}
		} else if err != nil {
			return store.MapError(err)
		} else {
			if _, err := tx.q().ExecContext(ctx, `UPDATE server_agents SET protocol_version = ?, agent_version = ?, capabilities = ?, os = ?, arch = ?, updated_at = ? WHERE tenant_id = ? AND id = ?`,
				protocolVersion, agentVersion, string(capsBytes), osName, arch, formatTS(now), string(scope.TenantID), string(agentID)); err != nil {
				return store.MapError(err)
			}
		}
		row := tx.q().QueryRowContext(ctx, `SELECT `+localAgentColumns+` FROM servers s JOIN server_agents a ON a.server_id = s.id AND a.tenant_id = s.tenant_id WHERE s.tenant_id = ? AND s.id = ?`, string(scope.TenantID), string(serverID))
		out, err = scanLocalAgent(row)
		return err
	})
	return out, err
}

func (r localAgentRepo) GetLocalAgent(ctx context.Context, scope domain.TenantScope) (domain.LocalAgent, error) {
	if err := scope.Validate(); err != nil {
		return domain.LocalAgent{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+localAgentColumns+` FROM servers s JOIN server_agents a ON a.server_id = s.id AND a.tenant_id = s.tenant_id
		WHERE s.tenant_id = ? AND s.kind = 'local' ORDER BY s.created_at ASC, s.id ASC LIMIT 1`, string(scope.TenantID))
	return scanLocalAgent(row)
}

func (r localAgentRepo) GetAgent(ctx context.Context, scope domain.TenantScope, agentID domain.ID) (domain.LocalAgent, error) {
	if err := scope.Validate(); err != nil {
		return domain.LocalAgent{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+localAgentColumns+` FROM servers s JOIN server_agents a ON a.server_id = s.id AND a.tenant_id = s.tenant_id
		WHERE s.tenant_id = ? AND a.id = ?`, string(scope.TenantID), string(agentID))
	return scanLocalAgent(row)
}

func (r localAgentRepo) GetAgentByServerID(ctx context.Context, scope domain.TenantScope, serverID domain.ID) (domain.LocalAgent, error) {
	if err := scope.Validate(); err != nil {
		return domain.LocalAgent{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+localAgentColumns+` FROM servers s JOIN server_agents a ON a.server_id = s.id AND a.tenant_id = s.tenant_id
		WHERE s.tenant_id = ? AND s.id = ?`, string(scope.TenantID), string(serverID))
	return scanLocalAgent(row)
}

func (r localAgentRepo) UpdateAgentHeartbeat(ctx context.Context, scope domain.TenantScope, agentID domain.ID, at time.Time, protocolVersion, agentVersion, osName, arch string, capabilities []string, clockOffset *int64, bufferDepth int64, status string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if bufferDepth < 0 {
		return domain.ValidationError("buffer_depth_bytes", "must be non-negative")
	}
	switch status {
	case "online", "offline", "degraded":
	default:
		return domain.ValidationError("status", "invalid agent status")
	}
	if capabilities == nil {
		capabilities = []string{}
	}
	capsBytes, err := json.Marshal(capabilities)
	if err != nil {
		return domain.ValidationError("capabilities", "invalid capabilities")
	}
	return r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		var serverID domain.ID
		if err := tx.q().QueryRowContext(ctx, `SELECT server_id FROM server_agents WHERE tenant_id = ? AND id = ?`, string(scope.TenantID), string(agentID)).Scan(&serverID); err != nil {
			return store.MapError(err)
		}
		res, err := tx.q().ExecContext(ctx, `UPDATE server_agents SET status = ?, protocol_version = ?, agent_version = ?, capabilities = ?, last_heartbeat_at = ?, clock_offset_ms = ?, buffer_depth_bytes = ?, os = ?, arch = ?, updated_at = ? WHERE tenant_id = ? AND id = ?`,
			status, protocolVersion, agentVersion, string(capsBytes), formatTS(at.UTC()), nullableInt64Ptr(clockOffset), bufferDepth, osName, arch, formatTS(at.UTC()), string(scope.TenantID), string(agentID))
		if err != nil {
			return store.MapError(err)
		}
		if err := requireAffected(res); err != nil {
			return err
		}
		_, err = tx.q().ExecContext(ctx, `UPDATE servers SET status = ?, last_seen_at = ?, core_agent_version = ?, updated_at = ?, version = version + 1 WHERE tenant_id = ? AND id = ?`,
			status, formatTS(at.UTC()), agentVersion, formatTS(at.UTC()), string(scope.TenantID), string(serverID))
		return store.MapError(err)
	})
}

// --- M5 core versions, instances and configurations ---

type coreVersionRepo struct{ s *Store }

func (s *Store) CoreVersions() store.CoreVersionRepository { return coreVersionRepo{s: s} }

const coreVersionColumns = `id, version, channel, os, arch, artifact_url, sha256, signature, manifest, released_at, min_platform_version, status, created_at`

func scanCoreVersion(row interface{ Scan(...any) error }) (domain.CoreVersion, error) {
	var out domain.CoreVersion
	var manifest, released, created string
	var minPlatform sql.NullString
	var status string
	if err := row.Scan(&out.ID, &out.Version, &out.Channel, &out.OS, &out.Arch, &out.ArtifactURL,
		&out.SHA256, &out.Signature, &manifest, &released, &minPlatform, &status, &created); err != nil {
		return out, store.MapError(err)
	}
	out.Manifest = manifest
	out.MinPlatformVersion = nullStringPtr(minPlatform)
	out.Status = domain.CoreVersionStatus(status)
	var err error
	if out.ReleasedAt, err = parseTS(released); err != nil {
		return out, err
	}
	if out.CreatedAt, err = parseTS(created); err != nil {
		return out, err
	}
	return out, nil
}

func (r coreVersionRepo) Create(ctx context.Context, version domain.CoreVersion) error {
	if err := version.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO hysteria_core_versions
		(id, version, channel, os, arch, artifact_url, sha256, signature, manifest, released_at, min_platform_version, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(version.ID), version.Version, version.Channel, version.OS, version.Arch, version.ArtifactURL,
		version.SHA256, version.Signature, version.Manifest, formatTS(version.ReleasedAt), nullableStringPtr(version.MinPlatformVersion),
		string(version.Status), formatTS(version.CreatedAt))
	return store.MapError(err)
}

func (r coreVersionRepo) Get(ctx context.Context, id domain.ID) (domain.CoreVersion, error) {
	row := r.s.q().QueryRowContext(ctx, `SELECT `+coreVersionColumns+` FROM hysteria_core_versions WHERE id = ?`, string(id))
	return scanCoreVersion(row)
}

func (r coreVersionRepo) GetByVersion(ctx context.Context, version, osName, arch string) (domain.CoreVersion, error) {
	row := r.s.q().QueryRowContext(ctx, `SELECT `+coreVersionColumns+` FROM hysteria_core_versions WHERE version = ? AND os = ? AND arch = ?`, version, osName, arch)
	return scanCoreVersion(row)
}

func (r coreVersionRepo) List(ctx context.Context) ([]domain.CoreVersion, error) {
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+coreVersionColumns+` FROM hysteria_core_versions ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.CoreVersion
	for rows.Next() {
		item, scanErr := scanCoreVersion(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

type instanceRepo struct{ s *Store }

func (s *Store) Instances() store.InstanceRepository { return instanceRepo{s: s} }

const instanceColumns = `id, tenant_id, server_id, name, core_version_id, status, auth_mode, unit_name, active_config_id, observed_config_sha256, enabled, created_at, updated_at, version`

func scanHysteriaInstance(row interface{ Scan(...any) error }) (domain.HysteriaInstance, error) {
	var out domain.HysteriaInstance
	var status, authMode, created, updated string
	var activeConfig, observed sql.NullString
	var enabled int
	if err := row.Scan(&out.ID, &out.TenantID, &out.ServerID, &out.Name, &out.CoreVersionID, &status, &authMode,
		&out.UnitName, &activeConfig, &observed, &enabled, &created, &updated, &out.Version); err != nil {
		return out, store.MapError(err)
	}
	out.Status = domain.InstanceStatus(status)
	out.AuthMode = domain.InstanceAuthMode(authMode)
	out.ActiveConfigID = nullIDPtr(activeConfig)
	out.ObservedConfigSHA256 = nullStringPtr(observed)
	out.Enabled = enabled != 0
	var err error
	if out.CreatedAt, err = parseTS(created); err != nil {
		return out, err
	}
	if out.UpdatedAt, err = parseTS(updated); err != nil {
		return out, err
	}
	return out, nil
}

func (r instanceRepo) Create(ctx context.Context, scope domain.TenantScope, instance domain.HysteriaInstance) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if instance.TenantID == "" {
		instance.TenantID = scope.TenantID
	}
	if instance.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "instance tenant does not match scope")
	}
	if err := instance.Validate(); err != nil {
		return err
	}
	enabled := 0
	if instance.Enabled {
		enabled = 1
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO hysteria_instances
		(id, tenant_id, server_id, name, core_version_id, status, auth_mode, unit_name, active_config_id, observed_config_sha256, enabled, created_at, updated_at, version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(instance.ID), string(instance.TenantID), string(instance.ServerID), instance.Name, string(instance.CoreVersionID),
		string(instance.Status), string(instance.AuthMode), instance.UnitName, nullableIDPtr(instance.ActiveConfigID),
		nullableStringPtr(instance.ObservedConfigSHA256), enabled, formatTS(instance.CreatedAt), formatTS(instance.UpdatedAt), int(instance.Version))
	return store.MapError(err)
}

func (r instanceRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.HysteriaInstance, error) {
	if err := scope.Validate(); err != nil {
		return domain.HysteriaInstance{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+instanceColumns+` FROM hysteria_instances WHERE tenant_id = ? AND id = ?`, string(scope.TenantID), string(id))
	return scanHysteriaInstance(row)
}

func (r instanceRepo) List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.HysteriaInstance, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+instanceColumns+` FROM hysteria_instances WHERE tenant_id = ? ORDER BY created_at DESC, id DESC LIMIT ?`, string(scope.TenantID), limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.HysteriaInstance
	for rows.Next() {
		item, scanErr := scanHysteriaInstance(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r instanceRepo) ListAll(ctx context.Context, limit int) ([]domain.HysteriaInstance, error) {
	if limit <= 0 {
		limit = 1000
	}
	if limit > 5000 {
		limit = 5000
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+instanceColumns+` FROM hysteria_instances ORDER BY created_at ASC, id ASC LIMIT ?`, limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.HysteriaInstance
	for rows.Next() {
		item, scanErr := scanHysteriaInstance(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r instanceRepo) Update(ctx context.Context, scope domain.TenantScope, instance domain.HysteriaInstance) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if instance.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "instance tenant does not match scope")
	}
	if err := instance.Validate(); err != nil {
		return err
	}
	enabled := 0
	if instance.Enabled {
		enabled = 1
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE hysteria_instances SET status = ?, active_config_id = ?, observed_config_sha256 = ?,
		enabled = ?, updated_at = ?, version = version + 1
		WHERE tenant_id = ? AND id = ? AND version = ?`,
		string(instance.Status), nullableIDPtr(instance.ActiveConfigID), nullableStringPtr(instance.ObservedConfigSHA256),
		enabled, formatTS(instance.UpdatedAt), string(scope.TenantID), string(instance.ID), int(instance.Version))
	if err != nil {
		return store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ConflictError("instance version conflict")
	}
	return nil
}

type configurationRepo struct{ s *Store }

func (s *Store) Configurations() store.ServerConfigurationRepository {
	return configurationRepo{s: s}
}

const configurationColumns = `id, tenant_id, instance_id, generation, status, config_document, config_sha256, validation_result, created_by, created_at, applied_at, superseded_by`

func scanServerConfiguration(row interface{ Scan(...any) error }) (domain.ServerConfiguration, error) {
	var out domain.ServerConfiguration
	var status, validation, created string
	var createdBy, applied, superseded sql.NullString
	if err := row.Scan(&out.ID, &out.TenantID, &out.InstanceID, &out.Generation, &status, &out.ConfigDocument,
		&out.ConfigSHA256, &validation, &createdBy, &created, &applied, &superseded); err != nil {
		return out, store.MapError(err)
	}
	out.Status = domain.ConfigStatus(status)
	out.ValidationResult = validation
	out.CreatedBy = nullIDPtr(createdBy)
	out.SupersededBy = nullIDPtr(superseded)
	var err error
	if out.CreatedAt, err = parseTS(created); err != nil {
		return out, err
	}
	if out.AppliedAt, err = nullTimePtr(applied); err != nil {
		return out, err
	}
	return out, nil
}

func (r configurationRepo) Create(ctx context.Context, scope domain.TenantScope, config domain.ServerConfiguration) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if config.TenantID == "" {
		config.TenantID = scope.TenantID
	}
	if config.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "configuration tenant does not match scope")
	}
	if err := config.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO server_configurations
		(id, tenant_id, instance_id, generation, status, config_document, config_sha256, validation_result, created_by, created_at, applied_at, superseded_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(config.ID), string(config.TenantID), string(config.InstanceID), config.Generation, string(config.Status),
		config.ConfigDocument, config.ConfigSHA256, config.ValidationResult, nullableIDPtr(config.CreatedBy),
		formatTS(config.CreatedAt), formatNullableTS(config.AppliedAt), nullableIDPtr(config.SupersededBy))
	return store.MapError(err)
}

func (r configurationRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.ServerConfiguration, error) {
	if err := scope.Validate(); err != nil {
		return domain.ServerConfiguration{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+configurationColumns+` FROM server_configurations WHERE tenant_id = ? AND id = ?`, string(scope.TenantID), string(id))
	return scanServerConfiguration(row)
}

func (r configurationRepo) GetByInstanceGeneration(ctx context.Context, scope domain.TenantScope, instanceID domain.ID, generation int64) (domain.ServerConfiguration, error) {
	if err := scope.Validate(); err != nil {
		return domain.ServerConfiguration{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+configurationColumns+` FROM server_configurations
		WHERE tenant_id = ? AND instance_id = ? AND generation = ?`, string(scope.TenantID), string(instanceID), generation)
	return scanServerConfiguration(row)
}

func (r configurationRepo) ListByInstance(ctx context.Context, scope domain.TenantScope, instanceID domain.ID) ([]domain.ServerConfiguration, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+configurationColumns+` FROM server_configurations
		WHERE tenant_id = ? AND instance_id = ? ORDER BY generation DESC`, string(scope.TenantID), string(instanceID))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.ServerConfiguration
	for rows.Next() {
		item, scanErr := scanServerConfiguration(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r configurationRepo) UpdateStatus(ctx context.Context, scope domain.TenantScope, id domain.ID, status domain.ConfigStatus, appliedAt *time.Time, supersededBy *domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if !status.Valid() {
		return domain.ValidationError("status", "invalid config status")
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE server_configurations SET status = ?, applied_at = ?, superseded_by = ?
		WHERE tenant_id = ? AND id = ?`, string(status), formatNullableTS(appliedAt), nullableIDPtr(supersededBy), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r configurationRepo) UpdateConfigDocument(ctx context.Context, scope domain.TenantScope, id domain.ID, document []byte) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE server_configurations SET config_document = ? WHERE tenant_id = ? AND id = ?`,
		document, string(scope.TenantID), string(id))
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
	var created, expires string
	err := r.s.q().QueryRowContext(ctx, `SELECT id, tenant_id, principal_id, endpoint_scope, key, request_hash, response_status, response_body, resource_id, created_at, expires_at
		FROM idempotency_keys WHERE tenant_id = ? AND principal_id = ? AND endpoint_scope = ? AND key = ?`,
		string(scope.TenantID), principalID, endpointScope, key).Scan(
		&out.ID, &out.TenantID, &out.PrincipalID, &out.EndpointScope, &out.Key, &out.RequestHash, &status, &body, &resource, &created, &expires)
	if err != nil {
		return out, store.MapError(err)
	}
	if status.Valid {
		v := int(status.Int64)
		out.ResponseStatus = &v
	}
	out.ResponseBody = body
	out.ResourceID = nullIDPtr(resource)
	if out.CreatedAt, err = parseTS(created); err != nil {
		return out, err
	}
	if out.ExpiresAt, err = parseTS(expires); err != nil {
		return out, err
	}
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
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(record.ID), string(record.TenantID), record.PrincipalID, record.EndpointScope, record.Key, record.RequestHash,
		status, nullableBytes(record.ResponseBody), nullIDValue(record.ResourceID), formatTS(record.CreatedAt), formatTS(record.ExpiresAt))
	return store.MapError(err)
}

func (r idempotencyRepo) Complete(ctx context.Context, scope domain.TenantScope, principalID, endpointScope, key, requestHash string, status int, body []byte) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE idempotency_keys
		SET response_status = ?, response_body = ?
		WHERE tenant_id = ? AND principal_id = ? AND endpoint_scope = ? AND key = ? AND request_hash = ? AND response_status IS NULL`,
		status, nullableBytes(body), string(scope.TenantID), principalID, endpointScope, key, requestHash)
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r idempotencyRepo) DeletePending(ctx context.Context, scope domain.TenantScope, principalID, endpointScope, key string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `DELETE FROM idempotency_keys
		WHERE tenant_id = ? AND principal_id = ? AND endpoint_scope = ? AND key = ? AND response_status IS NULL`,
		string(scope.TenantID), principalID, endpointScope, key)
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

// --- audit ---

type auditRepo struct{ s *Store }

func (s *Store) Audit() store.AuditRepository { return auditRepo{s: s} }

func (r auditRepo) Append(ctx context.Context, input domain.AuditAppend) (domain.AuditEvent, error) {
	var out domain.AuditEvent
	err := r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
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
		var lastSeq int64
		var query string
		var args []any
		if input.TenantID == nil {
			query = `SELECT event_hash, chain_seq FROM audit_events WHERE tenant_id IS NULL ORDER BY chain_seq DESC LIMIT 1`
		} else {
			query = `SELECT event_hash, chain_seq FROM audit_events WHERE tenant_id = ? ORDER BY chain_seq DESC LIMIT 1`
			args = []any{string(*input.TenantID)}
		}
		err := tx.q().QueryRowContext(ctx, query, args...).Scan(&prevHash, &lastSeq)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return store.MapError(err)
		}
		event := domain.AuditEvent{
			ID: id, TenantID: input.TenantID, TS: ts, ActorType: input.ActorType, ActorID: input.ActorID,
			Action: input.Action, ResourceType: input.ResourceType, ResourceID: input.ResourceID,
			Outcome: input.Outcome, IP: input.IP, UserAgent: input.UserAgent, RequestID: input.RequestID,
			TaskID: input.TaskID, BeforeHash: input.BeforeHash, AfterHash: input.AfterHash,
			Metadata: metadata, ChainSeq: lastSeq + 1, PrevHash: prevHash,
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
			(id, tenant_id, ts, actor_type, actor_id, action, resource_type, resource_id, outcome, ip, user_agent, request_id, task_id, before_hash, after_hash, metadata, chain_seq, prev_hash, event_hash)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			string(event.ID), nullIDValue(event.TenantID), formatTS(event.TS), string(event.ActorType), nullableStringPtr(event.ActorID),
			event.Action, event.ResourceType, nullableStringPtr(event.ResourceID), string(event.Outcome), nullableStringPtr(event.IP),
			event.UserAgent, nullableStringPtr(event.RequestID), nullIDValue(event.TaskID), nullableStringPtr(event.BeforeHash),
			nullableStringPtr(event.AfterHash), event.Metadata, event.ChainSeq, event.PrevHash, event.EventHash)
		if err != nil {
			return store.MapError(err)
		}
		out = event
		return nil
	})
	return out, err
}

const auditColumns = `id, tenant_id, ts, actor_type, actor_id, action, resource_type, resource_id, outcome, ip, user_agent, request_id, task_id, before_hash, after_hash, metadata, chain_seq, prev_hash, event_hash`

func scanAuditEvent(row interface{ Scan(...any) error }) (domain.AuditEvent, error) {
	var out domain.AuditEvent
	var tenant, actorID, resourceID, ip, requestID, taskID, beforeHash, afterHash sql.NullString
	var actorType, outcome, ts, action, resourceType, userAgent, metadata, prevHash, eventHash string
	if err := row.Scan(&out.ID, &tenant, &ts, &actorType, &actorID, &action, &resourceType, &resourceID, &outcome, &ip,
		&userAgent, &requestID, &taskID, &beforeHash, &afterHash, &metadata, &out.ChainSeq, &prevHash, &eventHash); err != nil {
		return out, store.MapError(err)
	}
	out.TenantID = nullIDPtr(tenant)
	out.ActorType = domain.AuditActorType(actorType)
	out.Action = action
	out.ResourceType = resourceType
	out.ActorID = nullStringPtr(actorID)
	out.ResourceID = nullStringPtr(resourceID)
	out.Outcome = domain.AuditOutcome(outcome)
	out.IP = nullStringPtr(ip)
	out.RequestID = nullStringPtr(requestID)
	out.TaskID = nullIDPtr(taskID)
	out.BeforeHash = nullStringPtr(beforeHash)
	out.AfterHash = nullStringPtr(afterHash)
	out.UserAgent = userAgent
	out.Metadata = metadata
	out.PrevHash = prevHash
	out.EventHash = eventHash
	var err error
	if out.TS, err = parseTS(ts); err != nil {
		return out, err
	}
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
		rows, err = r.s.q().QueryContext(ctx, `SELECT `+auditColumns+` FROM audit_events WHERE tenant_id IS NULL ORDER BY ts DESC, id DESC LIMIT ?`, limit)
	} else {
		if err := scope.Validate(); err != nil {
			return nil, err
		}
		rows, err = r.s.q().QueryContext(ctx, `SELECT `+auditColumns+` FROM audit_events WHERE tenant_id = ? ORDER BY ts DESC, id DESC LIMIT ?`, string(scope.TenantID), limit)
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

func (r auditRepo) Query(ctx context.Context, scope domain.TenantScope, filter store.AuditFilter) ([]domain.AuditEvent, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	conds := []string{"tenant_id = ?"}
	args := []any{string(scope.TenantID)}
	if filter.ActorType != nil {
		conds = append(conds, "actor_type = ?")
		args = append(args, string(*filter.ActorType))
	}
	if filter.ActorID != nil {
		conds = append(conds, "actor_id = ?")
		args = append(args, *filter.ActorID)
	}
	if filter.Action != nil {
		conds = append(conds, "action = ?")
		args = append(args, *filter.Action)
	}
	if filter.ResourceType != nil {
		conds = append(conds, "resource_type = ?")
		args = append(args, *filter.ResourceType)
	}
	if filter.ResourceID != nil {
		conds = append(conds, "resource_id = ?")
		args = append(args, *filter.ResourceID)
	}
	if filter.Outcome != nil {
		conds = append(conds, "outcome = ?")
		args = append(args, string(*filter.Outcome))
	}
	if filter.From != nil {
		conds = append(conds, "ts >= ?")
		args = append(args, formatTS(filter.From.UTC()))
	}
	if filter.To != nil {
		conds = append(conds, "ts < ?")
		args = append(args, formatTS(filter.To.UTC()))
	}
	if filter.BeforeTS != nil && filter.BeforeID != nil {
		conds = append(conds, "(ts < ? OR (ts = ? AND id < ?))")
		ts := formatTS(filter.BeforeTS.UTC())
		args = append(args, ts, ts, string(*filter.BeforeID))
	}
	args = append(args, limit)
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+auditColumns+` FROM audit_events WHERE `+strings.Join(conds, " AND ")+` ORDER BY ts DESC, id DESC LIMIT ?`, args...)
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
	chainKey := "installation"
	if scope == nil {
		rows, err = r.s.q().QueryContext(ctx, `SELECT `+auditColumns+` FROM audit_events WHERE tenant_id IS NULL ORDER BY chain_seq ASC, ts ASC, id ASC`)
	} else {
		if err := scope.Validate(); err != nil {
			return err
		}
		chainKey = string(scope.TenantID)
		rows, err = r.s.q().QueryContext(ctx, `SELECT `+auditColumns+` FROM audit_events WHERE tenant_id = ? ORDER BY chain_seq ASC, ts ASC, id ASC`, string(scope.TenantID))
	}
	if err != nil {
		return store.MapError(err)
	}
	defer rows.Close()
	pruned, err := loadPrunedAuditHashes(ctx, r.s.q(), chainKey)
	if err != nil {
		return err
	}
	expectedPrev := ""
	var expectedSeq int64 = 1
	for rows.Next() {
		event, scanErr := scanAuditEvent(rows)
		if scanErr != nil {
			return scanErr
		}
		for expectedSeq < event.ChainSeq {
			hash, ok := pruned[expectedSeq]
			if !ok {
				return domain.NewErrorf(domain.ProblemChecksumMismatch, "audit chain gap at sequence %d", expectedSeq)
			}
			expectedPrev = hash
			expectedSeq++
		}
		if event.ChainSeq != expectedSeq {
			return domain.NewErrorf(domain.ProblemChecksumMismatch, "audit chain sequence mismatch at event %s (got %d want %d)", event.ID, event.ChainSeq, expectedSeq)
		}
		expectedSeq++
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
	if err := rows.Err(); err != nil {
		return err
	}
	for {
		hash, ok := pruned[expectedSeq]
		if !ok {
			break
		}
		expectedPrev = hash
		expectedSeq++
	}
	_ = expectedPrev
	return nil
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
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(task.ID), string(task.TenantID), task.Type, task.TargetType, task.TargetID, nullIDValue(task.ServerID),
		task.Parameters, nullableStringPtr(task.IdempotencyKey), string(task.Status), task.Attempt, task.MaxAttempts,
		nullableStringPtr(task.LeaseOwner), formatNullableTS(task.LeaseExpiresAt), formatNullableTS(task.Deadline),
		task.Preconditions, nullableStringPtr(task.Result), nullableStringPtr(task.ErrorCode), nullableStringPtr(task.ErrorMessage),
		nullIDValue(task.RollbackOf), nullIDValue(task.CreatedBy), formatTS(task.CreatedAt), formatNullableTS(task.StartedAt), formatNullableTS(task.CompletedAt))
	return store.MapError(err)
}

const taskColumns = `id, tenant_id, type, target_type, target_id, server_id, parameters, idempotency_key, status, attempt, max_attempts,
 lease_owner, lease_expires_at, deadline, preconditions, result, error_code, error_message, rollback_of, created_by, created_at, started_at, completed_at`

func scanTask(row interface{ Scan(...any) error }) (domain.OperationTask, error) {
	var out domain.OperationTask
	var serverID, idempotencyKey, leaseOwner, leaseExpires, deadline, result, errorCode, errorMessage, rollbackOf, createdBy, startedAt, completedAt sql.NullString
	var status, params, preconditions, created string
	var attempt, maxAttempts int
	if err := row.Scan(&out.ID, &out.TenantID, &out.Type, &out.TargetType, &out.TargetID, &serverID, &params,
		&idempotencyKey, &status, &attempt, &maxAttempts, &leaseOwner, &leaseExpires, &deadline, &preconditions,
		&result, &errorCode, &errorMessage, &rollbackOf, &createdBy, &created, &startedAt, &completedAt); err != nil {
		return out, store.MapError(err)
	}
	out.ServerID = nullIDPtr(serverID)
	out.Parameters = params
	out.IdempotencyKey = nullStringPtr(idempotencyKey)
	out.Status = domain.OperationTaskStatus(status)
	out.Attempt = attempt
	out.MaxAttempts = maxAttempts
	out.LeaseOwner = nullStringPtr(leaseOwner)
	out.Preconditions = preconditions
	out.Result = nullStringPtr(result)
	out.ErrorCode = nullStringPtr(errorCode)
	out.ErrorMessage = nullStringPtr(errorMessage)
	out.RollbackOf = nullIDPtr(rollbackOf)
	out.CreatedBy = nullIDPtr(createdBy)
	var err error
	if out.LeaseExpiresAt, err = nullTimePtr(leaseExpires); err != nil {
		return out, err
	}
	if out.Deadline, err = nullTimePtr(deadline); err != nil {
		return out, err
	}
	if out.CreatedAt, err = parseTS(created); err != nil {
		return out, err
	}
	if out.StartedAt, err = nullTimePtr(startedAt); err != nil {
		return out, err
	}
	if out.CompletedAt, err = nullTimePtr(completedAt); err != nil {
		return out, err
	}
	return out, nil
}

func (r taskRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.OperationTask, error) {
	if err := scope.Validate(); err != nil {
		return domain.OperationTask{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+taskColumns+` FROM operation_tasks WHERE tenant_id = ? AND id = ?`, string(scope.TenantID), string(id))
	return scanTask(row)
}

func (r taskRepo) GetByIdempotencyKey(ctx context.Context, scope domain.TenantScope, key string) (domain.OperationTask, error) {
	if err := scope.Validate(); err != nil {
		return domain.OperationTask{}, err
	}
	if strings.TrimSpace(key) == "" {
		return domain.OperationTask{}, domain.ValidationError("idempotency_key", "must not be empty")
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+taskColumns+` FROM operation_tasks WHERE tenant_id = ? AND idempotency_key = ?`, string(scope.TenantID), key)
	return scanTask(row)
}

func (r taskRepo) List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.OperationTask, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+taskColumns+` FROM operation_tasks WHERE tenant_id = ? ORDER BY created_at DESC, id DESC LIMIT ?`, string(scope.TenantID), limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.OperationTask
	for rows.Next() {
		task, scanErr := scanTask(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, task)
	}
	return out, rows.Err()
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
	rows, err := r.s.q().QueryContext(ctx, `UPDATE operation_tasks
		SET status = 'leased', lease_owner = ?, lease_expires_at = ?, attempt = attempt + 1, started_at = COALESCE(started_at, ?)
		WHERE id IN (
			SELECT id FROM operation_tasks
			WHERE (status = 'queued' OR (status IN ('leased', 'dispatched') AND lease_expires_at IS NOT NULL AND lease_expires_at < ?))
			  AND attempt < max_attempts
			ORDER BY created_at ASC, id ASC
			LIMIT ?
		)
		RETURNING `+taskColumns,
		worker, formatTS(leaseUntil), formatTS(now), formatTS(now), limit)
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

func (r taskRepo) ClaimForServer(ctx context.Context, scope domain.TenantScope, serverID domain.ID, worker string, limit int, leaseDuration time.Duration, unassigned bool) ([]domain.OperationTask, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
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
	serverClause := "server_id = ?"
	args := []any{string(scope.TenantID), string(serverID)}
	if unassigned {
		serverClause = "(server_id = ? OR server_id IS NULL)"
	}
	query := `UPDATE operation_tasks
		SET status = 'leased', lease_owner = ?, lease_expires_at = ?, attempt = attempt + 1, started_at = COALESCE(started_at, ?)
		WHERE id IN (
			SELECT id FROM operation_tasks
			WHERE tenant_id = ? AND ` + serverClause + `
			  AND (status = 'queued' OR (status IN ('leased', 'dispatched') AND lease_expires_at IS NOT NULL AND lease_expires_at < ?))
			  AND attempt < max_attempts
			ORDER BY created_at ASC, id ASC
			LIMIT ?
		)
		RETURNING ` + taskColumns
	args = append([]any{worker, formatTS(leaseUntil), formatTS(now)}, args...)
	args = append(args, formatTS(now), limit)
	rows, err := r.s.q().QueryContext(ctx, query, args...)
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
		row := tx.q().QueryRowContext(ctx, `SELECT `+taskColumns+` FROM operation_tasks WHERE tenant_id = ? AND id = ?`, string(scope.TenantID), string(id))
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
			completedAt = formatTS(now)
		}
		var startedAt any
		if task.StartedAt == nil && target == domain.TaskRunning {
			startedAt = formatTS(now)
		} else {
			startedAt = formatNullableTS(task.StartedAt)
		}
		if finish {
			res, err := tx.q().ExecContext(ctx, `UPDATE operation_tasks SET status = ?, result = ?, error_code = ?, error_message = ?, started_at = ?, completed_at = ?
				WHERE tenant_id = ? AND id = ? AND status = ?`,
				string(target), nullableStringPtr(result), nullableStringPtr(errorCode), nullableStringPtr(errorMessage),
				startedAt, completedAt, string(scope.TenantID), string(id), string(task.Status))
			if err != nil {
				return store.MapError(err)
			}
			if err := requireAffected(res); err != nil {
				return err
			}
		} else {
			res, err := tx.q().ExecContext(ctx, `UPDATE operation_tasks SET status = ?, started_at = ? WHERE tenant_id = ? AND id = ? AND status = ?`,
				string(target), startedAt, string(scope.TenantID), string(id), string(task.Status))
			if err != nil {
				return store.MapError(err)
			}
			if err := requireAffected(res); err != nil {
				return err
			}
		}
		updatedRow := tx.q().QueryRowContext(ctx, `SELECT `+taskColumns+` FROM operation_tasks WHERE tenant_id = ? AND id = ?`, string(scope.TenantID), string(id))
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
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(assignment.ID), string(assignment.TenantID), string(assignment.ServerID), string(assignment.AgentID),
		string(assignment.OperationTaskID), string(assignment.Status), assignment.Attempt,
		formatNullableTS(assignment.DeliveredAt), formatNullableTS(assignment.LeaseExpiresAt), formatTS(assignment.CreatedAt))
	return store.MapError(err)
}

func (r assignmentRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.AgentAssignment, error) {
	if err := scope.Validate(); err != nil {
		return domain.AgentAssignment{}, err
	}
	var out domain.AgentAssignment
	var status, created string
	var delivered, leaseExpires sql.NullString
	err := r.s.q().QueryRowContext(ctx, `SELECT id, tenant_id, server_id, agent_id, operation_task_id, status, attempt, delivered_at, lease_expires_at, created_at
		FROM agent_assignments WHERE tenant_id = ? AND id = ?`, string(scope.TenantID), string(id)).Scan(
		&out.ID, &out.TenantID, &out.ServerID, &out.AgentID, &out.OperationTaskID, &status, &out.Attempt, &delivered, &leaseExpires, &created)
	if err != nil {
		return out, store.MapError(err)
	}
	out.Status = domain.AgentAssignmentStatus(status)
	var parseErr error
	if out.DeliveredAt, parseErr = nullTimePtr(delivered); parseErr != nil {
		return out, parseErr
	}
	if out.LeaseExpiresAt, parseErr = nullTimePtr(leaseExpires); parseErr != nil {
		return out, parseErr
	}
	if out.CreatedAt, parseErr = parseTS(created); parseErr != nil {
		return out, parseErr
	}
	return out, nil
}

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
		 must_change_password, bootstrap_expires_at, created_at, updated_at, deleted_at, version)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)`,
		string(admin.ID), string(admin.TenantID), admin.Username, pgStringPtr(admin.Email), admin.DisplayName,
		admin.PasswordHash, pgTimePtr(admin.PasswordChangedAt), string(admin.Status), admin.TOTPEnabled,
		pgBytes(admin.TOTPSecretCiphertext), counter, admin.FailedLoginCount,
		pgTimePtr(admin.LockedUntil), pgTimePtr(admin.LastLoginAt), admin.Locale,
		admin.MustChangePassword, pgTimePtr(admin.BootstrapExpiresAt),
		admin.CreatedAt.UTC(), admin.UpdatedAt.UTC(), pgTimePtr(admin.DeletedAt), int64(admin.Version))
	return store.MapError(err)
}

func scanAdministrator(row interface{ Scan(...any) error }) (domain.Administrator, error) {
	var out domain.Administrator
	var passwordChanged, lockedUntil, lastLogin, deleted, bootstrapExpires sql.NullTime
	var emailStr sql.NullString
	var status, locale string
	var totpCounter sql.NullInt64
	var version int64
	if err := row.Scan(&out.ID, &out.TenantID, &out.Username, &emailStr, &out.DisplayName, &out.PasswordHash,
		&passwordChanged, &status, &out.TOTPEnabled, &out.TOTPSecretCiphertext, &totpCounter,
		&out.FailedLoginCount, &lockedUntil, &lastLogin, &locale, &out.MustChangePassword, &bootstrapExpires,
		&out.CreatedAt, &out.UpdatedAt, &deleted, &version); err != nil {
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
	out.BootstrapExpiresAt = pgNullTimePtr(bootstrapExpires)
	out.DeletedAt = pgNullTimePtr(deleted)
	return out, nil
}

const administratorColumns = `id, tenant_id, username, email, display_name, password_hash, password_changed_at, status, totp_enabled,
 totp_secret_ciphertext, totp_last_counter, failed_login_count, locked_until, last_login_at, locale, must_change_password, bootstrap_expires_at, created_at, updated_at, deleted_at, version`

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
	var counter any
	if admin.TOTPLastCounter != nil {
		counter = *admin.TOTPLastCounter
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE administrators SET
		username=$1, email=$2, display_name=$3, password_hash=$4, password_changed_at=$5, status=$6, totp_enabled=$7,
		totp_secret_ciphertext=$8, totp_last_counter=$9, failed_login_count=$10, locked_until=$11, last_login_at=$12, locale=$13,
		must_change_password=$14, bootstrap_expires_at=$15, updated_at=$16, deleted_at=$17, version=$18
		WHERE tenant_id=$19 AND id=$20 AND version=$21`,
		admin.Username, pgStringPtr(admin.Email), admin.DisplayName, admin.PasswordHash,
		pgTimePtr(admin.PasswordChangedAt), string(admin.Status), admin.TOTPEnabled,
		pgBytes(admin.TOTPSecretCiphertext), counter, admin.FailedLoginCount,
		pgTimePtr(admin.LockedUntil), pgTimePtr(admin.LastLoginAt), admin.Locale,
		admin.MustChangePassword, pgTimePtr(admin.BootstrapExpiresAt),
		admin.UpdatedAt.UTC(), pgTimePtr(admin.DeletedAt), int64(admin.Version),
		string(scope.TenantID), string(admin.ID), int64(admin.Version-1))
	if err != nil {
		return store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		var existing int64
		err := r.s.q().QueryRowContext(ctx, `SELECT version FROM administrators WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(admin.ID)).Scan(&existing)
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
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+administratorColumns+` FROM administrators WHERE tenant_id = $1 ORDER BY created_at DESC, id DESC`, string(scope.TenantID))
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
		if _, err := tx.q().ExecContext(ctx, `DELETE FROM admin_recovery_codes WHERE tenant_id = $1 AND administrator_id = $2`, string(scope.TenantID), string(adminID)); err != nil {
			return store.MapError(err)
		}
		for _, hash := range codeHashes {
			id, err := tx.nextID()
			if err != nil {
				return err
			}
			if _, err := tx.q().ExecContext(ctx, `INSERT INTO admin_recovery_codes (id, tenant_id, administrator_id, code_hash, created_at) VALUES ($1,$2,$3,$4,$5)`,
				string(id), string(scope.TenantID), string(adminID), hash, createdAt.UTC()); err != nil {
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
	res, err := r.s.q().ExecContext(ctx, `UPDATE admin_recovery_codes SET used_at = $1 WHERE tenant_id = $2 AND administrator_id = $3 AND code_hash = $4 AND used_at IS NULL`,
		usedAt.UTC(), string(scope.TenantID), string(adminID), codeHash)
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r administratorRepo) DeleteRecoveryCodes(ctx context.Context, scope domain.TenantScope, adminID domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `DELETE FROM admin_recovery_codes WHERE tenant_id = $1 AND administrator_id = $2`, string(scope.TenantID), string(adminID))
	return store.MapError(err)
}

func (r administratorRepo) CountUnusedRecoveryCodes(ctx context.Context, scope domain.TenantScope, adminID domain.ID) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	var count int
	if err := r.s.q().QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_recovery_codes WHERE tenant_id = $1 AND administrator_id = $2 AND used_at IS NULL`, string(scope.TenantID), string(adminID)).Scan(&count); err != nil {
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

func (r roleRepo) UpdateRole(ctx context.Context, role domain.Role) error {
	if err := role.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE roles SET name = $1, description = $2 WHERE id = $3`, role.Name, role.Description, string(role.ID))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r roleRepo) DeleteRole(ctx context.Context, roleID domain.ID) error {
	res, err := r.s.q().ExecContext(ctx, `DELETE FROM roles WHERE id = $1`, string(roleID))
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
		rows, err = r.s.q().QueryContext(ctx, `SELECT id, tenant_id, name, description, is_builtin FROM roles WHERE tenant_id = $1 ORDER BY name`, string(scope.TenantID))
	}
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.Role
	for rows.Next() {
		var role domain.Role
		var tenant sql.NullString
		if err := rows.Scan(&role.ID, &tenant, &role.Name, &role.Description, &role.IsBuiltin); err != nil {
			return nil, store.MapError(err)
		}
		role.TenantID = pgNullIDPtr(tenant)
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
	_, err := r.s.q().ExecContext(ctx, `DELETE FROM role_permissions WHERE role_id = $1`, string(roleID))
	return store.MapError(err)
}

func (r roleRepo) ListRolePermissionCodes(ctx context.Context, roleID domain.ID) ([]string, error) {
	rows, err := r.s.q().QueryContext(ctx, `SELECT p.code FROM role_permissions rp JOIN permissions p ON p.id = rp.permission_id WHERE rp.role_id = $1 ORDER BY p.code`, string(roleID))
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
		WHERE rb.tenant_id = $1 AND rb.administrator_id = $2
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

func roleLockKey(scope domain.TenantScope) int64 {
	sum := sha256.Sum256([]byte("roles:" + string(scope.TenantID)))
	return int64(binary.BigEndian.Uint64(sum[:8]))
}

func (r roleRepo) LockTenantRoles(ctx context.Context, scope domain.TenantScope) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if _, err := r.s.q().ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", roleLockKey(scope)); err != nil {
		return store.MapError(err)
	}
	return nil
}

func (r roleRepo) ListAdministratorRoleIDs(ctx context.Context, scope domain.TenantScope, adminID domain.ID) ([]domain.ID, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT role_id FROM role_bindings WHERE tenant_id = $1 AND administrator_id = $2 ORDER BY role_id`,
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
		if _, err := tx.q().ExecContext(ctx, `DELETE FROM role_bindings WHERE tenant_id = $1 AND administrator_id = $2`,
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
			if _, err := tx.q().ExecContext(ctx, `INSERT INTO role_bindings (id, tenant_id, administrator_id, role_id, created_at, created_by) VALUES ($1,$2,$3,$4,$5,$6)`,
				string(id), string(scope.TenantID), string(adminID), string(roleID), now.UTC(), pgIDPtr(createdBy)); err != nil {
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
		WHERE rb.tenant_id = $1 AND rb.role_id = $2 AND a.status = 'active' AND a.deleted_at IS NULL`,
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
	err := r.s.q().QueryRowContext(ctx, `SELECT COUNT(*) FROM role_bindings WHERE tenant_id = $1 AND role_id = $2`,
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
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		string(session.ID), string(session.TenantID), string(session.AdministratorID), session.TokenHash,
		pgStringPtr(session.CSRFSecretHash), session.CreatedAt.UTC(), session.LastUsedAt.UTC(),
		session.ExpiresAt.UTC(), session.IdleExpiresAt.UTC(), pgTimePtr(session.RevokedAt),
		pgStringPtr(session.IPHash), session.UserAgent, string(session.AuthMethod), pgStringPtr(session.IP), pgTimePtr(session.StepUpExpiresAt))
	return store.MapError(err)
}

const sessionColumns = `id, tenant_id, administrator_id, token_hash, csrf_secret_hash, created_at, last_used_at,
 expires_at, idle_expires_at, revoked_at, ip_hash, user_agent, auth_method, ip, step_up_expires_at`

func scanSession(row interface{ Scan(...any) error }) (domain.AdminSession, error) {
	var out domain.AdminSession
	var csrfHash, ipHash, ip sql.NullString
	var revoked, stepUp sql.NullTime
	var authMethod string
	err := row.Scan(&out.ID, &out.TenantID, &out.AdministratorID, &out.TokenHash, &csrfHash, &out.CreatedAt, &out.LastUsedAt, &out.ExpiresAt, &out.IdleExpiresAt,
		&revoked, &ipHash, &out.UserAgent, &authMethod, &ip, &stepUp)
	if err != nil {
		return out, store.MapError(err)
	}
	out.CSRFSecretHash = pgNullStringPtr(csrfHash)
	out.IPHash = pgNullStringPtr(ipHash)
	out.StepUpExpiresAt = pgNullTimePtr(stepUp)
	out.IP = pgNullStringPtr(ip)
	out.AuthMethod = domain.SessionAuthMethod(authMethod)
	out.RevokedAt = pgNullTimePtr(revoked)
	return out, nil
}

func (r sessionRepo) GetByTokenHash(ctx context.Context, tokenHash string) (domain.AdminSession, error) {
	row := r.s.q().QueryRowContext(ctx, `SELECT `+sessionColumns+` FROM admin_sessions WHERE token_hash = $1`, tokenHash)
	return scanSession(row)
}

func (r sessionRepo) GetByID(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.AdminSession, error) {
	if err := scope.Validate(); err != nil {
		return domain.AdminSession{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+sessionColumns+` FROM admin_sessions WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(id))
	return scanSession(row)
}

func (r sessionRepo) ListByAdministrator(ctx context.Context, scope domain.TenantScope, adminID domain.ID) ([]domain.AdminSession, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+sessionColumns+` FROM admin_sessions WHERE tenant_id = $1 AND administrator_id = $2 ORDER BY created_at DESC, id DESC`,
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
	res, err := r.s.q().ExecContext(ctx, `UPDATE admin_sessions SET last_used_at = $1, idle_expires_at = $2 WHERE tenant_id = $3 AND id = $4 AND revoked_at IS NULL`,
		lastUsed.UTC(), idleExpiresAt.UTC(), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r sessionRepo) Revoke(ctx context.Context, scope domain.TenantScope, id domain.ID, revokedAt time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE admin_sessions SET revoked_at = $1, step_up_expires_at = NULL WHERE tenant_id = $2 AND id = $3 AND revoked_at IS NULL`,
		revokedAt.UTC(), string(scope.TenantID), string(id))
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
		res, err = r.s.q().ExecContext(ctx, `UPDATE admin_sessions SET revoked_at = $1, step_up_expires_at = NULL WHERE tenant_id = $2 AND administrator_id = $3 AND revoked_at IS NULL AND id <> $4`,
			revokedAt.UTC(), string(scope.TenantID), string(adminID), string(*exceptID))
	} else {
		res, err = r.s.q().ExecContext(ctx, `UPDATE admin_sessions SET revoked_at = $1, step_up_expires_at = NULL WHERE tenant_id = $2 AND administrator_id = $3 AND revoked_at IS NULL`,
			revokedAt.UTC(), string(scope.TenantID), string(adminID))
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
	res, err := r.s.q().ExecContext(ctx, `UPDATE admin_sessions SET token_hash = $1, csrf_secret_hash = $2, last_used_at = $3, expires_at = $4, idle_expires_at = $5, step_up_expires_at = NULL
		WHERE tenant_id = $6 AND id = $7 AND revoked_at IS NULL`,
		newTokenHash, newCSRFSecretHash, now.UTC(), expiresAt.UTC(), idleExpiresAt.UTC(), string(scope.TenantID), string(id))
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
	res, err := r.s.q().ExecContext(ctx, `UPDATE admin_sessions SET step_up_expires_at = $1 WHERE tenant_id = $2 AND id = $3 AND revoked_at IS NULL`,
		pgTimePtr(expiresAt), string(scope.TenantID), string(id))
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
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		string(challenge.ID), string(challenge.TenantID), string(challenge.AdministratorID), challenge.ChallengeHash,
		challenge.ExpiresAt.UTC(), challenge.AttemptsRemaining, pgTimePtr(challenge.ConsumedAt), challenge.CreatedAt.UTC())
	return store.MapError(err)
}

func scanChallenge(row interface{ Scan(...any) error }) (domain.TOTPChallenge, error) {
	var out domain.TOTPChallenge
	var consumed sql.NullTime
	if err := row.Scan(&out.ID, &out.TenantID, &out.AdministratorID, &out.ChallengeHash, &out.ExpiresAt, &out.AttemptsRemaining, &consumed, &out.CreatedAt); err != nil {
		return out, store.MapError(err)
	}
	out.ConsumedAt = pgNullTimePtr(consumed)
	return out, nil
}

func (r challengeRepo) GetByHash(ctx context.Context, challengeHash string) (domain.TOTPChallenge, error) {
	row := r.s.q().QueryRowContext(ctx, `SELECT id, tenant_id, administrator_id, challenge_hash, expires_at, attempts_remaining, consumed_at, created_at
		FROM admin_totp_challenges WHERE challenge_hash = $1`, challengeHash)
	return scanChallenge(row)
}

func (r challengeRepo) Consume(ctx context.Context, scope domain.TenantScope, id domain.ID, consumedAt time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE admin_totp_challenges SET consumed_at = $1 WHERE tenant_id = $2 AND id = $3 AND consumed_at IS NULL`,
		consumedAt.UTC(), string(scope.TenantID), string(id))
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
		WHERE tenant_id = $1 AND id = $2 AND attempts_remaining > 0 AND consumed_at IS NULL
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

func (r apiKeyRepo) List(ctx context.Context, scope domain.TenantScope, administratorID *domain.ID) ([]domain.APIKey, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	var rows *sql.Rows
	var err error
	if administratorID != nil {
		rows, err = r.s.q().QueryContext(ctx, `SELECT `+apiKeyColumns+` FROM api_keys WHERE tenant_id = $1 AND administrator_id = $2 ORDER BY created_at DESC, id DESC`, string(scope.TenantID), string(*administratorID))
	} else {
		rows, err = r.s.q().QueryContext(ctx, `SELECT `+apiKeyColumns+` FROM api_keys WHERE tenant_id = $1 ORDER BY created_at DESC, id DESC`, string(scope.TenantID))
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
	res, err := r.s.q().ExecContext(ctx, `UPDATE api_keys SET last_used_at = $1, last_used_ip_hash = $2 WHERE tenant_id = $3 AND id = $4`,
		usedAt.UTC(), pgStringPtr(ipHash), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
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

func scanAssignment(row interface{ Scan(...any) error }) (domain.AgentAssignment, error) {
	var out domain.AgentAssignment
	var status string
	var delivered, leaseExpires sql.NullTime
	if err := row.Scan(&out.ID, &out.TenantID, &out.ServerID, &out.AgentID, &out.OperationTaskID, &status, &out.Attempt, &delivered, &leaseExpires, &out.CreatedAt); err != nil {
		return out, store.MapError(err)
	}
	out.Status = domain.AgentAssignmentStatus(status)
	out.DeliveredAt = pgNullTimePtr(delivered)
	out.LeaseExpiresAt = pgNullTimePtr(leaseExpires)
	return out, nil
}

func (r assignmentRepo) GetByTaskAttempt(ctx context.Context, scope domain.TenantScope, taskID domain.ID, attempt int) (domain.AgentAssignment, error) {
	if err := scope.Validate(); err != nil {
		return domain.AgentAssignment{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT id, tenant_id, server_id, agent_id, operation_task_id, status, attempt, delivered_at, lease_expires_at, created_at
		FROM agent_assignments WHERE tenant_id = $1 AND operation_task_id = $2 AND attempt = $3`, string(scope.TenantID), string(taskID), attempt)
	return scanAssignment(row)
}

func (r assignmentRepo) UpdateStatus(ctx context.Context, scope domain.TenantScope, id domain.ID, status domain.AgentAssignmentStatus, deliveredAt, leaseExpiresAt *time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if !status.Valid() {
		return domain.ValidationError("status", "invalid assignment status")
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE agent_assignments SET status = $1, delivered_at = $2, lease_expires_at = $3
		WHERE tenant_id = $4 AND id = $5`, string(status), pgTimePtr(deliveredAt), pgTimePtr(leaseExpiresAt), string(scope.TenantID), string(id))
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
		FROM agent_assignments WHERE tenant_id = $1 AND operation_task_id = $2 ORDER BY attempt ASC, created_at ASC`, string(scope.TenantID), string(taskID))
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
	var lastHeartbeat sql.NullTime
	if err := row.Scan(&out.TenantID, &out.ServerID, &out.AgentID, &out.ServerName, &out.Status, &out.ProtocolVersion,
		&out.AgentVersion, &caps, &out.OS, &out.Arch, &clock, &out.BufferDepthBytes, &lastHeartbeat, &out.CreatedAt, &out.UpdatedAt); err != nil {
		return out, store.MapError(err)
	}
	if err := json.Unmarshal([]byte(caps), &out.Capabilities); err != nil {
		return out, fmt.Errorf("decode agent capabilities: %w", err)
	}
	if clock.Valid {
		v := clock.Int64
		out.ClockOffsetMS = &v
	}
	out.LastHeartbeatAt = pgNullTimePtr(lastHeartbeat)
	return out, nil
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
		err := tx.q().QueryRowContext(ctx, `SELECT id, kind FROM servers WHERE tenant_id = $1 AND name = $2`, string(scope.TenantID), serverName).Scan(&serverID, &kind)
		if errors.Is(err, sql.ErrNoRows) {
			serverID, err = tx.nextID()
			if err != nil {
				return err
			}
			if _, err := tx.q().ExecContext(ctx, `INSERT INTO servers
				(id, tenant_id, name, location, tags, kind, status, desired_generation, observed_generation, last_seen_at, labels, created_at, updated_at, version)
				VALUES ($1,$2,$3,'','[]'::jsonb,'local','offline',0,0,NULL,'{}'::jsonb,$4,$4,1)`,
				string(serverID), string(scope.TenantID), serverName, now); err != nil {
				return store.MapError(err)
			}
		} else if err != nil {
			return store.MapError(err)
		} else if kind != "local" {
			return domain.ValidationError("server_name", "server exists and is not a local server")
		}
		var agentID domain.ID
		err = tx.q().QueryRowContext(ctx, `SELECT id FROM server_agents WHERE tenant_id = $1 AND server_id = $2`, string(scope.TenantID), string(serverID)).Scan(&agentID)
		if errors.Is(err, sql.ErrNoRows) {
			agentID, err = tx.nextID()
			if err != nil {
				return err
			}
			if _, err := tx.q().ExecContext(ctx, `INSERT INTO server_agents
				(id, tenant_id, server_id, status, protocol_version, agent_version, capabilities, last_heartbeat_at, clock_offset_ms, buffer_depth_bytes, os, arch, created_at, updated_at)
				VALUES ($1,$2,$3,'offline',$4,$5,$6::jsonb,NULL,NULL,0,$7,$8,$9,$9)`,
				string(agentID), string(scope.TenantID), string(serverID), protocolVersion, agentVersion, string(capsBytes), osName, arch, now); err != nil {
				return store.MapError(err)
			}
		} else if err != nil {
			return store.MapError(err)
		} else {
			if _, err := tx.q().ExecContext(ctx, `UPDATE server_agents SET protocol_version = $1, agent_version = $2, capabilities = $3::jsonb, os = $4, arch = $5, updated_at = $6 WHERE tenant_id = $7 AND id = $8`,
				protocolVersion, agentVersion, string(capsBytes), osName, arch, now, string(scope.TenantID), string(agentID)); err != nil {
				return store.MapError(err)
			}
		}
		row := tx.q().QueryRowContext(ctx, `SELECT `+localAgentColumns+` FROM servers s JOIN server_agents a ON a.server_id = s.id AND a.tenant_id = s.tenant_id WHERE s.tenant_id = $1 AND s.id = $2`, string(scope.TenantID), string(serverID))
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
		WHERE s.tenant_id = $1 AND s.kind = 'local' ORDER BY s.created_at ASC, s.id ASC LIMIT 1`, string(scope.TenantID))
	return scanLocalAgent(row)
}

func (r localAgentRepo) GetAgent(ctx context.Context, scope domain.TenantScope, agentID domain.ID) (domain.LocalAgent, error) {
	if err := scope.Validate(); err != nil {
		return domain.LocalAgent{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+localAgentColumns+` FROM servers s JOIN server_agents a ON a.server_id = s.id AND a.tenant_id = s.tenant_id
		WHERE s.tenant_id = $1 AND a.id = $2`, string(scope.TenantID), string(agentID))
	return scanLocalAgent(row)
}

func (r localAgentRepo) GetAgentByServerID(ctx context.Context, scope domain.TenantScope, serverID domain.ID) (domain.LocalAgent, error) {
	if err := scope.Validate(); err != nil {
		return domain.LocalAgent{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+localAgentColumns+` FROM servers s JOIN server_agents a ON a.server_id = s.id AND a.tenant_id = s.tenant_id
		WHERE s.tenant_id = $1 AND s.id = $2`, string(scope.TenantID), string(serverID))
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
		if err := tx.q().QueryRowContext(ctx, `SELECT server_id FROM server_agents WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(agentID)).Scan(&serverID); err != nil {
			return store.MapError(err)
		}
		res, err := tx.q().ExecContext(ctx, `UPDATE server_agents SET status = $1, protocol_version = $2, agent_version = $3, capabilities = $4::jsonb, last_heartbeat_at = $5, clock_offset_ms = $6, buffer_depth_bytes = $7, os = $8, arch = $9, updated_at = $5 WHERE tenant_id = $10 AND id = $11`,
			status, protocolVersion, agentVersion, string(capsBytes), at.UTC(), clockOffset, bufferDepth, osName, arch, string(scope.TenantID), string(agentID))
		if err != nil {
			return store.MapError(err)
		}
		if err := requireAffected(res); err != nil {
			return err
		}
		_, err = tx.q().ExecContext(ctx, `UPDATE servers SET status = $1, last_seen_at = $2, core_agent_version = $3, updated_at = $2, version = version + 1 WHERE tenant_id = $4 AND id = $5`,
			status, at.UTC(), agentVersion, string(scope.TenantID), string(serverID))
		return store.MapError(err)
	})
}

// --- M5 core versions, instances and configurations ---

type coreVersionRepo struct{ s *Store }

func (s *Store) CoreVersions() store.CoreVersionRepository { return coreVersionRepo{s: s} }

const coreVersionColumns = `id, version, channel, os, arch, artifact_url, sha256, signature, manifest, released_at, min_platform_version, status, created_at`

func scanCoreVersion(row interface{ Scan(...any) error }) (domain.CoreVersion, error) {
	var out domain.CoreVersion
	var manifest, status string
	var minPlatform sql.NullString
	if err := row.Scan(&out.ID, &out.Version, &out.Channel, &out.OS, &out.Arch, &out.ArtifactURL,
		&out.SHA256, &out.Signature, &manifest, &out.ReleasedAt, &minPlatform, &status, &out.CreatedAt); err != nil {
		return out, store.MapError(err)
	}
	out.Manifest = manifest
	out.MinPlatformVersion = pgNullStringPtr(minPlatform)
	out.Status = domain.CoreVersionStatus(status)
	out.ReleasedAt = out.ReleasedAt.UTC()
	out.CreatedAt = out.CreatedAt.UTC()
	return out, nil
}

func (r coreVersionRepo) Create(ctx context.Context, version domain.CoreVersion) error {
	if err := version.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO hysteria_core_versions
		(id, version, channel, os, arch, artifact_url, sha256, signature, manifest, released_at, min_platform_version, status, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10,$11,$12,$13)`,
		string(version.ID), version.Version, version.Channel, version.OS, version.Arch, version.ArtifactURL,
		version.SHA256, version.Signature, version.Manifest, version.ReleasedAt.UTC(), pgStringPtr(version.MinPlatformVersion),
		string(version.Status), version.CreatedAt.UTC())
	return store.MapError(err)
}

func (r coreVersionRepo) Get(ctx context.Context, id domain.ID) (domain.CoreVersion, error) {
	row := r.s.q().QueryRowContext(ctx, `SELECT `+coreVersionColumns+` FROM hysteria_core_versions WHERE id = $1`, string(id))
	return scanCoreVersion(row)
}

func (r coreVersionRepo) GetByVersion(ctx context.Context, version, osName, arch string) (domain.CoreVersion, error) {
	row := r.s.q().QueryRowContext(ctx, `SELECT `+coreVersionColumns+` FROM hysteria_core_versions WHERE version = $1 AND os = $2 AND arch = $3`, version, osName, arch)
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
	var status, authMode string
	var activeConfig, observed sql.NullString
	var enabled bool
	if err := row.Scan(&out.ID, &out.TenantID, &out.ServerID, &out.Name, &out.CoreVersionID, &status, &authMode,
		&out.UnitName, &activeConfig, &observed, &enabled, &out.CreatedAt, &out.UpdatedAt, &out.Version); err != nil {
		return out, store.MapError(err)
	}
	out.Status = domain.InstanceStatus(status)
	out.AuthMode = domain.InstanceAuthMode(authMode)
	out.ActiveConfigID = pgNullIDPtr(activeConfig)
	out.ObservedConfigSHA256 = pgNullStringPtr(observed)
	out.Enabled = enabled
	out.CreatedAt = out.CreatedAt.UTC()
	out.UpdatedAt = out.UpdatedAt.UTC()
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
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO hysteria_instances
		(id, tenant_id, server_id, name, core_version_id, status, auth_mode, unit_name, active_config_id, observed_config_sha256, enabled, created_at, updated_at, version)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		string(instance.ID), string(instance.TenantID), string(instance.ServerID), instance.Name, string(instance.CoreVersionID),
		string(instance.Status), string(instance.AuthMode), instance.UnitName, pgIDPtr(instance.ActiveConfigID),
		pgStringPtr(instance.ObservedConfigSHA256), instance.Enabled, instance.CreatedAt.UTC(), instance.UpdatedAt.UTC(), int64(instance.Version))
	return store.MapError(err)
}

func (r instanceRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.HysteriaInstance, error) {
	if err := scope.Validate(); err != nil {
		return domain.HysteriaInstance{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+instanceColumns+` FROM hysteria_instances WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(id))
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
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+instanceColumns+` FROM hysteria_instances WHERE tenant_id = $1 ORDER BY created_at DESC, id DESC LIMIT $2`, string(scope.TenantID), limit)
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
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+instanceColumns+` FROM hysteria_instances ORDER BY created_at ASC, id ASC LIMIT $1`, limit)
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
	res, err := r.s.q().ExecContext(ctx, `UPDATE hysteria_instances SET status = $1, active_config_id = $2, observed_config_sha256 = $3,
		enabled = $4, updated_at = $5, version = version + 1
		WHERE tenant_id = $6 AND id = $7 AND version = $8`,
		string(instance.Status), pgIDPtr(instance.ActiveConfigID), pgStringPtr(instance.ObservedConfigSHA256),
		instance.Enabled, instance.UpdatedAt.UTC(), string(scope.TenantID), string(instance.ID), int64(instance.Version))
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
	var status, validation string
	var createdBy, superseded sql.NullString
	var applied sql.NullTime
	if err := row.Scan(&out.ID, &out.TenantID, &out.InstanceID, &out.Generation, &status, &out.ConfigDocument,
		&out.ConfigSHA256, &validation, &createdBy, &out.CreatedAt, &applied, &superseded); err != nil {
		return out, store.MapError(err)
	}
	out.Status = domain.ConfigStatus(status)
	out.ValidationResult = validation
	out.CreatedBy = pgNullIDPtr(createdBy)
	out.SupersededBy = pgNullIDPtr(superseded)
	out.CreatedAt = out.CreatedAt.UTC()
	out.AppliedAt = pgNullTimePtr(applied)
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
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9,$10,$11,$12)`,
		string(config.ID), string(config.TenantID), string(config.InstanceID), config.Generation, string(config.Status),
		config.ConfigDocument, config.ConfigSHA256, config.ValidationResult, pgIDPtr(config.CreatedBy),
		config.CreatedAt.UTC(), pgTimePtr(config.AppliedAt), pgIDPtr(config.SupersededBy))
	return store.MapError(err)
}

func (r configurationRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.ServerConfiguration, error) {
	if err := scope.Validate(); err != nil {
		return domain.ServerConfiguration{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+configurationColumns+` FROM server_configurations WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(id))
	return scanServerConfiguration(row)
}

func (r configurationRepo) GetByInstanceGeneration(ctx context.Context, scope domain.TenantScope, instanceID domain.ID, generation int64) (domain.ServerConfiguration, error) {
	if err := scope.Validate(); err != nil {
		return domain.ServerConfiguration{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+configurationColumns+` FROM server_configurations
		WHERE tenant_id = $1 AND instance_id = $2 AND generation = $3`, string(scope.TenantID), string(instanceID), generation)
	return scanServerConfiguration(row)
}

func (r configurationRepo) ListByInstance(ctx context.Context, scope domain.TenantScope, instanceID domain.ID) ([]domain.ServerConfiguration, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+configurationColumns+` FROM server_configurations
		WHERE tenant_id = $1 AND instance_id = $2 ORDER BY generation DESC`, string(scope.TenantID), string(instanceID))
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
	res, err := r.s.q().ExecContext(ctx, `UPDATE server_configurations SET status = $1, applied_at = $2, superseded_by = $3
		WHERE tenant_id = $4 AND id = $5`, string(status), pgTimePtr(appliedAt), pgIDPtr(supersededBy), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r configurationRepo) UpdateConfigDocument(ctx context.Context, scope domain.TenantScope, id domain.ID, document []byte) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE server_configurations SET config_document = $1 WHERE tenant_id = $2 AND id = $3`,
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

func (r idempotencyRepo) Complete(ctx context.Context, scope domain.TenantScope, principalID, endpointScope, key, requestHash string, status int, body []byte) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE idempotency_keys
		SET response_status = $1, response_body = $2
		WHERE tenant_id = $3 AND principal_id = $4 AND endpoint_scope = $5 AND key = $6 AND request_hash = $7 AND response_status IS NULL`,
		status, pgBytes(body), string(scope.TenantID), principalID, endpointScope, key, requestHash)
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
		WHERE tenant_id = $1 AND principal_id = $2 AND endpoint_scope = $3 AND key = $4 AND response_status IS NULL`,
		string(scope.TenantID), principalID, endpointScope, key)
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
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
		var lastSeq int64
		var query string
		var args []any
		if input.TenantID == nil {
			query = `SELECT event_hash, chain_seq FROM audit_events WHERE tenant_id IS NULL ORDER BY chain_seq DESC LIMIT 1`
		} else {
			query = `SELECT event_hash, chain_seq FROM audit_events WHERE tenant_id = $1 ORDER BY chain_seq DESC LIMIT 1`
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
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16::jsonb,$17,$18,$19)`,
			string(event.ID), pgIDPtr(event.TenantID), event.TS.UTC(), string(event.ActorType), pgStringPtr(event.ActorID),
			event.Action, event.ResourceType, pgStringPtr(event.ResourceID), string(event.Outcome), pgStringPtr(event.IP),
			event.UserAgent, pgStringPtr(event.RequestID), pgIDPtr(event.TaskID), pgStringPtr(event.BeforeHash),
			pgStringPtr(event.AfterHash), event.Metadata, event.ChainSeq, event.PrevHash, event.EventHash)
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
	var actorType, outcome, action, resourceType, userAgent, metadata, prevHash, eventHash string
	if err := row.Scan(&out.ID, &tenant, &out.TS, &actorType, &actorID, &action, &resourceType, &resourceID, &outcome, &ip,
		&userAgent, &requestID, &taskID, &beforeHash, &afterHash, &metadata, &out.ChainSeq, &prevHash, &eventHash); err != nil {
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
	conds := []string{"tenant_id = $1"}
	args := []any{string(scope.TenantID)}
	add := func(cond string, value any) {
		args = append(args, value)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}
	if filter.ActorType != nil {
		add("actor_type = $%d", string(*filter.ActorType))
	}
	if filter.ActorID != nil {
		add("actor_id = $%d", *filter.ActorID)
	}
	if filter.Action != nil {
		add("action = $%d", *filter.Action)
	}
	if filter.ResourceType != nil {
		add("resource_type = $%d", *filter.ResourceType)
	}
	if filter.ResourceID != nil {
		add("resource_id = $%d", *filter.ResourceID)
	}
	if filter.Outcome != nil {
		add("outcome = $%d", string(*filter.Outcome))
	}
	if filter.From != nil {
		add("ts >= $%d", filter.From.UTC())
	}
	if filter.To != nil {
		add("ts < $%d", filter.To.UTC())
	}
	if filter.BeforeTS != nil && filter.BeforeID != nil {
		args = append(args, filter.BeforeTS.UTC())
		tsIdx := len(args)
		args = append(args, string(*filter.BeforeID))
		idIdx := len(args)
		conds = append(conds, fmt.Sprintf("(ts < $%d OR (ts = $%d AND id < $%d))", tsIdx, tsIdx, idIdx))
	}
	args = append(args, limit)
	query := fmt.Sprintf(`SELECT %s FROM audit_events WHERE %s ORDER BY ts DESC, id DESC LIMIT $%d`, auditColumns, strings.Join(conds, " AND "), len(args))
	rows, err := r.s.q().QueryContext(ctx, query, args...)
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
		rows, err = r.s.q().QueryContext(ctx, `SELECT `+auditColumns+` FROM audit_events WHERE tenant_id = $1 ORDER BY chain_seq ASC, ts ASC, id ASC`, string(scope.TenantID))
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

func (r taskRepo) GetByIdempotencyKey(ctx context.Context, scope domain.TenantScope, key string) (domain.OperationTask, error) {
	if err := scope.Validate(); err != nil {
		return domain.OperationTask{}, err
	}
	if strings.TrimSpace(key) == "" {
		return domain.OperationTask{}, domain.ValidationError("idempotency_key", "must not be empty")
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+taskColumns+` FROM operation_tasks WHERE tenant_id = $1 AND idempotency_key = $2`, string(scope.TenantID), key)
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
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+taskColumns+` FROM operation_tasks WHERE tenant_id = $1 ORDER BY created_at DESC, id DESC LIMIT $2`, string(scope.TenantID), limit)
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
	serverClause := "server_id = $1"
	args := []any{string(serverID)}
	if unassigned {
		serverClause = "(server_id = $1 OR server_id IS NULL)"
	}
	// $1 server, $2 worker, $3 lease, $4 now, $5 tenant, $6 expiry, $7 limit
	query := `WITH candidates AS (
			SELECT id FROM operation_tasks
			WHERE tenant_id = $5 AND ` + serverClause + `
			  AND (status = 'queued' OR (status IN ('leased', 'dispatched') AND lease_expires_at IS NOT NULL AND lease_expires_at < $6))
			  AND attempt < max_attempts
			ORDER BY created_at ASC, id ASC
			FOR UPDATE SKIP LOCKED
			LIMIT $7
		)
		UPDATE operation_tasks t
		SET status = 'leased', lease_owner = $2, lease_expires_at = $3, attempt = t.attempt + 1, started_at = COALESCE(t.started_at, $4)
		FROM candidates c WHERE t.id = c.id
		RETURNING ` + prefixedColumns("t", taskColumns)
	args = append(args, worker, leaseUntil.UTC(), now, string(scope.TenantID), now, limit)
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

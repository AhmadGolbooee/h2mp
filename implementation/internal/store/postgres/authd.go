package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

func pgIntPtr(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

func pgNullIntPtr(ns sql.NullInt64) (*int, error) {
	if !ns.Valid {
		return nil, nil
	}
	v := int(ns.Int64)
	if int64(v) != ns.Int64 {
		return nil, fmt.Errorf("integer out of range")
	}
	return &v, nil
}

// --- client users ---

type clientUserRepo struct{ s *Store }

func (s *Store) Users() store.ClientUserRepository { return clientUserRepo{s: s} }

const clientUserColumns = `id, tenant_id, username, display_name, status, expires_at, access_profile_id, auth_policy_id, notes, tags, last_auth_at, created_at, updated_at, deleted_at, version`

func scanClientUser(row interface{ Scan(...any) error }) (domain.ClientUser, error) {
	var out domain.ClientUser
	var status string
	var expires, lastAuth, deleted sql.NullTime
	var authPolicyID sql.NullString
	var version int64
	if err := row.Scan(&out.ID, &out.TenantID, &out.Username, &out.DisplayName, &status, &expires,
		&out.AccessProfileID, &authPolicyID, &out.Notes, &out.Tags, &lastAuth, &out.CreatedAt, &out.UpdatedAt, &deleted, &version); err != nil {
		return out, store.MapError(err)
	}
	out.Status = domain.UserStatus(status)
	out.AuthPolicyID = pgNullIDPtr(authPolicyID)
	out.ExpiresAt = pgNullTimePtr(expires)
	out.LastAuthAt = pgNullTimePtr(lastAuth)
	out.DeletedAt = pgNullTimePtr(deleted)
	out.CreatedAt = out.CreatedAt.UTC()
	out.UpdatedAt = out.UpdatedAt.UTC()
	out.Version = domain.Version(version)
	return out, nil
}

func (r clientUserRepo) Create(ctx context.Context, scope domain.TenantScope, user domain.ClientUser) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if user.TenantID == "" {
		user.TenantID = scope.TenantID
	}
	if user.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "user tenant does not match scope")
	}
	if err := user.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO users
		(id, tenant_id, username, display_name, status, expires_at, access_profile_id, auth_policy_id, notes, tags, last_auth_at, created_at, updated_at, deleted_at, version)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11,$12,$13,$14,$15)`,
		string(user.ID), string(user.TenantID), user.Username, user.DisplayName, string(user.Status),
		pgTimePtr(user.ExpiresAt), string(user.AccessProfileID), pgIDPtr(user.AuthPolicyID),
		user.Notes, user.Tags, pgTimePtr(user.LastAuthAt), user.CreatedAt.UTC(), user.UpdatedAt.UTC(),
		pgTimePtr(user.DeletedAt), int64(user.Version))
	return store.MapError(err)
}

func (r clientUserRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.ClientUser, error) {
	if err := scope.Validate(); err != nil {
		return domain.ClientUser{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+clientUserColumns+` FROM users WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(id))
	return scanClientUser(row)
}

func (r clientUserRepo) GetByUsername(ctx context.Context, scope domain.TenantScope, username string) (domain.ClientUser, error) {
	if err := scope.Validate(); err != nil {
		return domain.ClientUser{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+clientUserColumns+` FROM users WHERE tenant_id = $1 AND username = $2`, string(scope.TenantID), strings.ToLower(strings.TrimSpace(username)))
	return scanClientUser(row)
}

func (r clientUserRepo) List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.ClientUser, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+clientUserColumns+` FROM users WHERE tenant_id = $1 ORDER BY created_at DESC, id DESC LIMIT $2`, string(scope.TenantID), limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.ClientUser
	for rows.Next() {
		item, scanErr := scanClientUser(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r clientUserRepo) Update(ctx context.Context, scope domain.TenantScope, user domain.ClientUser) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if user.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "user tenant does not match scope")
	}
	if err := user.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE users SET display_name = $1, status = $2, expires_at = $3, access_profile_id = $4,
		auth_policy_id = $5, notes = $6, tags = $7::jsonb, last_auth_at = $8, updated_at = $9, deleted_at = $10, version = version + 1
		WHERE tenant_id = $11 AND id = $12 AND version = $13`,
		user.DisplayName, string(user.Status), pgTimePtr(user.ExpiresAt), string(user.AccessProfileID),
		pgIDPtr(user.AuthPolicyID), user.Notes, user.Tags, pgTimePtr(user.LastAuthAt),
		user.UpdatedAt.UTC(), pgTimePtr(user.DeletedAt), string(scope.TenantID), string(user.ID), int64(user.Version))
	if err != nil {
		return store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ConflictError("user version conflict")
	}
	return nil
}

// --- user credentials ---

type userCredentialRepo struct{ s *Store }

func (s *Store) Credentials() store.UserCredentialRepository { return userCredentialRepo{s: s} }

const userCredentialColumns = `id, tenant_id, user_id, subscription_id, kind, secret_ciphertext, lookup_hash, version, status, rotated_at, expires_at, created_at`

func scanUserCredential(row interface{ Scan(...any) error }) (domain.UserCredential, error) {
	var out domain.UserCredential
	var kind, status string
	var subID sql.NullString
	var rotated, expires sql.NullTime
	var version int64
	if err := row.Scan(&out.ID, &out.TenantID, &out.UserID, &subID, &kind, &out.SecretCiphertext, &out.LookupHash,
		&version, &status, &rotated, &expires, &out.CreatedAt); err != nil {
		return out, store.MapError(err)
	}
	if subID.Valid && subID.String != "" {
		id := domain.ID(subID.String)
		out.SubscriptionID = &id
	}
	out.Kind = domain.UserCredentialKind(kind)
	out.Status = domain.UserCredentialStatus(status)
	out.Version = version
	out.RotatedAt = pgNullTimePtr(rotated)
	out.ExpiresAt = pgNullTimePtr(expires)
	out.CreatedAt = out.CreatedAt.UTC()
	return out, nil
}

func (r userCredentialRepo) Create(ctx context.Context, scope domain.TenantScope, cred domain.UserCredential) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if cred.TenantID == "" {
		cred.TenantID = scope.TenantID
	}
	if cred.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "credential tenant does not match scope")
	}
	if err := cred.Validate(); err != nil {
		return err
	}
	var cipher any
	if cred.SecretCiphertext != nil {
		cipher = cred.SecretCiphertext
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO user_credentials
		(id, tenant_id, user_id, kind, secret_ciphertext, lookup_hash, version, status, rotated_at, expires_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		string(cred.ID), string(cred.TenantID), string(cred.UserID), string(cred.Kind), cipher,
		cred.LookupHash, cred.Version, string(cred.Status), pgTimePtr(cred.RotatedAt),
		pgTimePtr(cred.ExpiresAt), cred.CreatedAt.UTC())
	return store.MapError(err)
}

func (r userCredentialRepo) GetActiveForUser(ctx context.Context, scope domain.TenantScope, userID domain.ID, kind domain.UserCredentialKind) (domain.UserCredential, error) {
	if err := scope.Validate(); err != nil {
		return domain.UserCredential{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+userCredentialColumns+` FROM user_credentials
		WHERE tenant_id = $1 AND user_id = $2 AND subscription_id IS NULL AND kind = $3 AND status = 'active'`, string(scope.TenantID), string(userID), string(kind))
	return scanUserCredential(row)
}

func (r userCredentialRepo) GetByLookupHash(ctx context.Context, scope domain.TenantScope, lookupHash string) (domain.UserCredential, error) {
	if err := scope.Validate(); err != nil {
		return domain.UserCredential{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+userCredentialColumns+` FROM user_credentials
		WHERE tenant_id = $1 AND lookup_hash = $2`, string(scope.TenantID), lookupHash)
	return scanUserCredential(row)
}

func (r userCredentialRepo) ListByUser(ctx context.Context, scope domain.TenantScope, userID domain.ID) ([]domain.UserCredential, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+userCredentialColumns+` FROM user_credentials
		WHERE tenant_id = $1 AND user_id = $2 ORDER BY version DESC, created_at DESC`, string(scope.TenantID), string(userID))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.UserCredential
	for rows.Next() {
		item, scanErr := scanUserCredential(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r userCredentialRepo) ListBySubscription(ctx context.Context, scope domain.TenantScope, subscriptionID domain.ID) ([]domain.UserCredential, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+userCredentialColumns+` FROM user_credentials WHERE tenant_id=$1 AND subscription_id=$2 ORDER BY version DESC, created_at DESC`, string(scope.TenantID), string(subscriptionID))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.UserCredential
	for rows.Next() {
		item, scanErr := scanUserCredential(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r userCredentialRepo) Revoke(ctx context.Context, scope domain.TenantScope, id domain.ID, revokedAt time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE user_credentials SET status = 'revoked', rotated_at = $1
		WHERE tenant_id = $2 AND id = $3`, revokedAt.UTC(), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r userCredentialRepo) UpdateSecretCiphertext(ctx context.Context, scope domain.TenantScope, id domain.ID, ciphertext []byte) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE user_credentials SET secret_ciphertext = $1 WHERE tenant_id = $2 AND id = $3`,
		ciphertext, string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

// --- access profiles ---

type accessProfileRepo struct{ s *Store }

func (s *Store) AccessProfiles() store.AccessProfileRepository { return accessProfileRepo{s: s} }

const accessProfileColumns = `id, tenant_id, name, description, client_template, subscription_formats, is_default, created_at, updated_at, version`

func scanAccessProfile(row interface{ Scan(...any) error }) (domain.AccessProfile, error) {
	var out domain.AccessProfile
	var isDefault bool
	var version int64
	if err := row.Scan(&out.ID, &out.TenantID, &out.Name, &out.Description, &out.ClientTemplate,
		&out.SubscriptionFormats, &isDefault, &out.CreatedAt, &out.UpdatedAt, &version); err != nil {
		return out, store.MapError(err)
	}
	out.IsDefault = isDefault
	out.CreatedAt = out.CreatedAt.UTC()
	out.UpdatedAt = out.UpdatedAt.UTC()
	out.Version = domain.Version(version)
	return out, nil
}

func (r accessProfileRepo) Create(ctx context.Context, scope domain.TenantScope, profile domain.AccessProfile) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if profile.TenantID == "" {
		profile.TenantID = scope.TenantID
	}
	if profile.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "access profile tenant does not match scope")
	}
	if err := profile.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO access_profiles
		(id, tenant_id, name, description, client_template, subscription_formats, is_default, created_at, updated_at, version)
		VALUES ($1,$2,$3,$4,$5::jsonb,$6::jsonb,$7,$8,$9,$10)`,
		string(profile.ID), string(profile.TenantID), strings.TrimSpace(profile.Name), profile.Description,
		profile.ClientTemplate, profile.SubscriptionFormats, profile.IsDefault,
		profile.CreatedAt.UTC(), profile.UpdatedAt.UTC(), int64(profile.Version))
	return store.MapError(err)
}

func (r accessProfileRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.AccessProfile, error) {
	if err := scope.Validate(); err != nil {
		return domain.AccessProfile{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+accessProfileColumns+` FROM access_profiles WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(id))
	return scanAccessProfile(row)
}

func (r accessProfileRepo) GetByName(ctx context.Context, scope domain.TenantScope, name string) (domain.AccessProfile, error) {
	if err := scope.Validate(); err != nil {
		return domain.AccessProfile{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+accessProfileColumns+` FROM access_profiles WHERE tenant_id = $1 AND name = $2`, string(scope.TenantID), strings.TrimSpace(name))
	return scanAccessProfile(row)
}

func (r accessProfileRepo) List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.AccessProfile, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+accessProfileColumns+` FROM access_profiles WHERE tenant_id = $1 ORDER BY is_default DESC, name ASC, id ASC LIMIT $2`, string(scope.TenantID), limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.AccessProfile
	for rows.Next() {
		item, scanErr := scanAccessProfile(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r accessProfileRepo) Update(ctx context.Context, scope domain.TenantScope, profile domain.AccessProfile) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if profile.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "access profile tenant does not match scope")
	}
	if err := profile.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE access_profiles SET name = $1, description = $2, client_template = $3::jsonb,
		subscription_formats = $4::jsonb, is_default = $5, updated_at = $6, version = version + 1
		WHERE tenant_id = $7 AND id = $8 AND version = $9`,
		strings.TrimSpace(profile.Name), profile.Description, profile.ClientTemplate, profile.SubscriptionFormats,
		profile.IsDefault, profile.UpdatedAt.UTC(), string(scope.TenantID), string(profile.ID), int64(profile.Version))
	if err != nil {
		return store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ConflictError("access profile version conflict")
	}
	return nil
}

func (r accessProfileRepo) Delete(ctx context.Context, scope domain.TenantScope, id domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `DELETE FROM access_profiles WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r accessProfileRepo) ClearDefault(ctx context.Context, scope domain.TenantScope, exceptID *domain.ID, now time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if exceptID != nil {
		_, err := r.s.q().ExecContext(ctx, `UPDATE access_profiles SET is_default = false, updated_at = $1, version = version + 1
			WHERE tenant_id = $2 AND is_default = true AND id != $3`, now.UTC(), string(scope.TenantID), string(*exceptID))
		return store.MapError(err)
	}
	_, err := r.s.q().ExecContext(ctx, `UPDATE access_profiles SET is_default = false, updated_at = $1, version = version + 1
		WHERE tenant_id = $2 AND is_default = true`, now.UTC(), string(scope.TenantID))
	return store.MapError(err)
}

// --- authentication policies ---

type authPolicyRepo struct{ s *Store }

func (s *Store) AuthPolicies() store.AuthenticationPolicyRepository { return authPolicyRepo{s: s} }

const authPolicyColumns = `id, tenant_id, name, instance_id, mode, offline_snapshot_ttl_seconds, fail_closed,
	device_limit_default, online_limit_default, ip_limit_default, allow_hwid, priority, enabled, created_at, updated_at, version`

func scanAuthPolicy(row interface{ Scan(...any) error }) (domain.AuthenticationPolicy, error) {
	var out domain.AuthenticationPolicy
	var instanceID sql.NullString
	var deviceLimit, onlineLimit, ipLimit sql.NullInt64
	var mode string
	var version int64
	if err := row.Scan(&out.ID, &out.TenantID, &out.Name, &instanceID, &mode, &out.OfflineSnapshotTTLSeconds,
		&out.FailClosed, &deviceLimit, &onlineLimit, &ipLimit, &out.AllowHWID, &out.Priority, &out.Enabled,
		&out.CreatedAt, &out.UpdatedAt, &version); err != nil {
		return out, store.MapError(err)
	}
	out.InstanceID = pgNullIDPtr(instanceID)
	out.Mode = domain.AuthPolicyMode(mode)
	var err error
	if out.DeviceLimitDefault, err = pgNullIntPtr(deviceLimit); err != nil {
		return out, err
	}
	if out.OnlineLimitDefault, err = pgNullIntPtr(onlineLimit); err != nil {
		return out, err
	}
	if out.IPLimitDefault, err = pgNullIntPtr(ipLimit); err != nil {
		return out, err
	}
	out.CreatedAt = out.CreatedAt.UTC()
	out.UpdatedAt = out.UpdatedAt.UTC()
	out.Version = domain.Version(version)
	return out, nil
}

func (r authPolicyRepo) Create(ctx context.Context, scope domain.TenantScope, policy domain.AuthenticationPolicy) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if policy.TenantID == "" {
		policy.TenantID = scope.TenantID
	}
	if policy.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "policy tenant does not match scope")
	}
	if err := policy.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO authentication_policies
		(id, tenant_id, name, instance_id, mode, offline_snapshot_ttl_seconds, fail_closed,
		 device_limit_default, online_limit_default, ip_limit_default, allow_hwid, priority, enabled, created_at, updated_at, version)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		string(policy.ID), string(policy.TenantID), strings.TrimSpace(policy.Name), pgIDPtr(policy.InstanceID),
		string(policy.Mode), policy.OfflineSnapshotTTLSeconds, policy.FailClosed,
		pgIntPtr(policy.DeviceLimitDefault), pgIntPtr(policy.OnlineLimitDefault), pgIntPtr(policy.IPLimitDefault),
		policy.AllowHWID, policy.Priority, policy.Enabled, policy.CreatedAt.UTC(), policy.UpdatedAt.UTC(), int64(policy.Version))
	return store.MapError(err)
}

func (r authPolicyRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.AuthenticationPolicy, error) {
	if err := scope.Validate(); err != nil {
		return domain.AuthenticationPolicy{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+authPolicyColumns+` FROM authentication_policies WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(id))
	return scanAuthPolicy(row)
}

func (r authPolicyRepo) List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.AuthenticationPolicy, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+authPolicyColumns+` FROM authentication_policies
		WHERE tenant_id = $1 ORDER BY priority DESC, name ASC, id ASC LIMIT $2`, string(scope.TenantID), limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.AuthenticationPolicy
	for rows.Next() {
		item, scanErr := scanAuthPolicy(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r authPolicyRepo) Update(ctx context.Context, scope domain.TenantScope, policy domain.AuthenticationPolicy) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if policy.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "policy tenant does not match scope")
	}
	if err := policy.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE authentication_policies SET name = $1, instance_id = $2, mode = $3,
		offline_snapshot_ttl_seconds = $4, fail_closed = $5, device_limit_default = $6, online_limit_default = $7,
		ip_limit_default = $8, allow_hwid = $9, priority = $10, enabled = $11, updated_at = $12, version = version + 1
		WHERE tenant_id = $13 AND id = $14 AND version = $15`,
		strings.TrimSpace(policy.Name), pgIDPtr(policy.InstanceID), string(policy.Mode),
		policy.OfflineSnapshotTTLSeconds, policy.FailClosed, pgIntPtr(policy.DeviceLimitDefault),
		pgIntPtr(policy.OnlineLimitDefault), pgIntPtr(policy.IPLimitDefault), policy.AllowHWID,
		policy.Priority, policy.Enabled, policy.UpdatedAt.UTC(), string(scope.TenantID),
		string(policy.ID), int64(policy.Version))
	if err != nil {
		return store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ConflictError("authentication policy version conflict")
	}
	return nil
}

func (r authPolicyRepo) Delete(ctx context.Context, scope domain.TenantScope, id domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `DELETE FROM authentication_policies WHERE tenant_id = $1 AND id = $2`, string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	return requireAffected(res)
}

func (r authPolicyRepo) GetEffectiveForInstance(ctx context.Context, scope domain.TenantScope, instanceID domain.ID) (domain.AuthenticationPolicy, error) {
	if err := scope.Validate(); err != nil {
		return domain.AuthenticationPolicy{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+authPolicyColumns+` FROM authentication_policies
		WHERE tenant_id = $1 AND enabled = true AND (instance_id = $2 OR instance_id IS NULL)
		ORDER BY CASE WHEN instance_id IS NOT NULL THEN 0 ELSE 1 END, priority DESC, updated_at DESC, id DESC LIMIT 1`,
		string(scope.TenantID), string(instanceID))
	return scanAuthPolicy(row)
}

// --- port allocations ---

type portAllocationRepo struct{ s *Store }

func (s *Store) PortAllocations() store.PortAllocationRepository { return portAllocationRepo{s: s} }

func (r portAllocationRepo) Allocate(ctx context.Context, scope domain.TenantScope, serverID, instanceID domain.ID, purpose string, start, end int, now time.Time) (int, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	if err := serverID.Validate("server_id"); err != nil {
		return 0, err
	}
	if err := instanceID.Validate("instance_id"); err != nil {
		return 0, err
	}
	if purpose != "adapter" {
		return 0, domain.ValidationError("purpose", "M6 only allocates adapter ports")
	}
	if err := domain.ValidatePortRange("port_range", start, end); err != nil {
		return 0, err
	}
	var allocated int
	err := r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		if _, err := tx.q().ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "h2mp:ports:tcp:"+string(serverID)); err != nil {
			return store.MapError(err)
		}
		used, err := tx.tcpPortRanges(ctx, scope.TenantID, serverID)
		if err != nil {
			return err
		}
		for port := start; port <= end; port++ {
			if !portInRanges(port, used) {
				allocated = port
				break
			}
		}
		if allocated == 0 {
			return domain.ConflictError("no free loopback adapter port available")
		}
		return tx.insertPortAllocation(ctx, scope.TenantID, serverID, instanceID, purpose, allocated, allocated, now)
	})
	return allocated, err
}

func (r portAllocationRepo) Reserve(ctx context.Context, scope domain.TenantScope, serverID, instanceID domain.ID, purpose string, port int, now time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if err := serverID.Validate("server_id"); err != nil {
		return err
	}
	if err := instanceID.Validate("instance_id"); err != nil {
		return err
	}
	if purpose != "adapter" {
		return domain.ValidationError("purpose", "M6 only reserves adapter ports")
	}
	if port < 1 || port > 65535 {
		return domain.ValidationError("port", "must be between 1 and 65535")
	}
	return r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		if _, err := tx.q().ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "h2mp:ports:tcp:"+string(serverID)); err != nil {
			return store.MapError(err)
		}
		used, err := tx.tcpPortRanges(ctx, scope.TenantID, serverID)
		if err != nil {
			return err
		}
		if portInRanges(port, used) {
			return domain.ConflictError("loopback adapter port is already allocated")
		}
		return tx.insertPortAllocation(ctx, scope.TenantID, serverID, instanceID, purpose, port, port, now)
	})
}

func (r portAllocationRepo) ReleaseByInstance(ctx context.Context, scope domain.TenantScope, instanceID domain.ID, now time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if err := instanceID.Validate("instance_id"); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `UPDATE port_allocations SET status = 'released', released_at = $1
		WHERE tenant_id = $2 AND instance_id = $3 AND purpose = 'adapter' AND status IN ('reserved', 'active')`,
		now.UTC(), string(scope.TenantID), string(instanceID))
	return store.MapError(err)
}

type portRange struct{ start, end int }

func (s *Store) tcpPortRanges(ctx context.Context, tenantID, serverID domain.ID) ([]portRange, error) {
	rows, err := s.q().QueryContext(ctx, `SELECT port_start, port_end FROM port_allocations
		WHERE tenant_id = $1 AND server_id = $2 AND protocol = 'tcp' AND status IN ('reserved', 'active')`,
		string(tenantID), string(serverID))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []portRange
	for rows.Next() {
		var r portRange
		if err := rows.Scan(&r.start, &r.end); err != nil {
			return nil, store.MapError(err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func portInRanges(port int, ranges []portRange) bool {
	for _, r := range ranges {
		if port >= r.start && port <= r.end {
			return true
		}
	}
	return false
}

func (s *Store) insertPortAllocation(ctx context.Context, tenantID, serverID, instanceID domain.ID, purpose string, start, end int, now time.Time) error {
	id, err := s.nextID()
	if err != nil {
		return err
	}
	_, err = s.q().ExecContext(ctx, `INSERT INTO port_allocations
		(id, tenant_id, server_id, instance_id, protocol, port_start, port_end, purpose, status, created_at, released_at)
		VALUES ($1,$2,$3,$4,'tcp',$5,$6,$7,'active',$8,NULL)`,
		string(id), string(tenantID), string(serverID), string(instanceID), start, end, purpose, now.UTC())
	if err != nil {
		return store.MapError(err)
	}
	return nil
}

package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type subscriptionRepo struct{ s *Store }

func subscriptionCiphertextBytes(b []byte) []byte {
	if len(b) == 0 {
		return []byte{}
	}
	return b
}

func (s *Store) Subscriptions() store.SubscriptionRepository { return subscriptionRepo{s: s} }

const subscriptionColumns = `id, tenant_id, user_id, access_profile_id, token_prefix, token_hash, token_ciphertext, status, formats,
	expires_at, last_fetched_at, fetch_count, rotated_at, max_concurrent_connections, created_at, updated_at, version`

func scanSubscription(row interface{ Scan(...any) error }) (domain.Subscription, error) {
	var s domain.Subscription
	var status, formats, created, updated string
	var expires, lastFetched, rotated sql.NullString
	var version int64
	if err := row.Scan(&s.ID, &s.TenantID, &s.UserID, &s.AccessProfileID, &s.TokenPrefix, &s.TokenHash, &s.TokenCiphertext,
		&status, &formats, &expires, &lastFetched, &s.FetchCount, &rotated, &s.MaxConcurrentConnections, &created, &updated, &version); err != nil {
		return s, store.MapError(err)
	}
	s.Status = domain.SubscriptionStatus(status)
	s.Formats = formats
	s.Version = domain.Version(version)
	var err error
	if s.ExpiresAt, err = nullTimePtr(expires); err != nil {
		return s, err
	}
	if s.LastFetchedAt, err = nullTimePtr(lastFetched); err != nil {
		return s, err
	}
	if s.RotatedAt, err = nullTimePtr(rotated); err != nil {
		return s, err
	}
	if s.CreatedAt, err = parseTS(created); err != nil {
		return s, err
	}
	if s.UpdatedAt, err = parseTS(updated); err != nil {
		return s, err
	}
	return s, nil
}

func (r subscriptionRepo) Create(ctx context.Context, scope domain.TenantScope, subscription domain.Subscription) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if subscription.TenantID == "" {
		subscription.TenantID = scope.TenantID
	}
	if subscription.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "subscription tenant does not match scope")
	}
	if err := subscription.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO subscriptions
		(id, tenant_id, user_id, access_profile_id, token_prefix, token_hash, token_ciphertext, status, formats,
		 expires_at, last_fetched_at, fetch_count, rotated_at, max_concurrent_connections, created_at, updated_at, version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(subscription.ID), string(subscription.TenantID), string(subscription.UserID), string(subscription.AccessProfileID),
		subscription.TokenPrefix, subscription.TokenHash, subscriptionCiphertextBytes(subscription.TokenCiphertext), string(subscription.Status), subscription.Formats,
		formatNullableTS(subscription.ExpiresAt), formatNullableTS(subscription.LastFetchedAt), subscription.FetchCount,
		formatNullableTS(subscription.RotatedAt), subscription.MaxConcurrentConnections, formatTS(subscription.CreatedAt), formatTS(subscription.UpdatedAt), int(subscription.Version))
	if err != nil {
		if store.IsUniqueViolation(err) {
			if strings.Contains(strings.ToLower(err.Error()), "token_hash") {
				return domain.ConflictError("subscription token conflict")
			}
			return domain.ConflictError("user already has an active subscription")
		}
		return store.MapError(err)
	}
	return nil
}

func (r subscriptionRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.Subscription, error) {
	if err := scope.Validate(); err != nil {
		return domain.Subscription{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+subscriptionColumns+` FROM subscriptions WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanSubscription(row)
}

func (r subscriptionRepo) GetByTokenHash(ctx context.Context, tokenHash string) (domain.Subscription, error) {
	if strings.TrimSpace(tokenHash) == "" {
		return domain.Subscription{}, domain.ValidationError("token_hash", "is required")
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+subscriptionColumns+` FROM subscriptions WHERE token_hash=?`, tokenHash)
	return scanSubscription(row)
}

func (r subscriptionRepo) GetActiveByUser(ctx context.Context, scope domain.TenantScope, userID domain.ID) (domain.Subscription, error) {
	if err := scope.Validate(); err != nil {
		return domain.Subscription{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+subscriptionColumns+` FROM subscriptions
		WHERE tenant_id=? AND user_id=? AND status='active'`, string(scope.TenantID), string(userID))
	return scanSubscription(row)
}

func (r subscriptionRepo) List(ctx context.Context, scope domain.TenantScope, filter store.SubscriptionFilter) ([]domain.Subscription, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	query := `SELECT ` + subscriptionColumns + ` FROM subscriptions WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if filter.UserID != nil {
		query += ` AND user_id=?`
		args = append(args, string(*filter.UserID))
	}
	if filter.Status != nil {
		query += ` AND status=?`
		args = append(args, string(*filter.Status))
	}
	if filter.BeforeTS != nil && filter.BeforeID != nil {
		if filter.Ascending {
			query += ` AND (created_at > ? OR (created_at = ? AND id > ?))`
		} else {
			query += ` AND (created_at < ? OR (created_at = ? AND id < ?))`
		}
		ts := formatTS(*filter.BeforeTS)
		args = append(args, ts, ts, string(*filter.BeforeID))
	}
	if filter.Ascending {
		query += ` ORDER BY created_at ASC, id ASC`
	} else {
		query += ` ORDER BY created_at DESC, id DESC`
	}
	query += ` LIMIT ?`
	args = append(args, limit)
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.Subscription
	for rows.Next() {
		item, scanErr := scanSubscription(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r subscriptionRepo) ListAll(ctx context.Context, scope domain.TenantScope) ([]domain.Subscription, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+subscriptionColumns+` FROM subscriptions
		WHERE tenant_id=? ORDER BY created_at ASC, id ASC`, string(scope.TenantID))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.Subscription
	for rows.Next() {
		item, scanErr := scanSubscription(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r subscriptionRepo) Update(ctx context.Context, scope domain.TenantScope, subscription domain.Subscription) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if subscription.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "subscription tenant does not match scope")
	}
	if err := subscription.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE subscriptions SET formats=?, status=?, expires_at=?, token_ciphertext=?, max_concurrent_connections=?, updated_at=?, version=version+1
		WHERE tenant_id=? AND id=? AND version=?`,
		subscription.Formats, string(subscription.Status), formatNullableTS(subscription.ExpiresAt), subscriptionCiphertextBytes(subscription.TokenCiphertext),
		subscription.MaxConcurrentConnections, formatTS(subscription.UpdatedAt), string(scope.TenantID), string(subscription.ID), int(subscription.Version))
	if err != nil {
		return store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ConflictError("subscription version conflict")
	}
	return nil
}

func (r subscriptionRepo) Rotate(ctx context.Context, scope domain.TenantScope, id domain.ID, tokenPrefix, tokenHash string, tokenCiphertext []byte, now time.Time, expiresAt *time.Time, expectedVersion *domain.Version) (domain.Subscription, error) {
	if err := scope.Validate(); err != nil {
		return domain.Subscription{}, err
	}
	if expectedVersion == nil {
		return domain.Subscription{}, domain.ValidationError("version", "expected subscription version is required")
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE subscriptions SET token_prefix=?, token_hash=?, token_ciphertext=?, rotated_at=?,
		expires_at=?, last_fetched_at=NULL, fetch_count=0, updated_at=?, version=version+1
		WHERE tenant_id=? AND id=? AND version=? AND status='active'`,
		tokenPrefix, tokenHash, subscriptionCiphertextBytes(tokenCiphertext), formatTS(now), formatNullableTS(expiresAt), formatTS(now),
		string(scope.TenantID), string(id), int(*expectedVersion))
	if err != nil {
		if store.IsUniqueViolation(err) {
			return domain.Subscription{}, domain.ConflictError("subscription token conflict")
		}
		return domain.Subscription{}, store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return domain.Subscription{}, err
	}
	if n == 0 {
		return domain.Subscription{}, domain.ConflictError("subscription version conflict or subscription is not active")
	}
	return r.Get(ctx, scope, id)
}

func (r subscriptionRepo) IncrementFetch(ctx context.Context, scope domain.TenantScope, id domain.ID, now time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `UPDATE subscriptions SET last_fetched_at=?, fetch_count=fetch_count+1
		WHERE tenant_id=? AND id=?`, formatTS(now), string(scope.TenantID), string(id))
	return store.MapError(err)
}

// --- profile instance links ---

type profileInstanceRepo struct{ s *Store }

func (s *Store) ProfileInstances() store.ProfileInstanceRepository {
	return profileInstanceRepo{s: s}
}

func (r profileInstanceRepo) ListInstanceLinks(ctx context.Context, scope domain.TenantScope, profileID domain.ID) ([]domain.ProfileInstance, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	var tenantID string
	if err := r.s.q().QueryRowContext(ctx, `SELECT tenant_id FROM access_profiles WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(profileID)).Scan(&tenantID); err != nil {
		return nil, store.MapError(err)
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT profile_id, instance_id, priority FROM profile_instances
		WHERE profile_id=? ORDER BY priority ASC, instance_id ASC`, string(profileID))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.ProfileInstance
	for rows.Next() {
		var link domain.ProfileInstance
		if err := rows.Scan(&link.ProfileID, &link.InstanceID, &link.Priority); err != nil {
			return nil, store.MapError(err)
		}
		out = append(out, link)
	}
	return out, rows.Err()
}

func (r profileInstanceRepo) ReplaceInstanceLinks(ctx context.Context, scope domain.TenantScope, profileID domain.ID, links []domain.ProfileInstance) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	return r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		var tenantID string
		if err := tx.q().QueryRowContext(ctx, `SELECT tenant_id FROM access_profiles WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(profileID)).Scan(&tenantID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.NotFoundError("access profile not found")
			}
			return store.MapError(err)
		}
		if _, err := tx.q().ExecContext(ctx, `DELETE FROM profile_instances WHERE profile_id=?`, string(profileID)); err != nil {
			return store.MapError(err)
		}
		for _, link := range links {
			link.ProfileID = profileID
			if err := link.Validate(); err != nil {
				return err
			}
			var instanceTenant string
			if err := tx.q().QueryRowContext(ctx, `SELECT tenant_id FROM hysteria_instances WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(link.InstanceID)).Scan(&instanceTenant); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return domain.ValidationError("instance_ids", "instance not found")
				}
				return store.MapError(err)
			}
			if _, err := tx.q().ExecContext(ctx, `INSERT INTO profile_instances (profile_id, instance_id, priority) VALUES (?, ?, ?)`,
				string(profileID), string(link.InstanceID), link.Priority); err != nil {
				return store.MapError(err)
			}
		}
		return nil
	})
}

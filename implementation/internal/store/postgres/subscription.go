package postgres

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
	var status string
	var expires, lastFetched, rotated sql.NullTime
	var version int64
	if err := row.Scan(&s.ID, &s.TenantID, &s.UserID, &s.AccessProfileID, &s.TokenPrefix, &s.TokenHash, &s.TokenCiphertext,
		&status, &s.Formats, &expires, &lastFetched, &s.FetchCount, &rotated, &s.MaxConcurrentConnections, &s.CreatedAt, &s.UpdatedAt, &version); err != nil {
		return s, store.MapError(err)
	}
	s.Status = domain.SubscriptionStatus(status)
	s.Version = domain.Version(version)
	s.ExpiresAt = pgNullTimePtr(expires)
	s.LastFetchedAt = pgNullTimePtr(lastFetched)
	s.RotatedAt = pgNullTimePtr(rotated)
	s.CreatedAt = s.CreatedAt.UTC()
	s.UpdatedAt = s.UpdatedAt.UTC()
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
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10,$11,$12,$13,$14,$15,$16,$17)`,
		string(subscription.ID), string(subscription.TenantID), string(subscription.UserID), string(subscription.AccessProfileID),
		subscription.TokenPrefix, subscription.TokenHash, subscriptionCiphertextBytes(subscription.TokenCiphertext), string(subscription.Status), subscription.Formats,
		pgTimePtr(subscription.ExpiresAt), pgTimePtr(subscription.LastFetchedAt), subscription.FetchCount,
		pgTimePtr(subscription.RotatedAt), subscription.MaxConcurrentConnections, subscription.CreatedAt.UTC(), subscription.UpdatedAt.UTC(), int64(subscription.Version))
	if err != nil {
		if store.IsUniqueViolation(err) {
			lower := strings.ToLower(err.Error())
			if strings.Contains(lower, "token_hash") {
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
	row := r.s.q().QueryRowContext(ctx, `SELECT `+subscriptionColumns+` FROM subscriptions WHERE tenant_id=$1 AND id=$2`, string(scope.TenantID), string(id))
	return scanSubscription(row)
}

func (r subscriptionRepo) GetByTokenHash(ctx context.Context, tokenHash string) (domain.Subscription, error) {
	if strings.TrimSpace(tokenHash) == "" {
		return domain.Subscription{}, domain.ValidationError("token_hash", "is required")
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+subscriptionColumns+` FROM subscriptions WHERE token_hash=$1`, tokenHash)
	return scanSubscription(row)
}

func (r subscriptionRepo) GetActiveByUser(ctx context.Context, scope domain.TenantScope, userID domain.ID) (domain.Subscription, error) {
	if err := scope.Validate(); err != nil {
		return domain.Subscription{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+subscriptionColumns+` FROM subscriptions
		WHERE tenant_id=$1 AND user_id=$2 AND status='active'`, string(scope.TenantID), string(userID))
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
	query := `SELECT ` + subscriptionColumns + ` FROM subscriptions WHERE tenant_id=$1`
	args := []any{string(scope.TenantID)}
	idx := 2
	if filter.UserID != nil {
		query += ` AND user_id=$` + itoa(idx)
		idx++
		args = append(args, string(*filter.UserID))
	}
	if filter.Status != nil {
		query += ` AND status=$` + itoa(idx)
		idx++
		args = append(args, string(*filter.Status))
	}
	if filter.BeforeTS != nil && filter.BeforeID != nil {
		if filter.Ascending {
			query += ` AND (created_at > $` + itoa(idx) + ` OR (created_at = $` + itoa(idx+1) + ` AND id > $` + itoa(idx+2) + `))`
		} else {
			query += ` AND (created_at < $` + itoa(idx) + ` OR (created_at = $` + itoa(idx+1) + ` AND id < $` + itoa(idx+2) + `))`
		}
		idx += 3
		args = append(args, filter.BeforeTS.UTC(), filter.BeforeTS.UTC(), string(*filter.BeforeID))
	}
	if filter.Ascending {
		query += ` ORDER BY created_at ASC, id ASC`
	} else {
		query += ` ORDER BY created_at DESC, id DESC`
	}
	query += ` LIMIT $` + itoa(idx)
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
		WHERE tenant_id=$1 ORDER BY created_at ASC, id ASC`, string(scope.TenantID))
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
	res, err := r.s.q().ExecContext(ctx, `UPDATE subscriptions SET formats=$1::jsonb, status=$2, expires_at=$3, token_ciphertext=$4, max_concurrent_connections=$5, updated_at=$6, version=version+1
		WHERE tenant_id=$7 AND id=$8 AND version=$9`,
		subscription.Formats, string(subscription.Status), pgTimePtr(subscription.ExpiresAt), subscriptionCiphertextBytes(subscription.TokenCiphertext),
		subscription.MaxConcurrentConnections, subscription.UpdatedAt.UTC(), string(scope.TenantID), string(subscription.ID), int64(subscription.Version))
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
	res, err := r.s.q().ExecContext(ctx, `UPDATE subscriptions SET token_prefix=$1, token_hash=$2, token_ciphertext=$3, rotated_at=$4,
		expires_at=$5, last_fetched_at=NULL, fetch_count=0, updated_at=$6, version=version+1
		WHERE tenant_id=$7 AND id=$8 AND version=$9 AND status='active'`,
		tokenPrefix, tokenHash, subscriptionCiphertextBytes(tokenCiphertext), now.UTC(), pgTimePtr(expiresAt), now.UTC(),
		string(scope.TenantID), string(id), int64(*expectedVersion))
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
	_, err := r.s.q().ExecContext(ctx, `UPDATE subscriptions SET last_fetched_at=$1, fetch_count=fetch_count+1
		WHERE tenant_id=$2 AND id=$3`, now.UTC(), string(scope.TenantID), string(id))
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
	if err := r.s.q().QueryRowContext(ctx, `SELECT tenant_id FROM access_profiles WHERE tenant_id=$1 AND id=$2`, string(scope.TenantID), string(profileID)).Scan(&tenantID); err != nil {
		return nil, store.MapError(err)
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT profile_id, instance_id, priority FROM profile_instances
		WHERE profile_id=$1 ORDER BY priority ASC, instance_id ASC`, string(profileID))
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
		if err := tx.q().QueryRowContext(ctx, `SELECT tenant_id FROM access_profiles WHERE tenant_id=$1 AND id=$2`, string(scope.TenantID), string(profileID)).Scan(&tenantID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return domain.NotFoundError("access profile not found")
			}
			return store.MapError(err)
		}
		if _, err := tx.q().ExecContext(ctx, `DELETE FROM profile_instances WHERE profile_id=$1`, string(profileID)); err != nil {
			return store.MapError(err)
		}
		for _, link := range links {
			link.ProfileID = profileID
			if err := link.Validate(); err != nil {
				return err
			}
			var instanceTenant string
			if err := tx.q().QueryRowContext(ctx, `SELECT tenant_id FROM hysteria_instances WHERE tenant_id=$1 AND id=$2`, string(scope.TenantID), string(link.InstanceID)).Scan(&instanceTenant); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return domain.ValidationError("instance_ids", "instance not found")
				}
				return store.MapError(err)
			}
			if _, err := tx.q().ExecContext(ctx, `INSERT INTO profile_instances (profile_id, instance_id, priority) VALUES ($1,$2,$3)`,
				string(profileID), string(link.InstanceID), link.Priority); err != nil {
				return store.MapError(err)
			}
		}
		return nil
	})
}

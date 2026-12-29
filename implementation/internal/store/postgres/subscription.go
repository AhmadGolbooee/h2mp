package postgres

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

type subscriptionRepo struct{ s *Store }

func subscriptionCiphertextBytes(b []byte) []byte {
	if len(b) == 0 {
		return []byte{}
	}
	return b
}

func (s *Store) Subscriptions() store.SubscriptionRepository { return subscriptionRepo{s: s} }

const subscriptionColumns = `id, tenant_id, user_id, access_profile_id, label, token_prefix, token_hash, token_ciphertext, status, formats,
	expires_at, last_fetched_at, fetch_count, rotated_at, max_concurrent_connections, created_at, updated_at, version`

func scanSubscription(row interface{ Scan(...any) error }) (domain.Subscription, error) {
	var s domain.Subscription
	var status string
	var expires, lastFetched, rotated sql.NullTime
	var version int64
	if err := row.Scan(&s.ID, &s.TenantID, &s.UserID, &s.AccessProfileID, &s.Label, &s.TokenPrefix, &s.TokenHash, &s.TokenCiphertext,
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
		(id, tenant_id, user_id, access_profile_id, label, token_prefix, token_hash, token_ciphertext, status, formats,
		 expires_at, last_fetched_at, fetch_count, rotated_at, max_concurrent_connections, created_at, updated_at, version)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11,$12,$13,$14,$15,$16,$17,$18)`,
		string(subscription.ID), string(subscription.TenantID), string(subscription.UserID), string(subscription.AccessProfileID), subscription.Label,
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
		WHERE tenant_id=$1 AND user_id=$2 AND status='active' ORDER BY created_at ASC, id ASC LIMIT 1`, string(scope.TenantID), string(userID))
	return scanSubscription(row)
}

func (r subscriptionRepo) ListActiveByUser(ctx context.Context, scope domain.TenantScope, userID domain.ID) ([]domain.Subscription, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+subscriptionColumns+` FROM subscriptions WHERE tenant_id=$1 AND user_id=$2 AND status='active' ORDER BY created_at ASC, id ASC`, string(scope.TenantID), string(userID))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.Subscription
	for rows.Next() {
		item, e := scanSubscription(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, item)
	}
	return out, rows.Err()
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
	res, err := r.s.q().ExecContext(ctx, `UPDATE subscriptions SET label=$1, formats=$2::jsonb, status=$3, expires_at=$4, token_ciphertext=$5, max_concurrent_connections=$6, updated_at=$7, version=version+1
		WHERE tenant_id=$8 AND id=$9 AND version=$10`,
		subscription.Label, subscription.Formats, string(subscription.Status), pgTimePtr(subscription.ExpiresAt), subscriptionCiphertextBytes(subscription.TokenCiphertext),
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

func (r subscriptionRepo) Delete(ctx context.Context, scope domain.TenantScope, id domain.ID, now time.Time) (domain.ID, []domain.ID, error) {
	if err := scope.Validate(); err != nil {
		return "", nil, err
	}
	var userID domain.ID
	var effectIDs []domain.ID
	err := r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		sub, err := r.Get(ctx, scope, id)
		if err != nil {
			return err
		}
		userID = sub.UserID
		var blockers int
		check := func(q string, args ...any) error {
			return tx.q().QueryRowContext(ctx, pgRebind(q), args...).Scan(&blockers)
		}
		if err := check(`SELECT COUNT(*) FROM order_fulfillments WHERE tenant_id=? AND h2mp_subscription_id=? AND status IN ('effect_pending','retrying','failed_retryable','dead_letter','manual_review')`, string(scope.TenantID), string(id)); err != nil {
			return store.MapError(err)
		}
		if blockers > 0 {
			return domain.ConflictError("subscription delete blocked by active order fulfillment")
		}
		if err := check(`SELECT COUNT(*) FROM refunds r JOIN orders o ON o.id=r.order_id AND o.tenant_id=r.tenant_id WHERE r.tenant_id=? AND r.status IN ('requested','approved') AND (o.target_h2mp_subscription_id=? OR o.id IN (SELECT order_id FROM order_fulfillments WHERE tenant_id=? AND h2mp_subscription_id=?))`, string(scope.TenantID), string(id), string(scope.TenantID), string(id)); err != nil {
			return store.MapError(err)
		}
		if blockers > 0 {
			return domain.ConflictError("subscription delete blocked by active refund")
		}
		if err := check(`SELECT COUNT(*) FROM sensitive_operation_requests WHERE tenant_id=? AND status IN ('pending_confirmation','challenge_issued') AND ((resource_type='subscription' AND resource_id=?) OR (resource_type='order' AND resource_id IN (SELECT id FROM orders WHERE tenant_id=? AND target_h2mp_subscription_id=?)))`, string(scope.TenantID), string(id), string(scope.TenantID), string(id)); err != nil {
			return store.MapError(err)
		}
		if blockers > 0 {
			return domain.ConflictError("subscription delete blocked by pending sensitive operation")
		}
		for _, stmt := range []string{
			`DELETE FROM connection_reservations WHERE tenant_id=? AND subscription_id=?`,
			`DELETE FROM subscription_delivery_stats WHERE tenant_id=? AND subscription_id=?`,
			`DELETE FROM online_sessions WHERE tenant_id=? AND (subscription_id=? OR auth_id=?)`,
			`DELETE FROM quota_reservations WHERE tenant_id=? AND subscription_id=?`,
			`DELETE FROM user_credentials WHERE tenant_id=? AND subscription_id=?`,
		} {
			args := []any{string(scope.TenantID), string(id)}
			if strings.Contains(stmt, "online_sessions") {
				args = append(args, string(id))
			}
			if _, err := tx.q().ExecContext(ctx, pgRebind(stmt), args...); err != nil {
				return store.MapError(err)
			}
		}
		for _, table := range []string{"traffic_usage_events", "usage_resets", "offline_overruns", "offline_conflicts", "accounting_gaps"} {
			if _, err := tx.q().ExecContext(ctx, pgRebind(`UPDATE `+table+` SET subscription_id=NULL WHERE tenant_id=? AND subscription_id=?`), string(scope.TenantID), string(id)); err != nil {
				return store.MapError(err)
			}
		}
		if _, err := tx.q().ExecContext(ctx, pgRebind(`DELETE FROM subscriptions WHERE tenant_id=? AND id=?`), string(scope.TenantID), string(id)); err != nil {
			return store.MapError(err)
		}
		insertEffect := func(effectType, aggregateType, aggregateID, dedupe string, payload map[string]any) error {
			effectID, err := tx.nextID()
			if err != nil {
				return err
			}
			raw, err := json.Marshal(payload)
			if err != nil {
				return err
			}
			_, err = tx.q().ExecContext(ctx, pgRebind(`INSERT INTO external_effect_outbox
				(id,tenant_id,effect_type,aggregate_type,aggregate_id,dedupe_key,payload_version,payload,status,attempts,max_attempts,generation,next_attempt_at,created_at,updated_at)
				VALUES (?,?,?,?,?,?,1,?,'pending',0,8,1,?,?,?)`),
				string(effectID), string(scope.TenantID), effectType, aggregateType, aggregateID, dedupe, string(raw), now.UTC(), now.UTC(), now.UTC())
			if err != nil {
				return store.MapError(err)
			}
			effectIDs = append(effectIDs, effectID)
			return nil
		}
		eventID, err := tx.nextID()
		if err != nil {
			return err
		}
		if err := insertEffect("authd_sync", "subscription", string(id), fmt.Sprintf("authd_sync:%s:local:delete:%s", scope.TenantID, eventID), map[string]any{"reason": "subscription_deleted", "subscription_id": id, "user_id": userID, "auth_id": id, "business_event_id": eventID}); err != nil {
			return err
		}
		type instanceRow struct{ id, name string }
		rows, err := tx.q().QueryContext(ctx, pgRebind(`SELECT id,name FROM hysteria_instances WHERE tenant_id=? AND enabled=TRUE AND status<>'decommissioned'`), string(scope.TenantID))
		if err != nil {
			return store.MapError(err)
		}
		var instances []instanceRow
		for rows.Next() {
			var ir instanceRow
			if err := rows.Scan(&ir.id, &ir.name); err != nil {
				rows.Close()
				return store.MapError(err)
			}
			instances = append(instances, ir)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return store.MapError(err)
		}
		rows.Close()
		for _, inst := range instances {
			if err := insertEffect("agent_kick", "subscription", string(id), fmt.Sprintf("kick:%s:%s:%s:delete:%s", scope.TenantID, inst.id, id, eventID), map[string]any{"instance_id": inst.id, "instance_name": inst.name, "auth_ids": []string{string(id)}, "reason": "subscription_deleted", "business_event_id": eventID}); err != nil {
				return err
			}
		}
		return nil
	})
	return userID, effectIDs, err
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

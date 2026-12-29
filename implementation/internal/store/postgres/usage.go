package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type usageRepo struct{ s *Store }

func (s *Store) Usage() store.UsageRepository { return usageRepo{s: s} }

func (r usageRepo) InsertEvent(ctx context.Context, scope domain.TenantScope, event domain.TrafficUsageEvent) (store.UsageInsertResult, error) {
	var result store.UsageInsertResult
	if err := scope.Validate(); err != nil {
		return result, err
	}
	event.TenantID = scope.TenantID
	if event.ID == "" {
		id, err := r.s.nextID()
		if err != nil {
			return result, err
		}
		event.ID = id
	}
	if event.ReceivedAt.IsZero() {
		event.ReceivedAt = r.s.now()
	}
	if err := event.Validate(); err != nil {
		return result, err
	}
	result.Event = event

	err := r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		existing, err := classifyExistingUsagePostgres(ctx, tx.q(), event)
		if err != nil {
			return err
		}
		if existing != nil {
			result.Outcome = existing.Outcome
			result.Detail = existing.Detail
			return nil
		}
		_, err = tx.q().ExecContext(ctx, `INSERT INTO traffic_usage_events
			(id, tenant_id, user_id, instance_id, server_id, agent_id, agent_sequence, event_id, tx_bytes, rx_bytes, counter_reset, payload_hash, window_start, window_end, received_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
			string(event.ID), string(event.TenantID), string(event.UserID), string(event.InstanceID), string(event.ServerID),
			string(event.AgentID), event.AgentSequence, event.EventID, event.TxBytes, event.RxBytes, event.CounterReset,
			event.PayloadHash, event.WindowStart.UTC(), event.WindowEnd.UTC(), event.ReceivedAt.UTC())
		if err != nil {
			return err
		}
		bucketStart := event.WindowStart.UTC().Truncate(time.Hour)
		_, err = tx.q().ExecContext(ctx, `INSERT INTO traffic_usage_buckets
			(tenant_id, user_id, instance_id, subscription_key, bucket_start, granularity, tx_bytes, rx_bytes, updated_at)
			VALUES ($1,$2,$3,'',$4,'hour',$5,$6,$7)
			ON CONFLICT (tenant_id, user_id, instance_id, subscription_key, bucket_start, granularity)
			DO UPDATE SET tx_bytes = traffic_usage_buckets.tx_bytes + EXCLUDED.tx_bytes,
			              rx_bytes = traffic_usage_buckets.rx_bytes + EXCLUDED.rx_bytes,
			              updated_at = EXCLUDED.updated_at`,
			string(event.TenantID), string(event.UserID), string(event.InstanceID), bucketStart,
			event.TxBytes, event.RxBytes, tx.now())
		if err != nil {
			return err
		}
		result.Outcome = store.UsageApplied
		return nil
	})
	if err == nil {
		return result, nil
	}
	if store.IsUniqueViolation(err) {
		existing, classifyErr := classifyExistingUsagePostgres(ctx, r.s.q(), event)
		if classifyErr != nil {
			return result, store.MapError(classifyErr)
		}
		if existing != nil {
			result.Outcome = existing.Outcome
			result.Detail = existing.Detail
			return result, nil
		}
	}
	return result, store.MapError(err)
}

func classifyExistingUsagePostgres(ctx context.Context, q queryer, event domain.TrafficUsageEvent) (*store.UsageInsertResult, error) {
	rows, err := q.QueryContext(ctx, `SELECT event_id, agent_sequence, payload_hash FROM traffic_usage_events
		WHERE agent_id = $1 AND (event_id = $2 OR agent_sequence = $3)`,
		string(event.AgentID), event.EventID, event.AgentSequence)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type existingRow struct {
		eventID  string
		sequence int64
		payload  string
	}
	var existing []existingRow
	for rows.Next() {
		var row existingRow
		if err := rows.Scan(&row.eventID, &row.sequence, &row.payload); err != nil {
			return nil, err
		}
		existing = append(existing, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(existing) == 0 {
		return nil, nil
	}
	for _, row := range existing {
		if row.eventID == event.EventID && row.sequence == event.AgentSequence && row.payload == event.PayloadHash {
			return &store.UsageInsertResult{Outcome: store.UsageDuplicate, Detail: "duplicate event"}, nil
		}
	}
	detail := "same event_id or agent_sequence with different payload"
	for _, row := range existing {
		if row.eventID == event.EventID && row.sequence == event.AgentSequence {
			detail = "same event_id with different payload"
		} else if row.sequence == event.AgentSequence {
			detail = "same agent_sequence already used by another event_id"
		}
	}
	return &store.UsageInsertResult{Outcome: store.UsageConflict, Detail: detail}, nil
}

func (r usageRepo) Totals(ctx context.Context, scope domain.TenantScope, userID domain.ID) (domain.UsageTotals, error) {
	var totals domain.UsageTotals
	if err := scope.Validate(); err != nil {
		return totals, err
	}
	if err := userID.Validate("user_id"); err != nil {
		return totals, err
	}
	err := r.s.q().QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(tx_bytes), 0), COALESCE(SUM(rx_bytes), 0)
		FROM traffic_usage_events WHERE tenant_id = $1 AND user_id = $2`, string(scope.TenantID), string(userID)).Scan(
		&totals.EventCount, &totals.EventTx, &totals.EventRx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return totals, store.MapError(err)
	}
	err = r.s.q().QueryRowContext(ctx, `SELECT
		COALESCE(SUM(tx_bytes), 0), COALESCE(SUM(rx_bytes), 0),
		COALESCE(SUM(CASE WHEN granularity = 'hour' THEN tx_bytes ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN granularity = 'hour' THEN rx_bytes ELSE 0 END), 0)
		FROM traffic_usage_buckets WHERE tenant_id = $1 AND user_id = $2`, string(scope.TenantID), string(userID)).Scan(
		&totals.BucketTx, &totals.BucketRx, &totals.HourBucketTx, &totals.HourBucketRx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return totals, store.MapError(err)
	}
	return totals, nil
}

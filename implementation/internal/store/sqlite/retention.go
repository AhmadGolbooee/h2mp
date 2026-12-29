package sqlite

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type retentionRepo struct{ s *Store }

func (s *Store) Retention() store.RetentionRepository { return retentionRepo{s} }

var _ store.RetentionRepository = retentionRepo{}

func (r retentionRepo) PruneAuditBefore(ctx context.Context, scope *domain.TenantScope, generalCutoff, securityCutoff, now time.Time) (int64, error) {
	chainKey := "installation"
	tenantClause := `tenant_id IS NULL`
	securityPredicate := `(actor_type IN ('admin','api_key') OR action LIKE 'auth.%' OR action LIKE 'admin.%' OR action LIKE 'role.%' OR action LIKE 'apikey.%' OR action LIKE 'security.%' OR action LIKE 'session.%')`
	selectQuery := `SELECT id, chain_seq, event_hash FROM audit_events WHERE ` + tenantClause + ` AND ((` + securityPredicate + ` AND ts < ?) OR (NOT ` + securityPredicate + ` AND ts < ?))`
	selectArgs := []any{formatTS(securityCutoff), formatTS(generalCutoff)}
	if scope != nil {
		if err := scope.Validate(); err != nil {
			return 0, err
		}
		chainKey = string(scope.TenantID)
		tenantClause = `tenant_id = ?`
		selectQuery = `SELECT id, chain_seq, event_hash FROM audit_events WHERE ` + tenantClause + ` AND ((` + securityPredicate + ` AND ts < ?) OR (NOT ` + securityPredicate + ` AND ts < ?))`
		selectArgs = []any{string(scope.TenantID), formatTS(securityCutoff), formatTS(generalCutoff)}
	}
	var pruned int64
	err := r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		rows, err := tx.q().QueryContext(ctx, selectQuery, selectArgs...)
		if err != nil {
			return store.MapError(err)
		}
		type candidate struct {
			id   string
			seq  int64
			hash string
		}
		var items []candidate
		for rows.Next() {
			var c candidate
			if err := rows.Scan(&c.id, &c.seq, &c.hash); err != nil {
				rows.Close()
				return store.MapError(err)
			}
			items = append(items, c)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return store.MapError(err)
		}
		rows.Close()
		for _, item := range items {
			if _, err := tx.q().ExecContext(ctx, `INSERT INTO audit_pruned_events (chain_key, chain_seq, event_hash, pruned_at)
				VALUES (?, ?, ?, ?) ON CONFLICT(chain_key, chain_seq) DO NOTHING`,
				chainKey, item.seq, item.hash, formatTS(now)); err != nil {
				return store.MapError(err)
			}
			if _, err := tx.q().ExecContext(ctx, `DELETE FROM audit_events WHERE id=?`, item.id); err != nil {
				return store.MapError(err)
			}
			pruned++
		}
		return nil
	})
	return pruned, err
}

func (r retentionRepo) PruneUsageBefore(ctx context.Context, scope domain.TenantScope, rawCutoff, hourlyCutoff, rollupCutoff, now time.Time) (raw, hourly, rollups int64, err error) {
	if err := scope.Validate(); err != nil {
		return 0, 0, 0, err
	}
	tenantID := string(scope.TenantID)
	err = r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		// Roll up raw events into day buckets before deleting them.
		rawCut := formatTS(rawCutoff)
		_, err := tx.q().ExecContext(ctx, `INSERT INTO traffic_usage_buckets
			(tenant_id, user_id, instance_id, subscription_key, bucket_start, granularity, tx_bytes, rx_bytes, updated_at)
			SELECT tenant_id, user_id, instance_id, COALESCE(subscription_id,''), substr(window_start, 1, 10) || 'T00:00:00Z', 'day',
			       COALESCE(SUM(tx_bytes), 0), COALESCE(SUM(rx_bytes), 0), ?
			FROM traffic_usage_events WHERE tenant_id=? AND window_start < ?
			GROUP BY tenant_id, user_id, instance_id, COALESCE(subscription_id,''), substr(window_start, 1, 10)
			ON CONFLICT(tenant_id, user_id, instance_id, subscription_key, bucket_start, granularity)
			DO UPDATE SET tx_bytes = traffic_usage_buckets.tx_bytes + excluded.tx_bytes,
			              rx_bytes = traffic_usage_buckets.rx_bytes + excluded.rx_bytes,
			              updated_at = excluded.updated_at`,
			formatTS(now), tenantID, rawCut)
		if err != nil {
			return store.MapError(err)
		}
		res, err := tx.q().ExecContext(ctx, `DELETE FROM traffic_usage_events WHERE tenant_id=? AND window_start < ?`, tenantID, rawCut)
		if err != nil {
			return store.MapError(err)
		}
		raw, _ = res.RowsAffected()
		res, err = tx.q().ExecContext(ctx, `DELETE FROM traffic_usage_buckets WHERE tenant_id=? AND granularity='hour' AND bucket_start < ?`, tenantID, formatTS(hourlyCutoff))
		if err != nil {
			return store.MapError(err)
		}
		hourly, _ = res.RowsAffected()
		res, err = tx.q().ExecContext(ctx, `DELETE FROM traffic_usage_buckets WHERE tenant_id=? AND granularity IN ('day','month') AND bucket_start < ?`, tenantID, formatTS(rollupCutoff))
		if err != nil {
			return store.MapError(err)
		}
		rollups, _ = res.RowsAffected()
		return nil
	})
	if err != nil {
		return 0, 0, 0, err
	}
	return raw, hourly, rollups, nil
}

// loadPrunedAuditHashes returns the pruned chain hashes for a chain.
func loadPrunedAuditHashes(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, chainKey string) (map[int64]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT chain_seq, event_hash FROM audit_pruned_events WHERE chain_key=? ORDER BY chain_seq ASC`, chainKey)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var seq int64
		var hash string
		if err := rows.Scan(&seq, &hash); err != nil {
			return nil, store.MapError(err)
		}
		out[seq] = hash
	}
	return out, rows.Err()
}

var _ = strings.TrimSpace

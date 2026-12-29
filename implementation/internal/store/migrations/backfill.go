package migrations

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
)

// rebind converts ? placeholders to PostgreSQL $n placeholders.
func rebind(dialect Dialect, query string) string {
	if dialect != DialectPostgres {
		return query
	}
	var b strings.Builder
	n := 0
	for _, r := range query {
		if r == '?' {
			n++
			fmt.Fprintf(&b, "$%d", n)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (r *Runner) backfillMultisub(ctx context.Context, q Queryer) error {
	if r.Dialect != DialectSQLite && r.Dialect != DialectPostgres {
		return nil
	}
	now := r.now()
	ts := func(t time.Time) any {
		if r.Dialect == DialectPostgres {
			return t
		}
		return domain.FormatTimestamp(t)
	}
	exec := func(query string, args ...any) error {
		_, err := q.ExecContext(ctx, rebind(r.Dialect, query), args...)
		return err
	}
	var completed string
	err := q.QueryRowContext(ctx, rebind(r.Dialect, `SELECT status FROM data_migrations WHERE name='multisub_backfill_v17'`)).Scan(&completed)
	if err == nil && completed == "completed" {
		return nil
	}
	if err != nil && err != sql.ErrNoRows {
		return domain.WrapError(domain.ProblemMigrationFailed, "read multisub backfill state", err)
	}

	type userSub struct {
		userID    string
		subID     string
		profileID string
		tenantID  string
	}
	rows, err := q.QueryContext(ctx, rebind(r.Dialect, `SELECT u.id, s.id, s.access_profile_id, s.tenant_id
		FROM users u JOIN subscriptions s ON s.user_id=u.id AND s.tenant_id=u.tenant_id AND s.status='active'
		GROUP BY u.id, s.id, s.access_profile_id, s.tenant_id HAVING COUNT(s.id)=1`))
	if err != nil {
		return domain.WrapError(domain.ProblemMigrationFailed, "list users for multisub backfill", err)
	}
	var users []userSub
	for rows.Next() {
		var item userSub
		if err := rows.Scan(&item.userID, &item.subID, &item.profileID, &item.tenantID); err != nil {
			rows.Close()
			return domain.WrapError(domain.ProblemMigrationFailed, "scan hybrid backfill user", err)
		}
		users = append(users, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return domain.WrapError(domain.ProblemMigrationFailed, "iterate multisub backfill users", err)
	}
	rows.Close()

	for _, item := range users {
		// Subscription-bound credentials stay untouched on legacy rows; active
		// user credentials for an active-subscription owner become bound to it.
		if err := exec(`UPDATE user_credentials SET subscription_id=? WHERE tenant_id=? AND user_id=? AND status='active' AND subscription_id IS NULL`, item.subID, item.tenantID, item.userID); err != nil {
			return domain.WrapError(domain.ProblemMigrationFailed, "bind legacy credentials", err)
		}
		// Legacy user-subject quotas map to the subscription with legacy_user origin.
		if err := exec(`UPDATE traffic_quotas SET subject_type='subscription', subject_id=?, origin_key='legacy_user', updated_at=?
			WHERE tenant_id=? AND subject_type='user' AND subject_id=? AND enabled=1 AND origin_key='explicit'`, item.subID, ts(now), item.tenantID, item.userID); err != nil {
			return domain.WrapError(domain.ProblemMigrationFailed, "map legacy user quota", err)
		}
		// Clone enabled access-profile quotas with deterministic origin key.
		pqRows, err := q.QueryContext(ctx, rebind(r.Dialect, `SELECT id, period, limit_bytes, reset_anchor, action
			FROM traffic_quotas WHERE tenant_id=? AND subject_type='access_profile' AND subject_id=? AND enabled=1 ORDER BY period, id`), item.tenantID, item.profileID)
		if err != nil {
			return domain.WrapError(domain.ProblemMigrationFailed, "list access profile quotas", err)
		}
		type pQuota struct {
			id, period, anchor, action string
			limit                      int64
		}
		var pqs []pQuota
		for pqRows.Next() {
			var pq pQuota
			if err := pqRows.Scan(&pq.id, &pq.period, &pq.limit, &pq.anchor, &pq.action); err != nil {
				pqRows.Close()
				return domain.WrapError(domain.ProblemMigrationFailed, "scan access profile quota", err)
			}
			pqs = append(pqs, pq)
		}
		if err := pqRows.Err(); err != nil {
			pqRows.Close()
			return domain.WrapError(domain.ProblemMigrationFailed, "iterate access profile quotas", err)
		}
		pqRows.Close()
		for _, pq := range pqs {
			origin := "access_profile:" + pq.id
			var existingID string
			lookupErr := q.QueryRowContext(ctx, rebind(r.Dialect, `SELECT id FROM traffic_quotas WHERE tenant_id=? AND subject_type='subscription' AND subject_id=? AND period=? AND origin_key=? AND enabled=1`), item.tenantID, item.subID, pq.period, origin).Scan(&existingID)
			if lookupErr == nil {
				continue
			}
			if lookupErr != sql.ErrNoRows {
				return domain.WrapError(domain.ProblemMigrationFailed, "lookup cloned quota", lookupErr)
			}
			qid, err := domain.NewID()
			if err != nil {
				return domain.WrapError(domain.ProblemMigrationFailed, "generate quota id", err)
			}
			if err := exec(`INSERT INTO traffic_quotas (id, tenant_id, subject_type, subject_id, period, limit_bytes, reset_anchor, action, enabled, origin_key, created_at, updated_at, version)
				VALUES (?, ?, 'subscription', ?, ?, ?, ?, ?, 1, ?, ?, ?, 1)`, string(qid), item.tenantID, item.subID, pq.period, pq.limit, pq.anchor, pq.action, origin, ts(now), ts(now)); err != nil {
				return domain.WrapError(domain.ProblemMigrationFailed, "clone access profile quota", err)
			}
		}
		updates := []string{
			`UPDATE traffic_usage_events SET subscription_id=? WHERE tenant_id=? AND user_id=? AND subscription_id IS NULL`,
			`UPDATE quota_reservations SET subscription_id=? WHERE tenant_id=? AND user_id=? AND subscription_id IS NULL`,
			`UPDATE usage_resets SET subscription_id=? WHERE tenant_id=? AND user_id=? AND subscription_id IS NULL`,
			`UPDATE offline_overruns SET subscription_id=? WHERE tenant_id=? AND user_id=? AND subscription_id IS NULL`,
			`UPDATE offline_conflicts SET subscription_id=? WHERE tenant_id=? AND user_id=? AND subscription_id IS NULL`,
			`UPDATE accounting_gaps SET subscription_id=? WHERE tenant_id=? AND user_id=? AND subscription_id IS NULL`,
		}
		for _, stmt := range updates {
			if err := exec(stmt, item.subID, item.tenantID, item.userID); err != nil {
				return domain.WrapError(domain.ProblemMigrationFailed, "backfill subscription attribution", err)
			}
		}
		if err := exec(`UPDATE traffic_usage_buckets SET subscription_key=? WHERE tenant_id=? AND user_id=? AND subscription_key=''`, item.subID, item.tenantID, item.userID); err != nil {
			return domain.WrapError(domain.ProblemMigrationFailed, "backfill usage buckets", err)
		}
		if err := exec(`UPDATE usage_retention_baselines SET subscription_key=? WHERE tenant_id=? AND user_id=? AND subscription_key=''`, item.subID, item.tenantID, item.userID); err != nil {
			return domain.WrapError(domain.ProblemMigrationFailed, "backfill usage baselines", err)
		}
		if err := exec(`UPDATE online_sessions SET auth_id=?, subscription_id=? WHERE tenant_id=? AND user_id=? AND auth_id=?`, item.subID, item.subID, item.tenantID, item.userID, item.userID); err != nil {
			return domain.WrapError(domain.ProblemMigrationFailed, "backfill online sessions", err)
		}
	}
	sum := sha256.Sum256([]byte("multisub_backfill_v17"))
	checksum := hex.EncodeToString(sum[:])
	if err := exec(`INSERT INTO data_migrations (name, version, status, checksum, started_at, completed_at, updated_at)
		VALUES ('multisub_backfill_v17', 1, 'completed', ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET version=excluded.version, status=excluded.status, checksum=excluded.checksum,
			started_at=excluded.started_at, completed_at=excluded.completed_at, updated_at=excluded.updated_at`,
		checksum, ts(now), ts(now), ts(now)); err != nil {
		return domain.WrapError(domain.ProblemMigrationFailed, "record multisub backfill", err)
	}
	return nil
}

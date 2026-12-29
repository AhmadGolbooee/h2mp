package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type accountingRepo struct{ s *Store }

func (s *Store) Accounting() store.AccountingRepository { return accountingRepo{s: s} }

const quotaColumns = `id, tenant_id, subject_type, subject_id, period, limit_bytes, reset_anchor, action, enabled, origin_key, created_at, updated_at, version`

func scanQuota(row interface{ Scan(...any) error }) (domain.TrafficQuota, error) {
	var q domain.TrafficQuota
	var subject, period, anchor, action, created, updated, origin string
	var enabled int
	var version int64
	if err := row.Scan(&q.ID, &q.TenantID, &subject, &q.SubjectID, &period, &q.LimitBytes, &anchor, &action, &enabled, &origin, &created, &updated, &version); err != nil {
		return q, store.MapError(err)
	}
	q.SubjectType = domain.QuotaSubjectType(subject)
	q.Period = domain.QuotaPeriod(period)
	parsedAnchor, err := domain.ParseResetAnchor(anchor)
	if err != nil {
		return q, err
	}
	q.ResetAnchor = parsedAnchor
	q.Action = domain.QuotaAction(action)
	q.OriginKey = origin
	if q.OriginKey == "" {
		q.OriginKey = "explicit"
	}
	q.Enabled = enabled != 0
	q.Version = version
	if q.CreatedAt, err = parseTS(created); err != nil {
		return q, err
	}
	if q.UpdatedAt, err = parseTS(updated); err != nil {
		return q, err
	}
	return q, nil
}

func (r accountingRepo) CreateQuota(ctx context.Context, scope domain.TenantScope, quota domain.TrafficQuota) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if quota.TenantID == "" {
		quota.TenantID = scope.TenantID
	}
	if quota.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "quota tenant does not match scope")
	}
	if err := quota.Validate(); err != nil {
		return err
	}
	origin := quota.OriginKey
	if origin == "" {
		origin = "explicit"
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO traffic_quotas
		(id, tenant_id, subject_type, subject_id, period, limit_bytes, reset_anchor, action, enabled, origin_key, created_at, updated_at, version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(quota.ID), string(quota.TenantID), string(quota.SubjectType), string(quota.SubjectID), string(quota.Period),
		quota.LimitBytes, domain.FormatResetAnchor(quota.ResetAnchor), string(quota.Action), boolToInt(quota.Enabled), origin,
		formatTS(quota.CreatedAt), formatTS(quota.UpdatedAt), quota.Version)
	return store.MapError(err)
}

func (r accountingRepo) GetQuota(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.TrafficQuota, error) {
	if err := scope.Validate(); err != nil {
		return domain.TrafficQuota{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+quotaColumns+` FROM traffic_quotas WHERE tenant_id = ? AND id = ?`, string(scope.TenantID), string(id))
	return scanQuota(row)
}

func (r accountingRepo) UpdateQuota(ctx context.Context, scope domain.TenantScope, quota domain.TrafficQuota) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if quota.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "quota tenant does not match scope")
	}
	if err := quota.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE traffic_quotas SET period=?, limit_bytes=?, reset_anchor=?, action=?, enabled=?,
		updated_at=?, version=version+1 WHERE tenant_id=? AND id=? AND version=?`,
		string(quota.Period), quota.LimitBytes, domain.FormatResetAnchor(quota.ResetAnchor), string(quota.Action), boolToInt(quota.Enabled),
		formatTS(quota.UpdatedAt), string(scope.TenantID), string(quota.ID), quota.Version)
	if err != nil {
		return store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ConflictError("quota version conflict")
	}
	return nil
}

func (r accountingRepo) DisableQuota(ctx context.Context, scope domain.TenantScope, id domain.ID, now time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE traffic_quotas SET enabled=0, updated_at=?, version=version+1 WHERE tenant_id=? AND id=? AND enabled=1`,
		formatTS(now), string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.NotFoundError("quota not found")
	}
	return nil
}

func (r accountingRepo) listQuotas(ctx context.Context, query string, args ...any) ([]domain.TrafficQuota, error) {
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.TrafficQuota
	for rows.Next() {
		q, scanErr := scanQuota(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

func (r accountingRepo) ListQuotasBySubject(ctx context.Context, scope domain.TenantScope, subjectType domain.QuotaSubjectType, subjectID domain.ID) ([]domain.TrafficQuota, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	return r.listQuotas(ctx, `SELECT `+quotaColumns+` FROM traffic_quotas WHERE tenant_id=? AND subject_type=? AND subject_id=? ORDER BY period ASC, id ASC`,
		string(scope.TenantID), string(subjectType), string(subjectID))
}

func (r accountingRepo) ListEnabledQuotasForUser(ctx context.Context, scope domain.TenantScope, userID, accessProfileID domain.ID) ([]domain.TrafficQuota, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	return r.listQuotas(ctx, `SELECT `+quotaColumns+` FROM traffic_quotas WHERE tenant_id=? AND enabled=1 AND
		((subject_type='user' AND subject_id=?) OR (subject_type='access_profile' AND subject_id=?))
		ORDER BY period ASC, id ASC`, string(scope.TenantID), string(userID), string(accessProfileID))
}

func (r accountingRepo) ListEnabledQuotasForSubscription(ctx context.Context, scope domain.TenantScope, subscriptionID domain.ID) ([]domain.TrafficQuota, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	return r.listQuotas(ctx, `SELECT `+quotaColumns+` FROM traffic_quotas WHERE tenant_id=? AND subject_type='subscription' AND subject_id=? AND enabled=1 ORDER BY period ASC, origin_key ASC, id ASC`, string(scope.TenantID), string(subscriptionID))
}

func (r accountingRepo) UsageBytes(ctx context.Context, scope domain.TenantScope, userID domain.ID, start, end *time.Time) (int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	query := `SELECT COALESCE(SUM(tx_bytes), 0), COALESCE(SUM(rx_bytes), 0) FROM traffic_usage_events WHERE tenant_id=? AND user_id=?`
	args := []any{string(scope.TenantID), string(userID)}
	if start != nil {
		query += ` AND window_start >= ?`
		args = append(args, formatTS(*start))
	}
	if end != nil {
		query += ` AND window_start < ?`
		args = append(args, formatTS(*end))
	}
	var tx, rx int64
	if err := r.s.q().QueryRowContext(ctx, query, args...).Scan(&tx, &rx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		return 0, store.MapError(err)
	}
	dayQuery := `SELECT COALESCE(SUM(tx_bytes),0), COALESCE(SUM(rx_bytes),0) FROM traffic_usage_buckets WHERE tenant_id=? AND user_id=? AND granularity='day'`
	dayArgs := []any{string(scope.TenantID), string(userID)}
	if start != nil {
		dayQuery += ` AND bucket_start>=?`
		dayArgs = append(dayArgs, formatTS(*start))
	}
	if end != nil {
		dayQuery += ` AND bucket_start<?`
		dayArgs = append(dayArgs, formatTS(*end))
	}
	var dayTx, dayRx int64
	if err := r.s.q().QueryRowContext(ctx, dayQuery, dayArgs...).Scan(&dayTx, &dayRx); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, store.MapError(err)
	}
	tx += dayTx
	rx += dayRx
	total, ok := domain.SafeAddBytes(tx, rx)
	if !ok {
		return 0, domain.NewError(domain.ProblemConstraintViolation, "usage aggregate overflow")
	}
	return total, nil
}

func (r accountingRepo) LatestUsageEventAt(ctx context.Context, scope domain.TenantScope, userID domain.ID) (*time.Time, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	var raw sql.NullString
	err := r.s.q().QueryRowContext(ctx, `SELECT MAX(received_at) FROM traffic_usage_events WHERE tenant_id=? AND user_id=?`,
		string(scope.TenantID), string(userID)).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) || !raw.Valid {
		return nil, nil
	}
	if err != nil {
		return nil, store.MapError(err)
	}
	t, err := parseTS(raw.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (r accountingRepo) LatestUsageReset(ctx context.Context, scope domain.TenantScope, userID domain.ID) (*time.Time, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	var raw string
	err := r.s.q().QueryRowContext(ctx, `SELECT reset_at FROM usage_resets WHERE tenant_id=? AND user_id=? ORDER BY reset_at DESC, id DESC LIMIT 1`,
		string(scope.TenantID), string(userID)).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, store.MapError(err)
	}
	t, err := parseTS(raw)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (r accountingRepo) InsertUsageReset(ctx context.Context, scope domain.TenantScope, reset domain.UsageReset) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if reset.TenantID == "" {
		reset.TenantID = scope.TenantID
	}
	if reset.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "reset tenant does not match scope")
	}
	if err := reset.ID.Validate("id"); err != nil {
		return err
	}
	if err := reset.UserID.Validate("user_id"); err != nil {
		return err
	}
	if reset.ResetAt.IsZero() || reset.CreatedAt.IsZero() {
		return domain.ValidationError("reset_at", "must be set")
	}
	if reset.PriorUsedBytes < 0 || len(reset.Reason) > 512 || len(reset.ActorID) > 128 {
		return domain.ValidationError("usage_reset", "invalid reset fields")
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO usage_resets
		(id, tenant_id, user_id, reset_at, window_start, window_end, prior_used_bytes, actor_id, reason, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(reset.ID), string(reset.TenantID), string(reset.UserID), formatTS(reset.ResetAt),
		formatNullableTS(reset.WindowStart), formatNullableTS(reset.WindowEnd), reset.PriorUsedBytes,
		reset.ActorID, reset.Reason, formatTS(reset.CreatedAt))
	return store.MapError(err)
}

func (r accountingRepo) ListUsageResets(ctx context.Context, scope domain.TenantScope, userID domain.ID, limit int) ([]domain.UsageReset, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT id, tenant_id, user_id, reset_at, window_start, window_end, prior_used_bytes, actor_id, reason, created_at
		FROM usage_resets WHERE tenant_id=? AND user_id=? ORDER BY reset_at DESC, id DESC LIMIT ?`, string(scope.TenantID), string(userID), limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.UsageReset
	for rows.Next() {
		var item domain.UsageReset
		var resetAt, created string
		var ws, we sql.NullString
		if err := rows.Scan(&item.ID, &item.TenantID, &item.UserID, &resetAt, &ws, &we, &item.PriorUsedBytes, &item.ActorID, &item.Reason, &created); err != nil {
			return nil, store.MapError(err)
		}
		var parseErr error
		if item.ResetAt, parseErr = parseTS(resetAt); parseErr != nil {
			return nil, parseErr
		}
		if item.WindowStart, parseErr = nullTimePtr(ws); parseErr != nil {
			return nil, parseErr
		}
		if item.WindowEnd, parseErr = nullTimePtr(we); parseErr != nil {
			return nil, parseErr
		}
		if item.CreatedAt, parseErr = parseTS(created); parseErr != nil {
			return nil, parseErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r accountingRepo) QueryUsageBuckets(ctx context.Context, scope domain.TenantScope, filter domain.UsageFilter) ([]domain.UsageBucketRow, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT b.user_id, b.instance_id, b.bucket_start, b.tx_bytes, b.rx_bytes
		FROM traffic_usage_buckets b JOIN hysteria_instances i ON i.id = b.instance_id AND i.tenant_id = b.tenant_id
		WHERE b.tenant_id=? AND b.granularity='hour'`
	args := []any{string(scope.TenantID)}
	if filter.UserID != nil {
		query += ` AND b.user_id=?`
		args = append(args, string(*filter.UserID))
	}
	if filter.InstanceID != nil {
		query += ` AND b.instance_id=?`
		args = append(args, string(*filter.InstanceID))
	}
	if filter.ServerID != nil {
		query += ` AND i.server_id=?`
		args = append(args, string(*filter.ServerID))
	}
	if filter.From != nil {
		query += ` AND b.bucket_start >= ?`
		args = append(args, formatTS(*filter.From))
	}
	if filter.To != nil {
		query += ` AND b.bucket_start < ?`
		args = append(args, formatTS(*filter.To))
	}
	query += ` ORDER BY b.bucket_start ASC, b.user_id ASC, b.instance_id ASC`
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.UsageBucketRow
	for rows.Next() {
		var row domain.UsageBucketRow
		var bucket string
		if err := rows.Scan(&row.UserID, &row.InstanceID, &bucket, &row.TxBytes, &row.RxBytes); err != nil {
			return nil, store.MapError(err)
		}
		parsed, parseErr := parseTS(bucket)
		if parseErr != nil {
			return nil, parseErr
		}
		row.BucketStart = parsed
		out = append(out, row)
	}
	return out, rows.Err()
}

// --- reservations ---

const reservationColumns = `id, tenant_id, user_id, instance_id, idempotency_key, source, status, amount_bytes,
	committed_bytes, released_bytes, held_bytes, created_at, expires_at, renewed_at, last_activity_at,
	hold_reason, resolved_at, resolution, evidence_sha256, version`

func scanReservation(row interface{ Scan(...any) error }) (domain.QuotaReservation, error) {
	var r domain.QuotaReservation
	var instanceID, renewedAt, lastActivity, resolvedAt sql.NullString
	var source, status, created, expires string
	var version int64
	if err := row.Scan(&r.ID, &r.TenantID, &r.UserID, &instanceID, &r.IdempotencyKey, &source, &status, &r.AmountBytes,
		&r.CommittedBytes, &r.ReleasedBytes, &r.HeldBytes, &created, &expires, &renewedAt, &lastActivity,
		&r.HoldReason, &resolvedAt, &r.Resolution, &r.EvidenceSHA256, &version); err != nil {
		return r, store.MapError(err)
	}
	r.InstanceID = nullIDPtr(instanceID)
	r.Source = domain.ReservationSource(source)
	r.Status = domain.QuotaReservationStatus(status)
	r.Version = version
	var err error
	if r.CreatedAt, err = parseTS(created); err != nil {
		return r, err
	}
	if r.ExpiresAt, err = parseTS(expires); err != nil {
		return r, err
	}
	if r.RenewedAt, err = nullTimePtr(renewedAt); err != nil {
		return r, err
	}
	if r.LastActivityAt, err = nullTimePtr(lastActivity); err != nil {
		return r, err
	}
	if r.ResolvedAt, err = nullTimePtr(resolvedAt); err != nil {
		return r, err
	}
	return r, nil
}

func (r accountingRepo) LockUser(ctx context.Context, scope domain.TenantScope, userID domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	// SQLite serializes write transactions via BEGIN IMMEDIATE; perform a
	// read to verify tenant/user ownership.
	var id string
	err := r.s.q().QueryRowContext(ctx, `SELECT id FROM users WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(userID)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.NotFoundError("user not found")
	}
	return store.MapError(err)
}

func (r accountingRepo) CreateReservation(ctx context.Context, scope domain.TenantScope, reservation domain.QuotaReservation) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if reservation.TenantID == "" {
		reservation.TenantID = scope.TenantID
	}
	if reservation.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "reservation tenant does not match scope")
	}
	if err := reservation.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO quota_reservations
		(id, tenant_id, user_id, instance_id, idempotency_key, source, status, amount_bytes, committed_bytes, released_bytes, held_bytes,
		 created_at, expires_at, renewed_at, last_activity_at, hold_reason, resolved_at, resolution, evidence_sha256, version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(reservation.ID), string(reservation.TenantID), string(reservation.UserID), nullableIDPtr(reservation.InstanceID),
		reservation.IdempotencyKey, string(reservation.Source), string(reservation.Status), reservation.AmountBytes,
		reservation.CommittedBytes, reservation.ReleasedBytes, reservation.HeldBytes, formatTS(reservation.CreatedAt),
		formatTS(reservation.ExpiresAt), formatNullableTS(reservation.RenewedAt), formatNullableTS(reservation.LastActivityAt),
		reservation.HoldReason, formatNullableTS(reservation.ResolvedAt), reservation.Resolution, reservation.EvidenceSHA256, reservation.Version)
	return store.MapError(err)
}

func (r accountingRepo) GetReservation(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.QuotaReservation, error) {
	if err := scope.Validate(); err != nil {
		return domain.QuotaReservation{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+reservationColumns+` FROM quota_reservations WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanReservation(row)
}

func (r accountingRepo) GetReservationByIdempotency(ctx context.Context, scope domain.TenantScope, key string) (domain.QuotaReservation, error) {
	if err := scope.Validate(); err != nil {
		return domain.QuotaReservation{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+reservationColumns+` FROM quota_reservations WHERE tenant_id=? AND idempotency_key=?`, string(scope.TenantID), key)
	return scanReservation(row)
}

func (r accountingRepo) UpdateReservation(ctx context.Context, scope domain.TenantScope, reservation domain.QuotaReservation) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if reservation.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "reservation tenant does not match scope")
	}
	if err := reservation.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE quota_reservations SET status=?, committed_bytes=?, released_bytes=?, held_bytes=?,
		expires_at=?, renewed_at=?, last_activity_at=?, hold_reason=?, resolved_at=?, resolution=?, evidence_sha256=?, version=version+1
		WHERE tenant_id=? AND id=? AND version=?`,
		string(reservation.Status), reservation.CommittedBytes, reservation.ReleasedBytes, reservation.HeldBytes,
		formatTS(reservation.ExpiresAt), formatNullableTS(reservation.RenewedAt), formatNullableTS(reservation.LastActivityAt),
		reservation.HoldReason, formatNullableTS(reservation.ResolvedAt), reservation.Resolution, reservation.EvidenceSHA256,
		string(scope.TenantID), string(reservation.ID), reservation.Version)
	if err != nil {
		return store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ConflictError("reservation version conflict")
	}
	return nil
}

func (r accountingRepo) ListReservations(ctx context.Context, scope domain.TenantScope, userID *domain.ID, statuses []domain.QuotaReservationStatus, limit int) ([]domain.QuotaReservation, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	query := `SELECT ` + reservationColumns + ` FROM quota_reservations WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if userID != nil {
		query += ` AND user_id=?`
		args = append(args, string(*userID))
	}
	if len(statuses) > 0 {
		placeholders := make([]string, len(statuses))
		for i, status := range statuses {
			placeholders[i] = "?"
			args = append(args, string(status))
		}
		query += ` AND status IN (` + strings.Join(placeholders, ",") + `)`
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.QuotaReservation
	for rows.Next() {
		item, scanErr := scanReservation(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r accountingRepo) ListExpiredReservations(ctx context.Context, scope domain.TenantScope, now time.Time, limit int) ([]domain.QuotaReservation, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+reservationColumns+` FROM quota_reservations
		WHERE tenant_id=? AND status='active' AND expires_at <= ? ORDER BY expires_at ASC, id ASC LIMIT ?`,
		string(scope.TenantID), formatTS(now), limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.QuotaReservation
	for rows.Next() {
		item, scanErr := scanReservation(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r accountingRepo) SumReservations(ctx context.Context, scope domain.TenantScope, userID domain.ID) (int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	var total int64
	err := r.s.q().QueryRowContext(ctx, `SELECT COALESCE(SUM(amount_bytes), 0) FROM quota_reservations
		WHERE tenant_id=? AND user_id=? AND status IN ('active','held')`, string(scope.TenantID), string(userID)).Scan(&total)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, store.MapError(err)
	}
	return total, nil
}

// --- event ingestion and gaps ---

func (r accountingRepo) InsertUsageEvent(ctx context.Context, scope domain.TenantScope, event domain.TrafficUsageEvent) (store.UsageInsertResult, error) {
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
	if event.Source == "" {
		event.Source = "core.traffic"
	}
	if err := event.Validate(); err != nil {
		return result, err
	}
	result.Event = event
	err := r.s.WithTx(ctx, func(txStore store.Store) error {
		tx := txStore.(*Store)
		existing, err := classifyExistingUsage(ctx, tx.q(), event)
		if err != nil {
			return err
		}
		if existing != nil {
			result.Outcome = existing.Outcome
			result.Detail = existing.Detail
			return nil
		}
		_, err = tx.q().ExecContext(ctx, `INSERT INTO traffic_usage_events
			(id, tenant_id, user_id, instance_id, server_id, agent_id, agent_sequence, event_id, tx_bytes, rx_bytes, counter_reset, payload_hash, window_start, window_end, received_at, source, restart_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			string(event.ID), string(event.TenantID), string(event.UserID), string(event.InstanceID), string(event.ServerID),
			string(event.AgentID), event.AgentSequence, event.EventID, event.TxBytes, event.RxBytes, boolToInt(event.CounterReset),
			event.PayloadHash, formatTS(event.WindowStart), formatTS(event.WindowEnd), formatTS(event.ReceivedAt), event.Source, event.RestartID)
		if err != nil {
			return err
		}
		bucketStart := event.WindowStart.UTC().Truncate(time.Hour)
		_, err = tx.q().ExecContext(ctx, `INSERT INTO traffic_usage_buckets
			(tenant_id, user_id, instance_id, subscription_key, bucket_start, granularity, tx_bytes, rx_bytes, updated_at)
			VALUES (?, ?, ?, '', ?, 'hour', ?, ?, ?)
			ON CONFLICT(tenant_id, user_id, instance_id, subscription_key, bucket_start, granularity)
			DO UPDATE SET tx_bytes = traffic_usage_buckets.tx_bytes + excluded.tx_bytes,
			              rx_bytes = traffic_usage_buckets.rx_bytes + excluded.rx_bytes,
			              updated_at = excluded.updated_at`,
			string(event.TenantID), string(event.UserID), string(event.InstanceID), formatTS(bucketStart),
			event.TxBytes, event.RxBytes, formatTS(tx.now()))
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
		existing, classifyErr := classifyExistingUsage(ctx, r.s.q(), event)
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

func (r accountingRepo) GetCheckpoint(ctx context.Context, scope domain.TenantScope, agentID domain.ID) (domain.AccountingCheckpoint, error) {
	cp := domain.AccountingCheckpoint{TenantID: scope.TenantID, AgentID: agentID}
	if err := scope.Validate(); err != nil {
		return cp, err
	}
	var received, updated string
	err := r.s.q().QueryRowContext(ctx, `SELECT highest_sequence, last_received_at, updated_at FROM agent_usage_checkpoints WHERE tenant_id=? AND agent_id=?`,
		string(scope.TenantID), string(agentID)).Scan(&cp.HighestSequence, &received, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return cp, nil
	}
	if err != nil {
		return cp, store.MapError(err)
	}
	var parseErr error
	if cp.LastReceivedAt, parseErr = parseTS(received); parseErr != nil {
		return cp, parseErr
	}
	if cp.UpdatedAt, parseErr = parseTS(updated); parseErr != nil {
		return cp, parseErr
	}
	return cp, nil
}

func (r accountingRepo) UpsertCheckpoint(ctx context.Context, scope domain.TenantScope, cp domain.AccountingCheckpoint) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if cp.TenantID != "" && cp.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "checkpoint tenant does not match scope")
	}
	if cp.HighestSequence < 0 || cp.LastReceivedAt.IsZero() || cp.UpdatedAt.IsZero() {
		return domain.ValidationError("checkpoint", "invalid checkpoint")
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO agent_usage_checkpoints (tenant_id, agent_id, highest_sequence, last_received_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(tenant_id, agent_id) DO UPDATE SET
			highest_sequence = MAX(agent_usage_checkpoints.highest_sequence, excluded.highest_sequence),
			last_received_at = CASE WHEN excluded.highest_sequence >= agent_usage_checkpoints.highest_sequence THEN excluded.last_received_at ELSE agent_usage_checkpoints.last_received_at END,
			updated_at = excluded.updated_at`,
		string(scope.TenantID), string(cp.AgentID), cp.HighestSequence, formatTS(cp.LastReceivedAt), formatTS(cp.UpdatedAt))
	return store.MapError(err)
}

const gapColumns = `id, tenant_id, agent_id, user_id, instance_id, kind, detail, start_at, end_at, status, gap_key, resolved_at, resolved_by, resolution, evidence_sha256, created_at`

func scanGap(row interface{ Scan(...any) error }) (domain.AccountingGap, error) {
	var g domain.AccountingGap
	var userID, instanceID, startAt, endAt, resolvedAt sql.NullString
	var status, created string
	if err := row.Scan(&g.ID, &g.TenantID, &g.AgentID, &userID, &instanceID, &g.Kind, &g.Detail, &startAt, &endAt, &status,
		&g.GapKey, &resolvedAt, &g.ResolvedBy, &g.Resolution, &g.EvidenceSHA256, &created); err != nil {
		return g, store.MapError(err)
	}
	g.UserID = nullIDPtr(userID)
	g.InstanceID = nullIDPtr(instanceID)
	g.Status = domain.AccountingGapStatus(status)
	var err error
	if g.StartAt, err = nullTimePtr(startAt); err != nil {
		return g, err
	}
	if g.EndAt, err = nullTimePtr(endAt); err != nil {
		return g, err
	}
	if g.ResolvedAt, err = nullTimePtr(resolvedAt); err != nil {
		return g, err
	}
	if g.CreatedAt, err = parseTS(created); err != nil {
		return g, err
	}
	return g, nil
}

func (r accountingRepo) RecordGap(ctx context.Context, scope domain.TenantScope, gap domain.AccountingGap) (bool, error) {
	if err := scope.Validate(); err != nil {
		return false, err
	}
	if gap.TenantID == "" {
		gap.TenantID = scope.TenantID
	}
	if gap.TenantID != scope.TenantID {
		return false, domain.ValidationError("tenant_id", "gap tenant does not match scope")
	}
	if gap.Status == "" {
		gap.Status = domain.GapOpen
	}
	if gap.CreatedAt.IsZero() {
		gap.CreatedAt = r.s.now()
	}
	if err := gap.Validate(); err != nil {
		return false, err
	}
	if gap.GapKey != "" {
		var existing string
		err := r.s.q().QueryRowContext(ctx, `SELECT id FROM accounting_gaps WHERE tenant_id=? AND gap_key=?`, string(scope.TenantID), gap.GapKey).Scan(&existing)
		if err == nil {
			return false, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return false, store.MapError(err)
		}
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO accounting_gaps
		(id, tenant_id, agent_id, user_id, instance_id, kind, detail, start_at, end_at, status, gap_key, resolved_at, resolved_by, resolution, evidence_sha256, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(gap.ID), string(gap.TenantID), string(gap.AgentID), nullableIDPtr(gap.UserID), nullableIDPtr(gap.InstanceID), gap.Kind, gap.Detail,
		formatNullableTS(gap.StartAt), formatNullableTS(gap.EndAt), string(gap.Status), gap.GapKey, formatNullableTS(gap.ResolvedAt),
		gap.ResolvedBy, gap.Resolution, gap.EvidenceSHA256, formatTS(gap.CreatedAt))
	if err != nil {
		if gap.GapKey != "" && store.IsUniqueViolation(err) {
			return false, nil
		}
		return false, store.MapError(err)
	}
	return true, nil
}

func (r accountingRepo) GetGap(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.AccountingGap, error) {
	if err := scope.Validate(); err != nil {
		return domain.AccountingGap{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+gapColumns+` FROM accounting_gaps WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanGap(row)
}

func (r accountingRepo) ListGaps(ctx context.Context, scope domain.TenantScope, status *domain.AccountingGapStatus, limit int) ([]domain.AccountingGap, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	query := `SELECT ` + gapColumns + ` FROM accounting_gaps WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if status != nil {
		query += ` AND status=?`
		args = append(args, string(*status))
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.AccountingGap
	for rows.Next() {
		item, scanErr := scanGap(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r accountingRepo) OpenGapsAffecting(ctx context.Context, scope domain.TenantScope, userID, instanceID domain.ID) ([]domain.AccountingGap, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+gapColumns+` FROM accounting_gaps
		WHERE tenant_id=? AND status='open' AND (user_id IS NULL OR user_id=?) AND (instance_id IS NULL OR instance_id=?)
		ORDER BY created_at ASC, id ASC LIMIT 100`, string(scope.TenantID), string(userID), string(instanceID))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.AccountingGap
	for rows.Next() {
		item, scanErr := scanGap(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r accountingRepo) ResolveGap(ctx context.Context, scope domain.TenantScope, id domain.ID, resolution, evidenceSHA256, resolvedBy string, now time.Time) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(resolution) == "" || len(resolution) > 1024 {
		return domain.ValidationError("resolution", "must be 1-1024 characters")
	}
	if len(resolvedBy) > 128 {
		return domain.ValidationError("resolved_by", "too long")
	}
	if err := domain.ValidateSHA256Hex("evidence_sha256", evidenceSHA256); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE accounting_gaps SET status='reconciled', resolved_at=?, resolved_by=?, resolution=?, evidence_sha256=?
		WHERE tenant_id=? AND id=? AND status='open'`, formatTS(now), resolvedBy, resolution, evidenceSHA256, string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		existing, getErr := r.GetGap(ctx, scope, id)
		if getErr != nil {
			return getErr
		}
		if existing.Status == domain.GapReconciled {
			return domain.ConflictError("gap is already reconciled")
		}
		return domain.NotFoundError("gap not found")
	}
	return nil
}

// --- online sessions ---

func (r accountingRepo) UpsertOnlineSession(ctx context.Context, scope domain.TenantScope, session domain.OnlineSession) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if session.TenantID == "" {
		session.TenantID = scope.TenantID
	}
	if session.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "online session tenant does not match scope")
	}
	if err := session.InstanceID.Validate("instance_id"); err != nil {
		return err
	}
	if err := session.UserID.Validate("user_id"); err != nil {
		return err
	}
	if session.OnlineCount < 0 || session.ObservedAt.IsZero() || session.UpdatedAt.IsZero() {
		return domain.ValidationError("online_session", "invalid online session")
	}
	authID := session.AuthID
	if authID == "" {
		authID = session.UserID
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO online_sessions (tenant_id, instance_id, auth_id, user_id, subscription_id, online_count, observed_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(tenant_id, instance_id, auth_id) DO UPDATE SET user_id=excluded.user_id, subscription_id=excluded.subscription_id,
			online_count=excluded.online_count, observed_at=excluded.observed_at, updated_at=excluded.updated_at
		WHERE excluded.observed_at >= online_sessions.observed_at`,
		string(scope.TenantID), string(session.InstanceID), string(authID), string(session.UserID), nullableIDPtr(session.SubscriptionID),
		session.OnlineCount, formatTS(session.ObservedAt), formatTS(session.UpdatedAt))
	return store.MapError(err)
}

func (r accountingRepo) ListOnlineSessions(ctx context.Context, scope domain.TenantScope, instanceID *domain.ID) ([]domain.OnlineSession, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT tenant_id, instance_id, auth_id, user_id, subscription_id, online_count, observed_at, updated_at FROM online_sessions WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if instanceID != nil {
		query += ` AND instance_id=?`
		args = append(args, string(*instanceID))
	}
	query += ` ORDER BY instance_id ASC, user_id ASC`
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.OnlineSession
	for rows.Next() {
		var s domain.OnlineSession
		var observed, updated string
		var subID sql.NullString
		if err := rows.Scan(&s.TenantID, &s.InstanceID, &s.AuthID, &s.UserID, &subID, &s.OnlineCount, &observed, &updated); err != nil {
			return nil, store.MapError(err)
		}
		s.SubscriptionID = nullIDPtr(subID)
		var parseErr error
		if s.ObservedAt, parseErr = parseTS(observed); parseErr != nil {
			return nil, parseErr
		}
		if s.UpdatedAt, parseErr = parseTS(updated); parseErr != nil {
			return nil, parseErr
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r accountingRepo) SumOnlineCount(ctx context.Context, scope domain.TenantScope, userID domain.ID, instanceID *domain.ID) (int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	query := `SELECT COALESCE(SUM(online_count), 0) FROM online_sessions WHERE tenant_id=? AND user_id=?`
	args := []any{string(scope.TenantID), string(userID)}
	if instanceID != nil {
		query += ` AND instance_id=?`
		args = append(args, string(*instanceID))
	}
	var total int64
	err := r.s.q().QueryRowContext(ctx, query, args...).Scan(&total)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, store.MapError(err)
	}
	return total, nil
}

func (r accountingRepo) LatestOnlineObservedAt(ctx context.Context, scope domain.TenantScope, userID domain.ID, instanceID *domain.ID) (*time.Time, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT MAX(observed_at) FROM online_sessions WHERE tenant_id=? AND user_id=?`
	args := []any{string(scope.TenantID), string(userID)}
	if instanceID != nil {
		query += ` AND instance_id=?`
		args = append(args, string(*instanceID))
	}
	var raw sql.NullString
	err := r.s.q().QueryRowContext(ctx, query, args...).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) || !raw.Valid {
		return nil, nil
	}
	if err != nil {
		return nil, store.MapError(err)
	}
	t, err := parseTS(raw.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// --- offline overruns ---

func (r accountingRepo) InsertOfflineOverrun(ctx context.Context, scope domain.TenantScope, overrun domain.OfflineOverrun) (bool, error) {
	if err := scope.Validate(); err != nil {
		return false, err
	}
	if overrun.TenantID == "" {
		overrun.TenantID = scope.TenantID
	}
	if overrun.TenantID != scope.TenantID {
		return false, domain.ValidationError("tenant_id", "overrun tenant does not match scope")
	}
	if strings.TrimSpace(overrun.ID) == "" || len(overrun.ID) > 128 {
		return false, domain.ValidationError("id", "invalid overrun id")
	}
	if err := overrun.UserID.Validate("user_id"); err != nil {
		return false, err
	}
	if overrun.Bytes <= 0 || overrun.RecordedAt.IsZero() || overrun.ReceivedAt.IsZero() {
		return false, domain.ValidationError("overrun", "invalid overrun")
	}
	res, err := r.s.q().ExecContext(ctx, `INSERT INTO offline_overruns (id, tenant_id, user_id, instance_id, quota_id, bytes, recorded_at, received_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO NOTHING`,
		overrun.ID, string(scope.TenantID), string(overrun.UserID), nullableIDPtr(overrun.InstanceID), nullableIDPtr(overrun.QuotaID),
		overrun.Bytes, formatTS(overrun.RecordedAt), formatTS(overrun.ReceivedAt))
	if err != nil {
		return false, store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (r accountingRepo) InsertOfflineConflict(ctx context.Context, scope domain.TenantScope, conflict domain.OfflineConflict) (bool, error) {
	if err := scope.Validate(); err != nil {
		return false, err
	}
	if conflict.TenantID == "" {
		conflict.TenantID = scope.TenantID
	}
	if conflict.TenantID != scope.TenantID {
		return false, domain.ValidationError("tenant_id", "conflict tenant does not match scope")
	}
	if strings.TrimSpace(conflict.ID) == "" || len(conflict.ID) > 128 {
		return false, domain.ValidationError("id", "invalid conflict id")
	}
	if err := conflict.UserID.Validate("user_id"); err != nil {
		return false, err
	}
	if conflict.SnapshotBytes < 0 || conflict.LocalBytes < 0 || conflict.RecordedAt.IsZero() || conflict.ReceivedAt.IsZero() {
		return false, domain.ValidationError("conflict", "invalid conflict")
	}
	res, err := r.s.q().ExecContext(ctx, `INSERT INTO offline_conflicts (id, tenant_id, user_id, instance_id, quota_id, snapshot_bytes, local_bytes, recorded_at, received_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO NOTHING`,
		conflict.ID, string(scope.TenantID), string(conflict.UserID), nullableIDPtr(conflict.InstanceID), nullableIDPtr(conflict.QuotaID),
		conflict.SnapshotBytes, conflict.LocalBytes, formatTS(conflict.RecordedAt), formatTS(conflict.ReceivedAt))
	if err != nil {
		return false, store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (r accountingRepo) ListOfflineOverruns(ctx context.Context, scope domain.TenantScope, userID domain.ID, limit int) ([]domain.OfflineOverrun, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT id, tenant_id, user_id, instance_id, quota_id, bytes, recorded_at, received_at
		FROM offline_overruns WHERE tenant_id=? AND user_id=? ORDER BY recorded_at DESC, id DESC LIMIT ?`,
		string(scope.TenantID), string(userID), limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.OfflineOverrun
	for rows.Next() {
		var o domain.OfflineOverrun
		var instanceID, quotaID sql.NullString
		var recorded, received string
		if err := rows.Scan(&o.ID, &o.TenantID, &o.UserID, &instanceID, &quotaID, &o.Bytes, &recorded, &received); err != nil {
			return nil, store.MapError(err)
		}
		o.InstanceID = nullIDPtr(instanceID)
		o.QuotaID = nullIDPtr(quotaID)
		var parseErr error
		if o.RecordedAt, parseErr = parseTS(recorded); parseErr != nil {
			return nil, parseErr
		}
		if o.ReceivedAt, parseErr = parseTS(received); parseErr != nil {
			return nil, parseErr
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (r accountingRepo) ListCheckpoints(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.AccountingCheckpoint, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT tenant_id, agent_id, highest_sequence, last_received_at, updated_at FROM agent_usage_checkpoints WHERE tenant_id=? ORDER BY updated_at DESC LIMIT ?`, string(scope.TenantID), limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.AccountingCheckpoint
	for rows.Next() {
		var cp domain.AccountingCheckpoint
		var lastRecv, updated string
		if err := rows.Scan(&cp.TenantID, &cp.AgentID, &cp.HighestSequence, &lastRecv, &updated); err != nil {
			return nil, store.MapError(err)
		}
		if cp.LastReceivedAt, err = parseTS(lastRecv); err != nil {
			return nil, err
		}
		if cp.UpdatedAt, err = parseTS(updated); err != nil {
			return nil, err
		}
		out = append(out, cp)
	}
	return out, rows.Err()
}

func (r accountingRepo) ListOfflineConflicts(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.OfflineConflict, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT id, tenant_id, user_id, instance_id, quota_id, snapshot_bytes, local_bytes, recorded_at, received_at FROM offline_conflicts WHERE tenant_id=? ORDER BY recorded_at DESC, id DESC LIMIT ?`, string(scope.TenantID), limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.OfflineConflict
	for rows.Next() {
		var c domain.OfflineConflict
		var instanceID, quotaID sql.NullString
		var recorded, received string
		if err := rows.Scan(&c.ID, &c.TenantID, &c.UserID, &instanceID, &quotaID, &c.SnapshotBytes, &c.LocalBytes, &recorded, &received); err != nil {
			return nil, store.MapError(err)
		}
		if instanceID.Valid {
			id := domain.ID(instanceID.String)
			c.InstanceID = &id
		}
		if quotaID.Valid {
			id := domain.ID(quotaID.String)
			c.QuotaID = &id
		}
		if c.RecordedAt, err = parseTS(recorded); err != nil {
			return nil, err
		}
		if c.ReceivedAt, err = parseTS(received); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r accountingRepo) UsageDirectionTotals(ctx context.Context, scope domain.TenantScope, start, end *time.Time) (int64, int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, 0, err
	}
	query := `SELECT COALESCE(SUM(tx_bytes),0), COALESCE(SUM(rx_bytes),0) FROM traffic_usage_events WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if start != nil {
		query += ` AND window_start>=?`
		args = append(args, formatTS(*start))
	}
	if end != nil {
		query += ` AND window_start<?`
		args = append(args, formatTS(*end))
	}
	var tx, rx int64
	if err := r.s.q().QueryRowContext(ctx, query, args...).Scan(&tx, &rx); err != nil {
		return 0, 0, store.MapError(err)
	}
	dayQuery := `SELECT COALESCE(SUM(tx_bytes),0), COALESCE(SUM(rx_bytes),0) FROM traffic_usage_buckets WHERE tenant_id=? AND granularity='day'`
	dayArgs := []any{string(scope.TenantID)}
	if start != nil {
		dayQuery += ` AND bucket_start>=?`
		dayArgs = append(dayArgs, formatTS(*start))
	}
	if end != nil {
		dayQuery += ` AND bucket_start<?`
		dayArgs = append(dayArgs, formatTS(*end))
	}
	var dayTx, dayRx int64
	if err := r.s.q().QueryRowContext(ctx, dayQuery, dayArgs...).Scan(&dayTx, &dayRx); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, 0, store.MapError(err)
	}
	return tx + dayTx, rx + dayRx, nil
}

func (r accountingRepo) UsageDirectionTotalsByUser(ctx context.Context, scope domain.TenantScope, userID *domain.ID, serverID *domain.ID, start, end *time.Time) ([]domain.UsageUserDirectionTotal, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	agg := map[domain.ID]*domain.UsageUserDirectionTotal{}
	query := `SELECT user_id, COALESCE(SUM(tx_bytes),0), COALESCE(SUM(rx_bytes),0) FROM traffic_usage_events WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if userID != nil {
		query += ` AND user_id=?`
		args = append(args, string(*userID))
	}
	if serverID != nil {
		query += ` AND server_id=?`
		args = append(args, string(*serverID))
	}
	if start != nil {
		query += ` AND window_start>=?`
		args = append(args, formatTS(*start))
	}
	if end != nil {
		query += ` AND window_start<?`
		args = append(args, formatTS(*end))
	}
	query += ` GROUP BY user_id`
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	for rows.Next() {
		var uid domain.ID
		var tx, rx int64
		if err := rows.Scan(&uid, &tx, &rx); err != nil {
			_ = rows.Close()
			return nil, store.MapError(err)
		}
		item := agg[uid]
		if item == nil {
			item = &domain.UsageUserDirectionTotal{UserID: uid}
			agg[uid] = item
		}
		item.TxBytes += tx
		item.RxBytes += rx
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Include retained daily buckets so long-window totals survive raw-event retention.
	dayQuery := `SELECT b.user_id, COALESCE(SUM(b.tx_bytes),0), COALESCE(SUM(b.rx_bytes),0) FROM traffic_usage_buckets b JOIN hysteria_instances i ON i.id=b.instance_id AND i.tenant_id=b.tenant_id WHERE b.tenant_id=? AND b.granularity='day'`
	dayArgs := []any{string(scope.TenantID)}
	if userID != nil {
		dayQuery += ` AND b.user_id=?`
		dayArgs = append(dayArgs, string(*userID))
	}
	if serverID != nil {
		dayQuery += ` AND i.server_id=?`
		dayArgs = append(dayArgs, string(*serverID))
	}
	if start != nil {
		dayQuery += ` AND b.bucket_start>=?`
		dayArgs = append(dayArgs, formatTS(*start))
	}
	if end != nil {
		dayQuery += ` AND b.bucket_start<?`
		dayArgs = append(dayArgs, formatTS(*end))
	}
	dayQuery += ` GROUP BY b.user_id`
	dayRows, err := r.s.q().QueryContext(ctx, dayQuery, dayArgs...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer dayRows.Close()
	for dayRows.Next() {
		var uid domain.ID
		var tx, rx int64
		if err := dayRows.Scan(&uid, &tx, &rx); err != nil {
			return nil, store.MapError(err)
		}
		item := agg[uid]
		if item == nil {
			item = &domain.UsageUserDirectionTotal{UserID: uid}
			agg[uid] = item
		}
		item.TxBytes += tx
		item.RxBytes += rx
	}
	if err := dayRows.Err(); err != nil {
		return nil, err
	}
	out := make([]domain.UsageUserDirectionTotal, 0, len(agg))
	for _, item := range agg {
		out = append(out, *item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UserID < out[j].UserID })
	return out, nil
}

// --- per-subscription connection reservations ---

const connectionReservationColumns = `id, tenant_id, subscription_id, user_id, instance_id, decision_id, source, status,
	created_at, expires_at, last_seen_at, released_at, release_reason`

func scanConnectionReservation(row interface{ Scan(...any) error }) (domain.ConnectionReservation, error) {
	var r domain.ConnectionReservation
	var created, expires, lastSeen string
	var released sql.NullString
	if err := row.Scan(&r.ID, &r.TenantID, &r.SubscriptionID, &r.UserID, &r.InstanceID, &r.DecisionID, &r.Source, &r.Status,
		&created, &expires, &lastSeen, &released, &r.ReleaseReason); err != nil {
		return r, store.MapError(err)
	}
	var err error
	if r.CreatedAt, err = parseTS(created); err != nil {
		return r, err
	}
	if r.ExpiresAt, err = parseTS(expires); err != nil {
		return r, err
	}
	if r.LastSeenAt, err = parseTS(lastSeen); err != nil {
		return r, err
	}
	if r.ReleasedAt, err = nullTimePtr(released); err != nil {
		return r, err
	}
	return r, nil
}

func (r accountingRepo) CreateConnectionReservation(ctx context.Context, scope domain.TenantScope, reservation domain.ConnectionReservation) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if reservation.TenantID == "" {
		reservation.TenantID = scope.TenantID
	}
	if reservation.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "connection reservation tenant does not match scope")
	}
	if err := reservation.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO connection_reservations
		(id, tenant_id, subscription_id, user_id, instance_id, decision_id, source, status, created_at, expires_at, last_seen_at, released_at, release_reason)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(reservation.ID), string(reservation.TenantID), string(reservation.SubscriptionID), string(reservation.UserID),
		string(reservation.InstanceID), reservation.DecisionID, reservation.Source, reservation.Status,
		formatTS(reservation.CreatedAt), formatTS(reservation.ExpiresAt), formatTS(reservation.LastSeenAt),
		formatNullableTS(reservation.ReleasedAt), reservation.ReleaseReason)
	return store.MapError(err)
}

func (r accountingRepo) GetConnectionReservationByDecision(ctx context.Context, scope domain.TenantScope, decisionID string) (domain.ConnectionReservation, error) {
	if err := scope.Validate(); err != nil {
		return domain.ConnectionReservation{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+connectionReservationColumns+` FROM connection_reservations WHERE tenant_id=? AND decision_id=?`,
		string(scope.TenantID), decisionID)
	return scanConnectionReservation(row)
}

func (r accountingRepo) ListConnectionReservations(ctx context.Context, scope domain.TenantScope, filter store.ConnectionReservationFilter) ([]domain.ConnectionReservation, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > 5000 {
		limit = 5000
	}
	query := `SELECT ` + connectionReservationColumns + ` FROM connection_reservations WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if filter.SubscriptionID != nil {
		query += ` AND subscription_id=?`
		args = append(args, string(*filter.SubscriptionID))
	}
	if filter.InstanceID != nil {
		query += ` AND instance_id=?`
		args = append(args, string(*filter.InstanceID))
	}
	if filter.UserID != nil {
		query += ` AND user_id=?`
		args = append(args, string(*filter.UserID))
	}
	if len(filter.Statuses) > 0 {
		marks := make([]string, len(filter.Statuses))
		for i, status := range filter.Statuses {
			marks[i] = "?"
			args = append(args, status)
		}
		query += ` AND status IN (` + strings.Join(marks, ",") + `)`
	}
	if filter.ExpiresAfter != nil {
		query += ` AND expires_at>?`
		args = append(args, formatTS(*filter.ExpiresAfter))
	}
	query += ` ORDER BY created_at ASC, id ASC LIMIT ?`
	args = append(args, limit)
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.ConnectionReservation
	for rows.Next() {
		item, scanErr := scanConnectionReservation(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r accountingRepo) UpdateConnectionReservation(ctx context.Context, scope domain.TenantScope, reservation domain.ConnectionReservation) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if reservation.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "connection reservation tenant does not match scope")
	}
	if err := reservation.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE connection_reservations
		SET status=?, expires_at=?, last_seen_at=?, released_at=?, release_reason=?
		WHERE tenant_id=? AND id=?`,
		reservation.Status, formatTS(reservation.ExpiresAt), formatTS(reservation.LastSeenAt),
		formatNullableTS(reservation.ReleasedAt), reservation.ReleaseReason, string(scope.TenantID), string(reservation.ID))
	if err != nil {
		return store.MapError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.NotFoundError("connection reservation not found")
	}
	return nil
}

func (r accountingRepo) CountActiveConnectionReservations(ctx context.Context, scope domain.TenantScope, subscriptionID domain.ID, now time.Time) (int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	var count int64
	err := r.s.q().QueryRowContext(ctx, `SELECT COUNT(*) FROM connection_reservations
		WHERE tenant_id=? AND subscription_id=? AND status='active' AND expires_at>?`,
		string(scope.TenantID), string(subscriptionID), formatTS(now)).Scan(&count)
	if err != nil {
		return 0, store.MapError(err)
	}
	return count, nil
}

func (r accountingRepo) ReleaseConnectionReservationsForSubscription(ctx context.Context, scope domain.TenantScope, subscriptionID domain.ID, status, reason string, now time.Time) (int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	switch status {
	case domain.ConnectionReservationReleased, domain.ConnectionReservationExpired, domain.ConnectionReservationRevoked:
	default:
		return 0, domain.ValidationError("status", "invalid release status")
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE connection_reservations
		SET status=?, released_at=?, release_reason=?
		WHERE tenant_id=? AND subscription_id=? AND status='active'`,
		status, formatTS(now), reason, string(scope.TenantID), string(subscriptionID))
	if err != nil {
		return 0, store.MapError(err)
	}
	return res.RowsAffected()
}

// UsageDirectionTotalsByUserInstance aggregates raw accepted usage events for
// an optional user/instance over a window. Retained daily buckets are not mixed
// in so live rate windows never double count.
func (r accountingRepo) UsageDirectionTotalsByUserInstance(ctx context.Context, scope domain.TenantScope, userID *domain.ID, instanceID *domain.ID, start, end *time.Time) ([]domain.UsageUserDirectionTotal, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT user_id, COALESCE(SUM(tx_bytes),0), COALESCE(SUM(rx_bytes),0) FROM traffic_usage_events WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if userID != nil {
		query += ` AND user_id=?`
		args = append(args, string(*userID))
	}
	if instanceID != nil {
		query += ` AND instance_id=?`
		args = append(args, string(*instanceID))
	}
	if start != nil {
		query += ` AND window_start>=?`
		args = append(args, formatTS(*start))
	}
	if end != nil {
		query += ` AND window_start<?`
		args = append(args, formatTS(*end))
	}
	query += ` GROUP BY user_id`
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.UsageUserDirectionTotal
	for rows.Next() {
		var item domain.UsageUserDirectionTotal
		if err := rows.Scan(&item.UserID, &item.TxBytes, &item.RxBytes); err != nil {
			return nil, store.MapError(err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UserID < out[j].UserID })
	return out, nil
}

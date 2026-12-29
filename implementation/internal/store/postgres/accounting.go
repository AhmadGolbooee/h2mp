package postgres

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
	var subject, period, anchor, action, origin string
	var version int64
	if err := row.Scan(&q.ID, &q.TenantID, &subject, &q.SubjectID, &period, &q.LimitBytes, &anchor, &action, &q.Enabled, &origin, &q.CreatedAt, &q.UpdatedAt, &version); err != nil {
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
	q.Version = version
	q.CreatedAt = q.CreatedAt.UTC()
	q.UpdatedAt = q.UpdatedAt.UTC()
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
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		string(quota.ID), string(quota.TenantID), string(quota.SubjectType), string(quota.SubjectID), string(quota.Period),
		quota.LimitBytes, domain.FormatResetAnchor(quota.ResetAnchor), string(quota.Action), quota.Enabled, origin,
		quota.CreatedAt.UTC(), quota.UpdatedAt.UTC(), quota.Version)
	return store.MapError(err)
}

func (r accountingRepo) GetQuota(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.TrafficQuota, error) {
	if err := scope.Validate(); err != nil {
		return domain.TrafficQuota{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+quotaColumns+` FROM traffic_quotas WHERE tenant_id=$1 AND id=$2`, string(scope.TenantID), string(id))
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
	res, err := r.s.q().ExecContext(ctx, `UPDATE traffic_quotas SET period=$1, limit_bytes=$2, reset_anchor=$3, action=$4, enabled=$5,
		updated_at=$6, version=version+1 WHERE tenant_id=$7 AND id=$8 AND version=$9`,
		string(quota.Period), quota.LimitBytes, domain.FormatResetAnchor(quota.ResetAnchor), string(quota.Action), quota.Enabled,
		quota.UpdatedAt.UTC(), string(scope.TenantID), string(quota.ID), quota.Version)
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
	res, err := r.s.q().ExecContext(ctx, `UPDATE traffic_quotas SET enabled=FALSE, updated_at=$1, version=version+1 WHERE tenant_id=$2 AND id=$3 AND enabled=TRUE`,
		now.UTC(), string(scope.TenantID), string(id))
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
	return r.listQuotas(ctx, `SELECT `+quotaColumns+` FROM traffic_quotas WHERE tenant_id=$1 AND subject_type=$2 AND subject_id=$3 ORDER BY period ASC, id ASC`,
		string(scope.TenantID), string(subjectType), string(subjectID))
}

func (r accountingRepo) ListEnabledQuotasForUser(ctx context.Context, scope domain.TenantScope, userID, accessProfileID domain.ID) ([]domain.TrafficQuota, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	return r.listQuotas(ctx, `SELECT `+quotaColumns+` FROM traffic_quotas WHERE tenant_id=$1 AND enabled=TRUE AND
		((subject_type='user' AND subject_id=$2) OR (subject_type='access_profile' AND subject_id=$3))
		ORDER BY period ASC, id ASC`, string(scope.TenantID), string(userID), string(accessProfileID))
}

func (r accountingRepo) ListEnabledQuotasForSubscription(ctx context.Context, scope domain.TenantScope, subscriptionID domain.ID) ([]domain.TrafficQuota, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	return r.listQuotas(ctx, `SELECT `+quotaColumns+` FROM traffic_quotas WHERE tenant_id=$1 AND subject_type='subscription' AND subject_id=$2 AND enabled=TRUE ORDER BY period ASC, origin_key ASC, id ASC`, string(scope.TenantID), string(subscriptionID))
}

func (r accountingRepo) UsageBytes(ctx context.Context, scope domain.TenantScope, userID domain.ID, start, end *time.Time) (int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	query := `SELECT COALESCE(SUM(tx_bytes),0)::BIGINT, COALESCE(SUM(rx_bytes),0)::BIGINT FROM traffic_usage_events WHERE tenant_id=$1 AND user_id=$2`
	args := []any{string(scope.TenantID), string(userID)}
	idx := 3
	if start != nil {
		query += ` AND window_start >= $` + itoa(idx)
		idx++
		args = append(args, start.UTC())
	}
	if end != nil {
		query += ` AND window_start < $` + itoa(idx)
		args = append(args, end.UTC())
	}
	var tx, rx int64
	if err := r.s.q().QueryRowContext(ctx, query, args...).Scan(&tx, &rx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		return 0, store.MapError(err)
	}
	dayQuery := `SELECT COALESCE(SUM(tx_bytes),0)::BIGINT, COALESCE(SUM(rx_bytes),0)::BIGINT FROM traffic_usage_buckets WHERE tenant_id=$1 AND user_id=$2 AND granularity='day'`
	dayArgs := []any{string(scope.TenantID), string(userID)}
	dayIdx := 3
	if start != nil {
		dayQuery += ` AND bucket_start >= $` + itoa(dayIdx)
		dayIdx++
		dayArgs = append(dayArgs, start.UTC())
	}
	if end != nil {
		dayQuery += ` AND bucket_start < $` + itoa(dayIdx)
		dayArgs = append(dayArgs, end.UTC())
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

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

func (r accountingRepo) LatestUsageEventAt(ctx context.Context, scope domain.TenantScope, userID domain.ID) (*time.Time, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	var t sql.NullTime
	err := r.s.q().QueryRowContext(ctx, `SELECT MAX(received_at) FROM traffic_usage_events WHERE tenant_id=$1 AND user_id=$2`,
		string(scope.TenantID), string(userID)).Scan(&t)
	if errors.Is(err, sql.ErrNoRows) || !t.Valid {
		return nil, nil
	}
	if err != nil {
		return nil, store.MapError(err)
	}
	v := t.Time.UTC()
	return &v, nil
}

func (r accountingRepo) LatestUsageReset(ctx context.Context, scope domain.TenantScope, userID domain.ID) (*time.Time, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	var t time.Time
	err := r.s.q().QueryRowContext(ctx, `SELECT reset_at FROM usage_resets WHERE tenant_id=$1 AND user_id=$2 ORDER BY reset_at DESC, id DESC LIMIT 1`,
		string(scope.TenantID), string(userID)).Scan(&t)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, store.MapError(err)
	}
	t = t.UTC()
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
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		string(reset.ID), string(reset.TenantID), string(reset.UserID), reset.ResetAt.UTC(),
		pgTimePtr(reset.WindowStart), pgTimePtr(reset.WindowEnd), reset.PriorUsedBytes,
		reset.ActorID, reset.Reason, reset.CreatedAt.UTC())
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
		FROM usage_resets WHERE tenant_id=$1 AND user_id=$2 ORDER BY reset_at DESC, id DESC LIMIT $3`, string(scope.TenantID), string(userID), limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.UsageReset
	for rows.Next() {
		var item domain.UsageReset
		var ws, we sql.NullTime
		if err := rows.Scan(&item.ID, &item.TenantID, &item.UserID, &item.ResetAt, &ws, &we, &item.PriorUsedBytes, &item.ActorID, &item.Reason, &item.CreatedAt); err != nil {
			return nil, store.MapError(err)
		}
		item.ResetAt = item.ResetAt.UTC()
		item.WindowStart = pgNullTimePtr(ws)
		item.WindowEnd = pgNullTimePtr(we)
		item.CreatedAt = item.CreatedAt.UTC()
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
		WHERE b.tenant_id=$1 AND b.granularity='hour'`
	args := []any{string(scope.TenantID)}
	idx := 2
	if filter.UserID != nil {
		query += ` AND b.user_id=$` + itoa(idx)
		idx++
		args = append(args, string(*filter.UserID))
	}
	if filter.InstanceID != nil {
		query += ` AND b.instance_id=$` + itoa(idx)
		idx++
		args = append(args, string(*filter.InstanceID))
	}
	if filter.ServerID != nil {
		query += ` AND i.server_id=$` + itoa(idx)
		idx++
		args = append(args, string(*filter.ServerID))
	}
	if filter.From != nil {
		query += ` AND b.bucket_start >= $` + itoa(idx)
		idx++
		args = append(args, filter.From.UTC())
	}
	if filter.To != nil {
		query += ` AND b.bucket_start < $` + itoa(idx)
		args = append(args, filter.To.UTC())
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
		if err := rows.Scan(&row.UserID, &row.InstanceID, &row.BucketStart, &row.TxBytes, &row.RxBytes); err != nil {
			return nil, store.MapError(err)
		}
		row.BucketStart = row.BucketStart.UTC()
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
	var instanceID sql.NullString
	var renewedAt, lastActivity, resolvedAt sql.NullTime
	var source, status string
	if err := row.Scan(&r.ID, &r.TenantID, &r.UserID, &instanceID, &r.IdempotencyKey, &source, &status, &r.AmountBytes,
		&r.CommittedBytes, &r.ReleasedBytes, &r.HeldBytes, &r.CreatedAt, &r.ExpiresAt, &renewedAt, &lastActivity,
		&r.HoldReason, &resolvedAt, &r.Resolution, &r.EvidenceSHA256, &r.Version); err != nil {
		return r, store.MapError(err)
	}
	r.InstanceID = pgNullIDPtr(instanceID)
	r.Source = domain.ReservationSource(source)
	r.Status = domain.QuotaReservationStatus(status)
	r.CreatedAt = r.CreatedAt.UTC()
	r.ExpiresAt = r.ExpiresAt.UTC()
	r.RenewedAt = pgNullTimePtr(renewedAt)
	r.LastActivityAt = pgNullTimePtr(lastActivity)
	r.ResolvedAt = pgNullTimePtr(resolvedAt)
	return r, nil
}

func (r accountingRepo) LockUser(ctx context.Context, scope domain.TenantScope, userID domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	var id string
	err := r.s.q().QueryRowContext(ctx, `SELECT id FROM users WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, string(scope.TenantID), string(userID)).Scan(&id)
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
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)`,
		string(reservation.ID), string(reservation.TenantID), string(reservation.UserID), pgIDPtr(reservation.InstanceID),
		reservation.IdempotencyKey, string(reservation.Source), string(reservation.Status), reservation.AmountBytes,
		reservation.CommittedBytes, reservation.ReleasedBytes, reservation.HeldBytes, reservation.CreatedAt.UTC(),
		reservation.ExpiresAt.UTC(), pgTimePtr(reservation.RenewedAt), pgTimePtr(reservation.LastActivityAt),
		reservation.HoldReason, pgTimePtr(reservation.ResolvedAt), reservation.Resolution, reservation.EvidenceSHA256, reservation.Version)
	return store.MapError(err)
}

func (r accountingRepo) GetReservation(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.QuotaReservation, error) {
	if err := scope.Validate(); err != nil {
		return domain.QuotaReservation{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+reservationColumns+` FROM quota_reservations WHERE tenant_id=$1 AND id=$2`, string(scope.TenantID), string(id))
	return scanReservation(row)
}

func (r accountingRepo) GetReservationByIdempotency(ctx context.Context, scope domain.TenantScope, key string) (domain.QuotaReservation, error) {
	if err := scope.Validate(); err != nil {
		return domain.QuotaReservation{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+reservationColumns+` FROM quota_reservations WHERE tenant_id=$1 AND idempotency_key=$2`, string(scope.TenantID), key)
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
	res, err := r.s.q().ExecContext(ctx, `UPDATE quota_reservations SET status=$1, committed_bytes=$2, released_bytes=$3, held_bytes=$4,
		expires_at=$5, renewed_at=$6, last_activity_at=$7, hold_reason=$8, resolved_at=$9, resolution=$10, evidence_sha256=$11, version=version+1
		WHERE tenant_id=$12 AND id=$13 AND version=$14`,
		string(reservation.Status), reservation.CommittedBytes, reservation.ReleasedBytes, reservation.HeldBytes,
		reservation.ExpiresAt.UTC(), pgTimePtr(reservation.RenewedAt), pgTimePtr(reservation.LastActivityAt),
		reservation.HoldReason, pgTimePtr(reservation.ResolvedAt), reservation.Resolution, reservation.EvidenceSHA256,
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
	query := `SELECT ` + reservationColumns + ` FROM quota_reservations WHERE tenant_id=$1`
	args := []any{string(scope.TenantID)}
	idx := 2
	if userID != nil {
		query += ` AND user_id=$` + itoa(idx)
		idx++
		args = append(args, string(*userID))
	}
	if len(statuses) > 0 {
		placeholders := make([]string, len(statuses))
		for i, status := range statuses {
			placeholders[i] = "$" + itoa(idx)
			idx++
			args = append(args, string(status))
		}
		query += ` AND status IN (` + strings.Join(placeholders, ",") + `)`
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT $` + itoa(idx)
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
		WHERE tenant_id=$1 AND status='active' AND expires_at <= $2 ORDER BY expires_at ASC, id ASC LIMIT $3`,
		string(scope.TenantID), now.UTC(), limit)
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
	err := r.s.q().QueryRowContext(ctx, `SELECT COALESCE(SUM(amount_bytes),0)::BIGINT FROM quota_reservations
		WHERE tenant_id=$1 AND user_id=$2 AND status IN ('active','held')`, string(scope.TenantID), string(userID)).Scan(&total)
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
			(id, tenant_id, user_id, instance_id, server_id, agent_id, agent_sequence, event_id, tx_bytes, rx_bytes, counter_reset, payload_hash, window_start, window_end, received_at, source, restart_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`,
			string(event.ID), string(event.TenantID), string(event.UserID), string(event.InstanceID), string(event.ServerID),
			string(event.AgentID), event.AgentSequence, event.EventID, event.TxBytes, event.RxBytes, event.CounterReset,
			event.PayloadHash, event.WindowStart.UTC(), event.WindowEnd.UTC(), event.ReceivedAt.UTC(), event.Source, event.RestartID)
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

func (r accountingRepo) GetCheckpoint(ctx context.Context, scope domain.TenantScope, agentID domain.ID) (domain.AccountingCheckpoint, error) {
	cp := domain.AccountingCheckpoint{TenantID: scope.TenantID, AgentID: agentID}
	if err := scope.Validate(); err != nil {
		return cp, err
	}
	err := r.s.q().QueryRowContext(ctx, `SELECT highest_sequence, last_received_at, updated_at FROM agent_usage_checkpoints WHERE tenant_id=$1 AND agent_id=$2`,
		string(scope.TenantID), string(agentID)).Scan(&cp.HighestSequence, &cp.LastReceivedAt, &cp.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return cp, nil
	}
	if err != nil {
		return cp, store.MapError(err)
	}
	cp.LastReceivedAt = cp.LastReceivedAt.UTC()
	cp.UpdatedAt = cp.UpdatedAt.UTC()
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
		VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (tenant_id, agent_id) DO UPDATE SET
			highest_sequence = GREATEST(agent_usage_checkpoints.highest_sequence, EXCLUDED.highest_sequence),
			last_received_at = CASE WHEN EXCLUDED.highest_sequence >= agent_usage_checkpoints.highest_sequence THEN EXCLUDED.last_received_at ELSE agent_usage_checkpoints.last_received_at END,
			updated_at = EXCLUDED.updated_at`,
		string(scope.TenantID), string(cp.AgentID), cp.HighestSequence, cp.LastReceivedAt.UTC(), cp.UpdatedAt.UTC())
	return store.MapError(err)
}

const gapColumns = `id, tenant_id, agent_id, user_id, instance_id, kind, detail, start_at, end_at, status, gap_key, resolved_at, resolved_by, resolution, evidence_sha256, created_at`

func scanGap(row interface{ Scan(...any) error }) (domain.AccountingGap, error) {
	var g domain.AccountingGap
	var userID, instanceID sql.NullString
	var startAt, endAt, resolvedAt sql.NullTime
	var status string
	if err := row.Scan(&g.ID, &g.TenantID, &g.AgentID, &userID, &instanceID, &g.Kind, &g.Detail, &startAt, &endAt, &status,
		&g.GapKey, &resolvedAt, &g.ResolvedBy, &g.Resolution, &g.EvidenceSHA256, &g.CreatedAt); err != nil {
		return g, store.MapError(err)
	}
	g.UserID = pgNullIDPtr(userID)
	g.InstanceID = pgNullIDPtr(instanceID)
	g.StartAt = pgNullTimePtr(startAt)
	g.EndAt = pgNullTimePtr(endAt)
	g.Status = domain.AccountingGapStatus(status)
	g.ResolvedAt = pgNullTimePtr(resolvedAt)
	g.CreatedAt = g.CreatedAt.UTC()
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
		err := r.s.q().QueryRowContext(ctx, `SELECT id FROM accounting_gaps WHERE tenant_id=$1 AND gap_key=$2`, string(scope.TenantID), gap.GapKey).Scan(&existing)
		if err == nil {
			return false, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return false, store.MapError(err)
		}
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO accounting_gaps
		(id, tenant_id, agent_id, user_id, instance_id, kind, detail, start_at, end_at, status, gap_key, resolved_at, resolved_by, resolution, evidence_sha256, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		string(gap.ID), string(gap.TenantID), string(gap.AgentID), pgIDPtr(gap.UserID), pgIDPtr(gap.InstanceID), gap.Kind, gap.Detail,
		pgTimePtr(gap.StartAt), pgTimePtr(gap.EndAt), string(gap.Status), gap.GapKey, pgTimePtr(gap.ResolvedAt),
		gap.ResolvedBy, gap.Resolution, gap.EvidenceSHA256, gap.CreatedAt.UTC())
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
	row := r.s.q().QueryRowContext(ctx, `SELECT `+gapColumns+` FROM accounting_gaps WHERE tenant_id=$1 AND id=$2`, string(scope.TenantID), string(id))
	return scanGap(row)
}

func (r accountingRepo) ListGaps(ctx context.Context, scope domain.TenantScope, status *domain.AccountingGapStatus, limit int) ([]domain.AccountingGap, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	query := `SELECT ` + gapColumns + ` FROM accounting_gaps WHERE tenant_id=$1`
	args := []any{string(scope.TenantID)}
	idx := 2
	if status != nil {
		query += ` AND status=$` + itoa(idx)
		idx++
		args = append(args, string(*status))
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT $` + itoa(idx)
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
		WHERE tenant_id=$1 AND status='open' AND (user_id IS NULL OR user_id=$2) AND (instance_id IS NULL OR instance_id=$3)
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
	res, err := r.s.q().ExecContext(ctx, `UPDATE accounting_gaps SET status='reconciled', resolved_at=$1, resolved_by=$2, resolution=$3, evidence_sha256=$4
		WHERE tenant_id=$5 AND id=$6 AND status='open'`, now.UTC(), resolvedBy, resolution, evidenceSHA256, string(scope.TenantID), string(id))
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
	var subID any
	if session.SubscriptionID != nil && *session.SubscriptionID != "" {
		subID = string(*session.SubscriptionID)
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO online_sessions (tenant_id, instance_id, auth_id, user_id, subscription_id, online_count, observed_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (tenant_id, instance_id, auth_id) DO UPDATE SET user_id=EXCLUDED.user_id, subscription_id=EXCLUDED.subscription_id,
			online_count=EXCLUDED.online_count, observed_at=EXCLUDED.observed_at, updated_at=EXCLUDED.updated_at
		WHERE EXCLUDED.observed_at >= online_sessions.observed_at`,
		string(scope.TenantID), string(session.InstanceID), string(authID), string(session.UserID), subID, session.OnlineCount,
		session.ObservedAt.UTC(), session.UpdatedAt.UTC())
	return store.MapError(err)
}

func (r accountingRepo) ListOnlineSessions(ctx context.Context, scope domain.TenantScope, instanceID *domain.ID) ([]domain.OnlineSession, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT tenant_id, instance_id, auth_id, user_id, subscription_id, online_count, observed_at, updated_at FROM online_sessions WHERE tenant_id=$1`
	args := []any{string(scope.TenantID)}
	if instanceID != nil {
		query += ` AND instance_id=$2`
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
		var subID sql.NullString
		if err := rows.Scan(&s.TenantID, &s.InstanceID, &s.AuthID, &s.UserID, &subID, &s.OnlineCount, &s.ObservedAt, &s.UpdatedAt); err != nil {
			return nil, store.MapError(err)
		}
		if subID.Valid && subID.String != "" {
			id := domain.ID(subID.String)
			s.SubscriptionID = &id
		}
		s.ObservedAt = s.ObservedAt.UTC()
		s.UpdatedAt = s.UpdatedAt.UTC()
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r accountingRepo) SumOnlineCount(ctx context.Context, scope domain.TenantScope, userID domain.ID, instanceID *domain.ID) (int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, err
	}
	query := `SELECT COALESCE(SUM(online_count),0)::BIGINT FROM online_sessions WHERE tenant_id=$1 AND user_id=$2`
	args := []any{string(scope.TenantID), string(userID)}
	if instanceID != nil {
		query += ` AND instance_id=$3`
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
	query := `SELECT MAX(observed_at) FROM online_sessions WHERE tenant_id=$1 AND user_id=$2`
	args := []any{string(scope.TenantID), string(userID)}
	if instanceID != nil {
		query += ` AND instance_id=$3`
		args = append(args, string(*instanceID))
	}
	var t sql.NullTime
	err := r.s.q().QueryRowContext(ctx, query, args...).Scan(&t)
	if errors.Is(err, sql.ErrNoRows) || !t.Valid {
		return nil, nil
	}
	if err != nil {
		return nil, store.MapError(err)
	}
	v := t.Time.UTC()
	return &v, nil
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
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (id) DO NOTHING`,
		overrun.ID, string(scope.TenantID), string(overrun.UserID), pgIDPtr(overrun.InstanceID), pgIDPtr(overrun.QuotaID),
		overrun.Bytes, overrun.RecordedAt.UTC(), overrun.ReceivedAt.UTC())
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
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (id) DO NOTHING`,
		conflict.ID, string(scope.TenantID), string(conflict.UserID), pgIDPtr(conflict.InstanceID), pgIDPtr(conflict.QuotaID),
		conflict.SnapshotBytes, conflict.LocalBytes, conflict.RecordedAt.UTC(), conflict.ReceivedAt.UTC())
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
		FROM offline_overruns WHERE tenant_id=$1 AND user_id=$2 ORDER BY recorded_at DESC, id DESC LIMIT $3`,
		string(scope.TenantID), string(userID), limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.OfflineOverrun
	for rows.Next() {
		var o domain.OfflineOverrun
		var instanceID, quotaID sql.NullString
		if err := rows.Scan(&o.ID, &o.TenantID, &o.UserID, &instanceID, &quotaID, &o.Bytes, &o.RecordedAt, &o.ReceivedAt); err != nil {
			return nil, store.MapError(err)
		}
		o.InstanceID = pgNullIDPtr(instanceID)
		o.QuotaID = pgNullIDPtr(quotaID)
		o.RecordedAt = o.RecordedAt.UTC()
		o.ReceivedAt = o.ReceivedAt.UTC()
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
	rows, err := r.s.q().QueryContext(ctx, `SELECT tenant_id, agent_id, highest_sequence, last_received_at, updated_at FROM agent_usage_checkpoints WHERE tenant_id=$1 ORDER BY updated_at DESC LIMIT $2`, string(scope.TenantID), limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.AccountingCheckpoint
	for rows.Next() {
		var cp domain.AccountingCheckpoint
		if err := rows.Scan(&cp.TenantID, &cp.AgentID, &cp.HighestSequence, &cp.LastReceivedAt, &cp.UpdatedAt); err != nil {
			return nil, store.MapError(err)
		}
		cp.LastReceivedAt = cp.LastReceivedAt.UTC()
		cp.UpdatedAt = cp.UpdatedAt.UTC()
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
	rows, err := r.s.q().QueryContext(ctx, `SELECT id, tenant_id, user_id, instance_id, quota_id, snapshot_bytes, local_bytes, recorded_at, received_at FROM offline_conflicts WHERE tenant_id=$1 ORDER BY recorded_at DESC, id DESC LIMIT $2`, string(scope.TenantID), limit)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.OfflineConflict
	for rows.Next() {
		var c domain.OfflineConflict
		var instanceID, quotaID sql.NullString
		if err := rows.Scan(&c.ID, &c.TenantID, &c.UserID, &instanceID, &quotaID, &c.SnapshotBytes, &c.LocalBytes, &c.RecordedAt, &c.ReceivedAt); err != nil {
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
		c.RecordedAt = c.RecordedAt.UTC()
		c.ReceivedAt = c.ReceivedAt.UTC()
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r accountingRepo) UsageDirectionTotals(ctx context.Context, scope domain.TenantScope, start, end *time.Time) (int64, int64, error) {
	if err := scope.Validate(); err != nil {
		return 0, 0, err
	}
	query := `SELECT COALESCE(SUM(tx_bytes),0)::BIGINT, COALESCE(SUM(rx_bytes),0)::BIGINT FROM traffic_usage_events WHERE tenant_id=$1`
	args := []any{string(scope.TenantID)}
	idx := 2
	if start != nil {
		query += ` AND window_start>=$` + itoa(idx)
		idx++
		args = append(args, start.UTC())
	}
	if end != nil {
		query += ` AND window_start<$` + itoa(idx)
		idx++
		args = append(args, end.UTC())
	}
	var tx, rx int64
	if err := r.s.q().QueryRowContext(ctx, query, args...).Scan(&tx, &rx); err != nil {
		return 0, 0, store.MapError(err)
	}
	dayQuery := `SELECT COALESCE(SUM(tx_bytes),0)::BIGINT, COALESCE(SUM(rx_bytes),0)::BIGINT FROM traffic_usage_buckets WHERE tenant_id=$1 AND granularity='day'`
	dayArgs := []any{string(scope.TenantID)}
	dayIdx := 2
	if start != nil {
		dayQuery += ` AND bucket_start >= $` + itoa(dayIdx)
		dayIdx++
		dayArgs = append(dayArgs, start.UTC())
	}
	if end != nil {
		dayQuery += ` AND bucket_start < $` + itoa(dayIdx)
		dayArgs = append(dayArgs, end.UTC())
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
	query := `SELECT user_id, COALESCE(SUM(tx_bytes),0)::BIGINT, COALESCE(SUM(rx_bytes),0)::BIGINT FROM traffic_usage_events WHERE tenant_id=$1`
	args := []any{string(scope.TenantID)}
	idx := 2
	if userID != nil {
		query += ` AND user_id=$` + itoa(idx)
		idx++
		args = append(args, string(*userID))
	}
	if serverID != nil {
		query += ` AND server_id=$` + itoa(idx)
		idx++
		args = append(args, string(*serverID))
	}
	if start != nil {
		query += ` AND window_start>=$` + itoa(idx)
		idx++
		args = append(args, start.UTC())
	}
	if end != nil {
		query += ` AND window_start<$` + itoa(idx)
		idx++
		args = append(args, end.UTC())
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
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()
	dayQuery := `SELECT b.user_id, COALESCE(SUM(b.tx_bytes),0)::BIGINT, COALESCE(SUM(b.rx_bytes),0)::BIGINT FROM traffic_usage_buckets b JOIN hysteria_instances i ON i.id=b.instance_id AND i.tenant_id=b.tenant_id WHERE b.tenant_id=$1 AND b.granularity='day'`
	dayArgs := []any{string(scope.TenantID)}
	dayIdx := 2
	if userID != nil {
		dayQuery += ` AND b.user_id=$` + itoa(dayIdx)
		dayIdx++
		dayArgs = append(dayArgs, string(*userID))
	}
	if serverID != nil {
		dayQuery += ` AND i.server_id=$` + itoa(dayIdx)
		dayIdx++
		dayArgs = append(dayArgs, string(*serverID))
	}
	if start != nil {
		dayQuery += ` AND b.bucket_start>=$` + itoa(dayIdx)
		dayIdx++
		dayArgs = append(dayArgs, start.UTC())
	}
	if end != nil {
		dayQuery += ` AND b.bucket_start<$` + itoa(dayIdx)
		dayIdx++
		dayArgs = append(dayArgs, end.UTC())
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
	var released sql.NullTime
	if err := row.Scan(&r.ID, &r.TenantID, &r.SubscriptionID, &r.UserID, &r.InstanceID, &r.DecisionID, &r.Source, &r.Status,
		&r.CreatedAt, &r.ExpiresAt, &r.LastSeenAt, &released, &r.ReleaseReason); err != nil {
		return r, store.MapError(err)
	}
	r.CreatedAt = r.CreatedAt.UTC()
	r.ExpiresAt = r.ExpiresAt.UTC()
	r.LastSeenAt = r.LastSeenAt.UTC()
	r.ReleasedAt = pgNullTimePtr(released)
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
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		string(reservation.ID), string(reservation.TenantID), string(reservation.SubscriptionID), string(reservation.UserID),
		string(reservation.InstanceID), reservation.DecisionID, reservation.Source, reservation.Status,
		reservation.CreatedAt.UTC(), reservation.ExpiresAt.UTC(), reservation.LastSeenAt.UTC(),
		pgTimePtr(reservation.ReleasedAt), reservation.ReleaseReason)
	return store.MapError(err)
}

func (r accountingRepo) GetConnectionReservationByDecision(ctx context.Context, scope domain.TenantScope, decisionID string) (domain.ConnectionReservation, error) {
	if err := scope.Validate(); err != nil {
		return domain.ConnectionReservation{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+connectionReservationColumns+` FROM connection_reservations WHERE tenant_id=$1 AND decision_id=$2`,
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
	query := `SELECT ` + connectionReservationColumns + ` FROM connection_reservations WHERE tenant_id=$1`
	args := []any{string(scope.TenantID)}
	idx := 2
	if filter.SubscriptionID != nil {
		query += ` AND subscription_id=$` + itoa(idx)
		idx++
		args = append(args, string(*filter.SubscriptionID))
	}
	if filter.InstanceID != nil {
		query += ` AND instance_id=$` + itoa(idx)
		idx++
		args = append(args, string(*filter.InstanceID))
	}
	if filter.UserID != nil {
		query += ` AND user_id=$` + itoa(idx)
		idx++
		args = append(args, string(*filter.UserID))
	}
	if len(filter.Statuses) > 0 {
		marks := make([]string, len(filter.Statuses))
		for i, status := range filter.Statuses {
			marks[i] = "$" + itoa(idx)
			idx++
			args = append(args, status)
		}
		query += ` AND status IN (` + strings.Join(marks, ",") + `)`
	}
	if filter.ExpiresAfter != nil {
		query += ` AND expires_at>$` + itoa(idx)
		idx++
		args = append(args, filter.ExpiresAfter.UTC())
	}
	query += ` ORDER BY created_at ASC, id ASC LIMIT $` + itoa(idx)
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
		SET status=$1, expires_at=$2, last_seen_at=$3, released_at=$4, release_reason=$5
		WHERE tenant_id=$6 AND id=$7`,
		reservation.Status, reservation.ExpiresAt.UTC(), reservation.LastSeenAt.UTC(),
		pgTimePtr(reservation.ReleasedAt), reservation.ReleaseReason, string(scope.TenantID), string(reservation.ID))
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
	err := r.s.q().QueryRowContext(ctx, `SELECT COUNT(*)::BIGINT FROM connection_reservations
		WHERE tenant_id=$1 AND subscription_id=$2 AND status='active' AND expires_at>$3`,
		string(scope.TenantID), string(subscriptionID), now.UTC()).Scan(&count)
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
		SET status=$1, released_at=$2, release_reason=$3
		WHERE tenant_id=$4 AND subscription_id=$5 AND status='active'`,
		status, now.UTC(), reason, string(scope.TenantID), string(subscriptionID))
	if err != nil {
		return 0, store.MapError(err)
	}
	return res.RowsAffected()
}

func (r accountingRepo) UsageDirectionTotalsByUserInstance(ctx context.Context, scope domain.TenantScope, userID *domain.ID, instanceID *domain.ID, start, end *time.Time) ([]domain.UsageUserDirectionTotal, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT user_id, COALESCE(SUM(tx_bytes),0)::BIGINT, COALESCE(SUM(rx_bytes),0)::BIGINT FROM traffic_usage_events WHERE tenant_id=$1`
	args := []any{string(scope.TenantID)}
	idx := 2
	if userID != nil {
		query += ` AND user_id=$` + itoa(idx)
		idx++
		args = append(args, string(*userID))
	}
	if instanceID != nil {
		query += ` AND instance_id=$` + itoa(idx)
		idx++
		args = append(args, string(*instanceID))
	}
	if start != nil {
		query += ` AND window_start>=$` + itoa(idx)
		idx++
		args = append(args, start.UTC())
	}
	if end != nil {
		query += ` AND window_start<$` + itoa(idx)
		idx++
		args = append(args, end.UTC())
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

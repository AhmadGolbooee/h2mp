package sqlite

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type notificationRepo struct{ s *Store }

func (s *Store) Notifications() store.NotificationRepository { return notificationRepo{s} }

var _ store.NotificationRepository = notificationRepo{}

func (r notificationRepo) CreateChannel(ctx context.Context, scope domain.TenantScope, channel domain.NotificationChannel) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if channel.TenantID == "" {
		channel.TenantID = scope.TenantID
	}
	if channel.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "notification channel tenant does not match scope")
	}
	if err := channel.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO notification_channels
		(id, tenant_id, name, type, config, secret_ciphertext, enabled, event_types, min_severity, last_success_at, last_failure_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(channel.ID), string(channel.TenantID), strings.TrimSpace(channel.Name), channel.Type, channel.Config,
		channel.SecretCiphertext, boolInt(channel.Enabled), channel.EventTypes, channel.MinSeverity,
		formatNullableTS(channel.LastSuccessAt), formatNullableTS(channel.LastFailureAt), formatTS(channel.CreatedAt), formatTS(channel.UpdatedAt))
	if err != nil {
		if store.IsUniqueViolation(err) {
			return domain.ConflictError("notification channel name already exists")
		}
		return store.MapError(err)
	}
	return nil
}

const notificationChannelColumns = `id, tenant_id, name, type, config, secret_ciphertext, enabled, event_types,
	min_severity, last_success_at, last_failure_at, created_at, updated_at`

func scanNotificationChannel(row interface{ Scan(...any) error }) (domain.NotificationChannel, error) {
	var c domain.NotificationChannel
	var enabled int
	var success, failure sql.NullString
	var created, updated string
	var secret []byte
	if err := row.Scan(&c.ID, &c.TenantID, &c.Name, &c.Type, &c.Config, &secret, &enabled, &c.EventTypes,
		&c.MinSeverity, &success, &failure, &created, &updated); err != nil {
		return c, store.MapError(err)
	}
	c.SecretCiphertext = secret
	c.Enabled = enabled != 0
	var err error
	if c.LastSuccessAt, err = nullTimePtr(success); err != nil {
		return c, err
	}
	if c.LastFailureAt, err = nullTimePtr(failure); err != nil {
		return c, err
	}
	if c.CreatedAt, err = parseTS(created); err != nil {
		return c, err
	}
	if c.UpdatedAt, err = parseTS(updated); err != nil {
		return c, err
	}
	return c, nil
}

func (r notificationRepo) GetChannel(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.NotificationChannel, error) {
	if err := scope.Validate(); err != nil {
		return domain.NotificationChannel{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+notificationChannelColumns+` FROM notification_channels WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanNotificationChannel(row)
}

func (r notificationRepo) GetChannelByName(ctx context.Context, scope domain.TenantScope, name string) (domain.NotificationChannel, error) {
	if err := scope.Validate(); err != nil {
		return domain.NotificationChannel{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+notificationChannelColumns+` FROM notification_channels WHERE tenant_id=? AND name=?`, string(scope.TenantID), strings.TrimSpace(name))
	return scanNotificationChannel(row)
}

func (r notificationRepo) ListChannels(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.NotificationChannel, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+notificationChannelColumns+` FROM notification_channels WHERE tenant_id=? ORDER BY name ASC LIMIT ?`,
		string(scope.TenantID), platformLimit(limit, 100, 500))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.NotificationChannel
	for rows.Next() {
		item, scanErr := scanNotificationChannel(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r notificationRepo) ListEnabledChannelsForSeverity(ctx context.Context, scope domain.TenantScope, severity string) ([]domain.NotificationChannel, error) {
	all, err := r.ListChannels(ctx, scope, 500)
	if err != nil {
		return nil, err
	}
	wantRank := domain.SeverityRank(severity)
	out := make([]domain.NotificationChannel, 0, len(all))
	for _, c := range all {
		if c.Enabled && domain.SeverityRank(c.MinSeverity) <= wantRank {
			out = append(out, c)
		}
	}
	return out, nil
}

func (r notificationRepo) UpdateChannel(ctx context.Context, scope domain.TenantScope, channel domain.NotificationChannel) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if channel.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "notification channel tenant does not match scope")
	}
	if err := channel.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE notification_channels SET name=?, type=?, config=?, secret_ciphertext=?, enabled=?,
		event_types=?, min_severity=?, last_success_at=?, last_failure_at=?, updated_at=? WHERE tenant_id=? AND id=?`,
		strings.TrimSpace(channel.Name), channel.Type, channel.Config, channel.SecretCiphertext, boolInt(channel.Enabled),
		channel.EventTypes, channel.MinSeverity, formatNullableTS(channel.LastSuccessAt), formatNullableTS(channel.LastFailureAt),
		formatTS(channel.UpdatedAt), string(scope.TenantID), string(channel.ID))
	if err != nil {
		if store.IsUniqueViolation(err) {
			return domain.ConflictError("notification channel name already exists")
		}
		return store.MapError(err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.NotFoundError("notification channel not found")
	}
	return nil
}

func (r notificationRepo) DeleteChannel(ctx context.Context, scope domain.TenantScope, id domain.ID) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `DELETE FROM notification_channels WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	if err != nil {
		return store.MapError(err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.NotFoundError("notification channel not found")
	}
	return nil
}

const notificationDeliveryColumns = `id, tenant_id, channel_id, alert_id, dedupe_key, status, attempts,
	next_attempt_at, last_error, payload, response_status, created_at, updated_at, delivered_at`

func scanNotificationDelivery(row interface{ Scan(...any) error }) (domain.NotificationDelivery, error) {
	var d domain.NotificationDelivery
	var alertID sql.NullString
	var response sql.NullInt64
	var nextAttempt, created, updated string
	var delivered sql.NullString
	if err := row.Scan(&d.ID, &d.TenantID, &d.ChannelID, &alertID, &d.DedupeKey, &d.Status, &d.Attempts,
		&nextAttempt, &d.LastError, &d.Payload, &response, &created, &updated, &delivered); err != nil {
		return d, store.MapError(err)
	}
	if alertID.Valid && alertID.String != "" {
		id := domain.ID(alertID.String)
		d.AlertID = &id
	}
	if response.Valid {
		v := int(response.Int64)
		d.ResponseStatus = &v
	}
	var err error
	if d.NextAttemptAt, err = parseTS(nextAttempt); err != nil {
		return d, err
	}
	if d.CreatedAt, err = parseTS(created); err != nil {
		return d, err
	}
	if d.UpdatedAt, err = parseTS(updated); err != nil {
		return d, err
	}
	if d.DeliveredAt, err = nullTimePtr(delivered); err != nil {
		return d, err
	}
	return d, nil
}

func (r notificationRepo) CreateDelivery(ctx context.Context, scope domain.TenantScope, delivery domain.NotificationDelivery) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if delivery.TenantID == "" {
		delivery.TenantID = scope.TenantID
	}
	if delivery.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "notification delivery tenant does not match scope")
	}
	if err := delivery.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, `INSERT INTO notification_deliveries
		(id, tenant_id, channel_id, alert_id, dedupe_key, status, attempts, next_attempt_at, last_error, payload, response_status, created_at, updated_at, delivered_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(delivery.ID), string(delivery.TenantID), string(delivery.ChannelID), nullableIDPtr(delivery.AlertID),
		delivery.DedupeKey, delivery.Status, delivery.Attempts, formatTS(delivery.NextAttemptAt), delivery.LastError,
		delivery.Payload, nullableIntPtr(delivery.ResponseStatus), formatTS(delivery.CreatedAt), formatTS(delivery.UpdatedAt), formatNullableTS(delivery.DeliveredAt))
	if err != nil {
		if store.IsUniqueViolation(err) {
			return domain.ConflictError("notification delivery already exists")
		}
		return store.MapError(err)
	}
	return nil
}

func (r notificationRepo) GetDelivery(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.NotificationDelivery, error) {
	if err := scope.Validate(); err != nil {
		return domain.NotificationDelivery{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+notificationDeliveryColumns+` FROM notification_deliveries WHERE tenant_id=? AND id=?`, string(scope.TenantID), string(id))
	return scanNotificationDelivery(row)
}

func (r notificationRepo) GetDeliveryByDedupe(ctx context.Context, scope domain.TenantScope, channelID domain.ID, dedupeKey string) (domain.NotificationDelivery, error) {
	if err := scope.Validate(); err != nil {
		return domain.NotificationDelivery{}, err
	}
	row := r.s.q().QueryRowContext(ctx, `SELECT `+notificationDeliveryColumns+` FROM notification_deliveries WHERE tenant_id=? AND channel_id=? AND dedupe_key=?`,
		string(scope.TenantID), string(channelID), dedupeKey)
	return scanNotificationDelivery(row)
}

func (r notificationRepo) ListDeliveries(ctx context.Context, scope domain.TenantScope, channelID *domain.ID, limit int) ([]domain.NotificationDelivery, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	query := `SELECT ` + notificationDeliveryColumns + ` FROM notification_deliveries WHERE tenant_id=?`
	args := []any{string(scope.TenantID)}
	if channelID != nil {
		query += ` AND channel_id=?`
		args = append(args, string(*channelID))
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, platformLimit(limit, 100, 500))
	rows, err := r.s.q().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.NotificationDelivery
	for rows.Next() {
		item, scanErr := scanNotificationDelivery(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r notificationRepo) ListDueDeliveries(ctx context.Context, now time.Time, limit int) ([]domain.NotificationDelivery, error) {
	rows, err := r.s.q().QueryContext(ctx, `SELECT `+notificationDeliveryColumns+` FROM notification_deliveries
		WHERE status IN ('pending', 'failed') AND next_attempt_at<=? ORDER BY next_attempt_at ASC, id ASC LIMIT ?`,
		formatTS(now), platformLimit(limit, 50, 200))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.NotificationDelivery
	for rows.Next() {
		item, scanErr := scanNotificationDelivery(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r notificationRepo) UpdateDelivery(ctx context.Context, scope domain.TenantScope, delivery domain.NotificationDelivery) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if delivery.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "notification delivery tenant does not match scope")
	}
	if err := delivery.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, `UPDATE notification_deliveries SET status=?, attempts=?, next_attempt_at=?, last_error=?,
		payload=?, response_status=?, updated_at=?, delivered_at=? WHERE tenant_id=? AND id=?`,
		delivery.Status, delivery.Attempts, formatTS(delivery.NextAttemptAt), delivery.LastError, delivery.Payload,
		nullableIntPtr(delivery.ResponseStatus), formatTS(delivery.UpdatedAt), formatNullableTS(delivery.DeliveredAt),
		string(scope.TenantID), string(delivery.ID))
	if err != nil {
		return store.MapError(err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.NotFoundError("notification delivery not found")
	}
	return nil
}

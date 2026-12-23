package postgres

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
	_, err := r.s.q().ExecContext(ctx, pgRebind(`INSERT INTO notification_channels
		(id, tenant_id, name, type, config, secret_ciphertext, enabled, event_types, min_severity, last_success_at, last_failure_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?::jsonb, ?, ?, ?::jsonb, ?, ?, ?, ?, ?)`),
		string(channel.ID), string(channel.TenantID), strings.TrimSpace(channel.Name), channel.Type, channel.Config,
		channel.SecretCiphertext, channel.Enabled, channel.EventTypes, channel.MinSeverity,
		pgTimePtr(channel.LastSuccessAt), pgTimePtr(channel.LastFailureAt), channel.CreatedAt.UTC(), channel.UpdatedAt.UTC())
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
	var success, failure sql.NullTime
	if err := row.Scan(&c.ID, &c.TenantID, &c.Name, &c.Type, &c.Config, &c.SecretCiphertext, &c.Enabled, &c.EventTypes,
		&c.MinSeverity, &success, &failure, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return c, store.MapError(err)
	}
	c.LastSuccessAt = pgNullTimePtr(success)
	c.LastFailureAt = pgNullTimePtr(failure)
	c.CreatedAt = c.CreatedAt.UTC()
	c.UpdatedAt = c.UpdatedAt.UTC()
	return c, nil
}

func (r notificationRepo) GetChannel(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.NotificationChannel, error) {
	if err := scope.Validate(); err != nil {
		return domain.NotificationChannel{}, err
	}
	row := r.s.q().QueryRowContext(ctx, pgRebind(`SELECT `+notificationChannelColumns+` FROM notification_channels WHERE tenant_id=? AND id=?`), string(scope.TenantID), string(id))
	return scanNotificationChannel(row)
}

func (r notificationRepo) GetChannelByName(ctx context.Context, scope domain.TenantScope, name string) (domain.NotificationChannel, error) {
	if err := scope.Validate(); err != nil {
		return domain.NotificationChannel{}, err
	}
	row := r.s.q().QueryRowContext(ctx, pgRebind(`SELECT `+notificationChannelColumns+` FROM notification_channels WHERE tenant_id=? AND name=?`), string(scope.TenantID), strings.TrimSpace(name))
	return scanNotificationChannel(row)
}

func (r notificationRepo) ListChannels(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.NotificationChannel, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, pgRebind(`SELECT `+notificationChannelColumns+` FROM notification_channels WHERE tenant_id=? ORDER BY name ASC LIMIT ?`),
		string(scope.TenantID), pgLimit(limit, 100, 500))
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
	res, err := r.s.q().ExecContext(ctx, pgRebind(`UPDATE notification_channels SET name=?, type=?, config=?::jsonb, secret_ciphertext=?, enabled=?,
		event_types=?::jsonb, min_severity=?, last_success_at=?, last_failure_at=?, updated_at=? WHERE tenant_id=? AND id=?`),
		strings.TrimSpace(channel.Name), channel.Type, channel.Config, channel.SecretCiphertext, channel.Enabled,
		channel.EventTypes, channel.MinSeverity, pgTimePtr(channel.LastSuccessAt), pgTimePtr(channel.LastFailureAt),
		channel.UpdatedAt.UTC(), string(scope.TenantID), string(channel.ID))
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
	res, err := r.s.q().ExecContext(ctx, pgRebind(`DELETE FROM notification_channels WHERE tenant_id=? AND id=?`), string(scope.TenantID), string(id))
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
	var delivered sql.NullTime
	if err := row.Scan(&d.ID, &d.TenantID, &d.ChannelID, &alertID, &d.DedupeKey, &d.Status, &d.Attempts,
		&d.NextAttemptAt, &d.LastError, &d.Payload, &response, &d.CreatedAt, &d.UpdatedAt, &delivered); err != nil {
		return d, store.MapError(err)
	}
	d.AlertID = pgNullIDPtr(alertID)
	if response.Valid {
		v := int(response.Int64)
		d.ResponseStatus = &v
	}
	d.NextAttemptAt = d.NextAttemptAt.UTC()
	d.CreatedAt = d.CreatedAt.UTC()
	d.UpdatedAt = d.UpdatedAt.UTC()
	d.DeliveredAt = pgNullTimePtr(delivered)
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
	_, err := r.s.q().ExecContext(ctx, pgRebind(`INSERT INTO notification_deliveries
		(id, tenant_id, channel_id, alert_id, dedupe_key, status, attempts, next_attempt_at, last_error, payload, response_status, created_at, updated_at, delivered_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?, ?, ?)`),
		string(delivery.ID), string(delivery.TenantID), string(delivery.ChannelID), pgIDPtr(delivery.AlertID),
		delivery.DedupeKey, delivery.Status, delivery.Attempts, delivery.NextAttemptAt.UTC(), delivery.LastError,
		delivery.Payload, pgIntPtr(delivery.ResponseStatus), delivery.CreatedAt.UTC(), delivery.UpdatedAt.UTC(), pgTimePtr(delivery.DeliveredAt))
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
	row := r.s.q().QueryRowContext(ctx, pgRebind(`SELECT `+notificationDeliveryColumns+` FROM notification_deliveries WHERE tenant_id=? AND id=?`), string(scope.TenantID), string(id))
	return scanNotificationDelivery(row)
}

func (r notificationRepo) GetDeliveryByDedupe(ctx context.Context, scope domain.TenantScope, channelID domain.ID, dedupeKey string) (domain.NotificationDelivery, error) {
	if err := scope.Validate(); err != nil {
		return domain.NotificationDelivery{}, err
	}
	row := r.s.q().QueryRowContext(ctx, pgRebind(`SELECT `+notificationDeliveryColumns+` FROM notification_deliveries WHERE tenant_id=? AND channel_id=? AND dedupe_key=?`),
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
	args = append(args, pgLimit(limit, 100, 500))
	rows, err := r.s.q().QueryContext(ctx, pgRebind(query), args...)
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
	rows, err := r.s.q().QueryContext(ctx, pgRebind(`SELECT `+notificationDeliveryColumns+` FROM notification_deliveries
		WHERE status IN ('pending', 'failed') AND next_attempt_at<=? ORDER BY next_attempt_at ASC, id ASC LIMIT ?`),
		now.UTC(), pgLimit(limit, 50, 200))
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
	res, err := r.s.q().ExecContext(ctx, pgRebind(`UPDATE notification_deliveries SET status=?, attempts=?, next_attempt_at=?, last_error=?,
		payload=?::jsonb, response_status=?, updated_at=?, delivered_at=? WHERE tenant_id=? AND id=?`),
		delivery.Status, delivery.Attempts, delivery.NextAttemptAt.UTC(), delivery.LastError, delivery.Payload,
		pgIntPtr(delivery.ResponseStatus), delivery.UpdatedAt.UTC(), pgTimePtr(delivery.DeliveredAt),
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

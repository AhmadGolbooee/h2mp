package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/notify"
	"h2mp.local/h2mp/internal/store"
)

const (
	notificationChannelSecretField = "notification_channel_secret"
	notificationMaxAttempts        = 5
)

// NotificationChannelInput creates or updates an external alert channel.
type NotificationChannelInput struct {
	Name        string
	Type        string
	Config      json.RawMessage
	Secret      string
	Enabled     *bool
	EventTypes  json.RawMessage
	MinSeverity string
}

type webhookConfig struct {
	URL string `json:"url"`
}

func parseWebhookConfig(raw string) (webhookConfig, error) {
	var cfg webhookConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return cfg, domain.ValidationError("config", "must be a JSON object with a url")
	}
	if strings.TrimSpace(cfg.URL) == "" {
		return cfg, domain.ValidationError("config", "webhook url is required")
	}
	return cfg, nil
}

func (s *Service) validateWebhookChannelConfig(raw string) error {
	cfg, err := parseWebhookConfig(raw)
	if err != nil {
		return err
	}
	if err := notify.ValidateWebhookURL(cfg.URL, s.cfg.NotificationAllowLocal); err != nil {
		return domain.ValidationError("config", "%v", err)
	}
	return nil
}

func (s *Service) CreateNotificationChannel(ctx context.Context, principal *Principal, input NotificationChannelInput) (domain.NotificationChannel, error) {
	var out domain.NotificationChannel
	if err := s.Authorize(ctx, principal, "alert:write"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	id, err := s.nextID()
	if err != nil {
		return out, err
	}
	now := s.now()
	channelType := strings.ToLower(strings.TrimSpace(input.Type))
	if channelType == "" {
		channelType = "webhook"
	}
	if channelType != "webhook" {
		return out, domain.ValidationError("type", "only webhook channels are enabled in this release")
	}
	configRaw := "{}"
	if len(input.Config) > 0 {
		configRaw = string(input.Config)
	}
	if err := s.validateWebhookChannelConfig(configRaw); err != nil {
		return out, err
	}
	eventTypes := "[]"
	if len(input.EventTypes) > 0 {
		var list []string
		if err := json.Unmarshal(input.EventTypes, &list); err != nil {
			return out, domain.ValidationError("event_types", "must be a JSON array of strings")
		}
		eventTypes = string(input.EventTypes)
	}
	severity := strings.ToLower(strings.TrimSpace(input.MinSeverity))
	if severity == "" {
		severity = "warning"
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	channel := domain.NotificationChannel{
		ID: id, TenantID: principal.TenantID, Name: strings.TrimSpace(input.Name), Type: channelType,
		Config: configRaw, Enabled: enabled, EventTypes: eventTypes, MinSeverity: severity,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := channel.Validate(); err != nil {
		return out, err
	}
	if strings.TrimSpace(input.Secret) != "" {
		blob, err := s.EncryptSecret([]byte(input.Secret), SecretAAD(principal.TenantID, id, notificationChannelSecretField))
		if err != nil {
			return out, err
		}
		channel.SecretCiphertext = blob
	}
	if err := s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Notifications().CreateChannel(ctx, scope, channel); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "notification_channel.created", ResourceType: "notification_channel", ResourceID: stringPtr(string(channel.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"name": channel.Name, "type": channel.Type, "enabled": channel.Enabled, "min_severity": channel.MinSeverity}),
		})
		return err
	}); err != nil {
		return out, err
	}
	out = channel
	return out, nil
}

func (s *Service) ListNotificationChannels(ctx context.Context, principal *Principal, limit int) ([]domain.NotificationChannel, error) {
	if err := s.Authorize(ctx, principal, "monitoring:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	items, err := s.store.Notifications().ListChannels(ctx, scope, limit)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []domain.NotificationChannel{}
	}
	return items, nil
}

func (s *Service) GetNotificationChannel(ctx context.Context, principal *Principal, id domain.ID) (domain.NotificationChannel, error) {
	if err := s.Authorize(ctx, principal, "monitoring:read"); err != nil {
		return domain.NotificationChannel{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.NotificationChannel{}, err
	}
	return s.store.Notifications().GetChannel(ctx, scope, id)
}

func (s *Service) UpdateNotificationChannel(ctx context.Context, principal *Principal, id domain.ID, input NotificationChannelInput) (domain.NotificationChannel, error) {
	var out domain.NotificationChannel
	if err := s.Authorize(ctx, principal, "alert:write"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		channel, err := tx.Notifications().GetChannel(ctx, scope, id)
		if err != nil {
			return err
		}
		if strings.TrimSpace(input.Name) != "" {
			channel.Name = strings.TrimSpace(input.Name)
		}
		if len(input.Config) > 0 {
			channel.Config = string(input.Config)
		}
		if err := s.validateWebhookChannelConfig(channel.Config); err != nil {
			return err
		}
		if len(input.EventTypes) > 0 {
			var list []string
			if err := json.Unmarshal(input.EventTypes, &list); err != nil {
				return domain.ValidationError("event_types", "must be a JSON array of strings")
			}
			channel.EventTypes = string(input.EventTypes)
		}
		if strings.TrimSpace(input.MinSeverity) != "" {
			channel.MinSeverity = strings.ToLower(strings.TrimSpace(input.MinSeverity))
		}
		if input.Enabled != nil {
			channel.Enabled = *input.Enabled
		}
		if strings.TrimSpace(input.Secret) != "" {
			blob, err := s.EncryptSecret([]byte(input.Secret), SecretAAD(channel.TenantID, channel.ID, notificationChannelSecretField))
			if err != nil {
				return err
			}
			channel.SecretCiphertext = blob
		}
		channel.UpdatedAt = s.now()
		if err := channel.Validate(); err != nil {
			return err
		}
		if err := tx.Notifications().UpdateChannel(ctx, scope, channel); err != nil {
			return err
		}
		out = channel
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "notification_channel.updated", ResourceType: "notification_channel", ResourceID: stringPtr(string(channel.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"name": channel.Name, "enabled": channel.Enabled, "min_severity": channel.MinSeverity}),
		})
		return err
	})
	return out, err
}

func (s *Service) DeleteNotificationChannel(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "alert:write"); err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	return s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Notifications().DeleteChannel(ctx, scope, id); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "notification_channel.deleted", ResourceType: "notification_channel", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
}

func (s *Service) ListNotificationDeliveries(ctx context.Context, principal *Principal, channelID *domain.ID, limit int) ([]domain.NotificationDelivery, error) {
	if err := s.Authorize(ctx, principal, "monitoring:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	items, err := s.store.Notifications().ListDeliveries(ctx, scope, channelID, limit)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []domain.NotificationDelivery{}
	}
	return items, nil
}

func (s *Service) TestNotificationChannel(ctx context.Context, principal *Principal, id domain.ID) (domain.NotificationDelivery, error) {
	var out domain.NotificationDelivery
	if err := s.Authorize(ctx, principal, "alert:write"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	if _, err := s.store.Notifications().GetChannel(ctx, scope, id); err != nil {
		return out, err
	}
	deliveryID, err := s.nextID()
	if err != nil {
		return out, err
	}
	now := s.now()
	payload := `{"test":true,"message":"H2MP notification test"}`
	delivery := domain.NotificationDelivery{
		ID: deliveryID, TenantID: principal.TenantID, ChannelID: id,
		DedupeKey: "test:" + string(deliveryID), Status: "pending", Attempts: 0,
		NextAttemptAt: now, Payload: payload, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.store.Notifications().CreateDelivery(ctx, scope, delivery); err != nil {
		return out, err
	}
	out, _ = s.processNotificationDelivery(ctx, scope, delivery)
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "notification_channel.test", ResourceType: "notification_channel", ResourceID: stringPtr(string(id)),
		Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"delivery_id": string(out.ID), "status": out.Status}),
	})
	return out, nil
}

func (s *Service) enqueueAlertNotifications(ctx context.Context, scope domain.TenantScope, alert domain.Alert) {
	channels, err := s.store.Notifications().ListEnabledChannelsForSeverity(ctx, scope, alert.Severity)
	if err != nil {
		return
	}
	payloadRaw, err := notificationAlertPayload(alert)
	if err != nil {
		return
	}
	for _, channel := range channels {
		dedupe := "alert:" + string(alert.ID)
		if _, err := s.store.Notifications().GetDeliveryByDedupe(ctx, scope, channel.ID, dedupe); err == nil {
			continue
		}
		id, err := s.nextID()
		if err != nil {
			continue
		}
		now := s.now()
		alertID := alert.ID
		delivery := domain.NotificationDelivery{
			ID: id, TenantID: scope.TenantID, ChannelID: channel.ID, AlertID: &alertID,
			DedupeKey: dedupe, Status: "pending", Attempts: 0, NextAttemptAt: now,
			Payload: payloadRaw, CreatedAt: now, UpdatedAt: now,
		}
		if err := s.store.Notifications().CreateDelivery(ctx, scope, delivery); err != nil {
			continue
		}
		_, _ = s.processNotificationDelivery(ctx, scope, delivery)
	}
}

func notificationAlertPayload(alert domain.Alert) (string, error) {
	var details any = map[string]any{}
	if strings.TrimSpace(alert.Details) != "" {
		_ = json.Unmarshal([]byte(alert.Details), &details)
	}
	payload := map[string]any{
		"alert_id": alert.ID, "tenant_id": alert.TenantID, "rule_id": alert.RuleID,
		"severity": alert.Severity, "status": alert.Status, "summary": alert.Summary,
		"fingerprint": alert.Fingerprint, "starts_at": alert.StartsAt.UTC().Format(time.RFC3339),
		"details": details,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func (s *Service) processNotificationDelivery(ctx context.Context, scope domain.TenantScope, delivery domain.NotificationDelivery) (domain.NotificationDelivery, error) {
	channel, err := s.store.Notifications().GetChannel(ctx, scope, delivery.ChannelID)
	if err != nil {
		return delivery, err
	}
	if !channel.Enabled {
		return delivery, domain.ConflictError("notification channel is disabled")
	}
	cfg, err := parseWebhookConfig(channel.Config)
	if err != nil {
		return delivery, err
	}
	var secret []byte
	if len(channel.SecretCiphertext) > 0 {
		secret, err = s.DecryptSecret(channel.SecretCiphertext, SecretAAD(channel.TenantID, channel.ID, notificationChannelSecretField))
		if err != nil {
			return delivery, errors.New("notification channel secret unavailable")
		}
	}
	now := s.now()
	status, deliverErr := notify.DeliverWebhook(ctx, cfg.URL, []byte(delivery.Payload), secret, s.cfg.NotificationAllowLocal, 5*time.Second)
	delivery.Attempts++
	delivery.UpdatedAt = now
	delivery.ResponseStatus = nil
	if status != 0 {
		s := status
		delivery.ResponseStatus = &s
	}
	if deliverErr == nil {
		delivery.Status = "delivered"
		delivery.LastError = ""
		delivery.DeliveredAt = &now
		channel.LastSuccessAt = &now
	} else {
		delivery.LastError = deliverErr.Error()
		if delivery.Attempts >= notificationMaxAttempts {
			delivery.Status = "dead_letter"
		} else {
			delivery.Status = "failed"
			backoff := time.Duration(30*(1<<(delivery.Attempts-1))) * time.Second
			if backoff > time.Hour {
				backoff = time.Hour
			}
			delivery.NextAttemptAt = now.Add(backoff)
		}
		channel.LastFailureAt = &now
	}
	channel.UpdatedAt = now
	if err := s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Notifications().UpdateDelivery(ctx, scope, delivery); err != nil {
			return err
		}
		return tx.Notifications().UpdateChannel(ctx, scope, channel)
	}); err != nil {
		return delivery, err
	}
	if deliverErr != nil {
		return delivery, deliverErr
	}
	return delivery, nil
}

// ProcessDueNotificationDeliveries retries pending/failed deliveries whose
// backoff has elapsed. It is bounded per call.
func (s *Service) ProcessDueNotificationDeliveries(ctx context.Context, limit int) (int, error) {
	now := s.now()
	items, err := s.store.Notifications().ListDueDeliveries(ctx, now, limit)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, item := range items {
		scope, err := domain.NewTenantScope(item.TenantID)
		if err != nil {
			continue
		}
		_, _ = s.processNotificationDelivery(ctx, scope, item)
		processed++
	}
	return processed, nil
}

var _ = fmt.Sprintf

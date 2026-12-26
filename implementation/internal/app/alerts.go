package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type AlertRuleInput struct {
	Name                   string
	Category               string
	Metric                 string
	Comparator             string
	Threshold              float64
	WindowSeconds          int
	EvaluationIntervalSecs int
	CooldownSeconds        int
	Severity               string
	Enabled                *bool
	Params                 json.RawMessage
	ExpectedVersion        *domain.Version
}

func (s *Service) CreateAlertRule(ctx context.Context, principal *Principal, input AlertRuleInput) (domain.AlertRule, error) {
	if err := s.Authorize(ctx, principal, "alert:write"); err != nil {
		return domain.AlertRule{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.AlertRule{}, err
	}
	id, err := s.nextID()
	if err != nil {
		return domain.AlertRule{}, err
	}
	now := s.now()
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	if input.WindowSeconds == 0 {
		input.WindowSeconds = 300
	}
	if input.EvaluationIntervalSecs == 0 {
		input.EvaluationIntervalSecs = 60
	}
	if input.CooldownSeconds == 0 {
		input.CooldownSeconds = 300
	}
	params := "{}"
	if len(input.Params) > 0 && json.Valid(input.Params) {
		params = string(input.Params)
	}
	if input.Category == "" {
		input.Category = domain.AlertCategoryResource
	}
	if input.Comparator == "" {
		input.Comparator = "gt"
	}
	if input.Severity == "" {
		input.Severity = "warning"
	}
	rule := domain.AlertRule{
		ID: id, TenantID: principal.TenantID, Name: strings.TrimSpace(input.Name), Category: input.Category, Metric: strings.TrimSpace(input.Metric),
		Comparator: input.Comparator, Threshold: input.Threshold, WindowSeconds: input.WindowSeconds,
		EvaluationIntervalSecs: input.EvaluationIntervalSecs, CooldownSeconds: input.CooldownSeconds,
		Severity: input.Severity, Enabled: enabled, Params: params, CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	if rule.Category == domain.AlertCategoryResource && rule.Metric == "" {
		return domain.AlertRule{}, domain.ValidationError("metric", "resource alert rule requires a metric name")
	}
	if err := rule.Validate(); err != nil {
		return domain.AlertRule{}, err
	}
	if err := s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Alerts().CreateAlertRule(ctx, scope, rule); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "alert_rule.created", ResourceType: "alert_rule", ResourceID: stringPtr(string(rule.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"name": rule.Name, "category": rule.Category, "severity": rule.Severity}),
		})
		return err
	}); err != nil {
		return domain.AlertRule{}, err
	}
	return rule, nil
}

func (s *Service) ListAlertRules(ctx context.Context, principal *Principal, limit int) ([]domain.AlertRule, error) {
	if err := s.Authorize(ctx, principal, "monitoring:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	items, err := s.store.Alerts().ListAlertRules(ctx, scope, limit)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []domain.AlertRule{}
	}
	return items, nil
}

func (s *Service) GetAlertRule(ctx context.Context, principal *Principal, id domain.ID) (domain.AlertRule, error) {
	if err := s.Authorize(ctx, principal, "monitoring:read"); err != nil {
		return domain.AlertRule{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.AlertRule{}, err
	}
	return s.store.Alerts().GetAlertRule(ctx, scope, id)
}

func (s *Service) UpdateAlertRule(ctx context.Context, principal *Principal, id domain.ID, input AlertRuleInput) (domain.AlertRule, error) {
	if err := s.Authorize(ctx, principal, "alert:write"); err != nil {
		return domain.AlertRule{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.AlertRule{}, err
	}
	var out domain.AlertRule
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		rule, err := tx.Alerts().GetAlertRule(ctx, scope, id)
		if err != nil {
			return err
		}
		if input.ExpectedVersion != nil && rule.Version != *input.ExpectedVersion {
			return domain.NewError(domain.ProblemPreconditionFailed, "alert rule version conflict")
		}
		if input.Name != "" {
			rule.Name = strings.TrimSpace(input.Name)
		}
		if input.Category != "" {
			rule.Category = input.Category
		}
		if input.Metric != "" {
			rule.Metric = strings.TrimSpace(input.Metric)
		}
		if input.Comparator != "" {
			rule.Comparator = input.Comparator
		}
		rule.Threshold = input.Threshold
		if input.WindowSeconds > 0 {
			rule.WindowSeconds = input.WindowSeconds
		}
		if input.EvaluationIntervalSecs > 0 {
			rule.EvaluationIntervalSecs = input.EvaluationIntervalSecs
		}
		if input.CooldownSeconds >= 0 {
			rule.CooldownSeconds = input.CooldownSeconds
		}
		if input.Severity != "" {
			rule.Severity = input.Severity
		}
		if input.Enabled != nil {
			rule.Enabled = *input.Enabled
		}
		if len(input.Params) > 0 && json.Valid(input.Params) {
			rule.Params = string(input.Params)
		}
		rule.UpdatedAt = s.now()
		if err := rule.Validate(); err != nil {
			return err
		}
		if err := tx.Alerts().UpdateAlertRule(ctx, scope, rule); err != nil {
			return err
		}
		rule.Version++
		out = rule
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "alert_rule.updated", ResourceType: "alert_rule", ResourceID: stringPtr(string(rule.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"name": rule.Name, "enabled": rule.Enabled, "version": rule.Version}),
		})
		return err
	})
	return out, err
}

func (s *Service) DeleteAlertRule(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "alert:write"); err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	return s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Alerts().DeleteAlertRule(ctx, scope, id); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "alert_rule.deleted", ResourceType: "alert_rule", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
}

type AlertListInput struct {
	Status           string
	Severity         string
	Category         string
	IncludeDismissed bool
	Limit            int
	Cursor           string
}

type AlertListPage struct {
	Items      []domain.AlertWithState `json:"items"`
	NextCursor string                  `json:"next_cursor,omitempty"`
	Unread     int                     `json:"unread"`
}

func (s *Service) ListAlerts(ctx context.Context, principal *Principal, input AlertListInput) (AlertListPage, error) {
	var page AlertListPage
	if err := s.Authorize(ctx, principal, "monitoring:read"); err != nil {
		return page, err
	}
	adminID, err := adminIDFromPrincipal(principal)
	if err != nil {
		return page, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return page, err
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		return page, domain.ValidationError("limit", "must be between 1 and 200")
	}
	filter := store.AlertFilter{Limit: limit + 1, IncludeDismissed: input.IncludeDismissed}
	if raw := strings.TrimSpace(input.Status); raw != "" {
		st := strings.ToLower(raw)
		if !domain.ValidAlertStatus(st) {
			return page, domain.ValidationError("status", "invalid alert status")
		}
		filter.Status = &st
	}
	if raw := strings.TrimSpace(input.Severity); raw != "" {
		sev := strings.ToLower(raw)
		if !domain.ValidAlertSeverity(sev) {
			return page, domain.ValidationError("severity", "invalid alert severity")
		}
		filter.Severity = &sev
	}
	if raw := strings.TrimSpace(input.Category); raw != "" {
		if !domain.ValidAlertCategory(raw) {
			return page, domain.ValidationError("category", "invalid alert category")
		}
		filter.Category = &raw
	}
	if raw := strings.TrimSpace(input.Cursor); raw != "" {
		payload, err := s.Cursor().Decode(raw)
		if err != nil {
			return page, domain.NewError(domain.ProblemInvalidCursor, "invalid cursor")
		}
		if payload.Endpoint != "alerts" || payload.PrincipalID != principalKey(principal) || payload.TenantID != string(scope.TenantID) {
			return page, domain.NewError(domain.ProblemInvalidCursor, "invalid cursor")
		}
		ts, err1 := domain.ParseTimestamp(payload.LastTS)
		id, err2 := domain.ParseID(payload.LastID)
		if err1 != nil || err2 != nil {
			return page, domain.NewError(domain.ProblemInvalidCursor, "invalid cursor")
		}
		filter.BeforeTS = &ts
		filter.BeforeID = &id
	}
	items, err := s.store.Alerts().ListAlertsForAdmin(ctx, scope, adminID, filter)
	if err != nil {
		return page, err
	}
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		page.NextCursor, err = s.Cursor().Encode(CursorPayload{
			Endpoint: "alerts", PrincipalID: principalKey(principal), TenantID: string(scope.TenantID),
			LastTS: domain.FormatTimestamp(last.StartsAt), LastID: string(last.ID),
		})
		if err != nil {
			return page, err
		}
	}
	page.Items = items
	if page.Items == nil {
		page.Items = []domain.AlertWithState{}
	}
	unread, err := s.store.Alerts().CountUnreadAlerts(ctx, scope, adminID)
	if err != nil {
		return page, err
	}
	page.Unread = unread
	return page, nil
}

func (s *Service) GetAlert(ctx context.Context, principal *Principal, id domain.ID) (domain.Alert, error) {
	if err := s.Authorize(ctx, principal, "monitoring:read"); err != nil {
		return domain.Alert{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.Alert{}, err
	}
	return s.store.Alerts().GetAlert(ctx, scope, id)
}

func (s *Service) AlertUnreadCount(ctx context.Context, principal *Principal) (int, error) {
	if err := s.Authorize(ctx, principal, "monitoring:read"); err != nil {
		return 0, err
	}
	adminID, err := adminIDFromPrincipal(principal)
	if err != nil {
		return 0, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return 0, err
	}
	return s.store.Alerts().CountUnreadAlerts(ctx, scope, adminID)
}

func (s *Service) markAlertRead(ctx context.Context, principal *Principal, id domain.ID, dismissed bool) error {
	if err := s.Authorize(ctx, principal, "monitoring:read"); err != nil {
		return err
	}
	adminID, err := adminIDFromPrincipal(principal)
	if err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	if _, err := s.store.Alerts().GetAlert(ctx, scope, id); err != nil {
		return err
	}
	now := s.now()
	state := domain.AlertUserState{TenantID: principal.TenantID, AlertID: id, AdministratorID: adminID, ReadAt: &now}
	if dismissed {
		state.DismissedAt = &now
	}
	if err := s.store.Alerts().UpsertAlertUserState(ctx, scope, state); err != nil {
		return err
	}
	action := "alert.read"
	if dismissed {
		action = "alert.dismissed"
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: action, ResourceType: "alert", ResourceID: stringPtr(string(id)), Outcome: domain.AuditSuccess, Metadata: `{}`,
	})
	return nil
}

func (s *Service) MarkAlertRead(ctx context.Context, principal *Principal, id domain.ID) error {
	return s.markAlertRead(ctx, principal, id, false)
}

func (s *Service) DismissAlert(ctx context.Context, principal *Principal, id domain.ID) error {
	return s.markAlertRead(ctx, principal, id, true)
}

func (s *Service) AcknowledgeAlert(ctx context.Context, principal *Principal, id domain.ID) (domain.Alert, error) {
	if err := s.Authorize(ctx, principal, "alert:write"); err != nil {
		return domain.Alert{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.Alert{}, err
	}
	var out domain.Alert
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		alert, err := tx.Alerts().GetAlert(ctx, scope, id)
		if err != nil {
			return err
		}
		if alert.Status == "resolved" {
			return domain.ConflictError("resolved alert cannot be acknowledged")
		}
		now := s.now()
		actor := ""
		if principal.ActorID() != nil {
			actor = *principal.ActorID()
		}
		alert.Status = "acknowledged"
		alert.AcknowledgedBy = &actor
		alert.AcknowledgedAt = &now
		alert.LastEvaluatedAt = now
		if err := tx.Alerts().UpdateAlert(ctx, scope, alert); err != nil {
			return err
		}
		out = alert
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "alert.acknowledged", ResourceType: "alert", ResourceID: stringPtr(string(alert.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"severity": alert.Severity, "rule_id": alert.RuleID}),
		})
		return err
	})
	return out, err
}

func (s *Service) SilenceAlert(ctx context.Context, principal *Principal, id domain.ID, until time.Time) (domain.Alert, error) {
	if err := s.Authorize(ctx, principal, "alert:write"); err != nil {
		return domain.Alert{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.Alert{}, err
	}
	now := s.now()
	until = until.UTC()
	if !until.After(now) {
		return domain.Alert{}, domain.ValidationError("until", "must be in the future")
	}
	if until.Sub(now) > 30*24*time.Hour {
		return domain.Alert{}, domain.ValidationError("until", "silence may not exceed 30 days")
	}
	var out domain.Alert
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		alert, err := tx.Alerts().GetAlert(ctx, scope, id)
		if err != nil {
			return err
		}
		if alert.Status == "resolved" {
			return domain.ConflictError("resolved alert cannot be silenced")
		}
		alert.Status = "silenced"
		alert.SilencedUntil = &until
		alert.LastEvaluatedAt = now
		if err := tx.Alerts().UpdateAlert(ctx, scope, alert); err != nil {
			return err
		}
		out = alert
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "alert.silenced", ResourceType: "alert", ResourceID: stringPtr(string(alert.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"silenced_until": until.Format(time.RFC3339)}),
		})
		return err
	})
	return out, err
}

func (s *Service) ResolveAlert(ctx context.Context, principal *Principal, id domain.ID) (domain.Alert, error) {
	if err := s.Authorize(ctx, principal, "alert:write"); err != nil {
		return domain.Alert{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.Alert{}, err
	}
	var out domain.Alert
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		alert, err := tx.Alerts().GetAlert(ctx, scope, id)
		if err != nil {
			return err
		}
		if alert.Status == "resolved" {
			return nil
		}
		now := s.now()
		alert.Status = "resolved"
		alert.ResolvedAt = &now
		alert.LastEvaluatedAt = now
		if err := tx.Alerts().UpdateAlert(ctx, scope, alert); err != nil {
			return err
		}
		out = alert
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "alert.resolved", ResourceType: "alert", ResourceID: stringPtr(string(alert.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"severity": alert.Severity, "rule_id": alert.RuleID}),
		})
		return err
	})
	return out, err
}

// --- evaluator ---

type alertFinding struct {
	Key        string
	Summary    string
	Details    map[string]any
	ServerID   *domain.ID
	InstanceID *domain.ID
}

func compareFloat(value, threshold float64, comparator string) bool {
	switch comparator {
	case "gt":
		return value > threshold
	case "gte":
		return value >= threshold
	case "lt":
		return value < threshold
	case "lte":
		return value <= threshold
	case "eq":
		return value == threshold
	case "neq":
		return value != threshold
	}
	return false
}

func (s *Service) evaluateRule(ctx context.Context, scope domain.TenantScope, rule domain.AlertRule, now time.Time) ([]alertFinding, error) {
	findings := []alertFinding{}
	windowStart := now.Add(-time.Duration(rule.WindowSeconds) * time.Second)
	switch rule.Category {
	case domain.AlertCategoryResource:
		rows, err := s.store.Monitoring().QueryMetrics(ctx, scope, store.MetricFilter{MetricNames: []string{rule.Metric}, From: &windowStart, To: &now, Limit: 5000})
		if err != nil {
			return nil, err
		}
		var sum float64
		var count int
		var last domain.MonitoringMetric
		for _, row := range rows {
			sum += row.Value
			count++
			if last.ID == "" || row.TS.After(last.TS) {
				last = row
			}
		}
		if count > 0 {
			value := sum / float64(count)
			if compareFloat(value, rule.Threshold, rule.Comparator) {
				findings = append(findings, alertFinding{
					Key: "metric:" + rule.Metric, Summary: fmt.Sprintf("%s condition met for %s", rule.Name, rule.Metric),
					Details:  map[string]any{"metric": rule.Metric, "observed_average": value, "threshold": rule.Threshold, "comparator": rule.Comparator, "samples": count, "window_seconds": rule.WindowSeconds},
					ServerID: last.ServerID, InstanceID: last.InstanceID,
				})
			}
		}
	case domain.AlertCategoryTraffic:
		tx, rx, err := s.store.Accounting().UsageDirectionTotals(ctx, scope, &windowStart, &now)
		if err != nil {
			return nil, err
		}
		value := float64(tx + rx)
		if compareFloat(value, rule.Threshold, rule.Comparator) {
			findings = append(findings, alertFinding{
				Key: "traffic:window", Summary: fmt.Sprintf("%s: traffic condition met", rule.Name),
				Details: map[string]any{"metric": "traffic_bytes", "observed_bytes": int64(value), "threshold_bytes": rule.Threshold, "comparator": rule.Comparator, "window_seconds": rule.WindowSeconds},
			})
		}
	case domain.AlertCategoryQuota:
		users, err := s.store.Users().Query(ctx, scope, store.UserFilter{Limit: 200})
		if err != nil {
			return nil, err
		}
		threshold := rule.Threshold
		if threshold <= 0 {
			threshold = 100
		}
		for _, user := range users {
			if user.Status == domain.UserDeleted || user.Status == domain.UserDisabled {
				continue
			}
			var evalUsedPercent float64
			var exhausted bool
			err := s.store.WithTx(ctx, func(tx store.Store) error {
				eval, err := s.evaluateUserQuotasTx(ctx, tx, scope, user, 0, now)
				if err != nil {
					return err
				}
				exhausted = !eval.Decision.Allowed || len(eval.Decision.Exhausted) > 0
				for _, state := range eval.Decision.States {
					if state.Quota.LimitBytes <= 0 {
						if state.Exhausted {
							evalUsedPercent = 100
						}
						continue
					}
					pct := float64(state.UsedBytes+state.ReservedBytes) * 100 / float64(state.Quota.LimitBytes)
					if pct > evalUsedPercent {
						evalUsedPercent = pct
					}
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
			trigger := exhausted
			if rule.Metric == "quota_percent" {
				trigger = compareFloat(evalUsedPercent, threshold, rule.Comparator)
			}
			if trigger {
				findings = append(findings, alertFinding{
					Key: "user:" + string(user.ID), Summary: fmt.Sprintf("%s: user %s quota threshold reached", rule.Name, user.Username),
					Details: map[string]any{"user_id": string(user.ID), "username": user.Username, "used_percent": evalUsedPercent, "threshold": threshold, "exhausted": exhausted},
				})
			}
		}
	case domain.AlertCategoryExpiry:
		thresholdDays := rule.Threshold
		if thresholdDays <= 0 {
			thresholdDays = 7
		}
		horizon := now.Add(time.Duration(thresholdDays * float64(24*time.Hour)))
		if rule.Metric == "subscription_expiry" {
			subs, err := s.store.Subscriptions().List(ctx, scope, store.SubscriptionFilter{Limit: 200})
			if err != nil {
				return nil, err
			}
			for _, sub := range subs {
				if sub.Status == domain.SubscriptionActive && sub.ExpiresAt != nil && !sub.ExpiresAt.After(horizon) {
					findings = append(findings, alertFinding{
						Key: "subscription:" + string(sub.ID), Summary: fmt.Sprintf("%s: subscription %s expires soon", rule.Name, sub.TokenPrefix),
						Details: map[string]any{"subscription_id": string(sub.ID), "user_id": string(sub.UserID), "expires_at": sub.ExpiresAt.UTC().Format(time.RFC3339)},
					})
				}
			}
		} else {
			status := domain.UserActive
			users, err := s.store.Users().Query(ctx, scope, store.UserFilter{Status: &status, Limit: 500})
			if err != nil {
				return nil, err
			}
			for _, user := range users {
				if user.ExpiresAt != nil && !user.ExpiresAt.After(horizon) {
					findings = append(findings, alertFinding{
						Key: "user:" + string(user.ID), Summary: fmt.Sprintf("%s: user %s expires soon", rule.Name, user.Username),
						Details: map[string]any{"user_id": string(user.ID), "username": user.Username, "expires_at": user.ExpiresAt.UTC().Format(time.RFC3339)},
					})
				}
			}
		}
	case domain.AlertCategoryHealth:
		if local, err := s.store.LocalAgents().GetLocalAgent(ctx, scope); err == nil {
			statusValue := 0.0
			if strings.EqualFold(local.Status, "online") {
				statusValue = 1
			}
			if compareFloat(statusValue, rule.Threshold, rule.Comparator) {
				findings = append(findings, alertFinding{
					Key: "local_agent", Summary: fmt.Sprintf("%s: local Agent status is %s", rule.Name, local.Status),
					Details:  map[string]any{"server_id": string(local.ServerID), "agent_status": local.Status, "value": statusValue, "threshold": rule.Threshold},
					ServerID: &local.ServerID,
				})
			}
		}
		if rule.Metric == "instance_failed" {
			instances, err := s.store.Instances().Query(ctx, scope, store.InstanceFilter{Limit: 500})
			if err != nil {
				return nil, err
			}
			for _, inst := range instances {
				if inst.Status == domain.InstanceFailed || inst.Status == domain.InstanceDegraded {
					findings = append(findings, alertFinding{
						Key: "instance:" + string(inst.ID), Summary: fmt.Sprintf("%s: instance %s is %s", rule.Name, inst.Name, inst.Status),
						Details: map[string]any{"instance_id": string(inst.ID), "status": string(inst.Status)}, InstanceID: &inst.ID, ServerID: &inst.ServerID,
					})
				}
			}
		}
	case domain.AlertCategoryAccounting:
		openStatus := domain.GapOpen
		gaps, err := s.store.Accounting().ListGaps(ctx, scope, &openStatus, 500)
		if err != nil {
			return nil, err
		}
		if compareFloat(float64(len(gaps)), rule.Threshold, rule.Comparator) {
			findings = append(findings, alertFinding{
				Key: "open_gaps", Summary: fmt.Sprintf("%s: %d open accounting gaps", rule.Name, len(gaps)),
				Details: map[string]any{"open_gaps": len(gaps), "threshold": rule.Threshold},
			})
		}
	case domain.AlertCategoryOperations:
		failed := domain.TaskFailed
		tasks, err := s.store.Tasks().Query(ctx, scope, store.OperationTaskFilter{Status: &failed, Limit: 500})
		if err != nil {
			return nil, err
		}
		count := 0
		for _, task := range tasks {
			at := task.CreatedAt
			if task.CompletedAt != nil {
				at = *task.CompletedAt
			}
			if !at.Before(windowStart) && !at.After(now) {
				count++
			}
		}
		if compareFloat(float64(count), rule.Threshold, rule.Comparator) {
			findings = append(findings, alertFinding{
				Key: "failed_operations", Summary: fmt.Sprintf("%s: %d failed operations", rule.Name, count),
				Details: map[string]any{"failed_operations": count, "threshold": rule.Threshold, "window_seconds": rule.WindowSeconds},
			})
		}
	case domain.AlertCategoryCertificateExpiry:
		thresholdDays := rule.Threshold
		if thresholdDays <= 0 {
			thresholdDays = 7
		}
		horizon := now.Add(time.Duration(thresholdDays * float64(24*time.Hour)))
		certs, err := s.store.Certificates().List(ctx, scope, store.CertificateFilter{Limit: 500})
		if err != nil {
			return nil, err
		}
		for _, cert := range certs {
			if cert.Status != "valid" && cert.Status != "expiring" {
				continue
			}
			if cert.NotAfter.After(horizon) {
				continue
			}
			daysLeft := int(cert.NotAfter.Sub(now).Hours() / 24)
			if daysLeft < 0 {
				daysLeft = 0
			}
			findings = append(findings, alertFinding{
				Key:     "certificate:" + string(cert.ID),
				Summary: fmt.Sprintf("%s: certificate %s expires in ~%d days", rule.Name, cert.Name, daysLeft),
				Details: map[string]any{
					"certificate_id": string(cert.ID), "name": cert.Name, "origin": string(cert.Origin),
					"not_after": cert.NotAfter.UTC().Format(time.RFC3339), "days_left": daysLeft,
					"threshold_days": thresholdDays, "fingerprint_sha256": cert.FingerprintSHA256,
				},
				InstanceID: cert.InstanceID,
			})
		}
	case domain.AlertCategorySecurity:
		failure := domain.AuditFailure
		events, err := s.store.Audit().Query(ctx, scope, store.AuditFilter{Outcome: &failure, From: &windowStart, To: &now, Limit: 500})
		if err != nil {
			return nil, err
		}
		count := 0
		for _, ev := range events {
			if strings.HasPrefix(ev.Action, "auth.") {
				count++
			}
		}
		if compareFloat(float64(count), rule.Threshold, rule.Comparator) {
			findings = append(findings, alertFinding{
				Key: "failed_auth", Summary: fmt.Sprintf("%s: %d failed authentication events", rule.Name, count),
				Details: map[string]any{"failed_auth_events": count, "threshold": rule.Threshold, "window_seconds": rule.WindowSeconds},
			})
		}
	}
	return findings, nil
}

// EvaluateAlertsForTenant evaluates enabled rules for one tenant and returns
// newly created/updated alert counts.
func (s *Service) EvaluateAlertsForTenant(ctx context.Context, tenantID domain.ID) (int, error) {
	scope, err := domain.NewTenantScope(tenantID)
	if err != nil {
		return 0, err
	}
	_, _ = s.ProcessDueNotificationDeliveries(ctx, 50)
	rules, err := s.store.Alerts().ListAlertRules(ctx, scope, 200)
	if err != nil {
		return 0, err
	}
	now := s.now()
	createdOrUpdated := 0
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		findings, err := s.evaluateRule(ctx, scope, rule, now)
		if err != nil {
			continue
		}
		for _, finding := range findings {
			fingerprint := "rule:" + string(rule.ID) + ":" + finding.Key
			open, findErr := s.store.Alerts().FindOpenAlertByFingerprint(ctx, scope, fingerprint)
			if findErr == nil {
				if open.Status == "silenced" && open.SilencedUntil != nil && now.After(*open.SilencedUntil) {
					open.Status = "firing"
					open.SilencedUntil = nil
					open.LastEvaluatedAt = now
					if err := s.store.WithTx(ctx, func(tx store.Store) error { return tx.Alerts().UpdateAlert(ctx, scope, open) }); err == nil {
						createdOrUpdated++
					}
				} else if !open.LastEvaluatedAt.Equal(now) {
					open.LastEvaluatedAt = now
					open.Summary = finding.Summary
					detailsRaw, _ := json.Marshal(finding.Details)
					open.Details = string(detailsRaw)
					if err := s.store.WithTx(ctx, func(tx store.Store) error { return tx.Alerts().UpdateAlert(ctx, scope, open) }); err == nil {
						createdOrUpdated++
					}
				}
				continue
			}
			if !domain.IsCode(findErr, domain.ProblemNotFound) {
				continue
			}
			if latest, err := s.store.Alerts().LatestAlertByFingerprint(ctx, scope, fingerprint); err == nil {
				reference := latest.StartsAt
				if latest.ResolvedAt != nil {
					reference = *latest.ResolvedAt
				}
				if now.Sub(reference) < time.Duration(rule.CooldownSeconds)*time.Second {
					continue
				}
			}
			id, err := s.nextID()
			if err != nil {
				continue
			}
			detailsRaw, _ := json.Marshal(finding.Details)
			alert := domain.Alert{
				ID: id, TenantID: tenantID, RuleID: string(rule.ID), ServerID: finding.ServerID, InstanceID: finding.InstanceID,
				Fingerprint: fingerprint, Severity: rule.Severity, Status: "firing", Summary: finding.Summary,
				Details: string(detailsRaw), StartsAt: now, LastEvaluatedAt: now,
			}
			if err := s.store.WithTx(ctx, func(tx store.Store) error {
				if err := tx.Alerts().CreateAlert(ctx, scope, alert); err != nil {
					return err
				}
				_, err := s.auditTx(ctx, tx, domain.AuditAppend{
					TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: nil,
					Action: "alert.fired", ResourceType: "alert", ResourceID: stringPtr(string(alert.ID)),
					Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"rule_id": alert.RuleID, "severity": alert.Severity, "fingerprint": alert.Fingerprint}),
				})
				return err
			}); err == nil {
				createdOrUpdated++
				s.enqueueAlertNotifications(ctx, scope, alert)
			}
		}
	}
	return createdOrUpdated, nil
}

// EvaluateAlertsNow manual bounded evaluation for the caller's tenant.
func (s *Service) EvaluateAlertsNow(ctx context.Context, principal *Principal) (int, error) {
	if err := s.Authorize(ctx, principal, "alert:write"); err != nil {
		return 0, err
	}
	count, err := s.EvaluateAlertsForTenant(ctx, principal.TenantID)
	if err != nil {
		return 0, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "alert_eval.manual", ResourceType: "alert", ResourceID: nil, Outcome: domain.AuditSuccess,
		Metadata: metadataJSON(map[string]any{"alerts_created_or_updated": count}),
	})
	return count, nil
}

// EvaluateAllAlerts evaluates all active tenants (bounded background helper).
func (s *Service) EvaluateAllAlerts(ctx context.Context) (int, error) {
	tenants, err := s.store.Tenants().List(ctx)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, tenant := range tenants {
		if tenant.Status != domain.TenantActive {
			continue
		}
		n, err := s.EvaluateAlertsForTenant(ctx, tenant.ID)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// SeedDefaultAlertRules creates a small safe default rule set when absent.
func (s *Service) SeedDefaultAlertRules(ctx context.Context, tenantID domain.ID) error {
	scope, err := domain.NewTenantScope(tenantID)
	if err != nil {
		return err
	}
	defaults := []domain.AlertRule{
		{Name: "High CPU", Category: domain.AlertCategoryResource, Metric: "cpu_percent", Comparator: "gt", Threshold: 85, WindowSeconds: 300, EvaluationIntervalSecs: 60, CooldownSeconds: 300, Severity: "warning", Enabled: true},
		{Name: "High memory", Category: domain.AlertCategoryResource, Metric: "memory_percent", Comparator: "gt", Threshold: 90, WindowSeconds: 300, EvaluationIntervalSecs: 60, CooldownSeconds: 300, Severity: "warning", Enabled: true},
		{Name: "Low disk space", Category: domain.AlertCategoryResource, Metric: "disk_percent", Comparator: "gt", Threshold: 90, WindowSeconds: 300, EvaluationIntervalSecs: 60, CooldownSeconds: 600, Severity: "critical", Enabled: true},
		{Name: "Accounting gaps", Category: domain.AlertCategoryAccounting, Metric: "open_gaps", Comparator: "gt", Threshold: 0, WindowSeconds: 300, EvaluationIntervalSecs: 60, CooldownSeconds: 300, Severity: "warning", Enabled: true},
		{Name: "Failed operations", Category: domain.AlertCategoryOperations, Metric: "failed_operations", Comparator: "gt", Threshold: 0, WindowSeconds: 900, EvaluationIntervalSecs: 60, CooldownSeconds: 300, Severity: "warning", Enabled: true},
		{Name: "Subscription expiring", Category: domain.AlertCategoryExpiry, Metric: "subscription_expiry", Comparator: "gt", Threshold: 0, WindowSeconds: 300, EvaluationIntervalSecs: 300, CooldownSeconds: 3600, Severity: "info", Enabled: true},
		{Name: "Certificate expiring", Category: domain.AlertCategoryCertificateExpiry, Metric: "certificate_expiry", Comparator: "gt", Threshold: 14, WindowSeconds: 300, EvaluationIntervalSecs: 3600, CooldownSeconds: 21600, Severity: "warning", Enabled: true},
	}
	now := s.now()
	for _, rule := range defaults {
		if _, err := s.store.Alerts().GetAlertRuleByName(ctx, scope, rule.Name); err == nil {
			continue
		}
		id, err := s.nextID()
		if err != nil {
			return err
		}
		rule.ID = id
		rule.TenantID = tenantID
		rule.Params = "{}"
		rule.CreatedAt = now
		rule.UpdatedAt = now
		rule.Version = 1
		if err := rule.Validate(); err != nil {
			return err
		}
		if err := s.store.Alerts().CreateAlertRule(ctx, scope, rule); err != nil && !domain.IsCode(err, domain.ProblemConflict) {
			return err
		}
	}
	return nil
}

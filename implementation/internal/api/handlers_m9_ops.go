package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
)

// --- subscription plans / analytics / bulk ---

type subscriptionPlanRequest struct {
	Name            string             `json:"name"`
	Description     string             `json:"description"`
	AccessProfileID string             `json:"access_profile_id"`
	Formats         []string           `json:"formats"`
	ExpiresInDays   *int               `json:"expires_in_days"`
	Quotas          []domain.PlanQuota `json:"quotas"`
}

func (h *Handler) handleListSubscriptionPlans(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 100, 500)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListSubscriptionPlans(r.Context(), principalFromContext(r.Context()), limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleCreateSubscriptionPlan(w http.ResponseWriter, r *http.Request) {
	var req subscriptionPlanRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	plan, err := h.svc.CreateSubscriptionPlan(r.Context(), principalFromContext(r.Context()), app.SubscriptionPlanInput{
		Name: req.Name, Description: req.Description, AccessProfileID: req.AccessProfileID, Formats: req.Formats,
		ExpiresInDays: req.ExpiresInDays, Quotas: req.Quotas,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/subscription-plans/"+string(plan.ID))
	writeJSON(w, http.StatusCreated, plan)
}

func (h *Handler) handleGetSubscriptionPlan(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	plan, err := h.svc.GetSubscriptionPlan(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (h *Handler) handleUpdateSubscriptionPlan(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	expected, err := parseIfMatch(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req subscriptionPlanRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	plan, err := h.svc.UpdateSubscriptionPlan(r.Context(), principalFromContext(r.Context()), id, app.SubscriptionPlanInput{
		Name: req.Name, Description: req.Description, AccessProfileID: req.AccessProfileID, Formats: req.Formats,
		ExpiresInDays: req.ExpiresInDays, Quotas: req.Quotas, ExpectedVersion: expected,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (h *Handler) handleDeleteSubscriptionPlan(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DeleteSubscriptionPlan(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

type duplicatePlanRequest struct {
	Name string `json:"name"`
}

func (h *Handler) handleDuplicateSubscriptionPlan(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req duplicatePlanRequest
	if err := decodeJSON(r, &req, false); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	plan, err := h.svc.DuplicateSubscriptionPlan(r.Context(), principalFromContext(r.Context()), id, req.Name)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/subscription-plans/"+string(plan.ID))
	writeJSON(w, http.StatusCreated, plan)
}

func (h *Handler) handleValidateSubscriptionPlan(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.ValidateSubscriptionPlan(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type applyPlanRequest struct {
	UserID string `json:"user_id"`
}

func (h *Handler) handleApplySubscriptionPlan(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req applyPlanRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	result, err := h.svc.ApplySubscriptionPlan(r.Context(), principalFromContext(r.Context()), id, app.ApplyPlanInput{UserID: req.UserID})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleSubscriptionAnalytics(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "from", "to"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	from, err := parseOptionalTime(r.URL.Query().Get("from"), "from")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	to, err := parseOptionalTime(r.URL.Query().Get("to"), "to")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.SubscriptionAnalytics(r.Context(), principalFromContext(r.Context()), from, to)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleSubscriptionForecast(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "user_id"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var userID *domain.ID
	if raw := strings.TrimSpace(r.URL.Query().Get("user_id")); raw != "" {
		id, err := domain.ParseID(raw)
		if err != nil {
			h.writeProblem(w, r, domain.ValidationError("user_id", "invalid user id"))
			return
		}
		userID = &id
	}
	items, err := h.svc.SubscriptionForecast(r.Context(), principalFromContext(r.Context()), userID)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

type bulkSubscriptionsRequest struct {
	Action          string     `json:"action"`
	SubscriptionIDs []string   `json:"subscription_ids"`
	ExpiresAt       *time.Time `json:"expires_at"`
	ClearExpiresAt  bool       `json:"clear_expires_at"`
}

func (h *Handler) handleBulkSubscriptionsPreview(w http.ResponseWriter, r *http.Request) {
	var req bulkSubscriptionsRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	result, err := h.svc.PreviewBulkSubscriptions(r.Context(), principalFromContext(r.Context()), app.BulkSubscriptionInput{
		Action: req.Action, SubscriptionIDs: req.SubscriptionIDs, ExpiresAt: req.ExpiresAt, ClearExpiresAt: req.ClearExpiresAt,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleBulkSubscriptionsExecute(w http.ResponseWriter, r *http.Request) {
	var req bulkSubscriptionsRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	result, err := h.svc.ExecuteBulkSubscriptions(r.Context(), principalFromContext(r.Context()), app.BulkSubscriptionInput{
		Action: req.Action, SubscriptionIDs: req.SubscriptionIDs, ExpiresAt: req.ExpiresAt, ClearExpiresAt: req.ClearExpiresAt,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// --- traffic analytics / reconciliation ---

func parseAnalyticsQuery(r *http.Request) (app.TrafficAnalyticsQuery, error) {
	q := r.URL.Query()
	out := app.TrafficAnalyticsQuery{Granularity: q.Get("granularity")}
	var err error
	if out.From, err = parseOptionalTime(q.Get("from"), "from"); err != nil {
		return out, err
	}
	if out.To, err = parseOptionalTime(q.Get("to"), "to"); err != nil {
		return out, err
	}
	for _, item := range []struct {
		name string
		dst  **domain.ID
	}{{"user_id", &out.UserID}, {"instance_id", &out.InstanceID}, {"server_id", &out.ServerID}} {
		if raw := strings.TrimSpace(q.Get(item.name)); raw != "" {
			id, parseErr := domain.ParseID(raw)
			if parseErr != nil {
				return out, domain.ValidationError(item.name, "invalid id")
			}
			*item.dst = &id
		}
	}
	if raw := strings.TrimSpace(q.Get("anomaly_ratio")); raw != "" {
		ratio, parseErr := strconv.ParseFloat(raw, 64)
		if parseErr != nil {
			return out, domain.ValidationError("anomaly_ratio", "must be a number")
		}
		out.AnomalyRatio = ratio
	}
	if raw := strings.TrimSpace(q.Get("min_bytes")); raw != "" {
		value, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil {
			return out, domain.ValidationError("min_bytes", "must be an integer")
		}
		out.MinBytes = value
	}
	return out, nil
}

func (h *Handler) handleTrafficAnalytics(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "from", "to", "granularity", "user_id", "instance_id", "server_id", "anomaly_ratio", "min_bytes"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	q, err := parseAnalyticsQuery(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.TrafficAnalytics(r.Context(), principalFromContext(r.Context()), q)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleQuotaForecast(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "user_id"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	raw := strings.TrimSpace(r.URL.Query().Get("user_id"))
	if raw == "" {
		h.writeProblem(w, r, domain.ValidationError("user_id", "is required"))
		return
	}
	userID, err := domain.ParseID(raw)
	if err != nil {
		h.writeProblem(w, r, domain.ValidationError("user_id", "invalid user id"))
		return
	}
	items, err := h.svc.QuotaForecast(r.Context(), principalFromContext(r.Context()), userID)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleReconciliationSummary(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 100, 500)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.ReconciliationSummary(r.Context(), principalFromContext(r.Context()), limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// --- monitoring ---

func (h *Handler) handleMonitoringSnapshot(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "server_id"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var serverID *domain.ID
	if raw := strings.TrimSpace(r.URL.Query().Get("server_id")); raw != "" {
		id, err := domain.ParseID(raw)
		if err != nil {
			h.writeProblem(w, r, domain.ValidationError("server_id", "invalid server id"))
			return
		}
		serverID = &id
	}
	view, err := h.svc.MonitoringSnapshot(r.Context(), principalFromContext(r.Context()), serverID)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleMonitoringCollect(w http.ResponseWriter, r *http.Request) {
	view, err := h.svc.CollectMonitoringNow(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleMetricsQuery(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "metric", "metrics", "server_id", "instance_id", "from", "to", "step", "step_seconds", "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	q := r.URL.Query()
	var metrics []string
	if raw := strings.TrimSpace(q.Get("metrics")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if part = strings.TrimSpace(part); part != "" {
				metrics = append(metrics, part)
			}
		}
	}
	if raw := strings.TrimSpace(q.Get("metric")); raw != "" {
		metrics = append(metrics, raw)
	}
	if len(metrics) > 10 {
		h.writeProblem(w, r, domain.ValidationError("metrics", "at most 10 metrics"))
		return
	}
	input := app.MetricsQueryInput{Metrics: metrics}
	var err error
	if input.From, err = parseOptionalTime(q.Get("from"), "from"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if input.To, err = parseOptionalTime(q.Get("to"), "to"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	for _, item := range []struct {
		name string
		dst  **domain.ID
	}{{"server_id", &input.ServerID}, {"instance_id", &input.InstanceID}} {
		if raw := strings.TrimSpace(q.Get(item.name)); raw != "" {
			id, parseErr := domain.ParseID(raw)
			if parseErr != nil {
				h.writeProblem(w, r, domain.ValidationError(item.name, "invalid id"))
				return
			}
			*item.dst = &id
		}
	}
	for _, name := range []string{"step", "step_seconds"} {
		if raw := strings.TrimSpace(q.Get(name)); raw != "" {
			v, scanErr := strconv.Atoi(raw)
			if scanErr != nil || v < 1 || v > 86400 {
				h.writeProblem(w, r, domain.ValidationError("step_seconds", "must be between 1 and 86400"))
				return
			}
			input.StepSeconds = v
		}
	}
	if limit, limitErr := parseLimitQuery(r, 2000, 5000); limitErr != nil {
		h.writeProblem(w, r, limitErr)
		return
	} else {
		input.Limit = limit
	}
	view, err := h.svc.QueryMetrics(r.Context(), principalFromContext(r.Context()), input)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleMetricNames(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "server_id"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var serverID *domain.ID
	if raw := strings.TrimSpace(r.URL.Query().Get("server_id")); raw != "" {
		id, err := domain.ParseID(raw)
		if err != nil {
			h.writeProblem(w, r, domain.ValidationError("server_id", "invalid server id"))
			return
		}
		serverID = &id
	}
	names, err := h.svc.ListMetricNames(r.Context(), principalFromContext(r.Context()), serverID)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": names})
}

// --- alerts ---

type alertRuleRequest struct {
	Name                   string          `json:"name"`
	Category               string          `json:"category"`
	Metric                 string          `json:"metric"`
	Comparator             string          `json:"comparator"`
	Threshold              float64         `json:"threshold"`
	WindowSeconds          int             `json:"window_seconds"`
	EvaluationIntervalSecs int             `json:"evaluation_interval_seconds"`
	CooldownSeconds        int             `json:"cooldown_seconds"`
	Severity               string          `json:"severity"`
	Enabled                *bool           `json:"enabled"`
	Params                 json.RawMessage `json:"params"`
}

func (h *Handler) handleListAlertRules(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 100, 500)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListAlertRules(r.Context(), principalFromContext(r.Context()), limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleCreateAlertRule(w http.ResponseWriter, r *http.Request) {
	var req alertRuleRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	rule, err := h.svc.CreateAlertRule(r.Context(), principalFromContext(r.Context()), app.AlertRuleInput{
		Name: req.Name, Category: req.Category, Metric: req.Metric, Comparator: req.Comparator, Threshold: req.Threshold,
		WindowSeconds: req.WindowSeconds, EvaluationIntervalSecs: req.EvaluationIntervalSecs, CooldownSeconds: req.CooldownSeconds,
		Severity: req.Severity, Enabled: req.Enabled, Params: req.Params,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/alert-rules/"+string(rule.ID))
	writeJSON(w, http.StatusCreated, rule)
}

func (h *Handler) handleGetAlertRule(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	rule, err := h.svc.GetAlertRule(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

func (h *Handler) handleUpdateAlertRule(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	expected, err := parseIfMatch(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req alertRuleRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	rule, err := h.svc.UpdateAlertRule(r.Context(), principalFromContext(r.Context()), id, app.AlertRuleInput{
		Name: req.Name, Category: req.Category, Metric: req.Metric, Comparator: req.Comparator, Threshold: req.Threshold,
		WindowSeconds: req.WindowSeconds, EvaluationIntervalSecs: req.EvaluationIntervalSecs, CooldownSeconds: req.CooldownSeconds,
		Severity: req.Severity, Enabled: req.Enabled, Params: req.Params, ExpectedVersion: expected,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

func (h *Handler) handleDeleteAlertRule(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DeleteAlertRule(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

func (h *Handler) handleListAlerts(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "status", "severity", "category", "include_dismissed", "limit", "cursor"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	q := r.URL.Query()
	limit, err := parseLimitQuery(r, 50, 200)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	includeDismissed := strings.EqualFold(q.Get("include_dismissed"), "true") || q.Get("include_dismissed") == "1"
	page, err := h.svc.ListAlerts(r.Context(), principalFromContext(r.Context()), app.AlertListInput{
		Status: q.Get("status"), Severity: q.Get("severity"), Category: q.Get("category"),
		IncludeDismissed: includeDismissed, Limit: limit, Cursor: q.Get("cursor"),
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handler) handleGetAlert(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	alert, err := h.svc.GetAlert(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, alert)
}

func (h *Handler) handleAlertUnreadCount(w http.ResponseWriter, r *http.Request) {
	count, err := h.svc.AlertUnreadCount(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"unread": count})
}

func (h *Handler) handleMarkAlertRead(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.MarkAlertRead(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": string(id), "read": true})
}

func (h *Handler) handleDismissAlert(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DismissAlert(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": string(id), "dismissed": true})
}

func (h *Handler) handleAcknowledgeAlert(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	alert, err := h.svc.AcknowledgeAlert(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, alert)
}

type silenceAlertRequest struct {
	Until time.Time `json:"until"`
}

func (h *Handler) handleSilenceAlert(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req silenceAlertRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	alert, err := h.svc.SilenceAlert(r.Context(), principalFromContext(r.Context()), id, req.Until)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, alert)
}

func (h *Handler) handleResolveAlert(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	alert, err := h.svc.ResolveAlert(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, alert)
}

func (h *Handler) handleEvaluateAlerts(w http.ResponseWriter, r *http.Request) {
	count, err := h.svc.EvaluateAlertsNow(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"evaluated": true, "alerts_created_or_updated": count})
}

// --- operations templates / jobs / bulk ---

type operationTemplateRequest struct {
	Name                 string          `json:"name"`
	Description          string          `json:"description"`
	OperationType        string          `json:"operation_type"`
	Parameters           json.RawMessage `json:"parameters"`
	RequiresConfirmation *bool           `json:"requires_confirmation"`
}

func (h *Handler) handleListOperationTemplates(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 100, 500)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListOperationTemplates(r.Context(), principalFromContext(r.Context()), limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleCreateOperationTemplate(w http.ResponseWriter, r *http.Request) {
	var req operationTemplateRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	tmpl, err := h.svc.CreateOperationTemplate(r.Context(), principalFromContext(r.Context()), app.OperationTemplateInput{
		Name: req.Name, Description: req.Description, OperationType: req.OperationType, Parameters: req.Parameters, RequiresConfirmation: req.RequiresConfirmation,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/operation-templates/"+string(tmpl.ID))
	writeJSON(w, http.StatusCreated, tmpl)
}

func (h *Handler) handleGetOperationTemplate(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	tmpl, err := h.svc.GetOperationTemplate(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, tmpl)
}

func (h *Handler) handleUpdateOperationTemplate(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	expected, err := parseIfMatch(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req operationTemplateRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	tmpl, err := h.svc.UpdateOperationTemplate(r.Context(), principalFromContext(r.Context()), id, app.OperationTemplateInput{
		Name: req.Name, Description: req.Description, OperationType: req.OperationType, Parameters: req.Parameters,
		RequiresConfirmation: req.RequiresConfirmation, ExpectedVersion: expected,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, tmpl)
}

func (h *Handler) handleDeleteOperationTemplate(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DeleteOperationTemplate(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

type bulkInstancesRequest struct {
	Action      string   `json:"action"`
	InstanceIDs []string `json:"instance_ids"`
}

func (h *Handler) handleBulkInstancesPreview(w http.ResponseWriter, r *http.Request) {
	var req bulkInstancesRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	result, err := h.svc.PreviewBulkInstances(r.Context(), principalFromContext(r.Context()), app.BulkInstanceInput{Action: req.Action, InstanceIDs: req.InstanceIDs})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleBulkInstancesExecute(w http.ResponseWriter, r *http.Request) {
	var req bulkInstancesRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	result, err := h.svc.ExecuteBulkInstances(r.Context(), principalFromContext(r.Context()), app.BulkInstanceInput{Action: req.Action, InstanceIDs: req.InstanceIDs})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type scheduledJobRequest struct {
	Name         string          `json:"name"`
	Kind         string          `json:"kind"`
	ScheduleCron string          `json:"schedule_cron"`
	Timezone     string          `json:"timezone"`
	Enabled      *bool           `json:"enabled"`
	Payload      json.RawMessage `json:"payload"`
}

func (h *Handler) handleListScheduledJobs(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 100, 500)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListScheduledJobs(r.Context(), principalFromContext(r.Context()), limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleCreateScheduledJob(w http.ResponseWriter, r *http.Request) {
	var req scheduledJobRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	job, err := h.svc.CreateScheduledJob(r.Context(), principalFromContext(r.Context()), app.ScheduledJobInput{
		Name: req.Name, Kind: req.Kind, ScheduleCron: req.ScheduleCron, Timezone: req.Timezone, Enabled: req.Enabled, Payload: req.Payload,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/scheduled-jobs/"+string(job.ID))
	writeJSON(w, http.StatusCreated, job)
}

func (h *Handler) handleGetScheduledJob(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	job, err := h.svc.GetScheduledJob(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (h *Handler) handleUpdateScheduledJob(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	expected, err := parseIfMatch(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req scheduledJobRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	job, err := h.svc.UpdateScheduledJob(r.Context(), principalFromContext(r.Context()), id, app.ScheduledJobInput{
		Name: req.Name, Kind: req.Kind, ScheduleCron: req.ScheduleCron, Timezone: req.Timezone, Enabled: req.Enabled, Payload: req.Payload, ExpectedVersion: expected,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (h *Handler) handleDeleteScheduledJob(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DeleteScheduledJob(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

func (h *Handler) handleRunScheduledJob(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	dryRun := r.URL.Query().Get("dry_run") == "true" || r.URL.Query().Get("dry_run") == "1"
	job, err := h.svc.RunScheduledJobNow(r.Context(), principalFromContext(r.Context()), id, dryRun)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

// --- backups / restore ---

type createBackupRequest struct {
	Scope       string `json:"scope"`
	RecoveryKey string `json:"recovery_key"`
}

func (h *Handler) handleListBackups(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "status", "scope", "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 50, 200)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListBackups(r.Context(), principalFromContext(r.Context()), r.URL.Query().Get("status"), r.URL.Query().Get("scope"), limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleCreateBackup(w http.ResponseWriter, r *http.Request) {
	var req createBackupRequest
	if err := decodeJSON(r, &req, false); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	backup, err := h.svc.CreateBackup(r.Context(), principalFromContext(r.Context()), app.BackupCreateInput{Scope: req.Scope, RecoveryKey: req.RecoveryKey})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/backups/"+string(backup.ID))
	writeJSON(w, http.StatusCreated, backup)
}

func (h *Handler) handleGetBackup(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	backup, err := h.svc.GetBackup(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, backup)
}

func (h *Handler) handleDeleteBackup(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DeleteBackup(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

type backupVerifyRequest struct {
	RecoveryKey string `json:"recovery_key"`
}

func (h *Handler) handleVerifyBackup(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req backupVerifyRequest
	if err := decodeJSON(r, &req, false); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.VerifyBackup(r.Context(), principalFromContext(r.Context()), id, req.RecoveryKey)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type restorePreviewRequest struct {
	RecoveryKey string `json:"recovery_key"`
}

func (h *Handler) handlePreviewRestore(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req restorePreviewRequest
	if err := decodeJSON(r, &req, false); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.PreviewRestore(r.Context(), principalFromContext(r.Context()), id, req.RecoveryKey)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type restoreBackupRequest struct {
	RecoveryKey  string `json:"recovery_key"`
	Confirmation string `json:"confirmation"`
}

func (h *Handler) handleRestoreBackup(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req restoreBackupRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	result, err := h.svc.RestoreBackup(r.Context(), principalFromContext(r.Context()), id, req.RecoveryKey, req.Confirmation)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleListRestoreOperations(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "status", "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 50, 200)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListRestoreOperations(r.Context(), principalFromContext(r.Context()), r.URL.Query().Get("status"), limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleGetRestoreOperation(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	op, err := h.svc.GetRestoreOperation(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, op)
}

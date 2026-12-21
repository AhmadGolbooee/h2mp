package app

import (
	"context"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type DashboardQuery struct {
	Range string
	From  *time.Time
	To    *time.Time
}

type DashboardSummary struct {
	TotalUsers             int     `json:"total_users"`
	ActiveUsers            int     `json:"active_users"`
	DisabledUsers          int     `json:"disabled_users"`
	ActiveSubscriptions    int     `json:"active_subscriptions"`
	ExpiringSubscriptions  int     `json:"expiring_subscriptions"`
	TotalInstances         int     `json:"total_instances"`
	RunningInstances       int     `json:"running_instances"`
	FailedInstances        int     `json:"failed_instances"`
	OpenGaps               int     `json:"open_gaps"`
	ActiveAlerts           int     `json:"active_alerts"`
	CriticalAlerts         int     `json:"critical_alerts"`
	TotalBytes             int64   `json:"total_bytes"`
	TxBytes                int64   `json:"tx_bytes"`
	RxBytes                int64   `json:"rx_bytes"`
	UploadBytesPerSecond   float64 `json:"upload_bytes_per_second"`
	DownloadBytesPerSecond float64 `json:"download_bytes_per_second"`
	QuotaExceededUsers     int     `json:"quota_exceeded_users"`
	FailedOperations       int     `json:"failed_operations"`
}

type DashboardComparison struct {
	PreviousTotalBytes int64   `json:"previous_total_bytes"`
	DeltaPercent       float64 `json:"delta_percent"`
	PreviousFailedOps  int     `json:"previous_failed_operations"`
}

type DashboardView struct {
	Range                string                  `json:"range"`
	From                 time.Time               `json:"from"`
	To                   time.Time               `json:"to"`
	GeneratedAt          time.Time               `json:"generated_at"`
	Summary              DashboardSummary        `json:"summary"`
	Comparison           DashboardComparison     `json:"comparison"`
	InstanceHealth       map[string]int          `json:"instance_health"`
	ServerStatus         string                  `json:"server_status,omitempty"`
	TrafficSeries        []TrafficPoint          `json:"traffic_series"`
	RecentOperations     []domain.OperationTask  `json:"recent_operations"`
	FailedOperationsList []domain.OperationTask  `json:"failed_operations_list"`
	RecentAudit          []domain.AuditEvent     `json:"recent_audit"`
	ResourceMetrics      map[string]float64      `json:"resource_metrics"`
	MetricsUnsupported   []string                `json:"metrics_unsupported"`
	MetricsStale         bool                    `json:"metrics_stale"`
	LastCollectedAt      *time.Time              `json:"last_collected_at,omitempty"`
	Alerts               []domain.AlertWithState `json:"alerts"`
}

func dashboardRange(q DashboardQuery, now time.Time) (string, time.Time, time.Time, error) {
	now = now.UTC()
	name := strings.ToLower(strings.TrimSpace(q.Range))
	if name == "" {
		if q.From != nil || q.To != nil {
			name = "custom"
		} else {
			name = "7d"
		}
	}
	startOfDay := func(t time.Time) time.Time {
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	}
	switch name {
	case "today":
		return name, startOfDay(now), now, nil
	case "yesterday":
		end := startOfDay(now)
		return name, end.AddDate(0, 0, -1), end, nil
	case "7d":
		return name, now.Add(-7 * 24 * time.Hour), now, nil
	case "30d":
		return name, now.Add(-30 * 24 * time.Hour), now, nil
	case "current_month":
		return name, time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC), now, nil
	case "previous_month":
		first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		return name, first.AddDate(0, -1, 0), first, nil
	case "custom":
		if q.From == nil || q.To == nil {
			return name, time.Time{}, time.Time{}, domain.ValidationError("range", "custom range requires from and to")
		}
		from, to := q.From.UTC(), q.To.UTC()
		if to.Before(from) {
			return name, time.Time{}, time.Time{}, domain.ValidationError("to", "must not be before from")
		}
		if to.Sub(from) > 366*24*time.Hour {
			return name, time.Time{}, time.Time{}, domain.ValidationError("from", "range must be at most 366 days")
		}
		return name, from, to, nil
	default:
		return name, time.Time{}, time.Time{}, domain.ValidationError("range", "supported values are today, yesterday, 7d, 30d, current_month, previous_month, custom")
	}
}

func (s *Service) Dashboard(ctx context.Context, principal *Principal, q DashboardQuery) (DashboardView, error) {
	view := DashboardView{
		InstanceHealth: map[string]int{}, TrafficSeries: []TrafficPoint{}, RecentOperations: []domain.OperationTask{},
		FailedOperationsList: []domain.OperationTask{}, RecentAudit: []domain.AuditEvent{}, ResourceMetrics: map[string]float64{},
		MetricsUnsupported: []string{}, Alerts: []domain.AlertWithState{},
	}
	if principal == nil {
		return view, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	now := s.now().UTC()
	rangeName, from, to, err := dashboardRange(q, now)
	if err != nil {
		return view, err
	}
	view.Range = rangeName
	view.From = from
	view.To = to
	view.GeneratedAt = now
	// Traffic totals + comparison.
	if principal.HasPermission("usage:read") {
		tx, rx, err := s.store.Accounting().UsageDirectionTotals(ctx, scope, &from, &to)
		if err != nil {
			return view, err
		}
		view.Summary.TxBytes = tx
		view.Summary.RxBytes = rx
		view.Summary.TotalBytes = tx + rx
		prevTo := from
		prevFrom := from.Add(-to.Sub(from))
		if ptx, prx, err := s.store.Accounting().UsageDirectionTotals(ctx, scope, &prevFrom, &prevTo); err == nil {
			prevTotal := ptx + prx
			view.Comparison.PreviousTotalBytes = prevTotal
			if prevTotal > 0 {
				view.Comparison.DeltaPercent = float64(view.Summary.TotalBytes-prevTotal) * 100 / float64(prevTotal)
			}
		}
		recentStart := now.Add(-time.Minute)
		if rtx, rrx, err := s.store.Accounting().UsageDirectionTotals(ctx, scope, &recentStart, &now); err == nil {
			view.Summary.UploadBytesPerSecond = float64(rtx) / 60.0
			view.Summary.DownloadBytesPerSecond = float64(rrx) / 60.0
		}
		rows, err := s.store.Accounting().QueryUsageBuckets(ctx, scope, domain.UsageFilter{From: &from, To: &to})
		if err != nil {
			return view, err
		}
		granularity := "hour"
		if to.Sub(from) > 48*time.Hour {
			granularity = "day"
		}
		seriesMap := map[time.Time]*TrafficPoint{}
		for _, row := range rows {
			bucket := row.BucketStart.UTC()
			if granularity == "day" {
				bucket = time.Date(bucket.Year(), bucket.Month(), bucket.Day(), 0, 0, 0, 0, time.UTC)
			} else {
				bucket = bucket.Truncate(time.Hour)
			}
			point := seriesMap[bucket]
			if point == nil {
				point = &TrafficPoint{BucketStart: bucket}
				seriesMap[bucket] = point
			}
			point.TxBytes += row.TxBytes
			point.RxBytes += row.RxBytes
			point.TotalBytes += row.TxBytes + row.RxBytes
		}
		seconds := 3600.0
		if granularity == "day" {
			seconds = 86400.0
		}
		for _, point := range seriesMap {
			point.AverageBps = float64(point.TotalBytes) / seconds
			view.TrafficSeries = append(view.TrafficSeries, *point)
		}
		sortTrafficSeries(view.TrafficSeries)
		if principal.HasPermission("quota:write") || principal.HasPermission("user:read") {
			// counted from users below
		}
	}
	// Users.
	if principal.HasPermission("user:read") {
		users, err := s.store.Users().Query(ctx, scope, store.UserFilter{Limit: 200})
		if err != nil {
			return view, err
		}
		view.Summary.TotalUsers = len(users)
		for _, u := range users {
			if u.Status == domain.UserDeleted {
				continue
			}
			if u.Status == domain.UserActive {
				view.Summary.ActiveUsers++
			}
			if u.Status == domain.UserDisabled {
				view.Summary.DisabledUsers++
			}
			if u.Status == domain.UserQuotaExceeded {
				view.Summary.QuotaExceededUsers++
			}
		}
	}
	// Subscriptions.
	if principal.HasPermission("subscription:read") {
		subs, err := s.store.Subscriptions().List(ctx, scope, store.SubscriptionFilter{Limit: 200})
		if err != nil {
			return view, err
		}
		for _, sub := range subs {
			if sub.Status == domain.SubscriptionActive {
				view.Summary.ActiveSubscriptions++
				if sub.ExpiresAt != nil && !sub.ExpiresAt.After(now.Add(7*24*time.Hour)) {
					view.Summary.ExpiringSubscriptions++
				}
			}
		}
	}
	// Instances/server.
	if principal.HasPermission("instance:read") {
		instances, err := s.store.Instances().Query(ctx, scope, store.InstanceFilter{Limit: 500})
		if err != nil {
			return view, err
		}
		for _, inst := range instances {
			if inst.Status == domain.InstanceDecommissioned {
				continue
			}
			view.Summary.TotalInstances++
			view.InstanceHealth[string(inst.Status)]++
			if inst.Status == domain.InstanceRunning {
				view.Summary.RunningInstances++
			}
			if inst.Status == domain.InstanceFailed || inst.Status == domain.InstanceDegraded {
				view.Summary.FailedInstances++
			}
		}
	}
	if principal.HasPermission("server:read") {
		if local, err := s.store.LocalAgents().GetLocalAgent(ctx, scope); err == nil {
			view.ServerStatus = local.Status
		}
	}
	// Accounting gaps.
	if principal.HasPermission("usage:read") {
		open := domain.GapOpen
		if gaps, err := s.store.Accounting().ListGaps(ctx, scope, &open, 500); err == nil {
			view.Summary.OpenGaps = len(gaps)
		}
	}
	// Operations.
	if principal.HasPermission("operations:read") {
		tasks, err := s.store.Tasks().Query(ctx, scope, store.OperationTaskFilter{Limit: 50})
		if err != nil {
			return view, err
		}
		failed := domain.TaskFailed
		failedAll, _ := s.store.Tasks().Query(ctx, scope, store.OperationTaskFilter{Status: &failed, Limit: 500})
		prevTo := from
		prevFrom := from.Add(-to.Sub(from))
		for _, task := range tasks {
			if len(view.RecentOperations) < 10 {
				view.RecentOperations = append(view.RecentOperations, task)
			}
		}
		for _, task := range failedAll {
			at := task.CreatedAt
			if task.CompletedAt != nil {
				at = *task.CompletedAt
			}
			if !at.Before(from) && !at.After(to) {
				view.Summary.FailedOperations++
				if len(view.FailedOperationsList) < 10 {
					view.FailedOperationsList = append(view.FailedOperationsList, task)
				}
			}
			if !at.Before(prevFrom) && !at.After(prevTo) {
				view.Comparison.PreviousFailedOps++
			}
		}
	}
	// Audit.
	if principal.HasPermission("audit:read") {
		if events, err := s.store.Audit().Query(ctx, scope, store.AuditFilter{Limit: 10}); err == nil {
			if events != nil {
				view.RecentAudit = events
			}
		}
	}
	// Alerts.
	if principal.HasPermission("monitoring:read") {
		if adminID := mustAdminID(principal); adminID != "" {
			if alerts, err := s.store.Alerts().ListAlertsForAdmin(ctx, scope, adminID, store.AlertFilter{Limit: 50}); err == nil {
				for _, alert := range alerts {
					if alert.Status != "resolved" {
						view.Summary.ActiveAlerts++
						if alert.Severity == "critical" {
							view.Summary.CriticalAlerts++
						}
					}
					if len(view.Alerts) < 10 {
						view.Alerts = append(view.Alerts, alert)
					}
				}
			}
		}
		if snapshot, err := s.MonitoringSnapshot(ctx, principal, nil); err == nil {
			view.ResourceMetrics = snapshot.Metrics
			view.MetricsStale = snapshot.Stale
			if !snapshot.Stale {
				ts := snapshot.TS
				view.LastCollectedAt = &ts
			}
			view.MetricsUnsupported = snapshot.Unsupported
		}
	}
	return view, nil
}

func sortTrafficSeries(series []TrafficPoint) {
	for i := 1; i < len(series); i++ {
		for j := i; j > 0 && series[j].BucketStart.Before(series[j-1].BucketStart); j-- {
			series[j], series[j-1] = series[j-1], series[j]
		}
	}
}

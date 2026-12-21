package app

import (
	"context"
	"sort"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type MonitoringSampleView struct {
	TS          time.Time          `json:"ts"`
	Metrics     map[string]float64 `json:"metrics"`
	Unsupported []string           `json:"unsupported"`
	DurationMS  float64            `json:"duration_ms"`
	ServerID    string             `json:"server_id,omitempty"`
	Stale       bool               `json:"stale"`
}

type MetricPoint struct {
	MetricName  string    `json:"metric_name"`
	TS          time.Time `json:"ts"`
	Value       float64   `json:"value"`
	Granularity string    `json:"granularity"`
}

type MetricSeriesView struct {
	MetricName string        `json:"metric_name"`
	Points     []MetricPoint `json:"points"`
}

type MetricsQueryInput struct {
	Metrics     []string
	ServerID    *domain.ID
	InstanceID  *domain.ID
	From        *time.Time
	To          *time.Time
	StepSeconds int
	Limit       int
}

type MetricsQueryView struct {
	From            time.Time          `json:"from"`
	To              time.Time          `json:"to"`
	StepSeconds     int                `json:"step_seconds"`
	Series          []MetricSeriesView `json:"series"`
	Stale           bool               `json:"stale"`
	LastCollectedAt *time.Time         `json:"last_collected_at,omitempty"`
}

func (s *Service) collectLocalMetrics(ctx context.Context, scope domain.TenantScope) (MonitoringSampleView, error) {
	var view MonitoringSampleView
	sample, err := s.monitorCollector.Collect(ctx)
	if err != nil {
		return view, err
	}
	now := s.now().UTC()
	metrics := make([]domain.MonitoringMetric, 0, len(sample.Metrics)+8)
	var serverID *domain.ID
	if local, err := s.store.LocalAgents().GetLocalAgent(ctx, scope); err == nil {
		id := local.ServerID
		serverID = &id
		view.ServerID = string(local.ServerID)
		sample.Metrics["server_agent_status"] = 0
		if strings.EqualFold(local.Status, "online") {
			sample.Metrics["server_agent_status"] = 1
		} else {
			sample.Unsupported = append(sample.Unsupported, "server_agent_status_online")
		}
	}
	if instances, err := s.store.Instances().List(ctx, scope, 500); err == nil {
		var total, running, failed, degraded float64
		for _, inst := range instances {
			if inst.Status == domain.InstanceDecommissioned {
				continue
			}
			total++
			switch inst.Status {
			case domain.InstanceRunning:
				running++
			case domain.InstanceFailed:
				failed++
			case domain.InstanceDegraded:
				degraded++
			}
		}
		sample.Metrics["instance_total"] = total
		sample.Metrics["instance_running"] = running
		sample.Metrics["instance_failed"] = failed
		sample.Metrics["instance_degraded"] = degraded
	}
	if gaps, err := s.store.Accounting().ListGaps(ctx, scope, ptrGapStatus(domain.GapOpen), 500); err == nil {
		sample.Metrics["accounting_open_gaps"] = float64(len(gaps))
	}
	for name, value := range sample.Metrics {
		id, err := s.nextID()
		if err != nil {
			return view, err
		}
		m := domain.MonitoringMetric{
			ID: id, TenantID: &scope.TenantID, ServerID: serverID, MetricName: name,
			Labels: `{}`, TS: now, Value: value, Granularity: "raw", CreatedAt: now,
		}
		metrics = append(metrics, m)
	}
	if err := s.store.Monitoring().InsertMetrics(ctx, scope, metrics); err != nil {
		return view, err
	}
	view.TS = now
	view.Metrics = sample.Metrics
	view.Unsupported = sample.Unsupported
	view.DurationMS = sample.DurationMS
	return view, nil
}

func ptrGapStatus(v domain.AccountingGapStatus) *domain.AccountingGapStatus { return &v }

// CollectMonitoringNow performs one bounded collection and returns the sample.
func (s *Service) CollectMonitoringNow(ctx context.Context, principal *Principal) (MonitoringSampleView, error) {
	if err := s.Authorize(ctx, principal, "monitoring:read"); err != nil {
		return MonitoringSampleView{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return MonitoringSampleView{}, err
	}
	tenant, err := s.store.Tenants().Get(ctx, principal.TenantID)
	if err != nil {
		return MonitoringSampleView{}, err
	}
	if !s.tenantSystemSettings(tenant).MonitoringEnabled {
		return MonitoringSampleView{}, domain.ConflictError("monitoring is disabled")
	}
	view, err := s.collectLocalMetrics(ctx, scope)
	if err != nil {
		return view, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "monitoring.collected", ResourceType: "monitoring", ResourceID: nil,
		Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"metric_count": len(view.Metrics)}),
	})
	return view, nil
}

// MonitoringSnapshot returns the latest stored values (real data only).
func (s *Service) MonitoringSnapshot(ctx context.Context, principal *Principal, serverID *domain.ID) (MonitoringSampleView, error) {
	if err := s.Authorize(ctx, principal, "monitoring:read"); err != nil {
		return MonitoringSampleView{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return MonitoringSampleView{}, err
	}
	now := s.now()
	from := now.Add(-30 * time.Minute)
	rows, err := s.store.Monitoring().QueryMetrics(ctx, scope, store.MetricFilter{ServerID: serverID, From: &from, To: &now, Limit: 5000})
	if err != nil {
		return MonitoringSampleView{}, err
	}
	latest := map[string]domain.MonitoringMetric{}
	for _, row := range rows {
		if prev, ok := latest[row.MetricName]; !ok || row.TS.After(prev.TS) {
			latest[row.MetricName] = row
		}
	}
	view := MonitoringSampleView{TS: now, Metrics: map[string]float64{}}
	for name, metric := range latest {
		view.Metrics[name] = metric.Value
		if metric.TS.After(view.TS) || view.TS.IsZero() {
			view.TS = metric.TS
		}
		if metric.ServerID != nil {
			view.ServerID = string(*metric.ServerID)
		}
	}
	last, err := s.store.Monitoring().LatestMetricTime(ctx, scope, serverID)
	if err == nil && last != nil {
		view.TS = *last
		view.Stale = now.Sub(*last) > 5*time.Minute
	}
	if len(view.Metrics) == 0 {
		view.Stale = true
	}
	return view, nil
}

func (s *Service) QueryMetrics(ctx context.Context, principal *Principal, input MetricsQueryInput) (MetricsQueryView, error) {
	var out MetricsQueryView
	if err := s.Authorize(ctx, principal, "monitoring:read"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	now := s.now()
	from := now.Add(-6 * time.Hour)
	if input.From != nil {
		from = input.From.UTC()
	}
	to := now
	if input.To != nil {
		to = input.To.UTC()
	}
	if to.Before(from) {
		return out, domain.ValidationError("to", "must not be before from")
	}
	if to.Sub(from) > 90*24*time.Hour {
		return out, domain.ValidationError("from", "range must be at most 90 days")
	}
	if len(input.Metrics) > 10 {
		return out, domain.ValidationError("metrics", "at most 10 metrics per query")
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 2000
	}
	if limit > 5000 {
		limit = 5000
	}
	rows, err := s.store.Monitoring().QueryMetrics(ctx, scope, store.MetricFilter{
		ServerID: input.ServerID, InstanceID: input.InstanceID, MetricNames: input.Metrics, From: &from, To: &to, Limit: limit,
	})
	if err != nil {
		return out, err
	}
	out.From = from
	out.To = to
	out.StepSeconds = input.StepSeconds
	if out.StepSeconds <= 0 {
		out.StepSeconds = int(to.Sub(from).Seconds() / 120)
	}
	if out.StepSeconds < 1 {
		out.StepSeconds = 1
	}
	if out.StepSeconds > 86400 {
		out.StepSeconds = 86400
	}
	series := map[string][]MetricPoint{}
	for _, row := range rows {
		bucketTS := row.TS.Truncate(time.Duration(out.StepSeconds) * time.Second)
		points := series[row.MetricName]
		if len(points) > 0 && points[len(points)-1].TS.Equal(bucketTS) {
			points[len(points)-1].Value = row.Value
			series[row.MetricName] = points
			continue
		}
		series[row.MetricName] = append(points, MetricPoint{MetricName: row.MetricName, TS: bucketTS, Value: row.Value, Granularity: row.Granularity})
	}
	for name, points := range series {
		out.Series = append(out.Series, MetricSeriesView{MetricName: name, Points: points})
	}
	sort.Slice(out.Series, func(i, j int) bool { return out.Series[i].MetricName < out.Series[j].MetricName })
	if out.Series == nil {
		out.Series = []MetricSeriesView{}
	}
	last, err := s.store.Monitoring().LatestMetricTime(ctx, scope, input.ServerID)
	if err == nil && last != nil {
		out.LastCollectedAt = last
		out.Stale = now.Sub(*last) > 5*time.Minute
	} else {
		out.Stale = true
	}
	return out, nil
}

func (s *Service) ListMetricNames(ctx context.Context, principal *Principal, serverID *domain.ID) ([]string, error) {
	if err := s.Authorize(ctx, principal, "monitoring:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	names, err := s.store.Monitoring().ListMetricNames(ctx, scope, serverID)
	if err != nil {
		return nil, err
	}
	if names == nil {
		names = []string{}
	}
	return names, nil
}

// MonitoringEnabled reports the validated tenant setting.
func (s *Service) MonitoringEnabled(ctx context.Context, tenantID domain.ID) bool {
	tenant, err := s.store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return false
	}
	return s.tenantSystemSettings(tenant).MonitoringEnabled
}

// InitializeTenantAutomation seeds safe default alert rules and maintenance
// jobs for a tenant. It is idempotent.
func (s *Service) InitializeTenantAutomation(ctx context.Context, tenantID domain.ID) error {
	if err := s.SeedDefaultAlertRules(ctx, tenantID); err != nil {
		return err
	}
	return s.EnsureDefaultScheduledJobs(ctx, tenantID)
}

// RunMonitoringTick collects one bounded local sample per active tenant where
// monitoring is enabled.
func (s *Service) RunMonitoringTick(ctx context.Context) (int, error) {
	tenants, err := s.store.Tenants().List(ctx)
	if err != nil {
		return 0, err
	}
	collected := 0
	for _, tenant := range tenants {
		if tenant.Status != domain.TenantActive {
			continue
		}
		if !s.tenantSystemSettings(tenant).MonitoringEnabled {
			continue
		}
		scope, err := domain.NewTenantScope(tenant.ID)
		if err != nil {
			continue
		}
		if _, err := s.collectLocalMetrics(ctx, scope); err != nil {
			continue
		}
		collected++
	}
	return collected, nil
}

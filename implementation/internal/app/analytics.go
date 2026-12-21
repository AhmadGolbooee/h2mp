package app

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type TrafficAnalyticsQuery struct {
	From         *time.Time
	To           *time.Time
	Granularity  string
	UserID       *domain.ID
	InstanceID   *domain.ID
	ServerID     *domain.ID
	AnomalyRatio float64
	MinBytes     int64
}

type TrafficPoint struct {
	BucketStart time.Time `json:"bucket_start"`
	TxBytes     int64     `json:"tx_bytes"`
	RxBytes     int64     `json:"rx_bytes"`
	TotalBytes  int64     `json:"total_bytes"`
	AverageBps  float64   `json:"average_bytes_per_second"`
}

type TrafficRankItem struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	TxBytes    int64   `json:"tx_bytes"`
	RxBytes    int64   `json:"rx_bytes"`
	TotalBytes int64   `json:"total_bytes"`
	Share      float64 `json:"share"`
}

type TrafficHeatmapCell struct {
	Weekday    int   `json:"weekday"`
	Hour       int   `json:"hour"`
	TotalBytes int64 `json:"total_bytes"`
}

type TrafficAnomaly struct {
	Type     string    `json:"type"`
	Bucket   time.Time `json:"bucket"`
	Value    int64     `json:"value_bytes"`
	Baseline int64     `json:"baseline_bytes"`
	Ratio    float64   `json:"ratio"`
	Severity string    `json:"severity"`
	Evidence string    `json:"evidence"`
}

type TrafficForecast struct {
	Method                string  `json:"method"`
	Assumptions           string  `json:"assumptions"`
	ObservedDays          float64 `json:"observed_days"`
	AverageBytesPerDay    float64 `json:"average_bytes_per_day"`
	ProjectedMonthlyBytes int64   `json:"projected_monthly_bytes"`
	IsEstimate            bool    `json:"is_estimate"`
}

type TrafficAnalyticsView struct {
	From                  time.Time            `json:"from"`
	To                    time.Time            `json:"to"`
	Granularity           string               `json:"granularity"`
	TotalTxBytes          int64                `json:"total_tx_bytes"`
	TotalRxBytes          int64                `json:"total_rx_bytes"`
	TotalBytes            int64                `json:"total_bytes"`
	UploadBytes           int64                `json:"upload_bytes"`
	DownloadBytes         int64                `json:"download_bytes"`
	PeakBytesPerSecond    float64              `json:"peak_bytes_per_second"`
	AverageBytesPerSecond float64              `json:"average_bytes_per_second"`
	CurrentUploadBps      float64              `json:"current_upload_bytes_per_second"`
	CurrentDownloadBps    float64              `json:"current_download_bytes_per_second"`
	Series                []TrafficPoint       `json:"series"`
	TopUsers              []TrafficRankItem    `json:"top_users"`
	TopInstances          []TrafficRankItem    `json:"top_instances"`
	ServerComparison      []TrafficRankItem    `json:"server_comparison"`
	Heatmap               []TrafficHeatmapCell `json:"heatmap"`
	Forecast              TrafficForecast      `json:"forecast"`
	Anomalies             []TrafficAnomaly     `json:"anomalies"`
}

func normalizeAnalyticsRange(from, to *time.Time, now time.Time) (time.Time, time.Time, error) {
	end := now.UTC()
	start := end.Add(-7 * 24 * time.Hour)
	if to != nil {
		end = to.UTC()
	}
	if from != nil {
		start = from.UTC()
	}
	if end.Before(start) {
		return time.Time{}, time.Time{}, domain.ValidationError("to", "must not be before from")
	}
	if end.Sub(start) > 366*24*time.Hour {
		return time.Time{}, time.Time{}, domain.ValidationError("from", "time range must be at most 366 days")
	}
	return start, end, nil
}

func (s *Service) TrafficAnalytics(ctx context.Context, principal *Principal, q TrafficAnalyticsQuery) (TrafficAnalyticsView, error) {
	var out TrafficAnalyticsView
	if err := s.Authorize(ctx, principal, "usage:read"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	now := s.now()
	start, end, err := normalizeAnalyticsRange(q.From, q.To, now)
	if err != nil {
		return out, err
	}
	granularity := strings.ToLower(strings.TrimSpace(q.Granularity))
	if granularity == "" {
		granularity = "day"
	}
	if granularity != "hour" && granularity != "day" {
		return out, domain.ValidationError("granularity", "must be hour or day")
	}
	if q.AnomalyRatio <= 0 {
		q.AnomalyRatio = 3.0
	}
	if q.AnomalyRatio < 1.5 || q.AnomalyRatio > 100 {
		return out, domain.ValidationError("anomaly_ratio", "must be between 1.5 and 100")
	}
	if q.MinBytes <= 0 {
		q.MinBytes = 1 << 20
	}
	rows, err := s.store.Accounting().QueryUsageBuckets(ctx, scope, domain.UsageFilter{
		UserID: q.UserID, ServerID: q.ServerID, InstanceID: q.InstanceID, From: &start, To: &end,
	})
	if err != nil {
		return out, err
	}
	instances, err := s.store.Instances().List(ctx, scope, 500)
	if err != nil {
		return out, err
	}
	instMap := make(map[domain.ID]domain.HysteriaInstance, len(instances))
	for _, inst := range instances {
		instMap[inst.ID] = inst
	}
	serverNames := map[domain.ID]string{}
	if local, err := s.ListLocalServers(ctx, principal); err == nil {
		for _, server := range local {
			serverNames[domain.ID(server.ServerID)] = server.Name
		}
	}
	seriesMap := map[time.Time]*TrafficPoint{}
	userAgg := map[domain.ID]*TrafficRankItem{}
	instAgg := map[domain.ID]*TrafficRankItem{}
	serverAgg := map[domain.ID]*TrafficRankItem{}
	heatmap := map[[2]int]int64{}
	var totalTx, totalRx int64
	for _, row := range rows {
		totalTx += row.TxBytes
		totalRx += row.RxBytes
		total := row.TxBytes + row.RxBytes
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
		point.TotalBytes += total
		u := userAgg[row.UserID]
		if u == nil {
			u = &TrafficRankItem{ID: string(row.UserID)}
			userAgg[row.UserID] = u
		}
		u.TxBytes += row.TxBytes
		u.RxBytes += row.RxBytes
		u.TotalBytes += total
		inst := instMap[row.InstanceID]
		ia := instAgg[row.InstanceID]
		if ia == nil {
			name := string(row.InstanceID)
			if inst.Name != "" {
				name = inst.Name
			}
			ia = &TrafficRankItem{ID: string(row.InstanceID), Name: name}
			instAgg[row.InstanceID] = ia
		}
		ia.TxBytes += row.TxBytes
		ia.RxBytes += row.RxBytes
		ia.TotalBytes += total
		if inst.ServerID != "" {
			sa := serverAgg[inst.ServerID]
			if sa == nil {
				name := serverNames[inst.ServerID]
				if name == "" {
					name = string(inst.ServerID)
				}
				sa = &TrafficRankItem{ID: string(inst.ServerID), Name: name}
				serverAgg[inst.ServerID] = sa
			}
			sa.TxBytes += row.TxBytes
			sa.RxBytes += row.RxBytes
			sa.TotalBytes += total
		}
		// Heatmap uses UTC weekday/hour from hourly bucket rows.
		hourBucket := row.BucketStart.UTC().Truncate(time.Hour)
		key := [2]int{int(hourBucket.Weekday()), hourBucket.Hour()}
		heatmap[key] += total
	}
	out.From = start
	out.To = end
	out.Granularity = granularity
	out.TotalTxBytes = totalTx
	out.TotalRxBytes = totalRx
	out.TotalBytes = totalTx + totalRx
	out.UploadBytes = totalTx
	out.DownloadBytes = totalRx
	out.Series = make([]TrafficPoint, 0, len(seriesMap))
	bucketSeconds := 3600.0
	if granularity == "day" {
		bucketSeconds = 86400.0
	}
	for _, point := range seriesMap {
		point.AverageBps = float64(point.TotalBytes) / bucketSeconds
		if point.AverageBps > out.PeakBytesPerSecond {
			out.PeakBytesPerSecond = point.AverageBps
		}
		out.Series = append(out.Series, *point)
	}
	sort.Slice(out.Series, func(i, j int) bool { return out.Series[i].BucketStart.Before(out.Series[j].BucketStart) })
	observedSeconds := end.Sub(start).Seconds()
	if observedSeconds > 0 {
		out.AverageBytesPerSecond = float64(out.TotalBytes) / observedSeconds
	}
	// Real-time rates from accepted events in the last 60 seconds.
	recentStart := now.Add(-time.Minute)
	if tx, rx, err := s.store.Accounting().UsageDirectionTotals(ctx, scope, &recentStart, &now); err == nil {
		out.CurrentUploadBps = float64(tx) / 60.0
		out.CurrentDownloadBps = float64(rx) / 60.0
	}
	// Rank users with names.
	rankUsers := make([]TrafficRankItem, 0, len(userAgg))
	for id, item := range userAgg {
		if user, err := s.store.Users().Get(ctx, scope, id); err == nil {
			item.Name = user.Username
		} else {
			item.Name = string(id)
		}
		if out.TotalBytes > 0 {
			item.Share = float64(item.TotalBytes) / float64(out.TotalBytes)
		}
		rankUsers = append(rankUsers, *item)
	}
	out.TopUsers = topRanks(rankUsers, 10)
	out.TopInstances = topRanks(mapValues(instAgg), 10)
	out.ServerComparison = topRanks(mapValues(serverAgg), 20)
	for key, value := range heatmap {
		out.Heatmap = append(out.Heatmap, TrafficHeatmapCell{Weekday: key[0], Hour: key[1], TotalBytes: value})
	}
	sort.Slice(out.Heatmap, func(i, j int) bool {
		if out.Heatmap[i].Weekday != out.Heatmap[j].Weekday {
			return out.Heatmap[i].Weekday < out.Heatmap[j].Weekday
		}
		return out.Heatmap[i].Hour < out.Heatmap[j].Hour
	})
	if out.Heatmap == nil {
		out.Heatmap = []TrafficHeatmapCell{}
	}
	observedDays := observedSeconds / 86400.0
	if observedDays < 1 {
		observedDays = 1
	}
	avgPerDay := float64(out.TotalBytes) / observedDays
	out.Forecast = TrafficForecast{
		Method: "linear_recent_average", IsEstimate: true,
		Assumptions:           "Projection uses total accepted traffic in the selected window divided by observed days, multiplied by 30; it assumes similar future usage and is an estimate, not a guarantee.",
		ObservedDays:          math.Round(observedDays*100) / 100,
		AverageBytesPerDay:    avgPerDay,
		ProjectedMonthlyBytes: int64(avgPerDay * 30),
	}
	out.Anomalies = detectTrafficAnomalies(out.Series, q.AnomalyRatio, q.MinBytes)
	return out, nil
}

func mapValues(m map[domain.ID]*TrafficRankItem) []TrafficRankItem {
	out := make([]TrafficRankItem, 0, len(m))
	for _, v := range m {
		out = append(out, *v)
	}
	return out
}

func topRanks(items []TrafficRankItem, limit int) []TrafficRankItem {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].TotalBytes != items[j].TotalBytes {
			return items[i].TotalBytes > items[j].TotalBytes
		}
		return items[i].ID < items[j].ID
	})
	if len(items) > limit {
		items = items[:limit]
	}
	if items == nil {
		items = []TrafficRankItem{}
	}
	return items
}

func detectTrafficAnomalies(series []TrafficPoint, ratioThreshold float64, minBytes int64) []TrafficAnomaly {
	out := []TrafficAnomaly{}
	if len(series) < 4 {
		return out
	}
	for i := 3; i < len(series); i++ {
		var baselineSum int64
		for j := 0; j < 3; j++ {
			baselineSum += series[i-1-j].TotalBytes
		}
		baseline := baselineSum / 3
		value := series[i].TotalBytes
		if value < minBytes || baseline <= 0 {
			continue
		}
		ratio := float64(value) / float64(baseline)
		if ratio < ratioThreshold {
			continue
		}
		severity := "warning"
		if ratio >= ratioThreshold*2 {
			severity = "critical"
		}
		out = append(out, TrafficAnomaly{
			Type: "traffic_spike", Bucket: series[i].BucketStart, Value: value, Baseline: baseline, Ratio: math.Round(ratio*100) / 100,
			Severity: severity, Evidence: "bucket traffic exceeded 3-bucket baseline by configured ratio threshold",
		})
		if len(out) >= 20 {
			break
		}
	}
	return out
}

type QuotaForecastItem struct {
	QuotaID                string     `json:"quota_id"`
	Period                 string     `json:"period"`
	LimitBytes             int64      `json:"limit_bytes"`
	UsedBytes              int64      `json:"used_bytes"`
	ReservedBytes          int64      `json:"reserved_bytes"`
	RemainingBytes         int64      `json:"remaining_bytes"`
	Action                 string     `json:"action"`
	AverageBytesPerDay     float64    `json:"average_bytes_per_day"`
	EstimatedDaysRemaining *float64   `json:"estimated_days_remaining,omitempty"`
	EstimatedExhaustionAt  *time.Time `json:"estimated_exhaustion_at,omitempty"`
	Exhausted              bool       `json:"exhausted"`
	IsEstimate             bool       `json:"is_estimate"`
	Assumptions            string     `json:"assumptions"`
}

func (s *Service) QuotaForecast(ctx context.Context, principal *Principal, userID domain.ID) ([]QuotaForecastItem, error) {
	if err := s.Authorize(ctx, principal, "user:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	from := now.Add(-7 * 24 * time.Hour)
	out := []QuotaForecastItem{}
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		user, err := tx.Users().Get(ctx, scope, userID)
		if err != nil {
			return err
		}
		eval, err := s.evaluateUserQuotasTx(ctx, tx, scope, user, 0, now)
		if err != nil {
			return err
		}
		used7d, err := tx.Accounting().UsageBytes(ctx, scope, userID, &from, &now)
		if err != nil {
			return err
		}
		avgPerDay := float64(used7d) / 7.0
		for _, state := range eval.Decision.States {
			item := QuotaForecastItem{
				QuotaID: string(state.Quota.ID), Period: string(state.Quota.Period), LimitBytes: state.Quota.LimitBytes,
				UsedBytes: state.UsedBytes, ReservedBytes: state.ReservedBytes, RemainingBytes: state.Remaining,
				Action: string(state.Quota.Action), AverageBytesPerDay: math.Round(avgPerDay*100) / 100,
				Exhausted: state.Exhausted, IsEstimate: true,
				Assumptions: "Average uses accepted traffic over the last 7 days; projection assumes similar future usage and is an estimate, not a guarantee.",
			}
			if avgPerDay > 0 && state.Remaining > 0 {
				days := float64(state.Remaining) / avgPerDay
				item.EstimatedDaysRemaining = &days
				eta := now.Add(time.Duration(days * float64(24*time.Hour)))
				item.EstimatedExhaustionAt = &eta
			}
			out = append(out, item)
		}
		return nil
	})
	return out, err
}

// --- reconciliation center ---

type ReconciliationView struct {
	OpenGaps       int                           `json:"open_gaps"`
	ReconciledGaps int                           `json:"reconciled_gaps"`
	Gaps           []domain.AccountingGap        `json:"gaps"`
	Conflicts      []domain.OfflineConflict      `json:"conflicts"`
	Checkpoints    []domain.AccountingCheckpoint `json:"checkpoints"`
	Note           string                        `json:"note"`
}

func (s *Service) ReconciliationSummary(ctx context.Context, principal *Principal, limit int) (ReconciliationView, error) {
	var out ReconciliationView
	if err := s.Authorize(ctx, principal, "usage:read"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	gaps, err := s.store.Accounting().ListGaps(ctx, scope, nil, limit)
	if err != nil {
		return out, err
	}
	for _, gap := range gaps {
		if gap.Status == domain.GapOpen {
			out.OpenGaps++
		} else {
			out.ReconciledGaps++
		}
	}
	if gaps == nil {
		gaps = []domain.AccountingGap{}
	}
	out.Gaps = gaps
	conflicts, err := s.store.Accounting().ListOfflineConflicts(ctx, scope, limit)
	if err != nil {
		return out, err
	}
	if conflicts == nil {
		conflicts = []domain.OfflineConflict{}
	}
	out.Conflicts = conflicts
	checkpoints, err := s.store.Accounting().ListCheckpoints(ctx, scope, limit)
	if err != nil {
		return out, err
	}
	if checkpoints == nil {
		checkpoints = []domain.AccountingCheckpoint{}
	}
	out.Checkpoints = checkpoints
	out.Note = "Accounting gaps require evidence-based reconciliation; missing bytes are never displayed as zero and no arbitrary usage editing is provided."
	return out, nil
}

package app

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
)

// QuotaInput describes one quota definition in a user quota replacement.
type QuotaInput struct {
	Period      string `json:"period"`
	LimitBytes  int64  `json:"limit_bytes"`
	ResetAnchor string `json:"reset_anchor"`
	Action      string `json:"action"`
	Enabled     *bool  `json:"enabled,omitempty"`
}

type quotaSpec struct {
	period      domain.QuotaPeriod
	limit       int64
	anchor      time.Time
	action      domain.QuotaAction
	enabled     bool
	anchorInput string
}

func parseQuotaInputs(inputs []QuotaInput) ([]quotaSpec, error) {
	if len(inputs) > 16 {
		return nil, domain.ValidationError("quotas", "too many quota definitions")
	}
	parsed := make([]quotaSpec, 0, len(inputs))
	seenPeriod := map[domain.QuotaPeriod]bool{}
	for _, in := range inputs {
		period := domain.QuotaPeriod(strings.ToLower(strings.TrimSpace(in.Period)))
		if !period.Valid() {
			return nil, domain.ValidationError("period", "must be daily, weekly, monthly or total")
		}
		if seenPeriod[period] {
			return nil, domain.ValidationError("period", "duplicate quota period")
		}
		seenPeriod[period] = true
		if in.LimitBytes < 0 {
			return nil, domain.ValidationError("limit_bytes", "must be >= 0")
		}
		action := domain.QuotaAction(strings.ToLower(strings.TrimSpace(in.Action)))
		if action == "" {
			action = domain.QuotaActionBlockAuth
		}
		if !action.Valid() {
			return nil, domain.ValidationError("action", "must be disable, block_auth or notify_only")
		}
		anchorRaw := strings.TrimSpace(in.ResetAnchor)
		if anchorRaw == "" {
			anchorRaw = "1970-01-01T00:00:00Z"
		}
		anchor, parseErr := domain.ParseResetAnchor(anchorRaw)
		if parseErr != nil {
			return nil, parseErr
		}
		enabled := true
		if in.Enabled != nil {
			enabled = *in.Enabled
		}
		parsed = append(parsed, quotaSpec{period: period, limit: in.LimitBytes, anchor: anchor, action: action, enabled: enabled, anchorInput: anchorRaw})
	}
	return parsed, nil
}

func (s *Service) createUserQuotasTx(ctx context.Context, tx store.Store, scope domain.TenantScope, principal *Principal, userID domain.ID, specs []quotaSpec, now time.Time) ([]domain.TrafficQuota, error) {
	out := make([]domain.TrafficQuota, 0, len(specs))
	for _, p := range specs {
		id, err := s.nextID()
		if err != nil {
			return nil, err
		}
		q := domain.TrafficQuota{
			ID: id, TenantID: scope.TenantID, SubjectType: domain.QuotaSubjectUser, SubjectID: userID,
			Period: p.period, LimitBytes: p.limit, ResetAnchor: p.anchor, Action: p.action, Enabled: p.enabled,
			CreatedAt: now, UpdatedAt: now, Version: 1,
		}
		if err := q.Validate(); err != nil {
			return nil, err
		}
		if err := tx.Accounting().CreateQuota(ctx, scope, q); err != nil {
			return nil, err
		}
		if _, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "quota.created", ResourceType: "traffic_quota", ResourceID: stringPtr(string(q.ID)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
				"user_id": string(userID), "period": string(q.Period), "limit_bytes": q.LimitBytes,
				"reset_anchor": domain.FormatResetAnchor(q.ResetAnchor), "action": string(q.Action), "enabled": q.Enabled,
			}),
		}); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, nil
}

// QuotaView is the API-safe quota representation with parsed UTC anchor.
type QuotaView struct {
	ID          string    `json:"id"`
	SubjectType string    `json:"subject_type"`
	SubjectID   string    `json:"subject_id"`
	Period      string    `json:"period"`
	LimitBytes  int64     `json:"limit_bytes"`
	ResetAnchor time.Time `json:"reset_anchor"`
	Action      string    `json:"action"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Version     int64     `json:"version"`
}

func quotaView(q domain.TrafficQuota) QuotaView {
	return QuotaView{
		ID: string(q.ID), SubjectType: string(q.SubjectType), SubjectID: string(q.SubjectID),
		Period: string(q.Period), LimitBytes: q.LimitBytes, ResetAnchor: q.ResetAnchor.UTC(),
		Action: string(q.Action), Enabled: q.Enabled, CreatedAt: q.CreatedAt, UpdatedAt: q.UpdatedAt, Version: q.Version,
	}
}

// UserUsageView reports raw accepted usage and per-quota effective usage.
type UserUsageView struct {
	UserID        string                   `json:"user_id"`
	AcceptedTx    int64                    `json:"accepted_tx_bytes"`
	AcceptedRx    int64                    `json:"accepted_rx_bytes"`
	AcceptedTotal int64                    `json:"accepted_total_bytes"`
	EventCount    int64                    `json:"event_count"`
	ReservedBytes int64                    `json:"reserved_bytes"`
	Quotas        []domain.QuotaUsageState `json:"quotas"`
	Resets        []domain.UsageReset      `json:"resets"`
	Online        []domain.OnlineSession   `json:"online,omitempty"`
}

// GetUserQuotas returns all quota rows for a user subject.
func (s *Service) GetUserQuotas(ctx context.Context, principal *Principal, userID domain.ID) ([]QuotaView, error) {
	if err := s.Authorize(ctx, principal, "user:read"); err != nil {
		if err2 := s.Authorize(ctx, principal, "quota:write"); err2 != nil {
			return nil, err2
		}
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.Users().Get(ctx, scope, userID); err != nil {
		return nil, err
	}
	rows, err := s.store.Accounting().ListQuotasBySubject(ctx, scope, domain.QuotaSubjectUser, userID)
	if err != nil {
		return nil, err
	}
	out := make([]QuotaView, 0, len(rows))
	for _, q := range rows {
		out = append(out, quotaView(q))
	}
	return out, nil
}

// ReplaceUserQuotas atomically replaces the enabled user-subject quotas. Limit
// changes/overrides and quota deletions are audited. Held reservations are
// never released by quota updates or resets.
func (s *Service) ReplaceUserQuotas(ctx context.Context, principal *Principal, userID domain.ID, inputs []QuotaInput) ([]QuotaView, error) {
	if err := s.Authorize(ctx, principal, "quota:write"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	parsed, err := parseQuotaInputs(inputs)
	if err != nil {
		return nil, err
	}
	seenPeriod := map[domain.QuotaPeriod]bool{}
	for _, p := range parsed {
		seenPeriod[p.period] = true
	}
	now := s.now()
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		user, err := tx.Users().Get(ctx, scope, userID)
		if err != nil {
			return err
		}
		if user.Status == domain.UserDeleted {
			return domain.ConflictError("deleted user quota cannot be changed")
		}
		existing, err := tx.Accounting().ListQuotasBySubject(ctx, scope, domain.QuotaSubjectUser, userID)
		if err != nil {
			return err
		}
		byPeriod := map[domain.QuotaPeriod]domain.TrafficQuota{}
		for _, q := range existing {
			if q.Enabled {
				byPeriod[q.Period] = q
			}
		}
		newQuotas := make([]domain.TrafficQuota, 0, len(parsed))
		for _, p := range parsed {
			if old, ok := byPeriod[p.period]; ok {
				old.LimitBytes = p.limit
				old.ResetAnchor = p.anchor
				old.Action = p.action
				old.Enabled = p.enabled
				old.UpdatedAt = now
				if err := old.Validate(); err != nil {
					return err
				}
				if err := tx.Accounting().UpdateQuota(ctx, scope, old); err != nil {
					return err
				}
				if _, err := s.auditTx(ctx, tx, domain.AuditAppend{
					TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
					Action: "quota.updated", ResourceType: "traffic_quota", ResourceID: stringPtr(string(old.ID)),
					Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
						"user_id": string(userID), "period": string(old.Period), "limit_bytes": old.LimitBytes,
						"reset_anchor": domain.FormatResetAnchor(old.ResetAnchor), "action": string(old.Action), "enabled": old.Enabled,
					}),
				}); err != nil {
					return err
				}
				newQuotas = append(newQuotas, old)
				continue
			}
			id, err := s.nextID()
			if err != nil {
				return err
			}
			q := domain.TrafficQuota{
				ID: id, TenantID: scope.TenantID, SubjectType: domain.QuotaSubjectUser, SubjectID: userID,
				Period: p.period, LimitBytes: p.limit, ResetAnchor: p.anchor, Action: p.action, Enabled: p.enabled,
				CreatedAt: now, UpdatedAt: now, Version: 1,
			}
			if q.Enabled {
				if err := tx.Accounting().CreateQuota(ctx, scope, q); err != nil {
					return err
				}
			} else {
				if err := tx.Accounting().CreateQuota(ctx, scope, q); err != nil {
					return err
				}
			}
			if _, err := s.auditTx(ctx, tx, domain.AuditAppend{
				TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
				Action: "quota.created", ResourceType: "traffic_quota", ResourceID: stringPtr(string(q.ID)),
				Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
					"user_id": string(userID), "period": string(q.Period), "limit_bytes": q.LimitBytes,
					"reset_anchor": domain.FormatResetAnchor(q.ResetAnchor), "action": string(q.Action), "enabled": q.Enabled,
				}),
			}); err != nil {
				return err
			}
			newQuotas = append(newQuotas, q)
		}
		for period, old := range byPeriod {
			if seenPeriod[period] {
				continue
			}
			if err := tx.Accounting().DisableQuota(ctx, scope, old.ID, now); err != nil {
				return err
			}
			if _, err := s.auditTx(ctx, tx, domain.AuditAppend{
				TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
				Action: "quota.disabled", ResourceType: "traffic_quota", ResourceID: stringPtr(string(old.ID)),
				Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
					"user_id": string(userID), "period": string(old.Period), "reason": "replaced",
				}),
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.triggerAuthdSync()
	return s.GetUserQuotas(ctx, principal, userID)
}

// quotaUsedBytesTx computes accepted usage for one quota's current window,
// applying the latest audited reset marker inside that window.
func (s *Service) quotaUsedBytesTx(ctx context.Context, tx store.Store, scope domain.TenantScope, userID domain.ID, quota domain.TrafficQuota, now time.Time) (int64, *time.Time, *time.Time, error) {
	windowStart, windowEnd, err := domain.QuotaWindowFor(quota.Period, quota.ResetAnchor, now)
	if err != nil {
		return 0, nil, nil, err
	}
	resetAt, err := tx.Accounting().LatestUsageReset(ctx, scope, userID)
	if err != nil {
		return 0, nil, nil, err
	}
	var startPtr, endPtr *time.Time
	if quota.Period == domain.QuotaTotal {
		if resetAt != nil {
			effective := resetAt.Add(time.Nanosecond)
			startPtr = &effective
		}
	} else {
		effectiveStart := windowStart
		if resetAt != nil && !resetAt.Before(effectiveStart) {
			effectiveStart = resetAt.Add(time.Nanosecond)
		}
		startPtr = &effectiveStart
		endPtr = &windowEnd
	}
	used, err := tx.Accounting().UsageBytes(ctx, scope, userID, startPtr, endPtr)
	if err != nil {
		return 0, nil, nil, err
	}
	if quota.Period == domain.QuotaTotal {
		return used, nil, nil, nil
	}
	return used, &windowStart, &windowEnd, nil
}

type quotaEvaluation struct {
	Decision domain.QuotaDecision
	Quotas   []domain.TrafficQuota
	Usage    map[domain.ID]int64
	Reserved int64
}

func (s *Service) evaluateUserQuotasTx(ctx context.Context, tx store.Store, scope domain.TenantScope, user domain.ClientUser, requestedReservation int64, now time.Time) (quotaEvaluation, error) {
	var eval quotaEvaluation
	quotas, err := tx.Accounting().ListEnabledQuotasForUser(ctx, scope, user.ID, user.AccessProfileID)
	if err != nil {
		return eval, err
	}
	eval.Quotas = quotas
	usage := make(map[domain.ID]int64, len(quotas))
	for _, q := range quotas {
		used, _, _, err := s.quotaUsedBytesTx(ctx, tx, scope, user.ID, q, now)
		if err != nil {
			return eval, err
		}
		usage[q.ID] = used
	}
	reserved, err := tx.Accounting().SumReservations(ctx, scope, user.ID)
	if err != nil {
		return eval, err
	}
	decision, err := domain.EvaluateQuotaSet(quotas, usage, reserved, requestedReservation, now)
	if err != nil {
		return eval, err
	}
	eval.Decision = decision
	eval.Usage = usage
	eval.Reserved = reserved
	return eval, nil
}

// GetUserUsage returns accepted usage, per-quota state and recent resets.
func (s *Service) GetUserUsage(ctx context.Context, principal *Principal, userID domain.ID) (UserUsageView, error) {
	var view UserUsageView
	if err := s.Authorize(ctx, principal, "user:read"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	now := s.now()
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		user, err := tx.Users().Get(ctx, scope, userID)
		if err != nil {
			return err
		}
		view.UserID = string(user.ID)
		eval, err := s.evaluateUserQuotasTx(ctx, tx, scope, user, 0, now)
		if err != nil {
			return err
		}
		view.ReservedBytes = eval.Reserved
		view.Quotas = eval.Decision.States
		if view.Quotas == nil {
			view.Quotas = []domain.QuotaUsageState{}
		}
		resets, err := tx.Accounting().ListUsageResets(ctx, scope, userID, 50)
		if err != nil {
			return err
		}
		if resets == nil {
			resets = []domain.UsageReset{}
		}
		view.Resets = resets
		online, err := tx.Accounting().ListOnlineSessions(ctx, scope, nil)
		if err != nil {
			return err
		}
		for _, o := range online {
			if o.UserID == userID && o.OnlineCount > 0 {
				view.Online = append(view.Online, o)
			}
		}
		return nil
	})
	if err != nil {
		return view, err
	}
	totals, err := s.store.Usage().Totals(ctx, scope, userID)
	if err != nil {
		return view, err
	}
	view.EventCount = totals.EventCount
	view.AcceptedTx = totals.EventTx
	view.AcceptedRx = totals.EventRx
	total, ok := domain.SafeAddBytes(totals.EventTx, totals.EventRx)
	if !ok {
		return view, domain.NewError(domain.ProblemConstraintViolation, "usage aggregate overflow")
	}
	view.AcceptedTotal = total
	return view, nil
}

// ResetUserUsage records an audited reset marker for current-period quota
// calculations. Raw immutable events are preserved and held/active
// reservations are never released.
func (s *Service) ResetUserUsage(ctx context.Context, principal *Principal, userID domain.ID, reason string) (UserUsageView, error) {
	if err := s.Authorize(ctx, principal, "quota:write"); err != nil {
		return UserUsageView{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return UserUsageView{}, err
	}
	reason = strings.TrimSpace(reason)
	if len(reason) > 512 {
		return UserUsageView{}, domain.ValidationError("reason", "must be <= 512 characters")
	}
	now := s.now()
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		user, err := tx.Users().Get(ctx, scope, userID)
		if err != nil {
			return err
		}
		if user.Status == domain.UserDeleted {
			return domain.ConflictError("deleted user usage cannot be reset")
		}
		if err := tx.Accounting().LockUser(ctx, scope, userID); err != nil {
			return err
		}
		totals, err := tx.Usage().Totals(ctx, scope, userID)
		if err != nil {
			return err
		}
		prior, ok := domain.SafeAddBytes(totals.EventTx, totals.EventRx)
		if !ok {
			return domain.NewError(domain.ProblemConstraintViolation, "usage aggregate overflow")
		}
		resetID, err := s.nextID()
		if err != nil {
			return err
		}
		reset := domain.UsageReset{
			ID: resetID, TenantID: scope.TenantID, UserID: userID, ResetAt: now,
			PriorUsedBytes: prior, Reason: reason, CreatedAt: now,
		}
		if principal != nil {
			if actor := principal.ActorID(); actor != nil {
				reset.ActorID = *actor
			}
		}
		if err := tx.Accounting().InsertUsageReset(ctx, scope, reset); err != nil {
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "user.usage.reset", ResourceType: "client_user", ResourceID: stringPtr(string(userID)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
				"username": user.Username, "prior_used_bytes": prior, "reason": reason,
				"reset_at": now.UTC().Format(time.RFC3339Nano), "reservations_released": false,
			}),
		})
		return err
	})
	if err != nil {
		return UserUsageView{}, err
	}
	s.triggerAuthdSync()
	return s.GetUserUsage(ctx, principal, userID)
}

// UsageQuery filters aggregated usage output.
type UsageQuery struct {
	UserID       *domain.ID
	ServerID     *domain.ID
	InstanceID   *domain.ID
	From         *time.Time
	To           *time.Time
	Granularity  string // hour|day|month|total
	IncludeTotal bool
}

func normalizeUsageGranularity(raw string) (string, error) {
	g := strings.ToLower(strings.TrimSpace(raw))
	if g == "" {
		g = "hour"
	}
	switch g {
	case "hour", "day", "month", "total":
		return g, nil
	default:
		return "", domain.ValidationError("granularity", "must be hour, day, month or total")
	}
}

func aggregateBucketStart(t time.Time, granularity string) time.Time {
	t = t.UTC()
	switch granularity {
	case "day":
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	case "month":
		return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	default:
		return t.UTC().Truncate(time.Hour)
	}
}

// QueryUsage returns integer-byte aggregated usage across user/instance/time.
func (s *Service) QueryUsage(ctx context.Context, principal *Principal, q UsageQuery) ([]domain.UsageAggregate, error) {
	if err := s.Authorize(ctx, principal, "usage:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	granularity, err := normalizeUsageGranularity(q.Granularity)
	if err != nil {
		return nil, err
	}
	if q.From != nil && q.To != nil && q.To.Before(*q.From) {
		return nil, domain.ValidationError("to", "must not be before from")
	}
	rows, err := s.store.Accounting().QueryUsageBuckets(ctx, scope, domain.UsageFilter{
		UserID: q.UserID, ServerID: q.ServerID, InstanceID: q.InstanceID, From: q.From, To: q.To,
	})
	if err != nil {
		return nil, err
	}
	type key struct {
		bucket     time.Time
		userID     domain.ID
		instanceID domain.ID
	}
	if granularity == "total" {
		var tx, rx int64
		for _, row := range rows {
			var ok bool
			if tx, ok = domain.SafeAddBytes(tx, row.TxBytes); !ok {
				return nil, domain.NewError(domain.ProblemConstraintViolation, "usage aggregate overflow")
			}
			if rx, ok = domain.SafeAddBytes(rx, row.RxBytes); !ok {
				return nil, domain.NewError(domain.ProblemConstraintViolation, "usage aggregate overflow")
			}
		}
		total, ok := domain.SafeAddBytes(tx, rx)
		if !ok {
			return nil, domain.NewError(domain.ProblemConstraintViolation, "usage aggregate overflow")
		}
		if q.UserID != nil {
			return []domain.UsageAggregate{{UserID: *q.UserID, TxBytes: tx, RxBytes: rx, TotalBytes: total}}, nil
		}
		if q.InstanceID != nil {
			return []domain.UsageAggregate{{InstanceID: *q.InstanceID, TxBytes: tx, RxBytes: rx, TotalBytes: total}}, nil
		}
		return []domain.UsageAggregate{{TxBytes: tx, RxBytes: rx, TotalBytes: total}}, nil
	}
	aggregated := map[key]*domain.UsageAggregate{}
	order := []key{}
	for _, row := range rows {
		k := key{bucket: aggregateBucketStart(row.BucketStart, granularity), userID: row.UserID, instanceID: row.InstanceID}
		agg, ok := aggregated[k]
		if !ok {
			agg = &domain.UsageAggregate{BucketStart: k.bucket, UserID: row.UserID, InstanceID: row.InstanceID}
			aggregated[k] = agg
			order = append(order, k)
		}
		var addOK bool
		if agg.TxBytes, addOK = domain.SafeAddBytes(agg.TxBytes, row.TxBytes); !addOK {
			return nil, domain.NewError(domain.ProblemConstraintViolation, "usage aggregate overflow")
		}
		if agg.RxBytes, addOK = domain.SafeAddBytes(agg.RxBytes, row.RxBytes); !addOK {
			return nil, domain.NewError(domain.ProblemConstraintViolation, "usage aggregate overflow")
		}
	}
	out := make([]domain.UsageAggregate, 0, len(order))
	for _, k := range order {
		agg := aggregated[k]
		total, ok := domain.SafeAddBytes(agg.TxBytes, agg.RxBytes)
		if !ok {
			return nil, domain.NewError(domain.ProblemConstraintViolation, "usage aggregate overflow")
		}
		agg.TotalBytes = total
		out = append(out, *agg)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].BucketStart.Equal(out[j].BucketStart) {
			return out[i].BucketStart.Before(out[j].BucketStart)
		}
		if out[i].UserID != out[j].UserID {
			return out[i].UserID < out[j].UserID
		}
		return out[i].InstanceID < out[j].InstanceID
	})
	if len(out) == 0 {
		out = []domain.UsageAggregate{}
	}
	return out, nil
}

// ExportUsage renders aggregated usage as JSON or CSV without any secrets.
func (s *Service) ExportUsage(ctx context.Context, principal *Principal, q UsageQuery, format string) (string, []byte, error) {
	rows, err := s.QueryUsage(ctx, principal, q)
	if err != nil {
		return "", nil, err
	}
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" || format == "json" {
		data, err := json.Marshal(map[string]any{"items": rows})
		return "application/json", data, err
	}
	if format != "csv" {
		return "", nil, domain.ValidationError("format", "must be json or csv")
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"bucket_start", "user_id", "instance_id", "tx_bytes", "rx_bytes", "total_bytes"})
	for _, row := range rows {
		bucket := ""
		if !row.BucketStart.IsZero() {
			bucket = row.BucketStart.UTC().Format(time.RFC3339Nano)
		}
		_ = w.Write([]string{bucket, string(row.UserID), string(row.InstanceID),
			strconv.FormatInt(row.TxBytes, 10), strconv.FormatInt(row.RxBytes, 10), strconv.FormatInt(row.TotalBytes, 10)})
	}
	w.Flush()
	return "text/csv; charset=utf-8", []byte(b.String()), w.Error()
}

// ListAccountingGaps returns durable gaps, including resolved evidence.
func (s *Service) ListAccountingGaps(ctx context.Context, principal *Principal, status string, limit int) ([]domain.AccountingGap, error) {
	if err := s.Authorize(ctx, principal, "usage:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	var filter *domain.AccountingGapStatus
	if strings.TrimSpace(status) != "" {
		v := domain.AccountingGapStatus(strings.ToLower(strings.TrimSpace(status)))
		if !v.Valid() {
			return nil, domain.ValidationError("status", "must be open or reconciled")
		}
		filter = &v
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.store.Accounting().ListGaps(ctx, scope, filter, limit)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []domain.AccountingGap{}
	}
	return rows, nil
}

// ResolveAccountingGap closes an open gap only with explicit evidence and an
// immutable audit record. It never changes usage bytes or deletes gaps.
func (s *Service) ResolveAccountingGap(ctx context.Context, principal *Principal, gapID domain.ID, resolution, evidenceSHA256 string) (domain.AccountingGap, error) {
	if err := s.Authorize(ctx, principal, "usage:read"); err != nil {
		return domain.AccountingGap{}, err
	}
	if err := s.Authorize(ctx, principal, "audit:read"); err != nil {
		// Closure is a state-changing accounting correction; require quota:write too.
		if err2 := s.Authorize(ctx, principal, "quota:write"); err2 != nil {
			return domain.AccountingGap{}, err2
		}
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.AccountingGap{}, err
	}
	resolution = strings.TrimSpace(resolution)
	evidenceSHA256 = strings.ToLower(strings.TrimSpace(evidenceSHA256))
	if resolution == "" || len(resolution) > 1024 {
		return domain.AccountingGap{}, domain.ValidationError("resolution", "must be 1-1024 characters")
	}
	if err := domain.ValidateSHA256Hex("evidence_sha256", evidenceSHA256); err != nil {
		return domain.AccountingGap{}, err
	}
	resolvedBy := ""
	if principal != nil {
		if actor := principal.ActorID(); actor != nil {
			resolvedBy = *actor
		}
	}
	now := s.now()
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		gap, err := tx.Accounting().GetGap(ctx, scope, gapID)
		if err != nil {
			return err
		}
		if err := tx.Accounting().ResolveGap(ctx, scope, gapID, resolution, evidenceSHA256, resolvedBy, now); err != nil {
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "accounting.gap.reconciled", ResourceType: "accounting_gap", ResourceID: stringPtr(string(gapID)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
				"kind": gap.Kind, "instance_id": idValue(gap.InstanceID), "user_id": idValue(gap.UserID),
				"evidence_sha256": evidenceSHA256, "resolution": resolution, "unknown_bytes_preserved": true,
			}),
		})
		return err
	})
	if err != nil {
		return domain.AccountingGap{}, err
	}
	s.triggerAuthdSync()
	return s.store.Accounting().GetGap(ctx, scope, gapID)
}

func idValue(id *domain.ID) string {
	if id == nil {
		return ""
	}
	return string(*id)
}

// ListInstanceSessions returns Agent-derived online evidence for an instance.
func (s *Service) ListInstanceSessions(ctx context.Context, principal *Principal, instanceID domain.ID) ([]domain.OnlineSession, error) {
	if err := s.Authorize(ctx, principal, "session:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.Instances().Get(ctx, scope, instanceID); err != nil {
		return nil, err
	}
	rows, err := s.store.Accounting().ListOnlineSessions(ctx, scope, &instanceID)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []domain.OnlineSession{}
	}
	return rows, nil
}

// KickUser enqueues internal one-shot /kick tasks for every active instance of
// the tenant. Kick is never a ban; durable auth denial is enforced separately.
func (s *Service) KickUser(ctx context.Context, principal *Principal, userID domain.ID, reason string) ([]domain.OperationTask, error) {
	if err := s.Authorize(ctx, principal, "session:kick"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.Users().Get(ctx, scope, userID); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "manual"
	}
	if len(reason) > 32 {
		return nil, domain.ValidationError("reason", "too long")
	}
	for _, ch := range reason {
		if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-') {
			return nil, domain.ValidationError("reason", "invalid reason token")
		}
	}
	var tasks []domain.OperationTask
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		enqueued, err := s.enqueueKickTasksTx(ctx, tx, scope, nil, userID, reason)
		if err != nil {
			return err
		}
		tasks = enqueued
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "user.kick_requested", ResourceType: "client_user", ResourceID: stringPtr(string(userID)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
				"reason": reason, "tasks": len(tasks), "scope": "user_auth_id_all_connections",
			}),
		})
		return err
	})
	return tasks, err
}

// enqueueKickTasksTx creates tasks using a transaction-bound store.
func (s *Service) enqueueKickTasksTx(ctx context.Context, tx store.Store, scope domain.TenantScope, instanceID *domain.ID, userID domain.ID, reason string) ([]domain.OperationTask, error) {
	local, err := tx.LocalAgents().GetLocalAgent(ctx, scope)
	if err != nil {
		if domain.IsCode(err, domain.ProblemNotFound) {
			return nil, nil
		}
		return nil, err
	}
	instances, err := tx.Instances().List(ctx, scope, 1000)
	if err != nil {
		return nil, err
	}
	var tasks []domain.OperationTask
	for _, inst := range instances {
		if instanceID != nil && inst.ID != *instanceID {
			continue
		}
		if inst.Status == domain.InstanceDecommissioned || inst.Status == domain.InstanceStopped {
			continue
		}
		params, _ := json.Marshal(ops.CoreSessionsKickParams{
			InstanceID: string(inst.ID), InstanceName: inst.Name, AuthIDs: []string{string(userID)},
		})
		_ = reason
		task, err := s.opsEngine.EnqueueOn(ctx, tx, scope, ops.EnqueueInput{
			Type: ops.TaskCoreSessionsKick, TargetType: "session", TargetID: string(inst.ID) + ":" + string(userID),
			ServerID: &local.ServerID, Parameters: string(params),
			MaxAttempts: 2,
			Actor:       ops.Actor{Type: domain.ActorSystem, ID: stringPtr("accounting")},
		})
		if err != nil {
			if domain.IsCode(err, domain.ProblemIdempotencyConflict) || domain.IsCode(err, domain.ProblemConstraintViolation) || domain.IsCode(err, domain.ProblemConflict) {
				continue
			}
			return tasks, err
		}
		tasks = append(tasks, task)
	}
	return tasks, nil
}

// KickInstanceSession enqueues a one-shot /kick for a session ID, which in M7
// is the Core auth ID (client user UUID): all streams of that user on the
// instance are terminated with the documented G-B24 limitation.
func (s *Service) KickInstanceSession(ctx context.Context, principal *Principal, instanceID, sessionID domain.ID) ([]domain.OperationTask, error) {
	if err := s.Authorize(ctx, principal, "session:kick"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.Instances().Get(ctx, scope, instanceID); err != nil {
		return nil, err
	}
	if _, err := s.store.Users().Get(ctx, scope, sessionID); err != nil {
		return nil, err
	}
	var tasks []domain.OperationTask
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		enqueued, err := s.enqueueKickTasksTx(ctx, tx, scope, &instanceID, sessionID, "session")
		if err != nil {
			return err
		}
		tasks = enqueued
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "session.kick_requested", ResourceType: "hysteria_instance", ResourceID: stringPtr(string(instanceID)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
				"session_id": string(sessionID), "auth_id_scope": true, "tasks": len(tasks),
			}),
		})
		return err
	})
	return tasks, err
}

// BuildAccountingTargets returns stats endpoints for all active local
// instances. Secrets are delivered only through the authenticated Agent socket.
func (s *Service) BuildAccountingTargets(ctx context.Context, scope domain.TenantScope) (agentproto.AccountingTargetsResponse, error) {
	var resp agentproto.AccountingTargetsResponse
	if err := scope.Validate(); err != nil {
		return resp, err
	}
	local, err := s.store.LocalAgents().GetLocalAgent(ctx, scope)
	if err != nil {
		if domain.IsCode(err, domain.ProblemNotFound) {
			resp.ServerTime = s.now()
			resp.GeneratedAt = s.now()
			resp.Targets = []agentproto.AccountingTarget{}
			return resp, nil
		}
		return resp, err
	}
	return s.buildAccountingTargetsForServer(ctx, scope, local.ServerID)
}

// BuildAccountingTargetsForAgent serves only instances belonging to the
// authenticated remote Agent's node.
func (s *Service) BuildAccountingTargetsForAgent(ctx context.Context, scope domain.TenantScope, identity domain.LocalAgent) (agentproto.AccountingTargetsResponse, error) {
	if err := scope.Validate(); err != nil {
		return agentproto.AccountingTargetsResponse{}, err
	}
	if identity.TenantID != scope.TenantID || identity.ServerID == "" {
		return agentproto.AccountingTargetsResponse{}, domain.NewError(agentproto.ProblemPermissionDenied, "agent identity mismatch")
	}
	server, err := s.store.Servers().Get(ctx, scope, identity.ServerID)
	if err != nil || server.Kind != domain.ServerKindRemote || server.Status == domain.ServerRevoked || server.RevokedAt != nil {
		return agentproto.AccountingTargetsResponse{}, domain.NewError(agentproto.ProblemPermissionDenied, "node is not active")
	}
	return s.buildAccountingTargetsForServer(ctx, scope, identity.ServerID)
}

func (s *Service) buildAccountingTargetsForServer(ctx context.Context, scope domain.TenantScope, serverID domain.ID) (agentproto.AccountingTargetsResponse, error) {
	var resp agentproto.AccountingTargetsResponse
	instances, err := s.store.Instances().List(ctx, scope, 1000)
	if err != nil {
		return resp, err
	}
	now := s.now()
	targets := make([]agentproto.AccountingTarget, 0, len(instances))
	for _, inst := range instances {
		if inst.TenantID != scope.TenantID || inst.ServerID != serverID || inst.Status == domain.InstanceDecommissioned {
			continue
		}
		revs, err := s.store.Configurations().ListByInstance(ctx, scope, inst.ID)
		if err != nil {
			return resp, err
		}
		var active *domain.ServerConfiguration
		for i := range revs {
			if revs[i].Status == domain.ConfigActive {
				active = &revs[i]
				break
			}
		}
		if active == nil && len(revs) > 0 {
			// Only an active config corresponds to the live Core process.
			continue
		}
		if active == nil {
			continue
		}
		doc, err := s.decryptConfigDocument(ctx, scope, *active)
		if err != nil {
			return resp, err
		}
		listen, secret, err := core.ExtractStatsEndpoint(doc.ConfigYAML)
		if err != nil {
			continue
		}
		if len(targets) >= 128 {
			break
		}
		targets = append(targets, agentproto.AccountingTarget{
			InstanceID: string(inst.ID), InstanceName: inst.Name, TenantID: string(inst.TenantID),
			ServerID: string(inst.ServerID), StatsListen: listen, StatsSecret: secret,
			PollIntervalSeconds: int(s.cfg.AccountingPollInterval / time.Second),
			ConfigGeneration:    active.Generation, ConfigSHA256: active.ConfigSHA256,
			ReservationBytes: s.cfg.QuotaReservationBytes, ReservationTTLSeconds: int(s.cfg.QuotaReservationTTL / time.Second),
		})
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].InstanceID < targets[j].InstanceID })
	resp.Targets = targets
	resp.ServerTime = now
	resp.GeneratedAt = now
	return resp, nil
}

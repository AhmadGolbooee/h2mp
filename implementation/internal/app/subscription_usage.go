package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// SubscriptionQuotaView is one quota state reported to a subscription client.
type SubscriptionQuotaView struct {
	Period         string     `json:"period"`
	Action         string     `json:"action"`
	LimitBytes     int64      `json:"limit_bytes"`
	UsedBytes      int64      `json:"used_bytes"`
	ReservedBytes  int64      `json:"reserved_bytes"`
	RemainingBytes int64      `json:"remaining_bytes"`
	Exhausted      bool       `json:"exhausted"`
	WindowStart    *time.Time `json:"window_start,omitempty"`
	WindowEnd      *time.Time `json:"window_end,omitempty"`
}

// SubscriptionUsageView is public-safe usage/quota metadata for a subscription
// token. It is used for the Subscription-Userinfo response header and the
// public usage endpoint.
type SubscriptionUsageView struct {
	UploadBytes    int64                   `json:"upload_bytes"`
	DownloadBytes  int64                   `json:"download_bytes"`
	UsedBytes      int64                   `json:"used_bytes"`
	TotalBytes     int64                   `json:"total_bytes,omitempty"`
	RemainingBytes *int64                  `json:"remaining_bytes,omitempty"`
	HasQuota       bool                    `json:"has_quota"`
	QuotaPeriod    string                  `json:"quota_period,omitempty"`
	QuotaAction    string                  `json:"quota_action,omitempty"`
	Quotas         []SubscriptionQuotaView `json:"quotas"`
	ExpiresAt      *time.Time              `json:"expires_at,omitempty"`
	WindowStart    *time.Time              `json:"window_start,omitempty"`
	WindowEnd      *time.Time              `json:"window_end,omitempty"`
}

// HeaderValue returns the standard Subscription-Userinfo header value consumed
// by Hysteria, Clash/Mihomo, sing-box and Xray subscription clients.
func (v SubscriptionUsageView) HeaderValue() string {
	parts := []string{
		fmt.Sprintf("upload=%d", v.UploadBytes),
		fmt.Sprintf("download=%d", v.DownloadBytes),
	}
	if v.HasQuota {
		parts = append(parts, fmt.Sprintf("total=%d", v.TotalBytes))
	}
	if v.ExpiresAt != nil {
		parts = append(parts, fmt.Sprintf("expire=%d", v.ExpiresAt.UTC().Unix()))
	}
	return strings.Join(parts, "; ")
}

func subscriptionQuotaPriority(period domain.QuotaPeriod) int {
	switch period {
	case domain.QuotaTotal:
		return 0
	case domain.QuotaMonthly:
		return 1
	case domain.QuotaWeekly:
		return 2
	case domain.QuotaDaily:
		return 3
	default:
		return 9
	}
}

func (s *Service) subscriptionUsageTx(ctx context.Context, tx store.Store, scope domain.TenantScope, sub domain.Subscription, user domain.ClientUser, now time.Time) (SubscriptionUsageView, error) {
	out := SubscriptionUsageView{Quotas: []SubscriptionQuotaView{}}
	eval, err := s.evaluateUserQuotasTx(ctx, tx, scope, user, 0, now)
	if err != nil {
		return out, err
	}
	statesByID := make(map[domain.ID]domain.QuotaUsageState, len(eval.Decision.States))
	for _, state := range eval.Decision.States {
		statesByID[state.Quota.ID] = state
	}
	var chosen *domain.TrafficQuota
	for i := range eval.Quotas {
		q := eval.Quotas[i]
		if !q.Enabled {
			continue
		}
		if chosen == nil {
			cp := q
			chosen = &cp
			continue
		}
		pri := subscriptionQuotaPriority(q.Period)
		best := subscriptionQuotaPriority(chosen.Period)
		if pri < best || (pri == best && q.LimitBytes < chosen.LimitBytes) || (pri == best && q.LimitBytes == chosen.LimitBytes && q.ID < chosen.ID) {
			cp := q
			chosen = &cp
		}
	}
	for _, q := range eval.Quotas {
		if !q.Enabled {
			continue
		}
		state, ok := statesByID[q.ID]
		if !ok {
			continue
		}
		out.Quotas = append(out.Quotas, SubscriptionQuotaView{
			Period: string(q.Period), Action: string(q.Action), LimitBytes: q.LimitBytes,
			UsedBytes: state.UsedBytes, ReservedBytes: state.ReservedBytes, RemainingBytes: state.Remaining,
			Exhausted: state.Exhausted, WindowStart: state.WindowStart, WindowEnd: state.WindowEnd,
		})
	}
	sort.SliceStable(out.Quotas, func(i, j int) bool {
		pi := subscriptionQuotaPriority(domain.QuotaPeriod(out.Quotas[i].Period))
		pj := subscriptionQuotaPriority(domain.QuotaPeriod(out.Quotas[j].Period))
		if pi != pj {
			return pi < pj
		}
		if out.Quotas[i].LimitBytes != out.Quotas[j].LimitBytes {
			return out.Quotas[i].LimitBytes < out.Quotas[j].LimitBytes
		}
		return out.Quotas[i].Period < out.Quotas[j].Period
	})

	var startPtr, endPtr *time.Time
	if chosen != nil {
		windowStart, windowEnd, winErr := domain.QuotaWindowFor(chosen.Period, chosen.ResetAnchor, now)
		if winErr != nil {
			return out, winErr
		}
		resetAt, resetErr := tx.Accounting().LatestUsageReset(ctx, scope, user.ID)
		if resetErr != nil {
			return out, resetErr
		}
		if chosen.Period == domain.QuotaTotal {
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
			out.WindowStart = &windowStart
			out.WindowEnd = &windowEnd
		}
		out.HasQuota = true
		out.TotalBytes = chosen.LimitBytes
		out.QuotaPeriod = string(chosen.Period)
		out.QuotaAction = string(chosen.Action)
		if state, ok := statesByID[chosen.ID]; ok {
			remaining := state.Remaining
			if remaining < 0 {
				remaining = 0
			}
			out.RemainingBytes = &remaining
			out.UsedBytes = state.UsedBytes
		}
	}
	rows, err := tx.Accounting().UsageDirectionTotalsByUser(ctx, scope, &user.ID, nil, startPtr, endPtr)
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		if row.UserID == user.ID {
			out.UploadBytes = row.TxBytes
			out.DownloadBytes = row.RxBytes
		}
	}
	if chosen == nil {
		out.UsedBytes = out.UploadBytes + out.DownloadBytes
	}
	var expires *time.Time
	if sub.ExpiresAt != nil {
		v := sub.ExpiresAt.UTC()
		expires = &v
	}
	if user.ExpiresAt != nil {
		v := user.ExpiresAt.UTC()
		if expires == nil || v.Before(*expires) {
			expires = &v
		}
	}
	out.ExpiresAt = expires
	return out, nil
}

// DeliverSubscriptionUsage returns usage/quota metadata for a public token.
// Invalid/revoked/expired tokens and deleted/disabled users fail closed with
// the same generic not-found error used by subscription delivery.
func (s *Service) DeliverSubscriptionUsage(ctx context.Context, token string) (SubscriptionUsageView, error) {
	var out SubscriptionUsageView
	if len(token) > 128 || !subscriptionTokenPattern(token) {
		return out, domain.NotFoundError("subscription not available")
	}
	hash := s.subscriptionTokenHash(token)
	now := s.now()
	err := s.store.WithTx(ctx, func(tx store.Store) error {
		sub, err := tx.Subscriptions().GetByTokenHash(ctx, hash)
		if err != nil {
			return domain.NotFoundError("subscription not available")
		}
		if subtleCompare(sub.TokenHash, hash) != 1 {
			return domain.NotFoundError("subscription not available")
		}
		scope, err := domain.NewTenantScope(sub.TenantID)
		if err != nil {
			return err
		}
		if sub.Status != domain.SubscriptionActive || (sub.ExpiresAt != nil && !now.Before(*sub.ExpiresAt)) {
			return domain.NotFoundError("subscription not available")
		}
		user, err := tx.Users().Get(ctx, scope, sub.UserID)
		if err != nil || user.Status != domain.UserActive || user.DeletedAt != nil || (user.ExpiresAt != nil && !now.Before(*user.ExpiresAt)) {
			return domain.NotFoundError("subscription not available")
		}
		profile, err := tx.AccessProfiles().Get(ctx, scope, sub.AccessProfileID)
		if err != nil {
			return domain.NotFoundError("subscription not available")
		}
		links, err := tx.ProfileInstances().ListInstanceLinks(ctx, scope, profile.ID)
		if err != nil {
			return err
		}
		checkInstances := []domain.ID{""}
		for _, link := range links {
			checkInstances = append(checkInstances, link.InstanceID)
		}
		seenInst := map[domain.ID]bool{}
		for _, instID := range checkInstances {
			if seenInst[instID] {
				continue
			}
			seenInst[instID] = true
			gaps, gapErr := tx.Accounting().OpenGapsAffecting(ctx, scope, user.ID, instID)
			if gapErr != nil {
				return gapErr
			}
			if len(gaps) > 0 {
				return domain.NotFoundError("subscription not available")
			}
		}
		eval, err := s.evaluateUserQuotasTx(ctx, tx, scope, user, 0, now)
		if err != nil {
			return err
		}
		if !eval.Decision.Allowed {
			return domain.NotFoundError("subscription not available")
		}
		out, err = s.subscriptionUsageTx(ctx, tx, scope, sub, user, now)
		if err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return SubscriptionUsageView{}, err
	}
	return out, nil
}

// GetSubscriptionUsage returns usage/quota metadata for an authenticated
// administrator view of one subscription.
func (s *Service) GetSubscriptionUsage(ctx context.Context, principal *Principal, id domain.ID) (SubscriptionUsageView, error) {
	var out SubscriptionUsageView
	if err := s.Authorize(ctx, principal, "subscription:read"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	now := s.now()
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		sub, err := tx.Subscriptions().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		if sub.Status != domain.SubscriptionActive || (sub.ExpiresAt != nil && !now.Before(*sub.ExpiresAt)) {
			return domain.NotFoundError("subscription not available")
		}
		user, err := tx.Users().Get(ctx, scope, sub.UserID)
		if err != nil {
			return domain.NotFoundError("subscription not available")
		}
		out, err = s.subscriptionUsageTx(ctx, tx, scope, sub, user, now)
		return err
	})
	if err != nil {
		return SubscriptionUsageView{}, err
	}
	return out, nil
}

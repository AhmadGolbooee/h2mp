package app

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type SubscriptionPlanInput struct {
	Name            string
	Description     string
	AccessProfileID string
	Formats         []string
	ExpiresInDays   *int
	Quotas          []domain.PlanQuota
	ExpectedVersion *domain.Version
}

func (s *Service) CreateSubscriptionPlan(ctx context.Context, principal *Principal, input SubscriptionPlanInput) (domain.SubscriptionPlan, error) {
	if err := s.Authorize(ctx, principal, "subscription:write"); err != nil {
		return domain.SubscriptionPlan{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.SubscriptionPlan{}, err
	}
	profileID, err := domain.ParseID(strings.TrimSpace(input.AccessProfileID))
	if err != nil {
		return domain.SubscriptionPlan{}, domain.ValidationError("access_profile_id", "invalid access profile id")
	}
	if _, err := s.store.AccessProfiles().Get(ctx, scope, profileID); err != nil {
		return domain.SubscriptionPlan{}, err
	}
	id, err := s.nextID()
	if err != nil {
		return domain.SubscriptionPlan{}, err
	}
	now := s.now()
	formats := input.Formats
	if formats == nil {
		formats = []string{}
	}
	quotas := input.Quotas
	if quotas == nil {
		quotas = []domain.PlanQuota{}
	}
	plan := domain.SubscriptionPlan{
		ID: id, TenantID: principal.TenantID, Name: strings.TrimSpace(input.Name), Description: strings.TrimSpace(input.Description),
		AccessProfileID: profileID, Formats: formats, ExpiresInDays: input.ExpiresInDays, Quotas: quotas,
		CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	if err := plan.Validate(); err != nil {
		return domain.SubscriptionPlan{}, err
	}
	if err := s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Plans().CreateSubscriptionPlan(ctx, scope, plan); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "subscription_plan.created", ResourceType: "subscription_plan", ResourceID: stringPtr(string(plan.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"name": plan.Name}),
		})
		return err
	}); err != nil {
		return domain.SubscriptionPlan{}, err
	}
	return plan, nil
}

func (s *Service) ListSubscriptionPlans(ctx context.Context, principal *Principal, limit int) ([]domain.SubscriptionPlan, error) {
	if err := s.Authorize(ctx, principal, "subscription:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	items, err := s.store.Plans().ListSubscriptionPlans(ctx, scope, limit)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []domain.SubscriptionPlan{}
	}
	return items, nil
}

func (s *Service) GetSubscriptionPlan(ctx context.Context, principal *Principal, id domain.ID) (domain.SubscriptionPlan, error) {
	if err := s.Authorize(ctx, principal, "subscription:read"); err != nil {
		return domain.SubscriptionPlan{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.SubscriptionPlan{}, err
	}
	return s.store.Plans().GetSubscriptionPlan(ctx, scope, id)
}

func (s *Service) UpdateSubscriptionPlan(ctx context.Context, principal *Principal, id domain.ID, input SubscriptionPlanInput) (domain.SubscriptionPlan, error) {
	if err := s.Authorize(ctx, principal, "subscription:write"); err != nil {
		return domain.SubscriptionPlan{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.SubscriptionPlan{}, err
	}
	var out domain.SubscriptionPlan
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		plan, err := tx.Plans().GetSubscriptionPlan(ctx, scope, id)
		if err != nil {
			return err
		}
		if input.ExpectedVersion != nil && plan.Version != *input.ExpectedVersion {
			return domain.NewError(domain.ProblemPreconditionFailed, "plan version conflict")
		}
		if input.Name != "" {
			plan.Name = strings.TrimSpace(input.Name)
		}
		if input.Description != "" {
			plan.Description = strings.TrimSpace(input.Description)
		}
		if strings.TrimSpace(input.AccessProfileID) != "" {
			profileID, err := domain.ParseID(strings.TrimSpace(input.AccessProfileID))
			if err != nil {
				return domain.ValidationError("access_profile_id", "invalid access profile id")
			}
			if _, err := tx.AccessProfiles().Get(ctx, scope, profileID); err != nil {
				return err
			}
			plan.AccessProfileID = profileID
		}
		if input.Formats != nil {
			plan.Formats = input.Formats
		}
		if input.ExpiresInDays != nil {
			plan.ExpiresInDays = input.ExpiresInDays
		}
		if input.Quotas != nil {
			plan.Quotas = input.Quotas
		}
		plan.UpdatedAt = s.now()
		if err := plan.Validate(); err != nil {
			return err
		}
		if err := tx.Plans().UpdateSubscriptionPlan(ctx, scope, plan); err != nil {
			return err
		}
		plan.Version++
		out = plan
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "subscription_plan.updated", ResourceType: "subscription_plan", ResourceID: stringPtr(string(plan.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"name": plan.Name, "version": plan.Version}),
		})
		return err
	})
	return out, err
}

func (s *Service) DeleteSubscriptionPlan(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "subscription:write"); err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	return s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Plans().DeleteSubscriptionPlan(ctx, scope, id); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "subscription_plan.deleted", ResourceType: "subscription_plan", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
}

func (s *Service) DuplicateSubscriptionPlan(ctx context.Context, principal *Principal, id domain.ID, name string) (domain.SubscriptionPlan, error) {
	if err := s.Authorize(ctx, principal, "subscription:write"); err != nil {
		return domain.SubscriptionPlan{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.SubscriptionPlan{}, err
	}
	source, err := s.store.Plans().GetSubscriptionPlan(ctx, scope, id)
	if err != nil {
		return domain.SubscriptionPlan{}, err
	}
	newID, err := s.nextID()
	if err != nil {
		return domain.SubscriptionPlan{}, err
	}
	now := s.now()
	name = strings.TrimSpace(name)
	if name == "" {
		name = source.Name + " copy"
	}
	plan := source
	plan.ID = newID
	plan.Name = name
	plan.CreatedAt = now
	plan.UpdatedAt = now
	plan.Version = 1
	if err := plan.Validate(); err != nil {
		return domain.SubscriptionPlan{}, err
	}
	if err := s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Plans().CreateSubscriptionPlan(ctx, scope, plan); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "subscription_plan.duplicated", ResourceType: "subscription_plan", ResourceID: stringPtr(string(plan.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"source_id": string(source.ID), "name": plan.Name}),
		})
		return err
	}); err != nil {
		return domain.SubscriptionPlan{}, err
	}
	return plan, nil
}

type PlanValidationView struct {
	Valid   bool     `json:"valid"`
	Errors  []string `json:"errors"`
	Formats []string `json:"formats"`
	Quotas  int      `json:"quotas"`
}

func (s *Service) ValidateSubscriptionPlan(ctx context.Context, principal *Principal, id domain.ID) (PlanValidationView, error) {
	if err := s.Authorize(ctx, principal, "subscription:read"); err != nil {
		return PlanValidationView{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return PlanValidationView{}, err
	}
	plan, err := s.store.Plans().GetSubscriptionPlan(ctx, scope, id)
	if err != nil {
		return PlanValidationView{}, err
	}
	view := PlanValidationView{Valid: true, Errors: []string{}, Formats: plan.Formats, Quotas: len(plan.Quotas)}
	if err := plan.Validate(); err != nil {
		view.Valid = false
		view.Errors = append(view.Errors, err.Error())
	}
	if _, err := s.store.AccessProfiles().Get(ctx, scope, plan.AccessProfileID); err != nil {
		view.Valid = false
		view.Errors = append(view.Errors, "access profile not found")
	}
	return view, nil
}

type ApplyPlanInput struct {
	UserID string
}

type ApplyPlanResult struct {
	PlanID              string `json:"plan_id"`
	UserID              string `json:"user_id"`
	AccessProfileID     string `json:"access_profile_id"`
	QuotasReplaced      bool   `json:"quotas_replaced"`
	SubscriptionUpdated bool   `json:"subscription_updated"`
	SubscriptionID      string `json:"subscription_id,omitempty"`
}

func (s *Service) ApplySubscriptionPlan(ctx context.Context, principal *Principal, planID domain.ID, input ApplyPlanInput) (ApplyPlanResult, error) {
	var result ApplyPlanResult
	if err := s.Authorize(ctx, principal, "subscription:write"); err != nil {
		return result, err
	}
	if err := s.Authorize(ctx, principal, "user:write"); err != nil {
		return result, err
	}
	if err := s.Authorize(ctx, principal, "quota:write"); err != nil {
		return result, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, err
	}
	userID, err := domain.ParseID(strings.TrimSpace(input.UserID))
	if err != nil {
		return result, domain.ValidationError("user_id", "invalid user id")
	}
	plan, err := s.store.Plans().GetSubscriptionPlan(ctx, scope, planID)
	if err != nil {
		return result, err
	}
	if err := plan.Validate(); err != nil {
		return result, err
	}
	user, err := s.store.Users().Get(ctx, scope, userID)
	if err != nil {
		return result, err
	}
	result.PlanID = string(plan.ID)
	result.UserID = string(userID)
	result.AccessProfileID = string(plan.AccessProfileID)
	if user.AccessProfileID != plan.AccessProfileID {
		profileID := string(plan.AccessProfileID)
		if _, err := s.UpdateUser(ctx, principal, userID, UpdateUserInput{AccessProfileID: &profileID}); err != nil {
			return result, err
		}
	}
	if plan.Quotas != nil {
		inputs := make([]QuotaInput, 0, len(plan.Quotas))
		for _, q := range plan.Quotas {
			enabled := q.Enabled
			inputs = append(inputs, QuotaInput{Period: q.Period, LimitBytes: q.LimitBytes, ResetAnchor: q.ResetAnchor, Action: q.Action, Enabled: &enabled})
		}
		if _, err := s.ReplaceUserQuotas(ctx, principal, userID, inputs); err != nil {
			return result, err
		}
		result.QuotasReplaced = true
	}
	if sub, err := s.store.Subscriptions().GetActiveByUser(ctx, scope, userID); err == nil {
		input := UpdateSubscriptionInput{ExpectedVersion: &sub.Version}
		if len(plan.Formats) > 0 {
			formats := append([]string(nil), plan.Formats...)
			input.Formats = &formats
		}
		if plan.ExpiresInDays != nil && sub.ExpiresAt == nil {
			exp := s.now().Add(time.Duration(*plan.ExpiresInDays) * 24 * time.Hour)
			input.ExpiresAt = &exp
		}
		if input.Formats != nil || input.ExpiresAt != nil {
			updated, err := s.UpdateSubscription(ctx, principal, sub.ID, input)
			if err != nil {
				return result, err
			}
			result.SubscriptionUpdated = true
			result.SubscriptionID = string(updated.ID)
		}
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "subscription_plan.applied", ResourceType: "subscription_plan", ResourceID: stringPtr(string(plan.ID)),
		Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"user_id": string(userID), "subscription_updated": result.SubscriptionUpdated}),
	})
	return result, nil
}

// --- subscription analytics / forecast / bulk ---

type SubscriptionAnalyticsSeries struct {
	BucketStart time.Time `json:"bucket_start"`
	Success     int64     `json:"success"`
	Denied      int64     `json:"denied"`
}

type SubscriptionAnalyticsView struct {
	From            time.Time                     `json:"from"`
	To              time.Time                     `json:"to"`
	TotalDeliveries int64                         `json:"total_deliveries"`
	Success         int64                         `json:"success"`
	Denied          int64                         `json:"denied"`
	ByFormat        map[string]int64              `json:"by_format"`
	Series          []SubscriptionAnalyticsSeries `json:"series"`
	Active          int                           `json:"active"`
	Revoked         int                           `json:"revoked"`
	ExpiredActive   int                           `json:"expired_active"`
	Expiring7d      int                           `json:"expiring_7d"`
	Expiring30d     int                           `json:"expiring_30d"`
	Rotations       int                           `json:"rotations"`
	Revocations     int                           `json:"revocations"`
}

func (s *Service) SubscriptionAnalytics(ctx context.Context, principal *Principal, from, to *time.Time) (SubscriptionAnalyticsView, error) {
	var out SubscriptionAnalyticsView
	if err := s.Authorize(ctx, principal, "subscription:read"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	now := s.now()
	out.To = now
	out.From = now.Add(-30 * 24 * time.Hour)
	if to != nil {
		out.To = to.UTC()
	}
	if from != nil {
		out.From = from.UTC()
	}
	if out.To.Before(out.From) {
		return out, domain.ValidationError("to", "must not be before from")
	}
	if out.To.Sub(out.From) > 366*24*time.Hour {
		return out, domain.ValidationError("from", "time range must be at most 366 days")
	}
	stats, err := s.store.Plans().ListDeliveryStats(ctx, scope, store.DeliveryStatsFilter{From: &out.From, To: &out.To, Limit: 20000})
	if err != nil {
		return out, err
	}
	out.ByFormat = map[string]int64{}
	series := map[time.Time]*SubscriptionAnalyticsSeries{}
	for _, stat := range stats {
		out.TotalDeliveries += stat.Count
		out.ByFormat[stat.Format] += stat.Count
		if stat.Outcome == "success" {
			out.Success += stat.Count
		} else {
			out.Denied += stat.Count
		}
		bucket := stat.BucketStart.UTC().Truncate(24 * time.Hour)
		item := series[bucket]
		if item == nil {
			item = &SubscriptionAnalyticsSeries{BucketStart: bucket}
			series[bucket] = item
		}
		if stat.Outcome == "success" {
			item.Success += stat.Count
		} else {
			item.Denied += stat.Count
		}
	}
	for _, item := range series {
		out.Series = append(out.Series, *item)
	}
	sort.Slice(out.Series, func(i, j int) bool { return out.Series[i].BucketStart.Before(out.Series[j].BucketStart) })
	if out.Series == nil {
		out.Series = []SubscriptionAnalyticsSeries{}
	}
	subs, err := s.store.Subscriptions().List(ctx, scope, store.SubscriptionFilter{Limit: 200})
	if err != nil {
		return out, err
	}
	for _, sub := range subs {
		if sub.Status == domain.SubscriptionActive {
			out.Active++
			if sub.ExpiresAt != nil {
				if !now.Before(*sub.ExpiresAt) {
					out.ExpiredActive++
				} else if sub.ExpiresAt.Sub(now) <= 7*24*time.Hour {
					out.Expiring7d++
					out.Expiring30d++
				} else if sub.ExpiresAt.Sub(now) <= 30*24*time.Hour {
					out.Expiring30d++
				}
			}
		} else {
			out.Revoked++
		}
	}
	rotAction := "subscription.rotated"
	if events, err := s.store.Audit().Query(ctx, scope, store.AuditFilter{Action: &rotAction, From: &out.From, To: &out.To, Limit: 500}); err == nil {
		out.Rotations = len(events)
	}
	revAction := "subscription.revoked"
	if events, err := s.store.Audit().Query(ctx, scope, store.AuditFilter{Action: &revAction, From: &out.From, To: &out.To, Limit: 500}); err == nil {
		out.Revocations = len(events)
	}
	return out, nil
}

type SubscriptionForecastItem struct {
	SubscriptionID string     `json:"subscription_id"`
	UserID         string     `json:"user_id"`
	Status         string     `json:"status"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	DaysRemaining  *int       `json:"days_remaining,omitempty"`
	ExpiringSoon   bool       `json:"expiring_soon"`
	Formats        []string   `json:"formats"`
	FetchCount     int64      `json:"fetch_count"`
	LastFetchedAt  *time.Time `json:"last_fetched_at,omitempty"`
}

func (s *Service) SubscriptionForecast(ctx context.Context, principal *Principal, userID *domain.ID) ([]SubscriptionForecastItem, error) {
	if err := s.Authorize(ctx, principal, "subscription:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	filter := store.SubscriptionFilter{Limit: 200}
	if userID != nil {
		filter.UserID = userID
	}
	subs, err := s.store.Subscriptions().List(ctx, scope, filter)
	if err != nil {
		return nil, err
	}
	now := s.now()
	out := make([]SubscriptionForecastItem, 0, len(subs))
	for _, sub := range subs {
		if sub.Status != domain.SubscriptionActive {
			continue
		}
		formats, _ := domain.ParseSubscriptionFormats(sub.Formats, false)
		item := SubscriptionForecastItem{SubscriptionID: string(sub.ID), UserID: string(sub.UserID), Status: string(sub.Status), Formats: formats, FetchCount: sub.FetchCount, LastFetchedAt: sub.LastFetchedAt}
		if sub.ExpiresAt != nil {
			exp := *sub.ExpiresAt
			item.ExpiresAt = &exp
			days := int(exp.Sub(now).Hours() / 24)
			item.DaysRemaining = &days
			item.ExpiringSoon = !now.Before(exp) || exp.Sub(now) <= 7*24*time.Hour
		}
		out = append(out, item)
	}
	return out, nil
}

type BulkSubscriptionInput struct {
	Action          string
	SubscriptionIDs []string
	ExpiresAt       *time.Time
	ClearExpiresAt  bool
}

type BulkSubscriptionItemResult struct {
	ID       string            `json:"id"`
	OK       bool              `json:"ok"`
	Error    string            `json:"error,omitempty"`
	Code     string            `json:"code,omitempty"`
	Status   string            `json:"status,omitempty"`
	Token    string            `json:"token,omitempty"`
	URLPath  string            `json:"url_path,omitempty"`
	URLPaths map[string]string `json:"url_paths,omitempty"`
}

type BulkSubscriptionResult struct {
	Action       string                       `json:"action"`
	DryRun       bool                         `json:"dry_run"`
	Total        int                          `json:"total"`
	Items        []BulkSubscriptionItemResult `json:"items"`
	SecretsShown bool                         `json:"secrets_shown,omitempty"`
}

func parseBulkSubscriptionIDs(raw []string) ([]domain.ID, error) {
	if len(raw) == 0 || len(raw) > 200 {
		return nil, domain.ValidationError("subscription_ids", "must contain 1-200 subscription ids")
	}
	out := make([]domain.ID, 0, len(raw))
	seen := map[domain.ID]bool{}
	for _, value := range raw {
		id, err := domain.ParseID(strings.TrimSpace(value))
		if err != nil {
			return nil, domain.ValidationError("subscription_ids", "invalid subscription id")
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

func (s *Service) bulkSubscriptionPreview(ctx context.Context, principal *Principal, input BulkSubscriptionInput) (BulkSubscriptionResult, []domain.ID, error) {
	result := BulkSubscriptionResult{Action: strings.TrimSpace(input.Action), Items: []BulkSubscriptionItemResult{}}
	if err := s.Authorize(ctx, principal, "subscription:write"); err != nil {
		return result, nil, err
	}
	switch result.Action {
	case "rotate", "revoke", "set_expiry", "clear_expiry":
	default:
		return result, nil, domain.ValidationError("action", "supported actions are rotate, revoke, set_expiry, clear_expiry")
	}
	if result.Action == "set_expiry" {
		if input.ExpiresAt == nil {
			return result, nil, domain.ValidationError("expires_at", "is required for set_expiry")
		}
		if !input.ExpiresAt.UTC().After(s.now()) {
			return result, nil, domain.ValidationError("expires_at", "must be in the future")
		}
	}
	ids, err := parseBulkSubscriptionIDs(input.SubscriptionIDs)
	if err != nil {
		return result, nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, nil, err
	}
	result.Total = len(ids)
	for _, id := range ids {
		item := BulkSubscriptionItemResult{ID: string(id), OK: true}
		sub, err := s.store.Subscriptions().Get(ctx, scope, id)
		if err != nil {
			item.OK = false
			item.Code = string(domain.CodeOf(err))
			item.Error = "subscription not found"
		} else {
			item.Status = string(sub.Status)
			if result.Action != "revoke" && sub.Status != domain.SubscriptionActive {
				item.OK = false
				item.Code = "conflict"
				item.Error = "subscription is not active"
			}
		}
		result.Items = append(result.Items, item)
	}
	return result, ids, nil
}

func (s *Service) PreviewBulkSubscriptions(ctx context.Context, principal *Principal, input BulkSubscriptionInput) (BulkSubscriptionResult, error) {
	result, _, err := s.bulkSubscriptionPreview(ctx, principal, input)
	result.DryRun = true
	return result, err
}

func (s *Service) ExecuteBulkSubscriptions(ctx context.Context, principal *Principal, input BulkSubscriptionInput) (BulkSubscriptionResult, error) {
	result, ids, err := s.bulkSubscriptionPreview(ctx, principal, input)
	if err != nil {
		return result, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, err
	}
	for i, id := range ids {
		if !result.Items[i].OK {
			continue
		}
		switch result.Action {
		case "revoke":
			err = s.RevokeSubscription(ctx, principal, id)
		case "rotate":
			secret, rotateErr := s.RotateSubscription(ctx, principal, id, RotateSubscriptionInput{})
			err = rotateErr
			if err == nil {
				result.Items[i].Token = secret.Token
				result.Items[i].URLPath = secret.URLPath
				result.Items[i].URLPaths = secret.URLPaths
				result.SecretsShown = true
			}
		case "set_expiry", "clear_expiry":
			sub, getErr := s.store.Subscriptions().Get(ctx, scope, id)
			if getErr != nil {
				err = getErr
				break
			}
			upd := UpdateSubscriptionInput{ExpectedVersion: &sub.Version}
			if result.Action == "set_expiry" {
				exp := input.ExpiresAt.UTC()
				upd.ExpiresAt = &exp
			} else {
				upd.ClearExpiresAt = true
			}
			_, err = s.UpdateSubscription(ctx, principal, id, upd)
		}
		if err != nil {
			result.Items[i].OK = false
			result.Items[i].Code = string(domain.CodeOf(err))
			result.Items[i].Error = userSafeError(err)
		}
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "subscription.bulk_" + result.Action, ResourceType: "subscription", ResourceID: nil,
		Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"total": result.Total, "action": result.Action}),
	})
	return result, nil
}

// --- delivery stats hooks ---

func (s *Service) recordSubscriptionDelivery(ctx context.Context, tx store.Store, scope domain.TenantScope, subscriptionID domain.ID, format, outcome string, now time.Time) {
	if !domain.ValidDeliveryFormat(format) {
		return
	}
	_ = tx.Plans().IncrementDeliveryStat(ctx, scope, subscriptionID, now.UTC().Truncate(time.Hour), format, outcome, now)
}

var _ = json.Marshal

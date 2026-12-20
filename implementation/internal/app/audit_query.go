package app

import (
	"context"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// AuditQueryInput are the validated filters for GET /audit-events.
type AuditQueryInput struct {
	ActorType    string
	ActorID      string
	Action       string
	ResourceType string
	ResourceID   string
	Outcome      string
	From         *time.Time
	To           *time.Time
	Limit        int
	Cursor       string
}

// AuditPage is one page of audit events plus the signed next cursor.
type AuditPage struct {
	Events     []domain.AuditEvent
	NextCursor string
}

func principalCursorID(principal *Principal) string {
	if principal == nil {
		return ""
	}
	if principal.APIKeyID != nil {
		return "apikey:" + string(*principal.APIKeyID)
	}
	if principal.AdministratorID != nil {
		return "admin:" + string(*principal.AdministratorID)
	}
	return ""
}

// QueryAudit returns tenant-scoped audit events with signed keyset pagination.
func (s *Service) QueryAudit(ctx context.Context, principal *Principal, input AuditQueryInput) (AuditPage, error) {
	var page AuditPage
	if err := s.Authorize(ctx, principal, "audit:read"); err != nil {
		return page, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return page, err
	}
	filter := store.AuditFilter{Limit: input.Limit}
	if filter.Limit <= 0 {
		filter.Limit = 50
	}
	if filter.Limit > 200 {
		return page, domain.ValidationError("limit", "must be between 1 and 200")
	}
	if input.ActorType != "" {
		at := domain.AuditActorType(input.ActorType)
		if !at.Valid() {
			return page, domain.ValidationError("actor_type", "invalid actor type")
		}
		filter.ActorType = &at
	}
	if input.ActorID != "" {
		v := input.ActorID
		filter.ActorID = &v
	}
	if input.Action != "" {
		v := input.Action
		filter.Action = &v
	}
	if input.ResourceType != "" {
		v := input.ResourceType
		filter.ResourceType = &v
	}
	if input.ResourceID != "" {
		v := input.ResourceID
		filter.ResourceID = &v
	}
	if input.Outcome != "" {
		outcome := domain.AuditOutcome(input.Outcome)
		if !outcome.Valid() {
			return page, domain.ValidationError("outcome", "invalid outcome")
		}
		filter.Outcome = &outcome
	}
	if input.From != nil && input.To != nil && !input.From.Before(*input.To) {
		return page, domain.ValidationError("from", "must be before to")
	}
	filter.From = input.From
	filter.To = input.To
	if input.Cursor != "" {
		payload, err := s.cursor().Decode(input.Cursor)
		if err != nil {
			return page, err
		}
		if payload.Endpoint != "audit_events" || payload.PrincipalID != principalCursorID(principal) || payload.TenantID != string(principal.TenantID) {
			return page, domain.NewError(domain.ProblemInvalidCursor, "invalid cursor")
		}
		beforeTS, err := time.Parse(time.RFC3339Nano, payload.LastTS)
		if err != nil {
			return page, domain.NewError(domain.ProblemInvalidCursor, "invalid cursor")
		}
		beforeID := domain.ID(payload.LastID)
		if err := beforeID.Validate("cursor"); err != nil {
			return page, domain.NewError(domain.ProblemInvalidCursor, "invalid cursor")
		}
		filter.BeforeTS = &beforeTS
		filter.BeforeID = &beforeID
	}
	requested := filter.Limit
	filter.Limit = requested + 1
	events, err := s.store.Audit().Query(ctx, scope, filter)
	if err != nil {
		return page, err
	}
	if len(events) > requested {
		events = events[:requested]
		last := events[len(events)-1]
		next, err := s.cursor().Encode(CursorPayload{
			Endpoint:    "audit_events",
			PrincipalID: principalCursorID(principal),
			TenantID:    string(principal.TenantID),
			LastTS:      domain.FormatTimestamp(last.TS),
			LastID:      string(last.ID),
		})
		if err != nil {
			return page, err
		}
		page.NextCursor = next
	}
	page.Events = events
	return page, nil
}

// VerifyAudit verifies the caller tenant audit chain.
func (s *Service) VerifyAudit(ctx context.Context, principal *Principal) error {
	if err := s.Authorize(ctx, principal, "audit:read"); err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	return s.store.Audit().VerifyChain(ctx, &scope)
}

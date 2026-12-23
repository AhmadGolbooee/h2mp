package app

import (
	"context"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// StepUp verifies the current password (and TOTP when enabled) and grants a
// short-lived session-bound step-up window for sensitive operations.
func (s *Service) StepUp(ctx context.Context, principal *Principal, currentPassword, totpCode string) (time.Time, error) {
	var zero time.Time
	if principal == nil || !principal.IsSession() || principal.AdministratorID == nil || principal.SessionID == nil {
		return zero, domain.NewError(domain.ProblemUnauthenticated, "session authentication required")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return zero, err
	}
	admin, err := s.store.Administrators().Get(ctx, scope, *principal.AdministratorID)
	if err != nil {
		return zero, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	ok, verifyErr := crypto.VerifyPassword(currentPassword, admin.PasswordHash)
	if verifyErr != nil || !ok {
		_, _ = s.AppendAudit(ctx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "auth.step_up", ResourceType: "admin_session", ResourceID: stringPtr(string(*principal.SessionID)),
			Outcome: domain.AuditFailure, Metadata: `{"reason":"invalid_credentials"}`,
		})
		return zero, domain.NewError(domain.ProblemUnauthenticated, "invalid credentials")
	}
	now := s.now()
	var counter *int64
	if admin.TOTPEnabled {
		if strings.TrimSpace(totpCode) == "" {
			_, _ = s.AppendAudit(ctx, domain.AuditAppend{
				TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
				Action: "auth.step_up", ResourceType: "admin_session", ResourceID: stringPtr(string(*principal.SessionID)),
				Outcome: domain.AuditFailure, Metadata: `{"reason":"totp_required"}`,
			})
			return zero, domain.ValidationError("code", "TOTP code is required")
		}
		secret, decryptErr := s.decryptTOTPSecret(admin)
		if decryptErr != nil {
			return zero, domain.NewError(domain.ProblemInternalError, "TOTP state unavailable")
		}
		last := int64(0)
		if admin.TOTPLastCounter != nil {
			last = *admin.TOTPLastCounter
		}
		matched, valid := crypto.ValidateTOTP(secret, crypto.NormalizeTOTPCode(totpCode), now, s.cfg.TOTPCodeSkew, last)
		if !valid {
			_, _ = s.AppendAudit(ctx, domain.AuditAppend{
				TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
				Action: "auth.step_up", ResourceType: "admin_session", ResourceID: stringPtr(string(*principal.SessionID)),
				Outcome: domain.AuditFailure, Metadata: `{"reason":"invalid_totp"}`,
			})
			return zero, domain.ValidationError("code", "invalid TOTP code")
		}
		counter = &matched
	}
	expires := now.Add(s.cfg.StepUpTTL)
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if admin.TOTPEnabled && counter != nil {
			admin.TOTPLastCounter = counter
			admin.UpdatedAt = now
			admin.Version++
			if err := tx.Administrators().Update(ctx, scope, admin); err != nil {
				return err
			}
		}
		if err := tx.Sessions().SetStepUpExpiresAt(ctx, scope, *principal.SessionID, &expires); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "auth.step_up", ResourceType: "admin_session", ResourceID: stringPtr(string(*principal.SessionID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"expires_at": expires.UTC().Format(time.RFC3339), "totp_used": admin.TOTPEnabled}),
		})
		return err
	})
	if err != nil {
		return zero, err
	}
	return expires, nil
}

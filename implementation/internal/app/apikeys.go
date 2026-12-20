package app

import (
	"context"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// CreateAPIKeyInput defines a new scoped API key.
type CreateAPIKeyInput struct {
	Name      string
	Scopes    []string
	ExpiresAt *time.Time
}

func (s *Service) canManageAllKeys(ctx context.Context, principal *Principal) bool {
	perms, err := s.EffectivePermissions(ctx, principal)
	if err != nil {
		return false
	}
	_, ok := perms["apikey:admin"]
	return ok
}

func validateKeyScopes(ctx context.Context, s *Service, principal *Principal, scopes []string) error {
	if len(scopes) == 0 {
		return domain.ValidationError("scopes", "at least one scope is required")
	}
	if err := validatePermissionList(scopes); err != nil {
		return err
	}
	perms, err := s.EffectivePermissions(ctx, principal)
	if err != nil {
		return err
	}
	for _, code := range scopes {
		if _, ok := perms[code]; !ok {
			return domain.ValidationError("scopes", "scope %q exceeds your current permissions", code)
		}
	}
	return nil
}

// CreateAPIKey creates a scoped API key and returns plaintext once.
func (s *Service) CreateAPIKey(ctx context.Context, principal *Principal, input CreateAPIKeyInput) (domain.APIKey, string, error) {
	var zero domain.APIKey
	if err := s.Authorize(ctx, principal, "apikey:write"); err != nil {
		return zero, "", err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return zero, "", err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 200 {
		return zero, "", domain.ValidationError("name", "must be non-empty up to 200 characters")
	}
	if err := validateKeyScopes(ctx, s, principal, input.Scopes); err != nil {
		return zero, "", err
	}
	now := s.now()
	if input.ExpiresAt != nil && !input.ExpiresAt.After(now) {
		return zero, "", domain.ValidationError("expires_at", "must be in the future")
	}
	prefix, secret, fullKey, err := crypto.GenerateAPIKey()
	if err != nil {
		return zero, "", err
	}
	id, err := s.nextID()
	if err != nil {
		return zero, "", err
	}
	var ownerID domain.ID
	if principal.APIKeyID != nil && principal.AdministratorID != nil {
		ownerID = *principal.AdministratorID
	} else if principal.AdministratorID != nil {
		ownerID = *principal.AdministratorID
	} else {
		return zero, "", domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	key := domain.APIKey{
		ID: id, TenantID: principal.TenantID, AdministratorID: ownerID, Name: name, Prefix: prefix,
		KeyHash: s.hashSecret(secret), Scopes: append([]string(nil), input.Scopes...),
		ExpiresAt: input.ExpiresAt, CreatedAt: now,
	}
	if err := key.Validate(); err != nil {
		return zero, "", err
	}
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.APIKeys().Create(ctx, scope, key); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "apikey.create", ResourceType: "api_key", ResourceID: stringPtr(string(key.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"name": name}),
		})
		return err
	})
	if err != nil {
		return zero, "", err
	}
	return key, fullKey, nil
}

// ListAPIKeys lists API keys; non-admin callers see only their own keys.
func (s *Service) ListAPIKeys(ctx context.Context, principal *Principal) ([]domain.APIKey, error) {
	if err := s.Authorize(ctx, principal, "apikey:write"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	var filter *domain.ID
	if !s.canManageAllKeys(ctx, principal) {
		if principal.AdministratorID == nil {
			return nil, domain.NewError(domain.ProblemForbidden, "permission denied")
		}
		filter = principal.AdministratorID
	}
	return s.store.APIKeys().List(ctx, scope, filter)
}

// GetAPIKey returns one API key if visible to the caller.
func (s *Service) GetAPIKey(ctx context.Context, principal *Principal, id domain.ID) (domain.APIKey, error) {
	if err := s.Authorize(ctx, principal, "apikey:write"); err != nil {
		return domain.APIKey{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.APIKey{}, err
	}
	key, err := s.store.APIKeys().Get(ctx, scope, id)
	if err != nil {
		return domain.APIKey{}, err
	}
	if !s.canManageAllKeys(ctx, principal) && (principal.AdministratorID == nil || key.AdministratorID != *principal.AdministratorID) {
		return domain.APIKey{}, domain.NotFoundError("api key not found")
	}
	return key, nil
}

// RotateAPIKey revokes the old key and creates a replacement with the same scopes/expiry.
func (s *Service) RotateAPIKey(ctx context.Context, principal *Principal, id domain.ID) (domain.APIKey, string, error) {
	var zero domain.APIKey
	if err := s.Authorize(ctx, principal, "apikey:write"); err != nil {
		return zero, "", err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return zero, "", err
	}
	key, err := s.GetAPIKey(ctx, principal, id)
	if err != nil {
		return zero, "", err
	}
	if key.RevokedAt != nil {
		return zero, "", domain.ConflictError("api key is already revoked")
	}
	prefix, secret, fullKey, err := crypto.GenerateAPIKey()
	if err != nil {
		return zero, "", err
	}
	newID, err := s.nextID()
	if err != nil {
		return zero, "", err
	}
	now := s.now()
	newKey := domain.APIKey{
		ID: newID, TenantID: key.TenantID, AdministratorID: key.AdministratorID, Name: key.Name,
		Prefix: prefix, KeyHash: s.hashSecret(secret), Scopes: append([]string(nil), key.Scopes...),
		ExpiresAt: key.ExpiresAt, CreatedAt: now,
	}
	if err := newKey.Validate(); err != nil {
		return zero, "", err
	}
	reason := "rotated"
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.APIKeys().Revoke(ctx, scope, key.ID, now, &reason); err != nil {
			return err
		}
		if err := tx.APIKeys().Create(ctx, scope, newKey); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "apikey.rotate", ResourceType: "api_key", ResourceID: stringPtr(string(newKey.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"replaced": string(key.ID)}),
		})
		return err
	})
	if err != nil {
		return zero, "", err
	}
	return newKey, fullKey, nil
}

// RevokeAPIKey revokes an API key immediately.
func (s *Service) RevokeAPIKey(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "apikey:write"); err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	key, err := s.GetAPIKey(ctx, principal, id)
	if err != nil {
		return err
	}
	now := s.now()
	reason := "revoked"
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.APIKeys().Revoke(ctx, scope, key.ID, now, &reason); err != nil && !domain.IsCode(err, domain.ProblemNotFound) {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "apikey.revoke", ResourceType: "api_key", ResourceID: stringPtr(string(key.ID)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
	return err
}

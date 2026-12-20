package app

import (
	"context"
	"time"

	"h2mp.local/h2mp/internal/domain"
)

const (
	// DefaultIdempotencyTTL is how long a stored idempotent response is replayed.
	DefaultIdempotencyTTL = 24 * time.Hour
	// MaxIdempotencyKeyLength bounds client-supplied idempotency keys.
	MaxIdempotencyKeyLength = 200
)

// LookupIdempotency returns a stored idempotency record when present.
func (s *Service) LookupIdempotency(ctx context.Context, scope domain.TenantScope, principalID, endpointScope, key string) (domain.IdempotencyRecord, error) {
	return s.store.Idempotency().Get(ctx, scope, principalID, endpointScope, key)
}

// SaveIdempotency inserts a completed response record under a fresh ID.
func (s *Service) SaveIdempotency(ctx context.Context, scope domain.TenantScope, principalID, endpointScope, key, requestHash string, status int, body []byte, resourceID *domain.ID) (domain.IdempotencyRecord, error) {
	id, err := s.nextID()
	if err != nil {
		return domain.IdempotencyRecord{}, err
	}
	now := s.now()
	record := domain.IdempotencyRecord{
		ID: id, TenantID: scope.TenantID, PrincipalID: principalID, EndpointScope: endpointScope,
		Key: key, RequestHash: requestHash, ResponseStatus: &status, ResponseBody: append([]byte(nil), body...),
		ResourceID: resourceID, CreatedAt: now, ExpiresAt: now.Add(DefaultIdempotencyTTL),
	}
	if err := s.store.Idempotency().Insert(ctx, record); err != nil {
		return domain.IdempotencyRecord{}, err
	}
	return record, nil
}

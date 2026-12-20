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

// ClaimIdempotency reserves an idempotency key before executing a mutation.
// The row has no response_status until CompleteIdempotency; the unique
// (tenant, principal, endpoint_scope, key) constraint elects one executor.
func (s *Service) ClaimIdempotency(ctx context.Context, scope domain.TenantScope, principalID, endpointScope, key, requestHash string) (domain.IdempotencyRecord, error) {
	id, err := s.nextID()
	if err != nil {
		return domain.IdempotencyRecord{}, err
	}
	now := s.now()
	record := domain.IdempotencyRecord{
		ID: id, TenantID: scope.TenantID, PrincipalID: principalID, EndpointScope: endpointScope,
		Key: key, RequestHash: requestHash, CreatedAt: now, ExpiresAt: now.Add(DefaultIdempotencyTTL),
	}
	if err := s.store.Idempotency().Insert(ctx, record); err != nil {
		return domain.IdempotencyRecord{}, err
	}
	return record, nil
}

// CompleteIdempotency stores the captured successful response on a pending reservation.
func (s *Service) CompleteIdempotency(ctx context.Context, scope domain.TenantScope, principalID, endpointScope, key, requestHash string, status int, body []byte) error {
	return s.store.Idempotency().Complete(ctx, scope, principalID, endpointScope, key, requestHash, status, body)
}

// ReleaseIdempotency removes an incomplete reservation after a failed/aborted request.
func (s *Service) ReleaseIdempotency(ctx context.Context, scope domain.TenantScope, principalID, endpointScope, key string) error {
	return s.store.Idempotency().DeletePending(ctx, scope, principalID, endpointScope, key)
}

// Completed responses are stored through ClaimIdempotency followed by
// CompleteIdempotency. There is intentionally no insert-completed-record helper:
// responses must be attached to a pre-claimed reservation so concurrent
// requests cannot execute the same operation twice.

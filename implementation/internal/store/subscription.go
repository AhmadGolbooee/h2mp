package store

import (
	"context"
	"time"

	"h2mp.local/h2mp/internal/domain"
)

// SubscriptionFilter selects subscriptions with keyset pagination and
// allowlisted filters. BeforeTS/BeforeID define the cursor boundary.
type SubscriptionFilter struct {
	UserID    *domain.ID
	Status    *domain.SubscriptionStatus
	BeforeTS  *time.Time
	BeforeID  *domain.ID
	Ascending bool
	Limit     int
}

// SubscriptionRepository persists subscription token records. Tokens are
// stored only as keyed HMAC hashes plus a non-secret prefix.
type SubscriptionRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, subscription domain.Subscription) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.Subscription, error)
	GetByTokenHash(ctx context.Context, tokenHash string) (domain.Subscription, error)
	GetActiveByUser(ctx context.Context, scope domain.TenantScope, userID domain.ID) (domain.Subscription, error)
	ListActiveByUser(ctx context.Context, scope domain.TenantScope, userID domain.ID) ([]domain.Subscription, error)
	List(ctx context.Context, scope domain.TenantScope, filter SubscriptionFilter) ([]domain.Subscription, error)
	// ListAll returns every subscription for a tenant without a batch cap; used
	// only by master-key rotation so no token ciphertext is left under the old key.
	ListAll(ctx context.Context, scope domain.TenantScope) ([]domain.Subscription, error)
	Update(ctx context.Context, scope domain.TenantScope, subscription domain.Subscription) error
	Rotate(ctx context.Context, scope domain.TenantScope, id domain.ID, tokenPrefix, tokenHash string, tokenCiphertext []byte, now time.Time, expiresAt *time.Time, expectedVersion *domain.Version) (domain.Subscription, error)
	IncrementFetch(ctx context.Context, scope domain.TenantScope, id domain.ID, now time.Time) error
	// Delete hard-deletes one subscription and cleans up subscription-owned
	// ephemeral rows/history references while preserving the H2MP User,
	// sibling subscriptions, orders, claims and ledger. It returns the owner
	// user ID and created outbox effect IDs.
	Delete(ctx context.Context, scope domain.TenantScope, id domain.ID, now time.Time) (domain.ID, []domain.ID, error)
}

// ProfileInstanceRepository manages access-profile to instance links.
type ProfileInstanceRepository interface {
	ListInstanceLinks(ctx context.Context, scope domain.TenantScope, profileID domain.ID) ([]domain.ProfileInstance, error)
	ReplaceInstanceLinks(ctx context.Context, scope domain.TenantScope, profileID domain.ID, links []domain.ProfileInstance) error
}

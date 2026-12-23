package store

import (
	"context"
	"time"

	"h2mp.local/h2mp/internal/domain"
)

// CertificateFilter filters certificate inventory queries.
type CertificateFilter struct {
	Status     string
	Origin     string
	InstanceID *domain.ID
	Limit      int
}

// CertificateRepository manages tenant-scoped certificate inventory. Private
// key material is stored only as envelope ciphertext.
type CertificateRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, cert domain.Certificate) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.Certificate, error)
	List(ctx context.Context, scope domain.TenantScope, filter CertificateFilter) ([]domain.Certificate, error)
	Update(ctx context.Context, scope domain.TenantScope, cert domain.Certificate) error
	Delete(ctx context.Context, scope domain.TenantScope, id domain.ID) error
	GetByFingerprint(ctx context.Context, scope domain.TenantScope, fingerprint string) (domain.Certificate, error)
	ListRenewalDue(ctx context.Context, scope domain.TenantScope, before time.Time, limit int) ([]domain.Certificate, error)
}

// ACMEAccountRepository manages tenant-scoped ACME account metadata.
type ACMEAccountRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, account domain.ACMEAccount) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.ACMEAccount, error)
	List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.ACMEAccount, error)
	Update(ctx context.Context, scope domain.TenantScope, account domain.ACMEAccount) error
}

// DNSProviderRepository manages tenant-scoped DNS-01 provider metadata and
// encrypted credentials.
type DNSProviderRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, provider domain.DNSProvider) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.DNSProvider, error)
	List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.DNSProvider, error)
	Update(ctx context.Context, scope domain.TenantScope, provider domain.DNSProvider) error
}

// FirewallRepository manages H2MP-owned desired firewall rules.
type FirewallRepository interface {
	ListRules(ctx context.Context, scope domain.TenantScope, serverID *domain.ID, limit int) ([]domain.FirewallRule, error)
	GetRule(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.FirewallRule, error)
	CreateRule(ctx context.Context, scope domain.TenantScope, rule domain.FirewallRule) error
	UpdateRule(ctx context.Context, scope domain.TenantScope, rule domain.FirewallRule) error
	DeleteRule(ctx context.Context, scope domain.TenantScope, id domain.ID) error
	NextRuleGeneration(ctx context.Context, scope domain.TenantScope, serverID domain.ID) (int64, error)
	MarkRulesApplied(ctx context.Context, scope domain.TenantScope, serverID domain.ID, generation int64, hash string) error
}

// FirewallStateRepository stores the last observed actual inet h2mp state.
type FirewallStateRepository interface {
	Get(ctx context.Context, scope domain.TenantScope, serverID domain.ID) (domain.FirewallState, error)
	Upsert(ctx context.Context, scope domain.TenantScope, state domain.FirewallState) error
}

// HoppingRepository manages tenant-scoped Hysteria 2 hopping profiles.
type HoppingRepository interface {
	Create(ctx context.Context, scope domain.TenantScope, profile domain.HoppingProfile) error
	Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.HoppingProfile, error)
	List(ctx context.Context, scope domain.TenantScope, instanceID *domain.ID, includeDeleted bool, limit int) ([]domain.HoppingProfile, error)
	Update(ctx context.Context, scope domain.TenantScope, profile domain.HoppingProfile) error
	GetActiveForInstance(ctx context.Context, scope domain.TenantScope, instanceID domain.ID) (domain.HoppingProfile, error)
}

// PortAllocationFilter filters port inventory queries.
type PortAllocationFilter struct {
	ServerID   *domain.ID
	InstanceID *domain.ID
	Protocol   string
	Purpose    string
	Status     string
	Limit      int
}

// PortInventoryRepository is the generalized M10 port allocation contract,
// extending the M6 adapter-only PortAllocationRepository methods.
type PortInventoryRepository interface {
	PortAllocationRepository
	ListAllocations(ctx context.Context, scope domain.TenantScope, filter PortAllocationFilter) ([]domain.PortAllocation, error)
	GetAllocation(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.PortAllocation, error)
	AllocateRange(ctx context.Context, scope domain.TenantScope, serverID domain.ID, instanceID *domain.ID, protocol, purpose string, poolStart, poolEnd, count int, now time.Time) (domain.PortAllocation, error)
	ReserveRange(ctx context.Context, scope domain.TenantScope, serverID domain.ID, instanceID *domain.ID, protocol, purpose string, start, end int, now time.Time) (domain.PortAllocation, error)
	ReleaseAllocation(ctx context.Context, scope domain.TenantScope, id domain.ID, now time.Time) error
	ReleaseByInstanceAndPurpose(ctx context.Context, scope domain.TenantScope, instanceID domain.ID, purpose string, now time.Time) error
	UpdateCheckStatus(ctx context.Context, scope domain.TenantScope, id domain.ID, status string, at time.Time) error
	HasOverlap(ctx context.Context, scope domain.TenantScope, serverID domain.ID, protocol string, start, end int, excludeID *domain.ID) (bool, error)
}

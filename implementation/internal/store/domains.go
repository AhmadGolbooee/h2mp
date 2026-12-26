package store

import (
	"context"

	"h2mp.local/h2mp/internal/domain"
)

// DomainMappingRepository persists each tenant's separated apex/panel domain
// mapping. Hostname uniqueness is enforced globally by the database because
// DNS names are globally unique.
type DomainMappingRepository interface {
	Get(ctx context.Context, scope domain.TenantScope) (domain.TenantDomainMapping, error)
	Upsert(ctx context.Context, scope domain.TenantScope, mapping domain.TenantDomainMapping) error
	// FindByPanelHostname returns any tenant mapping using the panel hostname or
	// apex domain, used for collision checks before activation.
	FindByHostname(ctx context.Context, hostname string) (domain.TenantDomainMapping, error)
}

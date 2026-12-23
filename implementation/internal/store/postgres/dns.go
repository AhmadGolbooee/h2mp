package postgres

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

type dnsProviderRepo struct{ s *Store }

func (s *Store) DNSProviders() store.DNSProviderRepository { return dnsProviderRepo{s} }

var _ store.DNSProviderRepository = dnsProviderRepo{}

const dnsProviderColumns = `id, tenant_id, name, type, config, credentials_ciphertext, status, last_used_at, created_at, updated_at`

func scanDNSProvider(row interface{ Scan(...any) error }) (domain.DNSProvider, error) {
	var p domain.DNSProvider
	var lastUsed sql.NullTime
	if err := row.Scan(&p.ID, &p.TenantID, &p.Name, &p.Type, &p.Config, &p.CredentialsCiphertext,
		&p.Status, &lastUsed, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return p, store.MapError(err)
	}
	if lastUsed.Valid {
		t := lastUsed.Time.UTC()
		p.LastUsedAt = &t
	}
	p.CreatedAt = p.CreatedAt.UTC()
	p.UpdatedAt = p.UpdatedAt.UTC()
	return p, nil
}

func (r dnsProviderRepo) Create(ctx context.Context, scope domain.TenantScope, p domain.DNSProvider) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if p.TenantID == "" {
		p.TenantID = scope.TenantID
	}
	if p.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "DNS provider tenant does not match scope")
	}
	if err := p.Validate(); err != nil {
		return err
	}
	_, err := r.s.q().ExecContext(ctx, pgRebind(`INSERT INTO dns_providers
		(id, tenant_id, name, type, config, credentials_ciphertext, status, last_used_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?::jsonb, ?, ?, ?, ?, ?)`),
		string(p.ID), string(p.TenantID), strings.TrimSpace(p.Name), p.Type, p.Config, p.CredentialsCiphertext,
		p.Status, pgTimePtr(p.LastUsedAt), p.CreatedAt.UTC(), p.UpdatedAt.UTC())
	if err != nil {
		if store.IsUniqueViolation(err) {
			return domain.ConflictError("DNS provider name already exists")
		}
		return store.MapError(err)
	}
	return nil
}

func (r dnsProviderRepo) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.DNSProvider, error) {
	if err := scope.Validate(); err != nil {
		return domain.DNSProvider{}, err
	}
	row := r.s.q().QueryRowContext(ctx, pgRebind(`SELECT `+dnsProviderColumns+` FROM dns_providers WHERE tenant_id=? AND id=?`), string(scope.TenantID), string(id))
	return scanDNSProvider(row)
}

func (r dnsProviderRepo) List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.DNSProvider, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	rows, err := r.s.q().QueryContext(ctx, pgRebind(`SELECT `+dnsProviderColumns+` FROM dns_providers WHERE tenant_id=? ORDER BY name ASC LIMIT ?`),
		string(scope.TenantID), pgLimit(limit, 100, 500))
	if err != nil {
		return nil, store.MapError(err)
	}
	defer rows.Close()
	var out []domain.DNSProvider
	for rows.Next() {
		item, scanErr := scanDNSProvider(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r dnsProviderRepo) Update(ctx context.Context, scope domain.TenantScope, p domain.DNSProvider) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if p.TenantID != scope.TenantID {
		return domain.ValidationError("tenant_id", "DNS provider tenant does not match scope")
	}
	if err := p.Validate(); err != nil {
		return err
	}
	res, err := r.s.q().ExecContext(ctx, pgRebind(`UPDATE dns_providers SET name=?, type=?, config=?::jsonb, credentials_ciphertext=?, status=?,
		last_used_at=?, updated_at=? WHERE tenant_id=? AND id=?`),
		strings.TrimSpace(p.Name), p.Type, p.Config, p.CredentialsCiphertext, p.Status,
		pgTimePtr(p.LastUsedAt), p.UpdatedAt.UTC(), string(scope.TenantID), string(p.ID))
	if err != nil {
		if store.IsUniqueViolation(err) {
			return domain.ConflictError("DNS provider name already exists")
		}
		return store.MapError(err)
	}
	return requireAffected(res)
}

var _ = time.Now

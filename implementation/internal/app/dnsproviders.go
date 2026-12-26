package app

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/acme"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

const dnsProviderCredentialField = "dns_provider_credentials"

type DNSProviderInput struct {
	Name        string
	Type        string
	Config      json.RawMessage
	Credentials json.RawMessage
}

type DNSProviderView struct {
	ID         domain.ID  `json:"id"`
	Name       string     `json:"name"`
	Type       string     `json:"type"`
	Config     string     `json:"config"`
	Status     string     `json:"status"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

type dnsProviderCredentials struct {
	APIToken string `json:"api_token"`
	APIBase  string `json:"api_base,omitempty"`
}

func dnsProviderView(p domain.DNSProvider) DNSProviderView {
	return DNSProviderView{
		ID: p.ID, Name: p.Name, Type: p.Type, Config: p.Config, Status: p.Status,
		LastUsedAt: p.LastUsedAt, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

func (s *Service) CreateDNSProvider(ctx context.Context, principal *Principal, input DNSProviderInput) (DNSProviderView, error) {
	var view DNSProviderView
	if err := s.Authorize(ctx, principal, "dnsprovider:write"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	name := strings.TrimSpace(input.Name)
	providerType := strings.ToLower(strings.TrimSpace(input.Type))
	if providerType == "" {
		providerType = "cloudflare"
	}
	if providerType != "cloudflare" {
		return view, domain.ValidationError("type", "only cloudflare DNS provider is supported")
	}
	config := "{}"
	if len(input.Config) > 0 {
		config = string(input.Config)
	}
	var creds dnsProviderCredentials
	if err := json.Unmarshal(input.Credentials, &creds); err != nil {
		return view, domain.ValidationError("credentials", "must be a JSON object with api_token")
	}
	if _, err := acme.NewCloudflareProvider(creds.APIToken, creds.APIBase); err != nil {
		return view, domain.ValidationError("credentials", "%v", err)
	}
	id, err := s.nextID()
	if err != nil {
		return view, err
	}
	credsRaw, err := json.Marshal(creds)
	if err != nil {
		return view, err
	}
	ciphertext, err := s.EncryptSecret(credsRaw, SecretAAD(scope.TenantID, id, dnsProviderCredentialField))
	if err != nil {
		return view, domain.NewError(domain.ProblemInternalError, "DNS provider credential encryption failed")
	}
	now := s.now()
	provider := domain.DNSProvider{
		ID: id, TenantID: scope.TenantID, Name: name, Type: providerType, Config: config,
		CredentialsCiphertext: ciphertext, Status: "active", CreatedAt: now, UpdatedAt: now,
	}
	if err := provider.Validate(); err != nil {
		return view, err
	}
	if err := s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.DNSProviders().Create(ctx, scope, provider); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "dns_provider.created", ResourceType: "dns_provider", ResourceID: stringPtr(string(provider.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"name": provider.Name, "type": provider.Type, "status": provider.Status}),
		})
		return err
	}); err != nil {
		return view, err
	}
	return dnsProviderView(provider), nil
}

// UpdateDNSProvider rotates/updates DNS provider metadata and encrypted
// credentials. Omitted fields keep their stored values; a supplied credential
// is re-validated and re-encrypted with the same record-bound AAD.
func (s *Service) UpdateDNSProvider(ctx context.Context, principal *Principal, id domain.ID, input DNSProviderInput) (DNSProviderView, error) {
	var view DNSProviderView
	if err := s.Authorize(ctx, principal, "dnsprovider:write"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	var updated domain.DNSProvider
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		provider, err := tx.DNSProviders().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		if name := strings.TrimSpace(input.Name); name != "" {
			provider.Name = name
		}
		if providerType := strings.ToLower(strings.TrimSpace(input.Type)); providerType != "" {
			if providerType != "cloudflare" {
				return domain.ValidationError("type", "only cloudflare DNS provider is supported")
			}
			provider.Type = providerType
		}
		if len(input.Config) > 0 {
			provider.Config = string(input.Config)
		}
		if len(input.Credentials) > 0 {
			var creds dnsProviderCredentials
			if err := json.Unmarshal(input.Credentials, &creds); err != nil {
				return domain.ValidationError("credentials", "must be a JSON object with api_token")
			}
			if _, err := acme.NewCloudflareProvider(creds.APIToken, creds.APIBase); err != nil {
				return domain.ValidationError("credentials", "%v", err)
			}
			credsRaw, err := json.Marshal(creds)
			if err != nil {
				return err
			}
			ciphertext, err := s.EncryptSecret(credsRaw, SecretAAD(scope.TenantID, provider.ID, dnsProviderCredentialField))
			if err != nil {
				return domain.NewError(domain.ProblemInternalError, "DNS provider credential encryption failed")
			}
			provider.CredentialsCiphertext = ciphertext
		}
		provider.UpdatedAt = s.now()
		if err := provider.Validate(); err != nil {
			return err
		}
		if err := tx.DNSProviders().Update(ctx, scope, provider); err != nil {
			return err
		}
		updated = provider
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "dns_provider.updated", ResourceType: "dns_provider", ResourceID: stringPtr(string(provider.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"name": provider.Name, "type": provider.Type, "status": provider.Status}),
		})
		return err
	})
	if err != nil {
		return view, err
	}
	return dnsProviderView(updated), nil
}

func (s *Service) ListDNSProviders(ctx context.Context, principal *Principal, limit int) ([]DNSProviderView, error) {
	if err := s.Authorize(ctx, principal, "certificate:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	items, err := s.store.DNSProviders().List(ctx, scope, limit)
	if err != nil {
		return nil, err
	}
	out := make([]DNSProviderView, 0, len(items))
	for _, item := range items {
		out = append(out, dnsProviderView(item))
	}
	return out, nil
}

func (s *Service) GetDNSProvider(ctx context.Context, principal *Principal, id domain.ID) (DNSProviderView, error) {
	if err := s.Authorize(ctx, principal, "certificate:read"); err != nil {
		return DNSProviderView{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return DNSProviderView{}, err
	}
	provider, err := s.store.DNSProviders().Get(ctx, scope, id)
	if err != nil {
		return DNSProviderView{}, err
	}
	return dnsProviderView(provider), nil
}

func (s *Service) dnsProviderFor(ctx context.Context, scope domain.TenantScope, id domain.ID) (acme.DNSProvider, error) {
	provider, err := s.store.DNSProviders().Get(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	if provider.Status != "active" {
		return nil, domain.ConflictError("DNS provider is not active")
	}
	raw, err := s.DecryptSecret(provider.CredentialsCiphertext, SecretAAD(provider.TenantID, provider.ID, dnsProviderCredentialField))
	if err != nil {
		return nil, domain.ConflictError("DNS provider credentials are unavailable")
	}
	var creds dnsProviderCredentials
	if err := json.Unmarshal(raw, &creds); err != nil {
		return nil, domain.NewError(domain.ProblemInternalError, "DNS provider credentials are invalid")
	}
	impl, err := acme.NewCloudflareProvider(creds.APIToken, creds.APIBase)
	if err != nil {
		return nil, domain.ConflictError("DNS provider configuration is invalid")
	}
	return impl, nil
}

package app

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// trustedCertificateMaterialTx selects an existing, currently valid,
// non-self-signed certificate from inventory whose SANs cover every required
// SAN for the instance. Unassigned certificates and certificates already
// assigned to the same instance are eligible; certificates assigned to a
// different instance are never stolen. The newest valid certificate wins.
func (s *Service) trustedCertificateMaterialTx(ctx context.Context, tx store.Store, scope domain.TenantScope, instanceID domain.ID, sans []string, now time.Time) (*core.CertificateMaterial, error) {
	certs, err := tx.Certificates().List(ctx, scope, store.CertificateFilter{Limit: 500})
	if err != nil {
		return nil, nil
	}
	var best *core.CertificateMaterial
	var bestNotAfter time.Time
	for _, c := range certs {
		if c.Origin == domain.CertificateOriginSelfSigned {
			continue
		}
		if c.InstanceID != nil && *c.InstanceID != instanceID {
			continue
		}
		if now.Before(c.NotBefore) || !now.Before(c.NotAfter) {
			continue
		}
		keyPEM, decErr := s.DecryptSecret(c.KeyCiphertext, certificateKeyAAD(scope.TenantID, c.ID))
		if decErr != nil || len(keyPEM) == 0 {
			continue
		}
		info, valErr := core.ValidateCertificateBundle(c.CertPEM, string(keyPEM), c.FingerprintSHA256, sans, now)
		if valErr != nil {
			continue
		}
		// A non-platform certificate that is its own issuer is self-signed even
		// when imported; do not prefer it over a genuinely trusted certificate.
		if info.Issuer == info.Subject {
			continue
		}
		if best == nil || info.NotAfter.After(bestNotAfter) {
			m := core.CertificateBundleMaterial(info, string(keyPEM))
			best = &m
			bestNotAfter = info.NotAfter
		}
	}
	return best, nil
}

// ensureDefaultProfileForInstanceTx keeps the default access profile usable
// without manual CLI/API setup: when it has no linked instances yet, link the
// newly created instance and populate a minimal client template/formats.
func (s *Service) ensureDefaultProfileForInstanceTx(ctx context.Context, tx store.Store, scope domain.TenantScope, instanceID domain.ID, instanceName string, sans []string, now time.Time) error {
	profile, err := s.ensureDefaultProfileTx(ctx, tx, scope, now)
	if err != nil {
		return err
	}
	links, err := tx.ProfileInstances().ListInstanceLinks(ctx, scope, profile.ID)
	if err != nil {
		return err
	}
	if len(links) == 0 {
		if err := s.replaceProfileInstanceIDsTx(ctx, tx, scope, profile.ID, []string{string(instanceID)}); err != nil {
			return err
		}
	}
	var tmpl map[string]any
	if err := json.Unmarshal([]byte(profile.ClientTemplate), &tmpl); err != nil || tmpl == nil {
		tmpl = map[string]any{}
	}
	host := ""
	for _, san := range sans {
		candidate := strings.TrimSpace(strings.ToLower(san))
		if candidate == "" || net.ParseIP(candidate) != nil || strings.HasPrefix(candidate, "*.") {
			continue
		}
		host = candidate
		break
	}
	changed := false
	if strings.TrimSpace(asString(tmpl["name"])) == "" {
		tmpl["name"] = instanceName
		changed = true
	}
	if strings.TrimSpace(asString(tmpl["server"])) == "" && host != "" {
		tmpl["server"] = host
		changed = true
	}
	if strings.TrimSpace(asString(tmpl["sni"])) == "" && host != "" {
		tmpl["sni"] = host
		changed = true
	}
	if _, ok := tmpl["alpn"]; !ok {
		tmpl["alpn"] = []string{"h3"}
		changed = true
	}
	if changed {
		raw, marshalErr := json.Marshal(tmpl)
		if marshalErr != nil {
			return marshalErr
		}
		profile.ClientTemplate = string(raw)
	}
	var formats []string
	if err := json.Unmarshal([]byte(profile.SubscriptionFormats), &formats); err != nil || len(formats) == 0 {
		defaultFormats, err := domain.SubscriptionFormatsJSON(domain.DefaultSubscriptionFormats(), true)
		if err != nil {
			return err
		}
		profile.SubscriptionFormats = defaultFormats
		changed = true
	}
	if changed {
		profile.UpdatedAt = now
		if err := profile.Validate(); err != nil {
			return err
		}
		if err := tx.AccessProfiles().Update(ctx, scope, profile); err != nil {
			return err
		}
	}
	return nil
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

// reconcileInstanceAuthMode repairs stale persisted metadata for existing
// installations: the active config document is the source of truth.
func (s *Service) reconcileInstanceAuthMode(ctx context.Context, scope domain.TenantScope, instance *domain.HysteriaInstance) {
	if instance == nil || instance.ActiveConfigID == nil {
		return
	}
	cfg, err := s.store.Configurations().Get(ctx, scope, *instance.ActiveConfigID)
	if err != nil {
		return
	}
	doc, err := s.decryptConfigDocument(ctx, scope, cfg)
	if err != nil {
		return
	}
	want := authModeFor(doc.Input.Auth.Type)
	if instance.AuthMode != want {
		instance.AuthMode = want
		instance.UpdatedAt = s.now()
		_ = s.store.Instances().Update(ctx, scope, *instance)
	}
}

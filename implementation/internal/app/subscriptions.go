package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"net"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/clientconfig"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

const (
	subscriptionTokenPrefix = "h2mp_sub_"
	subscriptionTokenSecret = 32 // bytes -> 43 base64url chars
	subscriptionURLPrefix   = "/sub/v1/"
)

var subscriptionTokenPattern = func(token string) bool {
	if !strings.HasPrefix(token, subscriptionTokenPrefix) {
		return false
	}
	rest := strings.TrimPrefix(token, subscriptionTokenPrefix)
	parts := strings.SplitN(rest, "_", 2)
	if len(parts) != 2 || len(parts[0]) != 8 || len(parts[1]) != 43 {
		return false
	}
	for _, ch := range parts[0] {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return false
		}
	}
	for _, ch := range parts[1] {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}

func (s *Service) generateSubscriptionToken() (token, prefix string, err error) {
	pbuf := make([]byte, 4)
	if _, err := rand.Read(pbuf); err != nil {
		return "", "", domain.NewError(domain.ProblemInternalError, "subscription token generation failed")
	}
	prefix = hex.EncodeToString(pbuf)
	sbuf := make([]byte, subscriptionTokenSecret)
	if _, err := rand.Read(sbuf); err != nil {
		return "", "", domain.NewError(domain.ProblemInternalError, "subscription token generation failed")
	}
	secret := base64.RawURLEncoding.EncodeToString(sbuf)
	return subscriptionTokenPrefix + prefix + "_" + secret, prefix, nil
}

func (s *Service) subscriptionTokenHash(token string) string { return s.hashToken(token) }

// CreateSubscriptionInput describes a new user subscription.
type CreateSubscriptionInput struct {
	UserID                   string
	Label                    string
	Formats                  []string
	ExpiresAt                *time.Time
	MaxConcurrentConnections *int
}

type SubscriptionView struct {
	Subscription domain.Subscription `json:"subscription"`
	URLPath      string              `json:"url_path,omitempty"`
}

type SubscriptionSecretResult struct {
	Subscription domain.Subscription `json:"subscription"`
	Token        string              `json:"token,omitempty"`
	URLPath      string              `json:"url_path,omitempty"`
	URLPaths     map[string]string   `json:"url_paths,omitempty"`
	SecretShown  bool                `json:"secret_shown"`
}

type SubscriptionListInput struct {
	UserID string
	Status string
	Limit  int
	Cursor string
	Sort   string
}

type SubscriptionListPage struct {
	Items      []domain.Subscription
	NextCursor string
}

type UpdateSubscriptionInput struct {
	Label                    *string
	Formats                  *[]string
	ExpiresAt                *time.Time
	ClearExpiresAt           bool
	MaxConcurrentConnections *int
	ExpectedVersion          *domain.Version
}

type RotateSubscriptionInput struct {
	ExpectedVersion *domain.Version
	ExpiresAt       *time.Time
	ClearExpiresAt  bool
}

// SubscriptionRenderResult is a rendered client config. Body contains the
// proxy credential for active delivery and must never be logged or audited.
type SubscriptionRenderResult struct {
	SubscriptionID string
	Format         string
	ContentType    string
	Body           []byte
	ETag           string
	UsageHeader    string
}

func subscriptionFormatsOrProfile(profileFormats string, requested []string) (string, error) {
	if requested != nil {
		return domain.SubscriptionFormatsJSON(requested, true)
	}
	if formats, err := domain.ParseSubscriptionFormats(profileFormats, false); err == nil && len(formats) > 0 {
		return domain.SubscriptionFormatsJSON(formats, true)
	}
	return domain.SubscriptionFormatsJSON(domain.DefaultSubscriptionFormats(), true)
}

func subscriptionTokenAAD(tenantID, subscriptionID domain.ID) []byte {
	return SecretAAD(tenantID, subscriptionID, "subscription_token")
}

func subscriptionURLPaths(token, formatsJSON string) map[string]string {
	formats, err := domain.ParseSubscriptionFormats(formatsJSON, false)
	if err != nil {
		return nil
	}
	paths := make(map[string]string, len(formats)+2)
	for _, format := range formats {
		paths[format] = subscriptionURLPrefix + token + "/" + format
		switch format {
		case domain.SubscriptionFormatXray:
			paths[domain.SubscriptionFormatXrayFragment] = subscriptionURLPrefix + token + "/" + domain.SubscriptionFormatXrayFragment
		case domain.SubscriptionFormatSingBoxFull:
			paths[domain.SubscriptionFormatSingBoxFullFragment] = subscriptionURLPrefix + token + "/" + domain.SubscriptionFormatSingBoxFullFragment
		}
	}
	return paths
}

// SubscriptionLinks decrypts the recoverable token ciphertext (if present) and
// returns the default path plus per-format paths for authenticated admin views.
// Legacy rows created before encrypted token storage return empty links until
// they are rotated.
func (s *Service) SubscriptionLinks(sub domain.Subscription) (string, map[string]string) {
	if len(sub.TokenCiphertext) == 0 {
		return "", nil
	}
	plain, err := s.DecryptSecret(sub.TokenCiphertext, subscriptionTokenAAD(sub.TenantID, sub.ID))
	if err != nil || len(plain) == 0 || len(plain) > 256 {
		return "", nil
	}
	token := string(plain)
	return subscriptionURLPrefix + token, subscriptionURLPaths(token, sub.Formats)
}

func normalizeSubscriptionExpiry(expiresAt *time.Time, now time.Time) (*time.Time, error) {
	if expiresAt == nil {
		return nil, nil
	}
	t := expiresAt.UTC()
	if !t.After(now) {
		return nil, domain.ValidationError("expires_at", "must be in the future")
	}
	return &t, nil
}

func (s *Service) CreateSubscription(ctx context.Context, principal *Principal, input CreateSubscriptionInput) (SubscriptionSecretResult, error) {
	var result SubscriptionSecretResult
	if err := s.Authorize(ctx, principal, "subscription:write"); err != nil {
		return result, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, err
	}
	userID, err := domain.ParseID(strings.TrimSpace(input.UserID))
	if err != nil {
		return result, domain.ValidationError("user_id", "invalid user id")
	}
	now := s.now()
	expiresAt, err := normalizeSubscriptionExpiry(input.ExpiresAt, now)
	if err != nil {
		return result, err
	}
	maxConcurrent := 0
	if input.MaxConcurrentConnections != nil {
		maxConcurrent = *input.MaxConcurrentConnections
	}
	if err := domain.ValidateMaxConcurrentConnections(maxConcurrent); err != nil {
		return result, err
	}
	token, prefix, err := s.generateSubscriptionToken()
	if err != nil {
		return result, err
	}
	subID, err := s.nextID()
	if err != nil {
		return result, err
	}
	tokenCiphertext, err := s.EncryptSecret([]byte(token), subscriptionTokenAAD(scope.TenantID, subID))
	if err != nil {
		return result, domain.NewError(domain.ProblemInternalError, "subscription token encryption failed")
	}
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		user, err := tx.Users().Get(ctx, scope, userID)
		if err != nil {
			return err
		}
		if user.Status == domain.UserDeleted {
			return domain.ConflictError("deleted user cannot have a subscription")
		}
		profile, err := tx.AccessProfiles().Get(ctx, scope, user.AccessProfileID)
		if err != nil {
			return err
		}
		formats, err := subscriptionFormatsOrProfile(profile.SubscriptionFormats, input.Formats)
		if err != nil {
			return err
		}
		label := strings.TrimSpace(input.Label)
		if len(label) > 128 || strings.ContainsAny(label, "\x00\r\n") {
			return domain.ValidationError("label", "invalid label")
		}
		sub := domain.Subscription{
			ID: subID, TenantID: scope.TenantID, UserID: userID, AccessProfileID: profile.ID, Label: label,
			TokenPrefix: prefix, TokenHash: s.subscriptionTokenHash(token), TokenCiphertext: tokenCiphertext,
			Status: domain.SubscriptionActive, Formats: formats, ExpiresAt: expiresAt,
			MaxConcurrentConnections: maxConcurrent, CreatedAt: now, UpdatedAt: now, Version: 1,
		}
		if err := sub.Validate(); err != nil {
			return err
		}
		if err := tx.Subscriptions().Create(ctx, scope, sub); err != nil {
			return err
		}
		// Subscription-bound credential: independent per subscription and never
		// shared with sibling subscriptions or legacy user-bound credentials.
		cred, _, _, err := s.newCredential(ctx, scope, userID, &subID, domain.CredentialUserPass, 1, "", nil, now)
		if err != nil {
			return err
		}
		if err := tx.Credentials().Create(ctx, scope, cred); err != nil {
			return err
		}
		// Clone enabled access-profile quotas into subscription-scoped quotas.
		profileQuotas, err := tx.Accounting().ListQuotasBySubject(ctx, scope, domain.QuotaSubjectAccessProfile, profile.ID)
		if err != nil {
			return err
		}
		for _, pq := range profileQuotas {
			if !pq.Enabled {
				continue
			}
			qid, err := s.nextID()
			if err != nil {
				return err
			}
			q := domain.TrafficQuota{
				ID: qid, TenantID: scope.TenantID, SubjectType: domain.QuotaSubjectSubscription, SubjectID: subID,
				OriginKey: "access_profile:" + string(pq.ID), Period: pq.Period, LimitBytes: pq.LimitBytes,
				ResetAnchor: pq.ResetAnchor, Action: pq.Action, Enabled: true, CreatedAt: now, UpdatedAt: now, Version: 1,
			}
			if err := tx.Accounting().CreateQuota(ctx, scope, q); err != nil {
				return err
			}
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "subscription.created", ResourceType: "subscription", ResourceID: stringPtr(string(sub.ID)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
				"user_id": string(userID), "access_profile_id": string(profile.ID), "formats": formats,
				"token_prefix": prefix, "expires_at": timeStringPtr(expiresAt), "secret_shown_once": true,
				"max_concurrent_connections": maxConcurrent,
			}),
		})
		if err != nil {
			return err
		}
		result.Subscription = sub
		result.Token = token
		result.URLPath = subscriptionURLPrefix + token
		result.URLPaths = subscriptionURLPaths(token, formats)
		result.SecretShown = true
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}

func timeStringPtr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func (s *Service) ListSubscriptions(ctx context.Context, principal *Principal, input SubscriptionListInput) (SubscriptionListPage, error) {
	var page SubscriptionListPage
	if err := s.Authorize(ctx, principal, "subscription:read"); err != nil {
		return page, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return page, err
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		return page, domain.ValidationError("limit", "must be between 1 and 200")
	}
	sortName, ascending, err := parsePageSort(input.Sort)
	if err != nil {
		return page, err
	}
	filter := store.SubscriptionFilter{Ascending: ascending, Limit: limit + 1}
	if raw := strings.TrimSpace(input.UserID); raw != "" {
		id, err := domain.ParseID(raw)
		if err != nil {
			return page, domain.ValidationError("user_id", "invalid user id")
		}
		filter.UserID = &id
	}
	if raw := strings.TrimSpace(input.Status); raw != "" {
		st := domain.SubscriptionStatus(strings.ToLower(raw))
		if !st.Valid() {
			return page, domain.ValidationError("status", "must be active or revoked")
		}
		filter.Status = &st
	}
	beforeTS, beforeID, err := s.decodePageCursor(input.Cursor, "subscriptions:"+sortName, sortName, principal, scope)
	if err != nil {
		return page, err
	}
	filter.BeforeTS, filter.BeforeID = beforeTS, beforeID
	subs, err := s.store.Subscriptions().List(ctx, scope, filter)
	if err != nil {
		return page, err
	}
	if len(subs) > limit {
		subs = subs[:limit]
		last := subs[len(subs)-1]
		page.NextCursor, err = s.encodePageCursor("subscriptions:"+sortName, principal, scope, last.CreatedAt, last.ID)
		if err != nil {
			return page, err
		}
	}
	page.Items = subs
	if page.Items == nil {
		page.Items = []domain.Subscription{}
	}
	return page, nil
}

func principalKey(principal *Principal) string {
	if principal == nil {
		return ""
	}
	if principal.APIKeyID != nil {
		return "apikey:" + string(*principal.APIKeyID)
	}
	if principal.AdministratorID != nil {
		return "admin:" + string(*principal.AdministratorID)
	}
	return ""
}

func (s *Service) GetSubscription(ctx context.Context, principal *Principal, id domain.ID) (domain.Subscription, error) {
	if err := s.Authorize(ctx, principal, "subscription:read"); err != nil {
		return domain.Subscription{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.Subscription{}, err
	}
	return s.store.Subscriptions().Get(ctx, scope, id)
}

func (s *Service) UpdateSubscription(ctx context.Context, principal *Principal, id domain.ID, input UpdateSubscriptionInput) (domain.Subscription, error) {
	if err := s.Authorize(ctx, principal, "subscription:write"); err != nil {
		return domain.Subscription{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.Subscription{}, err
	}
	now := s.now()
	if input.ClearExpiresAt && input.ExpiresAt != nil {
		return domain.Subscription{}, domain.ValidationError("expires_at", "cannot set and clear expiry together")
	}
	var out domain.Subscription
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		sub, err := tx.Subscriptions().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		if input.ExpectedVersion != nil && sub.Version != *input.ExpectedVersion {
			return domain.NewError(domain.ProblemPreconditionFailed, "subscription version conflict")
		}
		changes := map[string]any{}
		if input.Label != nil {
			label := strings.TrimSpace(*input.Label)
			if len(label) > 128 || strings.ContainsAny(label, "\x00\r\n") {
				return domain.ValidationError("label", "invalid label")
			}
			sub.Label = label
			changes["label"] = label
		}
		if input.Formats != nil {
			formats, err := domain.SubscriptionFormatsJSON(*input.Formats, true)
			if err != nil {
				return err
			}
			sub.Formats = formats
			changes["formats"] = formats
		}
		if input.ClearExpiresAt {
			sub.ExpiresAt = nil
			changes["expires_at"] = nil
		} else if input.ExpiresAt != nil {
			exp, err := normalizeSubscriptionExpiry(input.ExpiresAt, now)
			if err != nil {
				return err
			}
			sub.ExpiresAt = exp
			changes["expires_at"] = exp.UTC().Format(time.RFC3339Nano)
		}
		oldLimit := sub.MaxConcurrentConnections
		if input.MaxConcurrentConnections != nil {
			if err := domain.ValidateMaxConcurrentConnections(*input.MaxConcurrentConnections); err != nil {
				return err
			}
			sub.MaxConcurrentConnections = *input.MaxConcurrentConnections
			changes["max_concurrent_connections"] = sub.MaxConcurrentConnections
		}
		sub.UpdatedAt = now
		if err := sub.Validate(); err != nil {
			return err
		}
		if err := tx.Subscriptions().Update(ctx, scope, sub); err != nil {
			return err
		}
		if sub.MaxConcurrentConnections == 0 && oldLimit != 0 {
			if err := s.releaseSubscriptionConnectionsTx(ctx, tx, scope, sub.ID, domain.ConnectionReservationReleased, "limit_unlimited", now); err != nil {
				return err
			}
		}
		sub.Version++
		out = sub
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "subscription.updated", ResourceType: "subscription", ResourceID: stringPtr(string(sub.ID)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
				"user_id": string(sub.UserID), "changes": changes, "version": sub.Version,
			}),
		})
		return err
	})
	return out, err
}

func (s *Service) RevokeSubscription(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "subscription:write"); err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	now := s.now()
	return s.store.WithTx(ctx, func(tx store.Store) error {
		sub, err := tx.Subscriptions().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		if sub.Status == domain.SubscriptionRevoked {
			return nil
		}
		sub.Status = domain.SubscriptionRevoked
		sub.UpdatedAt = now
		if err := tx.Subscriptions().Update(ctx, scope, sub); err != nil {
			return err
		}
		if err := s.releaseSubscriptionConnectionsTx(ctx, tx, scope, sub.ID, domain.ConnectionReservationRevoked, "subscription_revoked", now); err != nil {
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "subscription.revoked", ResourceType: "subscription", ResourceID: stringPtr(string(sub.ID)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
				"user_id": string(sub.UserID), "token_prefix": sub.TokenPrefix,
			}),
		})
		return err
	})
}

func (s *Service) RotateSubscription(ctx context.Context, principal *Principal, id domain.ID, input RotateSubscriptionInput) (SubscriptionSecretResult, error) {
	var result SubscriptionSecretResult
	if err := s.Authorize(ctx, principal, "subscription:write"); err != nil {
		return result, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, err
	}
	now := s.now()
	if input.ClearExpiresAt && input.ExpiresAt != nil {
		return result, domain.ValidationError("expires_at", "cannot set and clear expiry together")
	}
	token, prefix, err := s.generateSubscriptionToken()
	if err != nil {
		return result, err
	}
	tokenCiphertext, err := s.EncryptSecret([]byte(token), subscriptionTokenAAD(scope.TenantID, id))
	if err != nil {
		return result, domain.NewError(domain.ProblemInternalError, "subscription token encryption failed")
	}
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		sub, err := tx.Subscriptions().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		if sub.Status != domain.SubscriptionActive {
			return domain.ConflictError("revoked subscription cannot be rotated")
		}
		if input.ExpectedVersion != nil && sub.Version != *input.ExpectedVersion {
			return domain.NewError(domain.ProblemPreconditionFailed, "subscription version conflict")
		}
		expires := sub.ExpiresAt
		if input.ClearExpiresAt {
			expires = nil
		} else if input.ExpiresAt != nil {
			normalized, err := normalizeSubscriptionExpiry(input.ExpiresAt, now)
			if err != nil {
				return err
			}
			expires = normalized
		}
		expected := sub.Version
		updated, err := tx.Subscriptions().Rotate(ctx, scope, id, prefix, s.subscriptionTokenHash(token), tokenCiphertext, now, expires, &expected)
		if err != nil {
			return err
		}
		if _, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "subscription.rotated", ResourceType: "subscription", ResourceID: stringPtr(string(updated.ID)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
				"user_id": string(updated.UserID), "old_token_prefix": sub.TokenPrefix, "new_token_prefix": prefix,
				"version": updated.Version, "secret_shown_once": true,
			}),
		}); err != nil {
			return err
		}
		result.Subscription = updated
		result.Token = token
		result.URLPath = subscriptionURLPrefix + token
		result.URLPaths = subscriptionURLPaths(token, updated.Formats)
		result.SecretShown = true
		return nil
	})
	return result, err
}

// --- rendering/delivery ---

func validateRequestHost(host string) string {
	host = strings.TrimSpace(host)
	if host == "" || len(host) > 255 || strings.ContainsAny(host, "\x00\r\n/@?#") {
		return ""
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "" || strings.ContainsAny(host, " \t/\\") {
		return ""
	}
	return host
}

func isWildcardHost(host string) bool {
	host = strings.Trim(host, "[]")
	return host == "" || host == "0.0.0.0" || host == "::" || host == "*"
}

func (s *Service) subscriptionInstancesTx(ctx context.Context, tx store.Store, scope domain.TenantScope, profileID domain.ID, tmpl clientconfig.Template, requestHost string) ([]clientconfig.Instance, error) {
	links, err := tx.ProfileInstances().ListInstanceLinks(ctx, scope, profileID)
	if err != nil {
		return nil, err
	}
	if len(links) == 0 {
		return nil, domain.NotFoundError("access profile has no linked Hysteria instances; link at least one instance in Access profiles")
	}
	apexDomain, err := apexDomainForTenant(ctx, tx, scope)
	if err != nil {
		return nil, err
	}
	if apexDomain != "" {
		// Override legacy access-profile server/SNI overrides too so every
		// Hysteria2 subscription/config uses the canonical apex domain.
		tmpl.Server = apexDomain
		tmpl.SNI = apexDomain
	}
	out := make([]clientconfig.Instance, 0, len(links))
	for _, link := range links {
		inst, err := tx.Instances().Get(ctx, scope, link.InstanceID)
		if err != nil {
			return nil, err
		}
		if inst.Status == domain.InstanceDecommissioned || !inst.Enabled {
			continue
		}
		revs, err := tx.Configurations().ListByInstance(ctx, scope, inst.ID)
		if err != nil {
			return nil, err
		}
		var cfg *domain.ServerConfiguration
		if inst.ActiveConfigID != nil {
			for i := range revs {
				if revs[i].ID == *inst.ActiveConfigID {
					cfg = &revs[i]
					break
				}
			}
		}
		if cfg == nil && len(revs) > 0 {
			cfg = &revs[0]
		}
		if cfg == nil {
			continue
		}
		doc, err := s.decryptConfigDocument(ctx, scope, *cfg)
		if err != nil {
			continue
		}
		if apexDomain != "" && !certificateCoversHostname(doc.Certificate.SANs, apexDomain) {
			return nil, domain.ConflictError("instance " + inst.Name + " certificate does not cover apex domain " + apexDomain + "; apply a configuration revision using the apex domain")
		}
		listen := strings.TrimSpace(doc.Input.Listen)
		host, portRaw, err := net.SplitHostPort(listen)
		if err != nil {
			// Listen may be normalized as ":443" (empty host is valid).
			continue
		}
		port, err := strconv.Atoi(portRaw)
		if err != nil || port < 1 || port > 65535 {
			continue
		}
		sanHost := ""
		for _, san := range doc.Input.TLS.SANs {
			candidate := strings.TrimSpace(san)
			if candidate == "" || net.ParseIP(candidate) != nil || strings.HasPrefix(candidate, "*.") {
				continue
			}
			sanHost = candidate
			break
		}
		if isWildcardHost(host) {
			switch {
			case tmpl.Server != "":
				host = tmpl.Server
			case validateRequestHost(requestHost) != "":
				host = validateRequestHost(requestHost)
			case sanHost != "":
				// Admin preview/diagnostics have no request host; use the
				// instance's hostname SAN so they remain renderable.
				host = sanHost
			default:
				return nil, domain.ConflictError("instance listen host is wildcard; set client_template.server")
			}
		}
		if err := validateRenderHost(host); err != nil {
			return nil, err
		}
		sni := tmpl.SNI
		if sni == "" {
			sni = sanHost
		}
		if sni == "" {
			sni = host
		}
		if apexDomain != "" {
			// The separated apex domain is canonical for every Hysteria2
			// subscription/config, overriding legacy template or SAN hosts.
			host = apexDomain
			sni = apexDomain
		}
		alpn := tmpl.ALPN
		if len(alpn) == 0 {
			alpn = []string{"h3"}
		}
		ci := clientconfig.Instance{
			ID: string(inst.ID), Name: inst.Name, ServerHost: host, Port: port, SNI: sni, ALPN: alpn,
			Enabled: true, CertificateFingerprint: doc.Certificate.FingerprintSHA256,
			CertificatePublicKeySHA256: certificatePublicKeySHA256(doc.Certificate.CertPEM),
			IgnoreClientBandwidth:      doc.Input.IgnoreClientBandwidth,
			RequiresClientCert:         doc.Input.TLS.ClientCAPEM != "",
		}
		if doc.Input.Bandwidth != nil {
			// Server upload = client download; server download = client upload.
			ci.ServerBandwidthUpMbps = doc.Input.Bandwidth.UpMbps
			ci.ServerBandwidthDownMbps = doc.Input.Bandwidth.DownMbps
		}
		if doc.Input.TLS.ECH != nil && doc.Input.TLS.ECH.Enabled {
			echList, echErr := core.ECHConfigListBase64(doc.Input.TLS.ECH.KeyPEM)
			if echErr != nil {
				return nil, domain.ConflictError("instance ECH key material is invalid")
			}
			ci.ECHConfigList = echList
		}
		if doc.Input.Obfs != nil && doc.Input.Obfs.Type != "" {
			ci.ObfsType = doc.Input.Obfs.Type
			ci.ObfsPassword = doc.Input.Obfs.Password
			if doc.Input.Obfs.Type == "gecko" {
				ci.ObfsMinPacketSize = doc.Input.Obfs.MinPacketSize
				ci.ObfsMaxPacketSize = doc.Input.Obfs.MaxPacketSize
			}
		}
		if cert, certErr := tx.Certificates().GetByFingerprint(ctx, scope, doc.Certificate.FingerprintSHA256); certErr == nil && cert.Origin != domain.CertificateOriginSelfSigned && cert.Issuer != cert.Subject {
			ci.CertificateTrusted = true
		}
		if hop, hopErr := tx.Hopping().GetActiveForInstance(ctx, scope, inst.ID); hopErr == nil && hop.Enabled && hop.Status == "active" {
			ci.HopPortSet = hop.PortSet
			if ci.HopPortSet == "" && hop.PortStart >= 1 && hop.PortEnd >= hop.PortStart {
				ci.HopPortSet = domain.PortSetFromRange(hop.PortStart, hop.PortEnd)
			}
			ci.HopPortStart = hop.PortStart
			ci.HopPortEnd = hop.PortEnd
			if hop.IntervalMode == "fixed" && hop.IntervalSeconds != nil {
				ci.HopIntervalSeconds = *hop.IntervalSeconds
			} else if hop.IntervalMode == "random" && hop.MinIntervalSeconds != nil && hop.MaxIntervalSeconds != nil {
				ci.HopMinInterval = *hop.MinIntervalSeconds
				ci.HopMaxInterval = *hop.MaxIntervalSeconds
			}
		}
		out = append(out, ci)
	}
	if len(out) == 0 {
		return nil, domain.NotFoundError("subscription has no renderable instances")
	}
	return out, nil
}

func certificatePublicKeySHA256(certPEM string) string {
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil {
		return ""
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return ""
	}
	spki, err := x509.MarshalPKIXPublicKey(cert.PublicKey)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(spki)
	return base64.StdEncoding.EncodeToString(sum[:])
}

func validateRenderHost(host string) error {
	if host == "" || len(host) > 253 || strings.ContainsAny(host, " \t\r\n\x00/?#@") {
		return domain.ValidationError("client_template.server", "invalid server host")
	}
	if net.ParseIP(strings.Trim(host, "[]")) != nil {
		return nil
	}
	for _, ch := range host {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '-') {
			return domain.ValidationError("client_template.server", "invalid server host")
		}
	}
	return nil
}

func (s *Service) renderSubscriptionTx(ctx context.Context, tx store.Store, scope domain.TenantScope, sub domain.Subscription, format, requestHost string, now time.Time) (SubscriptionRenderResult, error) {
	var result SubscriptionRenderResult
	formats, err := domain.ParseSubscriptionFormats(sub.Formats, true)
	if err != nil {
		return result, err
	}
	requestedFormat := strings.ToLower(strings.TrimSpace(format))
	format, _ = domain.NormalizeSubscriptionFormat(requestedFormat)
	if requestedFormat == "" {
		for _, f := range formats {
			if f == domain.SubscriptionFormatURI {
				format = f
				break
			}
		}
		if format == "" {
			format = formats[0]
		}
		requestedFormat = format
	}
	allowed := false
	for _, f := range formats {
		if f == format {
			allowed = true
			break
		}
	}
	if !allowed || !domain.ValidSubscriptionFormat(format) {
		return result, domain.NotFoundError("subscription format not available")
	}
	user, err := tx.Users().Get(ctx, scope, sub.UserID)
	if err != nil {
		return result, domain.NotFoundError("subscription not available")
	}
	if user.Status != domain.UserActive || (user.ExpiresAt != nil && !now.Before(*user.ExpiresAt)) || user.DeletedAt != nil {
		return result, domain.NotFoundError("subscription not available")
	}
	profile, err := tx.AccessProfiles().Get(ctx, scope, sub.AccessProfileID)
	if err != nil {
		return result, domain.NotFoundError("subscription not available")
	}
	links, err := tx.ProfileInstances().ListInstanceLinks(ctx, scope, profile.ID)
	if err != nil {
		return result, err
	}
	// Accounting gaps fail closed for gaps affecting the user/tenant or any
	// linked instance (including tenant-level gaps with no instance).
	checkInstances := []domain.ID{""}
	for _, link := range links {
		checkInstances = append(checkInstances, link.InstanceID)
	}
	seenInst := map[domain.ID]bool{}
	for _, instID := range checkInstances {
		if seenInst[instID] {
			continue
		}
		seenInst[instID] = true
		gaps, err := tx.Accounting().OpenGapsAffecting(ctx, scope, user.ID, instID)
		if err != nil {
			return result, err
		}
		if len(gaps) > 0 {
			return result, domain.NotFoundError("subscription not available")
		}
	}
	eval, err := s.evaluateUserQuotasTx(ctx, tx, scope, user, 0, now)
	if err != nil {
		return result, err
	}
	if !eval.Decision.Allowed {
		return result, domain.NotFoundError("subscription not available")
	}
	tmpl, err := clientconfig.ParseTemplate(profile.ClientTemplate)
	if err != nil {
		return result, domain.ConflictError("access profile client template is invalid")
	}
	if apexDomain, apexErr := apexDomainForTenant(ctx, tx, scope); apexErr != nil {
		return result, apexErr
	} else if apexDomain != "" {
		tmpl.Server = apexDomain
		tmpl.SNI = apexDomain
	}
	instances, err := s.subscriptionInstancesTx(ctx, tx, scope, profile.ID, tmpl, requestHost)
	if err != nil {
		return result, err
	}
	creds, err := tx.Credentials().ListBySubscription(ctx, scope, sub.ID)
	if err != nil {
		return result, err
	}
	if len(creds) == 0 {
		creds, err = tx.Credentials().ListByUser(ctx, scope, user.ID)
		if err != nil {
			return result, err
		}
	}
	var chosen *domain.UserCredential
	// Deterministic selection: subscription-bound credentials first (fallback
	// legacy user-bound only when no subscription credential exists), userpass
	// first then proxy_password; only recoverable active credentials render.
	for i := range creds {
		c := creds[i]
		if c.Status != domain.UserCredentialActive || len(c.SecretCiphertext) == 0 {
			continue
		}
		if c.ExpiresAt != nil && !now.Before(*c.ExpiresAt) {
			continue
		}
		if chosen == nil || (c.Kind == domain.CredentialUserPass && chosen.Kind != domain.CredentialUserPass) {
			cp := c
			chosen = &cp
		}
	}
	if chosen == nil {
		return result, domain.ConflictError("subscription has no recoverable active proxy credential")
	}
	plain, err := s.DecryptSecret(chosen.SecretCiphertext, SecretAAD(scope.TenantID, chosen.ID, "client_credential_secret"))
	if err != nil || len(plain) == 0 || len(plain) > 512 {
		return result, domain.NewError(domain.ProblemInternalError, "subscription credential unavailable")
	}
	body, contentType, err := clientconfig.Render(clientconfig.Input{
		SubscriptionID: string(sub.ID), Username: user.Username, ProfileName: profile.Name,
		CredentialKind: chosen.Kind, CredentialSecret: string(plain), Template: tmpl, Instances: instances, Format: requestedFormat,
	})
	if err != nil {
		return result, domain.ConflictError("subscription configuration could not be rendered")
	}
	usage, err := s.subscriptionUsageTx(ctx, tx, scope, sub, user, now)
	if err != nil {
		return result, err
	}
	sum := sha256.Sum256(body)
	result = SubscriptionRenderResult{
		SubscriptionID: string(sub.ID), Format: format, ContentType: contentType, Body: body,
		ETag: `"` + hex.EncodeToString(sum[:]) + `"`, UsageHeader: usage.HeaderValue(),
	}
	return result, nil
}

// SubscriptionDiagnosticsView is the non-secret variant/format diagnostics for
// one subscription. It never contains credentials, obfuscation passwords,
// ECH private keys or certificate pin material.
type SubscriptionDiagnosticsView struct {
	SubscriptionID string                          `json:"subscription_id"`
	Formats        []string                        `json:"formats"`
	Diagnostics    clientconfig.VariantDiagnostics `json:"diagnostics"`
}

// SubscriptionVariantDiagnostics builds the Cartesian variant catalog,
// exclusions/reasons and exact-representation warnings for a subscription.
func (s *Service) SubscriptionVariantDiagnostics(ctx context.Context, principal *Principal, id domain.ID) (SubscriptionDiagnosticsView, error) {
	var view SubscriptionDiagnosticsView
	if err := s.Authorize(ctx, principal, "subscription:read"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		sub, err := tx.Subscriptions().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		formats, err := domain.ParseSubscriptionFormats(sub.Formats, true)
		if err != nil {
			return err
		}
		profile, err := tx.AccessProfiles().Get(ctx, scope, sub.AccessProfileID)
		if err != nil {
			return err
		}
		tmpl, err := clientconfig.ParseTemplate(profile.ClientTemplate)
		if err != nil {
			return domain.ConflictError("access profile client template is invalid")
		}
		instances, err := s.subscriptionInstancesTx(ctx, tx, scope, profile.ID, tmpl, "")
		if err != nil {
			return err
		}
		diag, err := clientconfig.Diagnose(clientconfig.Input{
			SubscriptionID: string(sub.ID), ProfileName: profile.Name, Template: tmpl,
			Instances: instances, Format: "",
		})
		if err != nil {
			return domain.ConflictError("subscription variants could not be diagnosed")
		}
		view = SubscriptionDiagnosticsView{
			SubscriptionID: string(sub.ID), Formats: formats, Diagnostics: diag,
		}
		return nil
	})
	return view, err
}

// RenderSubscription renders a subscription for an authenticated administrator;
// it enforces the same active/eligibility rules as public delivery.
func (s *Service) RenderSubscription(ctx context.Context, principal *Principal, id domain.ID, format string) (SubscriptionRenderResult, error) {
	var result SubscriptionRenderResult
	if err := s.Authorize(ctx, principal, "subscription:read"); err != nil {
		return result, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, err
	}
	now := s.now()
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		sub, err := tx.Subscriptions().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		if sub.Status != domain.SubscriptionActive || (sub.ExpiresAt != nil && !now.Before(*sub.ExpiresAt)) {
			return domain.NotFoundError("subscription not available")
		}
		result, err = s.renderSubscriptionTx(ctx, tx, scope, sub, format, "", now)
		return err
	})
	return result, err
}

// DeliverSubscription resolves a high-entropy public token and renders the
// requested format after all status/quota/gap checks. Errors intentionally do
// not reveal whether a token exists.
func (s *Service) DeliverSubscription(ctx context.Context, token, format, requestHost string) (SubscriptionRenderResult, error) {
	return s.deliverSubscription(ctx, token, format, requestHost, "")
}

// DeliverSubscriptionQR renders the URI body for QR generation and records the
// delivery under the "qr" analytics format.
func (s *Service) DeliverSubscriptionQR(ctx context.Context, token, requestHost string) (SubscriptionRenderResult, error) {
	return s.deliverSubscription(ctx, token, domain.SubscriptionFormatURI, requestHost, "qr")
}

func (s *Service) deliverSubscription(ctx context.Context, token, format, requestHost, statFormat string) (SubscriptionRenderResult, error) {
	var result SubscriptionRenderResult
	if len(token) > 128 || !subscriptionTokenPattern(token) {
		return result, domain.NotFoundError("subscription not available")
	}
	hash := s.subscriptionTokenHash(token)
	now := s.now()
	statDenied := strings.ToLower(strings.TrimSpace(format))
	statDenied, _ = domain.NormalizeSubscriptionFormat(statDenied)
	if !domain.ValidDeliveryFormat(statDenied) {
		statDenied = domain.SubscriptionFormatURI
	}
	var deliveryErr error
	err := s.store.WithTx(ctx, func(tx store.Store) error {
		sub, err := tx.Subscriptions().GetByTokenHash(ctx, hash)
		if err != nil {
			if domain.IsCode(err, domain.ProblemNotFound) {
				return domain.NotFoundError("subscription not available")
			}
			return err
		}
		if subtleCompare(sub.TokenHash, hash) != 1 {
			return domain.NotFoundError("subscription not available")
		}
		scope, err := domain.NewTenantScope(sub.TenantID)
		if err != nil {
			return err
		}
		if sub.Status != domain.SubscriptionActive || (sub.ExpiresAt != nil && !now.Before(*sub.ExpiresAt)) {
			s.recordSubscriptionDelivery(ctx, tx, scope, sub.ID, statDenied, "denied", now)
			deliveryErr = domain.NotFoundError("subscription not available")
			return nil
		}
		result, err = s.renderSubscriptionTx(ctx, tx, scope, sub, format, requestHost, now)
		if err != nil {
			// Public delivery fails closed with a generic 404 for every
			// eligibility/config/credential failure to avoid a state oracle.
			s.recordSubscriptionDelivery(ctx, tx, scope, sub.ID, statDenied, "denied", now)
			deliveryErr = domain.NotFoundError("subscription not available")
			return nil
		}
		if err := tx.Subscriptions().IncrementFetch(ctx, scope, sub.ID, now); err != nil {
			return err
		}
		successFormat := statFormat
		if successFormat == "" {
			successFormat = result.Format
		}
		s.recordSubscriptionDelivery(ctx, tx, scope, sub.ID, successFormat, "success", now)
		return nil
	})
	if err != nil {
		return SubscriptionRenderResult{}, err
	}
	if deliveryErr != nil {
		return SubscriptionRenderResult{}, deliveryErr
	}
	return result, nil
}

func subtleCompare(a, b string) int {
	if len(a) != len(b) {
		return 0
	}
	var diff byte
	for i := 0; i < len(a); i++ {
		diff |= a[i] ^ b[i]
	}
	if diff == 0 {
		return 1
	}
	return 0
}

// --- profile instance links ---

func parseInstanceIDList(raw []string) ([]domain.ID, error) {
	if len(raw) > 64 {
		return nil, domain.ValidationError("instance_ids", "too many instances")
	}
	seen := map[domain.ID]bool{}
	out := make([]domain.ID, 0, len(raw))
	for _, value := range raw {
		id, err := domain.ParseID(strings.TrimSpace(value))
		if err != nil {
			return nil, domain.ValidationError("instance_ids", "invalid instance id")
		}
		if seen[id] {
			return nil, domain.ValidationError("instance_ids", "duplicate instance id")
		}
		seen[id] = true
		out = append(out, id)
	}
	return out, nil
}

func (s *Service) replaceProfileInstanceIDsTx(ctx context.Context, tx store.Store, scope domain.TenantScope, profileID domain.ID, ids []string) error {
	parsed, err := parseInstanceIDList(ids)
	if err != nil {
		return err
	}
	links := make([]domain.ProfileInstance, 0, len(parsed))
	for i, id := range parsed {
		links = append(links, domain.ProfileInstance{ProfileID: profileID, InstanceID: id, Priority: i})
	}
	return tx.ProfileInstances().ReplaceInstanceLinks(ctx, scope, profileID, links)
}

// ProfileInstanceIDs returns ordered instance IDs linked to a profile.
func (s *Service) ProfileInstanceIDs(ctx context.Context, principal *Principal, profileID domain.ID) ([]string, error) {
	if err := s.Authorize(ctx, principal, "profile:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	links, err := s.store.ProfileInstances().ListInstanceLinks(ctx, scope, profileID)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(links))
	for _, link := range links {
		out = append(out, string(link.InstanceID))
	}
	return out, nil
}

// DeleteSubscriptionResult is the safe result of a hard subscription delete.
type DeleteSubscriptionResult struct {
	Deleted        bool        `json:"deleted"`
	SubscriptionID domain.ID   `json:"subscription_id"`
	UserID         domain.ID   `json:"user_id"`
	AuthID         domain.ID   `json:"auth_id"`
	EffectIDs      []domain.ID `json:"effect_ids"`
}

// DeleteSubscription hard-deletes one subscription and subscription-owned
// ephemeral state while preserving the H2MP User, sibling subscriptions,
// orders, claims, ledger and historical usage references.
func (s *Service) DeleteSubscription(ctx context.Context, principal *Principal, id domain.ID) (DeleteSubscriptionResult, error) {
	var result DeleteSubscriptionResult
	if err := s.Authorize(ctx, principal, "subscription:write"); err != nil {
		return result, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, err
	}
	now := s.now()
	var userID domain.ID
	var effectIDs []domain.ID
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if _, err := tx.Subscriptions().Get(ctx, scope, id); err != nil {
			return err
		}
		uid, effects, err := tx.Subscriptions().Delete(ctx, scope, id, now)
		if err != nil {
			return err
		}
		userID = uid
		effectIDs = effects
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "subscription.deleted", ResourceType: "subscription", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
				"user_id": string(uid), "auth_id": string(id), "effect_ids": effectIDs,
			}),
		})
		return err
	})
	if err != nil {
		return result, err
	}
	s.triggerAuthdSync()
	result = DeleteSubscriptionResult{Deleted: true, SubscriptionID: id, UserID: userID, AuthID: id, EffectIDs: effectIDs}
	return result, nil
}

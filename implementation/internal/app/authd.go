package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"

	"h2mp.local/h2mp/internal/authd"
	"h2mp.local/h2mp/internal/clientconfig"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// AuthdCoordinator is implemented by the CP server to synchronously push
// signed snapshots to authd and verify per-instance listener readiness.
type AuthdCoordinator interface {
	EnsureInstance(ctx context.Context, instanceID string) error
	RequestSync()
}

type authdServiceState struct {
	mu              sync.Mutex
	lastFingerprint map[string]string
	lastSnapshot    map[string]authd.SignedSnapshot
	lastVersion     map[string]int64
	lastIssued      map[string]time.Time
}

func newAuthdServiceState() *authdServiceState {
	return &authdServiceState{
		lastFingerprint: make(map[string]string),
		lastSnapshot:    make(map[string]authd.SignedSnapshot),
		lastVersion:     make(map[string]int64),
		lastIssued:      make(map[string]time.Time),
	}
}

// SetAuthdCoordinator wires the optional CP authd synchronization coordinator.
func (s *Service) SetAuthdCoordinator(c AuthdCoordinator) { s.authdCoord = c }

func (s *Service) triggerAuthdSync() {
	if s.authdCoord != nil {
		s.authdCoord.RequestSync()
	}
}

// CredentialView is write-only metadata for a client credential (never secret/hash).
type CredentialView struct {
	ID                     string                      `json:"id"`
	Kind                   domain.UserCredentialKind   `json:"kind"`
	Version                int64                       `json:"version"`
	Status                 domain.UserCredentialStatus `json:"status"`
	CreatedAt              time.Time                   `json:"created_at"`
	RotatedAt              *time.Time                  `json:"rotated_at,omitempty"`
	ExpiresAt              *time.Time                  `json:"expires_at,omitempty"`
	HasRecoverableSecret   bool                        `json:"has_recoverable_secret"`
	RecoverableSecretShown bool                        `json:"recoverable_secret_shown,omitempty"`
}

func credentialView(c domain.UserCredential) CredentialView {
	return CredentialView{
		ID: string(c.ID), Kind: c.Kind, Version: c.Version, Status: c.Status,
		CreatedAt: c.CreatedAt, RotatedAt: c.RotatedAt, ExpiresAt: c.ExpiresAt,
		HasRecoverableSecret: len(c.SecretCiphertext) > 0,
	}
}

// UserView is a client user with sanitized credential metadata only.
type UserView struct {
	User        domain.ClientUser `json:"user"`
	Credential  *CredentialView   `json:"credential,omitempty"`
	Credentials []CredentialView  `json:"credentials,omitempty"`
}

// CreateUserInput describes a new client user.
type CreateUserInput struct {
	Username        string
	DisplayName     string
	Status          domain.UserStatus
	ExpiresAt       *time.Time
	AccessProfileID string
	AuthPolicyID    string
	Notes           string
	Tags            []string
	CredentialKind  domain.UserCredentialKind
	Password        string
	Quotas          []QuotaInput
}

// CreateUserResult returns the created user and a one-time generated secret.
type CreateUserResult struct {
	User        domain.ClientUser `json:"user"`
	Credential  CredentialView    `json:"credential"`
	Secret      string            `json:"secret,omitempty"`
	SecretShown bool              `json:"secret_shown"`
	Quotas      []QuotaView       `json:"quotas,omitempty"`
}

// RotateCredentialResult returns the rotated credential and a one-time secret.
type RotateCredentialResult struct {
	User        domain.ClientUser `json:"user"`
	Credential  CredentialView    `json:"credential"`
	Secret      string            `json:"secret,omitempty"`
	SecretShown bool              `json:"secret_shown"`
}

// UpdateUserInput describes mutable user fields. Nil fields are unchanged.
type UpdateUserInput struct {
	DisplayName     *string
	Status          *domain.UserStatus
	ExpiresAt       *time.Time
	ClearExpiresAt  bool
	AccessProfileID *string
	AuthPolicyID    *string
	ClearAuthPolicy bool
	Notes           *string
	Tags            *[]string
	ExpectedVersion *domain.Version
}

// RotateCredentialInput selects the rotated credential kind and optional human password.
type RotateCredentialInput struct {
	Kind      domain.UserCredentialKind
	Password  string
	ExpiresAt *time.Time
}

// AccessProfileInput describes access profile create/update fields.
type AccessProfileInput struct {
	Name                string
	Description         string
	ClientTemplate      string
	SubscriptionFormats []string
	IsDefault           bool
	InstanceIDs         []string
	ExpectedVersion     *domain.Version
}

// AuthPolicyInput describes authentication policy create/update fields.
type AuthPolicyInput struct {
	Name                      string
	InstanceID                string
	ClearInstance             bool
	Mode                      domain.AuthPolicyMode
	OfflineSnapshotTTLSeconds *int
	FailClosed                *bool
	DeviceLimitDefault        *int
	OnlineLimitDefault        *int
	IPLimitDefault            *int
	AllowHWID                 bool
	Priority                  *int
	Enabled                   *bool
	ExpectedVersion           *domain.Version
}

func (s *Service) ensureDefaultProfileTx(ctx context.Context, tx store.Store, scope domain.TenantScope, now time.Time) (domain.AccessProfile, error) {
	profiles, err := tx.AccessProfiles().List(ctx, scope, 1000)
	if err != nil {
		return domain.AccessProfile{}, err
	}
	for _, p := range profiles {
		if p.IsDefault {
			return p, nil
		}
	}
	if p, err := tx.AccessProfiles().GetByName(ctx, scope, "Default"); err == nil {
		p.IsDefault = true
		p.UpdatedAt = now
		if err := tx.AccessProfiles().Update(ctx, scope, p); err != nil {
			return domain.AccessProfile{}, err
		}
		return p, nil
	}
	id, err := s.nextID()
	if err != nil {
		return domain.AccessProfile{}, err
	}
	defaultFormats, err := domain.SubscriptionFormatsJSON(domain.DefaultSubscriptionFormats(), true)
	if err != nil {
		return domain.AccessProfile{}, err
	}
	profile := domain.AccessProfile{
		ID: id, TenantID: scope.TenantID, Name: "Default", Description: "Default access profile",
		ClientTemplate: "{}", SubscriptionFormats: defaultFormats, IsDefault: true,
		CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	if err := tx.AccessProfiles().Create(ctx, scope, profile); err != nil {
		return domain.AccessProfile{}, err
	}
	return profile, nil
}

func (s *Service) resolveAccessProfileTx(ctx context.Context, tx store.Store, scope domain.TenantScope, id string, now time.Time) (domain.AccessProfile, error) {
	if strings.TrimSpace(id) == "" {
		return s.ensureDefaultProfileTx(ctx, tx, scope, now)
	}
	profileID, err := domain.ParseID(strings.TrimSpace(id))
	if err != nil {
		return domain.AccessProfile{}, domain.ValidationError("access_profile_id", "invalid access profile id")
	}
	profile, err := tx.AccessProfiles().Get(ctx, scope, profileID)
	if err != nil {
		if domain.IsCode(err, domain.ProblemNotFound) {
			return domain.AccessProfile{}, domain.ValidationError("access_profile_id", "access profile not found")
		}
		return domain.AccessProfile{}, err
	}
	return profile, nil
}

func (s *Service) resolveAuthPolicyTx(ctx context.Context, tx store.Store, scope domain.TenantScope, id string) (*domain.ID, error) {
	if strings.TrimSpace(id) == "" {
		return nil, nil
	}
	policyID, err := domain.ParseID(strings.TrimSpace(id))
	if err != nil {
		return nil, domain.ValidationError("auth_policy_id", "invalid authentication policy id")
	}
	if _, err := tx.AuthPolicies().Get(ctx, scope, policyID); err != nil {
		if domain.IsCode(err, domain.ProblemNotFound) {
			return nil, domain.ValidationError("auth_policy_id", "authentication policy not found")
		}
		return nil, err
	}
	return &policyID, nil
}

func (s *Service) newCredential(ctx context.Context, scope domain.TenantScope, userID domain.ID, subscriptionID *domain.ID, kind domain.UserCredentialKind, version int64, password string, expiresAt *time.Time, now time.Time) (domain.UserCredential, string, bool, error) {
	var zero domain.UserCredential
	_ = ctx
	if kind == "" {
		kind = domain.CredentialUserPass
	}
	if !kind.Valid() {
		return zero, "", false, domain.ValidationError("credential_kind", "must be userpass or proxy_password")
	}
	if kind == domain.CredentialProxyPassword && password != "" {
		return zero, "", false, domain.ValidationError("password", "proxy_password credentials are generated only")
	}
	credID, err := s.nextID()
	if err != nil {
		return zero, "", false, err
	}
	cred := domain.UserCredential{
		ID: credID, TenantID: scope.TenantID, UserID: userID, SubscriptionID: subscriptionID, Kind: kind, Version: version,
		Status: domain.UserCredentialActive, ExpiresAt: expiresAt, CreatedAt: now,
	}
	secretOut := ""
	secretShown := false
	if password != "" {
		if err := crypto.ValidatePasswordPolicy(password); err != nil {
			return zero, "", false, domain.ValidationError("password", "%v", err)
		}
		hash, err := crypto.HashPassword(password, s.cfg.PasswordParams)
		if err != nil {
			return zero, "", false, domain.NewError(domain.ProblemInternalError, "credential hashing failed")
		}
		cred.LookupHash = hash
		cred.SecretCiphertext = []byte{}
	} else {
		secret, err := authd.GenerateCredentialSecret()
		if err != nil {
			return zero, "", false, domain.NewError(domain.ProblemInternalError, "credential generation failed")
		}
		pepper := authd.DeriveCredentialPepper(s.master)
		cred.LookupHash = authd.CredentialLookupHash(pepper, string(scope.TenantID), string(userID), string(kind), version, secret)
		encrypted, err := s.EncryptSecret([]byte(secret), SecretAAD(scope.TenantID, credID, "client_credential_secret"))
		if err != nil {
			return zero, "", false, domain.NewError(domain.ProblemInternalError, "credential encryption failed")
		}
		cred.SecretCiphertext = encrypted
		secretOut = secret
		secretShown = true
	}
	if err := cred.Validate(); err != nil {
		return zero, "", false, err
	}
	return cred, secretOut, secretShown, nil
}

func tagsJSON(tags []string) (string, error) {
	if tags == nil {
		tags = []string{}
	}
	if len(tags) > 64 {
		return "", domain.ValidationError("tags", "too many tags")
	}
	clean := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if len(tag) == 0 || len(tag) > 64 || strings.ContainsAny(tag, "\x00\r\n") {
			return "", domain.ValidationError("tags", "contains an invalid tag")
		}
		clean = append(clean, tag)
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return "", domain.ValidationError("tags", "invalid tags")
	}
	return string(raw), nil
}

func profileAuditMetadata(values map[string]any) string {
	raw, _ := json.Marshal(values)
	return string(raw)
}

// CreateUser creates a client user and an initial generated/password credential.
func (s *Service) CreateUser(ctx context.Context, principal *Principal, input CreateUserInput) (CreateUserResult, error) {
	var result CreateUserResult
	if err := s.Authorize(ctx, principal, "user:write"); err != nil {
		return result, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, err
	}
	username := domain.NormalizeClientUsername(input.Username)
	if err := domain.ValidateClientUsername("username", username); err != nil {
		return result, err
	}
	display := strings.TrimSpace(input.DisplayName)
	if display == "" {
		display = username
	}
	status := input.Status
	if status == "" {
		status = domain.UserActive
	}
	if !status.Valid() || status == domain.UserDeleted {
		return result, domain.ValidationError("status", "invalid initial user status")
	}
	tags, err := tagsJSON(input.Tags)
	if err != nil {
		return result, err
	}
	var quotaSpecs []quotaSpec
	if len(input.Quotas) > 0 {
		if err := s.Authorize(ctx, principal, "quota:write"); err != nil {
			return result, err
		}
		quotaSpecs, err = parseQuotaInputs(input.Quotas)
		if err != nil {
			return result, err
		}
	}
	now := s.now()
	userID, err := s.nextID()
	if err != nil {
		return result, err
	}
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		profile, err := s.resolveAccessProfileTx(ctx, tx, scope, input.AccessProfileID, now)
		if err != nil {
			return err
		}
		policyID, err := s.resolveAuthPolicyTx(ctx, tx, scope, input.AuthPolicyID)
		if err != nil {
			return err
		}
		user := domain.ClientUser{
			ID: userID, TenantID: scope.TenantID, Username: username, DisplayName: display,
			Status: status, ExpiresAt: input.ExpiresAt, AccessProfileID: profile.ID,
			AuthPolicyID: policyID, Notes: input.Notes, Tags: tags,
			CreatedAt: now, UpdatedAt: now, Version: 1,
		}
		if err := user.Validate(); err != nil {
			return err
		}
		if err := tx.Users().Create(ctx, scope, user); err != nil {
			return err
		}
		cred, secret, shown, err := s.newCredential(ctx, scope, userID, nil, input.CredentialKind, 1, input.Password, nil, now)
		if err != nil {
			return err
		}
		if err := tx.Credentials().Create(ctx, scope, cred); err != nil {
			return err
		}
		if len(quotaSpecs) > 0 {
			createdQuotas, err := s.createUserQuotasTx(ctx, tx, scope, principal, userID, quotaSpecs, now)
			if err != nil {
				return err
			}
			result.Quotas = make([]QuotaView, 0, len(createdQuotas))
			for _, q := range createdQuotas {
				result.Quotas = append(result.Quotas, quotaView(q))
			}
		}
		result.User = user
		result.Credential = credentialView(cred)
		result.Credential.RecoverableSecretShown = shown
		result.Secret = secret
		result.SecretShown = shown
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "user.created", ResourceType: "client_user", ResourceID: stringPtr(string(userID)),
			Outcome: domain.AuditSuccess,
			Metadata: profileAuditMetadata(map[string]any{
				"username": username, "status": string(status), "access_profile_id": string(profile.ID),
				"credential_kind": string(cred.Kind), "credential_version": cred.Version,
				"secret_shown_once": shown, "quota_count": len(quotaSpecs),
			}),
		})
		return err
	})
	if err != nil {
		return result, err
	}
	s.triggerAuthdSync()
	return result, nil
}

// GetUser returns a client user with sanitized credential metadata.
func (s *Service) GetUser(ctx context.Context, principal *Principal, id domain.ID) (UserView, error) {
	var view UserView
	if err := s.Authorize(ctx, principal, "user:read"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	user, err := s.store.Users().Get(ctx, scope, id)
	if err != nil {
		return view, err
	}
	creds, err := s.store.Credentials().ListByUser(ctx, scope, id)
	if err != nil {
		return view, err
	}
	view.User = user
	view.Credentials = make([]CredentialView, 0, len(creds))
	for _, c := range creds {
		view.Credentials = append(view.Credentials, credentialView(c))
		if c.Status == domain.UserCredentialActive {
			cv := credentialView(c)
			view.Credential = &cv
		}
	}
	return view, nil
}

// ListUsers returns client users with active credential metadata (never secrets).
func (s *Service) ListUsers(ctx context.Context, principal *Principal, limit int) ([]UserView, error) {
	if err := s.Authorize(ctx, principal, "user:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	users, err := s.store.Users().List(ctx, scope, limit)
	if err != nil {
		return nil, err
	}
	out := make([]UserView, 0, len(users))
	for _, user := range users {
		view := UserView{User: user}
		creds, err := s.store.Credentials().ListByUser(ctx, scope, user.ID)
		if err != nil {
			return nil, err
		}
		for _, c := range creds {
			cv := credentialView(c)
			if c.Status == domain.UserCredentialActive {
				view.Credential = &cv
			}
		}
		out = append(out, view)
	}
	return out, nil
}

// UpdateUser updates mutable client user fields with optimistic concurrency.
func (s *Service) UpdateUser(ctx context.Context, principal *Principal, id domain.ID, input UpdateUserInput) (UserView, error) {
	var view UserView
	if err := s.Authorize(ctx, principal, "user:write"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	now := s.now()
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		user, err := tx.Users().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		if input.ExpectedVersion != nil && user.Version != *input.ExpectedVersion {
			return domain.NewError(domain.ProblemPreconditionFailed, "user version conflict")
		}
		if user.Status == domain.UserDeleted {
			return domain.ConflictError("deleted user cannot be updated")
		}
		if input.DisplayName != nil {
			user.DisplayName = strings.TrimSpace(*input.DisplayName)
		}
		statusChanged := false
		if input.Status != nil {
			if !input.Status.Valid() {
				return domain.ValidationError("status", "invalid user status")
			}
			if *input.Status == domain.UserDeleted {
				return domain.ValidationError("status", "use delete endpoint for deletion")
			}
			if user.Status != *input.Status {
				statusChanged = true
			}
			user.Status = *input.Status
		}
		if input.ClearExpiresAt {
			user.ExpiresAt = nil
		} else if input.ExpiresAt != nil {
			t := input.ExpiresAt.UTC()
			user.ExpiresAt = &t
		}
		if input.AccessProfileID != nil {
			profile, err := s.resolveAccessProfileTx(ctx, tx, scope, *input.AccessProfileID, now)
			if err != nil {
				return err
			}
			user.AccessProfileID = profile.ID
		}
		if input.ClearAuthPolicy {
			user.AuthPolicyID = nil
		} else if input.AuthPolicyID != nil {
			policyID, err := s.resolveAuthPolicyTx(ctx, tx, scope, *input.AuthPolicyID)
			if err != nil {
				return err
			}
			user.AuthPolicyID = policyID
		}
		if input.Notes != nil {
			user.Notes = *input.Notes
		}
		if input.Tags != nil {
			tags, err := tagsJSON(*input.Tags)
			if err != nil {
				return err
			}
			user.Tags = tags
		}
		user.UpdatedAt = now
		if err := user.Validate(); err != nil {
			return err
		}
		if err := tx.Users().Update(ctx, scope, user); err != nil {
			return err
		}
		user.Version++
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "user.updated", ResourceType: "client_user", ResourceID: stringPtr(string(id)),
			Outcome:  domain.AuditSuccess,
			Metadata: profileAuditMetadata(map[string]any{"username": user.Username, "status": string(user.Status), "version": user.Version}),
		})
		if err != nil {
			return err
		}
		if statusChanged {
			reason := ""
			switch user.Status {
			case domain.UserDisabled:
				reason = "disabled"
			case domain.UserExpired:
				reason = "expired"
			case domain.UserQuotaExceeded:
				reason = "quota"
			}
			if reason != "" {
				if _, err := s.enqueueKickTasksTx(ctx, tx, scope, nil, user.ID, reason); err != nil {
					return err
				}
			}
		}
		view = UserView{User: user}
		return nil
	})
	if err != nil {
		return view, err
	}
	s.triggerAuthdSync()
	return s.GetUser(ctx, principal, id)
}

// SetUserEnabled enables or disables a client user (disabled covers suspension).
func (s *Service) SetUserEnabled(ctx context.Context, principal *Principal, id domain.ID, enabled bool) (UserView, error) {
	var view UserView
	if err := s.Authorize(ctx, principal, "user:write"); err != nil {
		return view, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return view, err
	}
	now := s.now()
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		user, err := tx.Users().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		if user.Status == domain.UserDeleted {
			return domain.ConflictError("deleted user cannot be re-enabled")
		}
		action := "user.disabled"
		if enabled {
			user.Status = domain.UserActive
			action = "user.enabled"
		} else {
			user.Status = domain.UserDisabled
		}
		user.UpdatedAt = now
		if err := tx.Users().Update(ctx, scope, user); err != nil {
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: action, ResourceType: "client_user", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"username": user.Username}),
		})
		if err != nil {
			return err
		}
		if !enabled {
			if _, err := s.enqueueKickTasksTx(ctx, tx, scope, nil, user.ID, "disabled"); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return view, err
	}
	s.triggerAuthdSync()
	return s.GetUser(ctx, principal, id)
}

// DeleteUser soft-deletes a user and revokes active credentials.
func (s *Service) DeleteUser(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "user:delete"); err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	now := s.now()
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		user, err := tx.Users().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		if user.Status == domain.UserDeleted {
			return nil
		}
		creds, err := tx.Credentials().ListByUser(ctx, scope, id)
		if err != nil {
			return err
		}
		for _, c := range creds {
			if c.Status == domain.UserCredentialActive {
				if err := tx.Credentials().Revoke(ctx, scope, c.ID, now); err != nil {
					return err
				}
			}
		}
		user.Status = domain.UserDeleted
		user.DeletedAt = &now
		user.UpdatedAt = now
		if err := tx.Users().Update(ctx, scope, user); err != nil {
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "user.deleted", ResourceType: "client_user", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"username": user.Username}),
		})
		if err != nil {
			return err
		}
		if _, err := s.enqueueKickTasksTx(ctx, tx, scope, nil, user.ID, "deleted"); err != nil {
			return err
		}
		return nil
	})
	if err == nil {
		s.triggerAuthdSync()
	}
	return err
}

// RotateUserCredential revokes active credentials and issues a new version.
func (s *Service) RotateUserCredential(ctx context.Context, principal *Principal, id domain.ID, input RotateCredentialInput) (RotateCredentialResult, error) {
	var result RotateCredentialResult
	if err := s.Authorize(ctx, principal, "user:write"); err != nil {
		return result, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, err
	}
	now := s.now()
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		user, err := tx.Users().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		if user.Status == domain.UserDeleted {
			return domain.ConflictError("deleted user cannot rotate credentials")
		}
		existing, err := tx.Credentials().ListByUser(ctx, scope, id)
		if err != nil {
			return err
		}
		kind := input.Kind
		if kind == "" {
			kind = domain.CredentialUserPass
			for _, c := range existing {
				if c.Status == domain.UserCredentialActive {
					kind = c.Kind
				}
			}
		}
		if !kind.Valid() {
			return domain.ValidationError("credential_kind", "must be userpass or proxy_password")
		}
		var nextVersion int64 = 1
		for _, c := range existing {
			if c.Version >= nextVersion {
				nextVersion = c.Version + 1
			}
			if c.Status == domain.UserCredentialActive {
				if err := tx.Credentials().Revoke(ctx, scope, c.ID, now); err != nil {
					return err
				}
			}
		}
		cred, secret, shown, err := s.newCredential(ctx, scope, id, nil, kind, nextVersion, input.Password, input.ExpiresAt, now)
		if err != nil {
			return err
		}
		if err := tx.Credentials().Create(ctx, scope, cred); err != nil {
			return err
		}
		result.User = user
		result.Credential = credentialView(cred)
		result.Credential.RecoverableSecretShown = shown
		result.Secret = secret
		result.SecretShown = shown
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "user.credential.rotated", ResourceType: "client_user", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess,
			Metadata: profileAuditMetadata(map[string]any{
				"username": user.Username, "credential_kind": string(cred.Kind),
				"credential_version": cred.Version, "secret_shown_once": shown,
			}),
		})
		return err
	})
	if err != nil {
		return result, err
	}
	s.triggerAuthdSync()
	return result, nil
}

// --- access profiles ---

func (s *Service) ListAccessProfiles(ctx context.Context, principal *Principal, limit int) ([]domain.AccessProfile, error) {
	if err := s.Authorize(ctx, principal, "profile:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	return s.store.AccessProfiles().List(ctx, scope, limit)
}

func (s *Service) GetAccessProfile(ctx context.Context, principal *Principal, id domain.ID) (domain.AccessProfile, error) {
	if err := s.Authorize(ctx, principal, "profile:read"); err != nil {
		return domain.AccessProfile{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.AccessProfile{}, err
	}
	return s.store.AccessProfiles().Get(ctx, scope, id)
}

func normalizeFormats(formats []string, current string) (string, error) {
	if formats == nil {
		if strings.TrimSpace(current) == "" {
			return "[]", nil
		}
		return current, nil
	}
	return domain.SubscriptionFormatsJSON(formats, false)
}

func (s *Service) CreateAccessProfile(ctx context.Context, principal *Principal, input AccessProfileInput) (domain.AccessProfile, error) {
	var out domain.AccessProfile
	if err := s.Authorize(ctx, principal, "profile:write"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	template := strings.TrimSpace(input.ClientTemplate)
	if template == "" {
		template = "{}"
	}
	if _, err := clientconfig.ParseTemplate(template); err != nil {
		return out, domain.ValidationError("client_template", "%s", err.Error())
	}
	formats, err := normalizeFormats(input.SubscriptionFormats, "")
	if err != nil {
		return out, err
	}
	now := s.now()
	id, err := s.nextID()
	if err != nil {
		return out, err
	}
	profile := domain.AccessProfile{
		ID: id, TenantID: scope.TenantID, Name: strings.TrimSpace(input.Name), Description: input.Description,
		ClientTemplate: template, SubscriptionFormats: formats, IsDefault: input.IsDefault,
		CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	if err := profile.Validate(); err != nil {
		return out, err
	}
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if profile.IsDefault {
			if err := tx.AccessProfiles().ClearDefault(ctx, scope, nil, now); err != nil {
				return err
			}
		}
		if err := tx.AccessProfiles().Create(ctx, scope, profile); err != nil {
			return err
		}
		if err := s.replaceProfileInstanceIDsTx(ctx, tx, scope, profile.ID, input.InstanceIDs); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "access_profile.created", ResourceType: "access_profile", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"name": profile.Name, "is_default": profile.IsDefault}),
		})
		return err
	})
	if err != nil {
		return out, err
	}
	s.triggerAuthdSync()
	return profile, nil
}

func (s *Service) UpdateAccessProfile(ctx context.Context, principal *Principal, id domain.ID, input AccessProfileInput) (domain.AccessProfile, error) {
	var out domain.AccessProfile
	if err := s.Authorize(ctx, principal, "profile:write"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	now := s.now()
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		profile, err := tx.AccessProfiles().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		if input.ExpectedVersion != nil && profile.Version != *input.ExpectedVersion {
			return domain.NewError(domain.ProblemPreconditionFailed, "access profile version conflict")
		}
		if strings.TrimSpace(input.Name) != "" {
			profile.Name = strings.TrimSpace(input.Name)
		}
		if input.Description != "" {
			profile.Description = input.Description
		}
		if strings.TrimSpace(input.ClientTemplate) != "" {
			template := strings.TrimSpace(input.ClientTemplate)
			if _, err := clientconfig.ParseTemplate(template); err != nil {
				return domain.ValidationError("client_template", "%s", err.Error())
			}
			profile.ClientTemplate = template
		}
		formats, err := normalizeFormats(input.SubscriptionFormats, profile.SubscriptionFormats)
		if err != nil {
			return err
		}
		profile.SubscriptionFormats = formats
		if input.IsDefault {
			if err := tx.AccessProfiles().ClearDefault(ctx, scope, &profile.ID, now); err != nil {
				return err
			}
			profile.IsDefault = true
		}
		profile.UpdatedAt = now
		if err := profile.Validate(); err != nil {
			return err
		}
		if err := tx.AccessProfiles().Update(ctx, scope, profile); err != nil {
			return err
		}
		if input.InstanceIDs != nil {
			if err := s.replaceProfileInstanceIDsTx(ctx, tx, scope, profile.ID, input.InstanceIDs); err != nil {
				return err
			}
		}
		profile.Version++
		out = profile
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "access_profile.updated", ResourceType: "access_profile", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"name": profile.Name, "version": profile.Version}),
		})
		return err
	})
	if err == nil {
		s.triggerAuthdSync()
	}
	return out, err
}

func (s *Service) DeleteAccessProfile(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "profile:write"); err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	now := s.now()
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		profile, err := tx.AccessProfiles().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		if err := tx.AccessProfiles().Delete(ctx, scope, id); err != nil {
			if domain.IsCode(err, domain.ProblemConstraintViolation) {
				return domain.ConflictError("access profile is referenced by users")
			}
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "access_profile.deleted", ResourceType: "access_profile", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"name": profile.Name, "deleted_at": now}),
		})
		return err
	})
	if err == nil {
		s.triggerAuthdSync()
	}
	return err
}

// --- authentication policies ---

func (s *Service) ListAuthPolicies(ctx context.Context, principal *Principal, limit int) ([]domain.AuthenticationPolicy, error) {
	if err := s.Authorize(ctx, principal, "policy:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	return s.store.AuthPolicies().List(ctx, scope, limit)
}

func (s *Service) GetAuthPolicy(ctx context.Context, principal *Principal, id domain.ID) (domain.AuthenticationPolicy, error) {
	if err := s.Authorize(ctx, principal, "policy:read"); err != nil {
		return domain.AuthenticationPolicy{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.AuthenticationPolicy{}, err
	}
	return s.store.AuthPolicies().Get(ctx, scope, id)
}

func (s *Service) resolvePolicyInstanceTx(ctx context.Context, tx store.Store, scope domain.TenantScope, raw string) (*domain.ID, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	id, err := domain.ParseID(strings.TrimSpace(raw))
	if err != nil {
		return nil, domain.ValidationError("instance_id", "invalid instance id")
	}
	if _, err := tx.Instances().Get(ctx, scope, id); err != nil {
		if domain.IsCode(err, domain.ProblemNotFound) {
			return nil, domain.ValidationError("instance_id", "instance not found")
		}
		return nil, err
	}
	return &id, nil
}

func (s *Service) CreateAuthPolicy(ctx context.Context, principal *Principal, input AuthPolicyInput) (domain.AuthenticationPolicy, error) {
	var out domain.AuthenticationPolicy
	if err := s.Authorize(ctx, principal, "policy:write"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	mode := input.Mode
	if mode == "" {
		mode = domain.AuthPolicyHTTP
	}
	ttl := authd.DefaultTTLSeconds
	if input.OfflineSnapshotTTLSeconds != nil {
		ttl = *input.OfflineSnapshotTTLSeconds
	}
	if input.FailClosed != nil && !*input.FailClosed {
		return out, domain.ValidationError("fail_closed", "fail_closed must remain true in M6")
	}
	priority := 0
	if input.Priority != nil {
		priority = *input.Priority
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	now := s.now()
	id, err := s.nextID()
	if err != nil {
		return out, err
	}
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		instanceID, err := s.resolvePolicyInstanceTx(ctx, tx, scope, input.InstanceID)
		if err != nil {
			return err
		}
		policy := domain.AuthenticationPolicy{
			ID: id, TenantID: scope.TenantID, Name: strings.TrimSpace(input.Name), InstanceID: instanceID,
			Mode: mode, OfflineSnapshotTTLSeconds: ttl, FailClosed: true,
			DeviceLimitDefault: input.DeviceLimitDefault, OnlineLimitDefault: input.OnlineLimitDefault,
			IPLimitDefault: input.IPLimitDefault, AllowHWID: input.AllowHWID, Priority: priority,
			Enabled: enabled, CreatedAt: now, UpdatedAt: now, Version: 1,
		}
		if err := policy.Validate(); err != nil {
			return err
		}
		if err := tx.AuthPolicies().Create(ctx, scope, policy); err != nil {
			return err
		}
		out = policy
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "auth_policy.created", ResourceType: "authentication_policy", ResourceID: stringPtr(string(id)),
			Outcome:  domain.AuditSuccess,
			Metadata: profileAuditMetadata(map[string]any{"name": policy.Name, "mode": string(policy.Mode), "ttl_seconds": policy.OfflineSnapshotTTLSeconds, "enabled": policy.Enabled}),
		})
		return err
	})
	if err == nil {
		s.triggerAuthdSync()
	}
	return out, err
}

func (s *Service) UpdateAuthPolicy(ctx context.Context, principal *Principal, id domain.ID, input AuthPolicyInput) (domain.AuthenticationPolicy, error) {
	var out domain.AuthenticationPolicy
	if err := s.Authorize(ctx, principal, "policy:write"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	now := s.now()
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		policy, err := tx.AuthPolicies().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		if input.ExpectedVersion != nil && policy.Version != *input.ExpectedVersion {
			return domain.NewError(domain.ProblemPreconditionFailed, "authentication policy version conflict")
		}
		if strings.TrimSpace(input.Name) != "" {
			policy.Name = strings.TrimSpace(input.Name)
		}
		if input.ClearInstance {
			policy.InstanceID = nil
		} else if strings.TrimSpace(input.InstanceID) != "" {
			instanceID, err := s.resolvePolicyInstanceTx(ctx, tx, scope, input.InstanceID)
			if err != nil {
				return err
			}
			policy.InstanceID = instanceID
		}
		if input.Mode != "" {
			policy.Mode = input.Mode
		}
		if input.OfflineSnapshotTTLSeconds != nil {
			policy.OfflineSnapshotTTLSeconds = *input.OfflineSnapshotTTLSeconds
		}
		if input.FailClosed != nil {
			if !*input.FailClosed {
				return domain.ValidationError("fail_closed", "fail_closed must remain true in M6")
			}
			policy.FailClosed = true
		}
		if input.DeviceLimitDefault != nil {
			policy.DeviceLimitDefault = input.DeviceLimitDefault
		}
		if input.OnlineLimitDefault != nil {
			policy.OnlineLimitDefault = input.OnlineLimitDefault
		}
		if input.IPLimitDefault != nil {
			policy.IPLimitDefault = input.IPLimitDefault
		}
		if input.Priority != nil {
			policy.Priority = *input.Priority
		}
		if input.Enabled != nil {
			policy.Enabled = *input.Enabled
		}
		policy.UpdatedAt = now
		if err := policy.Validate(); err != nil {
			return err
		}
		if err := tx.AuthPolicies().Update(ctx, scope, policy); err != nil {
			return err
		}
		policy.Version++
		out = policy
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "auth_policy.updated", ResourceType: "authentication_policy", ResourceID: stringPtr(string(id)),
			Outcome:  domain.AuditSuccess,
			Metadata: profileAuditMetadata(map[string]any{"name": policy.Name, "mode": string(policy.Mode), "ttl_seconds": policy.OfflineSnapshotTTLSeconds, "enabled": policy.Enabled}),
		})
		return err
	})
	if err == nil {
		s.triggerAuthdSync()
	}
	return out, err
}

func (s *Service) DeleteAuthPolicy(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "policy:write"); err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		policy, err := tx.AuthPolicies().Get(ctx, scope, id)
		if err != nil {
			return err
		}
		if err := tx.AuthPolicies().Delete(ctx, scope, id); err != nil {
			if domain.IsCode(err, domain.ProblemConstraintViolation) {
				return domain.ConflictError("authentication policy is referenced by users")
			}
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "auth_policy.deleted", ResourceType: "authentication_policy", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"name": policy.Name}),
		})
		return err
	})
	if err == nil {
		s.triggerAuthdSync()
	}
	return err
}

// --- live CP decision channel ---

func (s *Service) findInstanceAny(ctx context.Context, id domain.ID) (domain.HysteriaInstance, error) {
	instances, err := s.store.Instances().ListAll(ctx, 5000)
	if err != nil {
		return domain.HysteriaInstance{}, err
	}
	for _, inst := range instances {
		if inst.ID == id {
			return inst, nil
		}
	}
	return domain.HysteriaInstance{}, domain.NotFoundError("instance not found")
}

func userEligibilityDecision(user domain.ClientUser, cred domain.UserCredential, now time.Time) (bool, string) {
	if cred.Status != domain.UserCredentialActive {
		return false, authd.ReasonCredentialRevoked
	}
	if cred.ExpiresAt != nil && !now.Before(*cred.ExpiresAt) {
		return false, authd.ReasonCredentialExpired
	}
	switch user.Status {
	case domain.UserActive:
	case domain.UserDisabled:
		return false, authd.ReasonUserDisabled
	case domain.UserExpired:
		return false, authd.ReasonUserExpired
	case domain.UserDeleted:
		return false, authd.ReasonUserDeleted
	case domain.UserQuotaExceeded:
		return false, authd.ReasonUserQuotaExceededStatus
	default:
		return false, authd.ReasonUserDisabled
	}
	if user.ExpiresAt != nil && !now.Before(*user.ExpiresAt) {
		return false, authd.ReasonUserExpired
	}
	return true, authd.ReasonOK
}

func (s *Service) verifyDBUserpass(ctx context.Context, scope domain.TenantScope, user domain.ClientUser, password string) (bool, domain.UserCredential, string) {
	creds, err := s.store.Credentials().ListByUser(ctx, scope, user.ID)
	if err != nil {
		return false, domain.UserCredential{}, authd.ReasonBadCredential
	}
	pepper := authd.DeriveCredentialPepper(s.master)
	var last domain.UserCredential
	matched := 0
	var matchedCred domain.UserCredential
	for _, cred := range creds {
		if cred.Kind != domain.CredentialUserPass || cred.Status != domain.UserCredentialActive {
			continue
		}
		last = cred
		if strings.HasPrefix(cred.LookupHash, "$argon2id$") {
			ok, err := crypto.VerifyPassword(password, cred.LookupHash)
			if err == nil && ok {
				matched++
				matchedCred = cred
			}
			continue
		}
		if authd.VerifyCredentialLookup(pepper, string(scope.TenantID), string(user.ID), user.Username, string(cred.Kind), cred.Version, password, cred.LookupHash) {
			matched++
			matchedCred = cred
		}
	}
	if matched == 1 {
		return true, matchedCred, authd.ReasonOK
	}
	return false, last, authd.ReasonBadCredential
}

func (s *Service) verifyDBProxy(ctx context.Context, scope domain.TenantScope, candidate string) (domain.ClientUser, domain.UserCredential, bool) {
	pepper := authd.DeriveCredentialPepper(s.master)
	lookup := authd.ProxyLookupHash(pepper, string(scope.TenantID), candidate)
	cred, err := s.store.Credentials().GetByLookupHash(ctx, scope, lookup)
	if err != nil || cred.Status != domain.UserCredentialActive || cred.Kind != domain.CredentialProxyPassword {
		return domain.ClientUser{}, domain.UserCredential{}, false
	}
	user, err := s.store.Users().Get(ctx, scope, cred.UserID)
	if err != nil {
		return domain.ClientUser{}, domain.UserCredential{}, false
	}
	return user, cred, true
}

// DecideClientAuth is the M6-compatible live CP decision wrapper.
func (s *Service) DecideClientAuth(ctx context.Context, instanceID, addr, auth string, tx uint64) (authd.CPDecisionResponse, error) {
	return s.DecideClientAuthWithDecision(ctx, instanceID, addr, auth, tx, "")
}

// DecideClientAuthWithDecision is the CP live decision used by authd over the
// protected local Unix socket. It checks credential/status/expiry, open
// accounting gaps, atomic multi-quota limits and creates an idempotent TTL
// reservation (fixed configurable amount) for allowed quota-limited users.
func (s *Service) DecideClientAuthWithDecision(ctx context.Context, instanceID, addr, auth string, tx uint64, decisionID string) (authd.CPDecisionResponse, error) {
	var resp authd.CPDecisionResponse
	_ = addr
	_ = tx
	id, err := domain.ParseID(strings.TrimSpace(instanceID))
	if err != nil {
		return resp, domain.ValidationError("instance_id", "invalid instance id")
	}
	inst, err := s.findInstanceAny(ctx, id)
	if err != nil {
		return resp, err
	}
	if inst.Status == domain.InstanceDecommissioned {
		resp.Reason = authd.ReasonInternalError
		return resp, nil
	}
	scope, err := domain.NewTenantScope(inst.TenantID)
	if err != nil {
		return resp, err
	}
	if len(auth) == 0 || len(auth) > authd.MaxCallbackAuthBytes || strings.ContainsRune(auth, 0) {
		resp.Reason = authd.ReasonBadCredential
		return resp, nil
	}
	now := s.now()
	username, password, hasColon := strings.Cut(auth, ":")
	var matchedUser *domain.ClientUser
	var matchedCred domain.UserCredential
	if hasColon {
		lower := domain.NormalizeClientUsername(username)
		if len(lower) > 0 && len(lower) <= 64 {
			if user, uErr := s.store.Users().GetByUsername(ctx, scope, lower); uErr == nil {
				ok, cred, reason := s.verifyDBUserpass(ctx, scope, user, password)
				if !ok {
					resp.Reason = reason
					return resp, nil
				}
				eligible, reason := userEligibilityDecision(user, cred, now)
				if !eligible {
					resp.Reason = reason
					return resp, nil
				}
				u := user
				matchedUser = &u
				matchedCred = cred
			}
		}
		if matchedUser == nil {
			if s.dummyVerifyForUnknown(password) {
				// dummy work only
			}
		}
	}
	if matchedUser == nil {
		if user, cred, ok := s.verifyDBProxy(ctx, scope, auth); ok {
			eligible, reason := userEligibilityDecision(user, cred, now)
			if !eligible {
				resp.Reason = reason
				return resp, nil
			}
			u := user
			matchedUser = &u
			matchedCred = cred
		}
	}
	if matchedUser == nil {
		resp.Reason = authd.ReasonUnknownUser
		return resp, nil
	}
	resp = authd.CPDecisionResponse{
		Allow: true, ID: string(matchedUser.ID), Reason: authd.ReasonOK, Username: matchedUser.Username,
		CredentialKind: string(matchedCred.Kind), CredentialVersion: matchedCred.Version,
	}
	triggerSync := false
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		user, err := tx.Users().Get(ctx, scope, matchedUser.ID)
		if err != nil {
			return err
		}
		if err := tx.Accounting().LockUser(ctx, scope, user.ID); err != nil {
			return err
		}
		user, err = tx.Users().Get(ctx, scope, matchedUser.ID)
		if err != nil {
			return err
		}
		eligible, reason := userEligibilityDecision(user, matchedCred, now)
		if !eligible {
			resp.Allow = false
			resp.Reason = reason
			return nil
		}
		gaps, err := tx.Accounting().OpenGapsAffecting(ctx, scope, user.ID, inst.ID)
		if err != nil {
			return err
		}
		if len(gaps) > 0 {
			resp.Allow = false
			resp.Reason = authd.ReasonAccountingGap
			resp.ID = ""
			_, _ = s.auditTx(ctx, tx, domain.AuditAppend{
				TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("accounting"),
				Action: "auth.client.quota_fail_closed", ResourceType: "client_user", ResourceID: stringPtr(string(user.ID)),
				Outcome: domain.AuditDenied, Metadata: profileAuditMetadata(map[string]any{
					"reason": "accounting_gap", "instance_id": string(inst.ID), "gap_count": len(gaps),
				}),
			})
			triggerSync = false
			return nil
		}
		// reserveConnection enforces the per-subscription concurrent limit
		// atomically only after all credential/user/gap/quota checks pass, so
		// failed auth never consumes a slot.
		reserveConnection := func() error {
			if !resp.Allow {
				return nil
			}
			sub, subErr := tx.Subscriptions().GetActiveByUser(ctx, scope, user.ID)
			if subErr != nil {
				if domain.IsCode(subErr, domain.ProblemNotFound) {
					return nil
				}
				return subErr
			}
			if sub.Status != domain.SubscriptionActive || sub.MaxConcurrentConnections <= 0 {
				return nil
			}
			resID, created, allowed, active, limit, resErr := s.reserveConnectionSlotTx(ctx, tx, scope, sub, user.ID, inst.ID, decisionID, now)
			if resErr != nil {
				return resErr
			}
			if !allowed {
				// Release a quota reservation created earlier in this same
				// transaction so denied auth leaves no booked capacity.
				if resp.ReservationID != "" {
					if qres, gErr := tx.Accounting().GetReservation(ctx, scope, domain.ID(resp.ReservationID)); gErr == nil && qres.Status == domain.ReservationActive {
						qres.Status = domain.ReservationReleased
						qres.ReleasedBytes = qres.AmountBytes
						qres.HeldBytes = 0
						released := now
						qres.ResolvedAt = &released
						qres.Resolution = "connection_limit_denied"
						if updErr := tx.Accounting().UpdateReservation(ctx, scope, qres); updErr != nil {
							return updErr
						}
					}
				}
				resp.Allow = false
				resp.ID = ""
				resp.Reason = authd.ReasonConnectionLimitReached
				resp.ReservationID = ""
				resp.ConnectionReservationID = ""
				_, auditErr := s.auditTx(ctx, tx, domain.AuditAppend{
					TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("accounting"),
					Action: "auth.client.concurrent_limit", ResourceType: "client_user", ResourceID: stringPtr(string(user.ID)),
					Outcome: domain.AuditDenied, Metadata: profileAuditMetadata(map[string]any{
						"subscription_id": string(sub.ID), "instance_id": string(inst.ID),
						"limit": limit, "active_connections": active, "source": "auth_decision",
					}),
				})
				return auditErr
			}
			resp.ConnectionReservationID = resID
			if created {
				_, auditErr := s.auditTx(ctx, tx, domain.AuditAppend{
					TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("accounting"),
					Action: "auth.client.connection_reserved", ResourceType: "connection_reservation", ResourceID: stringPtr(resID),
					Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
						"user_id": string(user.ID), "subscription_id": string(sub.ID), "instance_id": string(inst.ID),
						"limit": limit, "active_connections_before": active, "source": "auth_decision",
					}),
				})
				if auditErr != nil {
					return auditErr
				}
			}
			return nil
		}
		requested := s.cfg.QuotaReservationBytes
		quotas, err := tx.Accounting().ListEnabledQuotasForUser(ctx, scope, user.ID, user.AccessProfileID)
		if err != nil {
			return err
		}
		if len(quotas) > 0 {
			idempotencyKey := ""
			if strings.TrimSpace(decisionID) != "" {
				decisionID = strings.TrimSpace(decisionID)
				if len(decisionID) > 128 || strings.ContainsAny(decisionID, "\x00\r\n") {
					return domain.ValidationError("decision_id", "invalid decision id")
				}
				idempotencyKey = "decision:" + decisionID
				if existing, gErr := tx.Accounting().GetReservationByIdempotency(ctx, scope, idempotencyKey); gErr == nil {
					resp.ReservationID = string(existing.ID)
					return reserveConnection()
				} else if !domain.IsCode(gErr, domain.ProblemNotFound) {
					return gErr
				}
			}
			eval, err := s.evaluateUserQuotasTx(ctx, tx, scope, user, requested, now)
			if err != nil {
				return err
			}
			// EvaluateQuotaSet returns notify-only exhaustion as allowed.
			if !eval.Decision.Allowed {
				resp.Allow = false
				resp.Reason = authd.ReasonQuotaExceeded
				resp.ID = ""
				resp.QuotaAction = string(eval.Decision.Action)
				if eval.Decision.Action == domain.QuotaActionDisable && user.Status == domain.UserActive {
					user.Status = domain.UserQuotaExceeded
					user.UpdatedAt = now
					if err := tx.Users().Update(ctx, scope, user); err != nil {
						return err
					}
					var limiting domain.QuotaUsageState
					for _, state := range eval.Decision.States {
						if state.Quota.ID == eval.Decision.LimitingQuotaID {
							limiting = state
							break
						}
					}
					if _, err := s.auditTx(ctx, tx, domain.AuditAppend{
						TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("accounting"),
						Action: "quota.exhausted", ResourceType: "client_user", ResourceID: stringPtr(string(user.ID)),
						Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
							"quota_id": string(eval.Decision.LimitingQuotaID), "period": string(limiting.Quota.Period),
							"action": string(domain.QuotaActionDisable), "used_bytes": limiting.UsedBytes,
							"reserved_bytes": limiting.ReservedBytes, "limit_bytes": limiting.Quota.LimitBytes,
							"manual_reenable_required": true, "kick": true, "source": "auth_decision",
						}),
					}); err != nil {
						return err
					}
					if _, err := s.enqueueKickTasksTx(ctx, tx, scope, nil, user.ID, "quota"); err != nil {
						return err
					}
					triggerSync = true
				} else if eval.Decision.Action == domain.QuotaActionBlockAuth || eval.Decision.Action == domain.QuotaActionNotifyOnly {
					_, err := s.auditTx(ctx, tx, domain.AuditAppend{
						TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("accounting"),
						Action: "quota.auth_denied", ResourceType: "client_user", ResourceID: stringPtr(string(user.ID)),
						Outcome: domain.AuditDenied, Metadata: profileAuditMetadata(map[string]any{
							"action": string(eval.Decision.Action), "limiting_quota_id": string(eval.Decision.LimitingQuotaID),
							"instance_id": string(inst.ID), "source": "auth_decision",
						}),
					})
					if err != nil {
						return err
					}
				}
				return nil
			}
			if eval.Decision.NotifyOnly {
				_, err := s.auditTx(ctx, tx, domain.AuditAppend{
					TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("accounting"),
					Action: "quota.notify_only", ResourceType: "client_user", ResourceID: stringPtr(string(user.ID)),
					Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
						"instance_id": string(inst.ID), "source": "auth_decision",
					}),
				})
				if err != nil {
					return err
				}
			}
			if idempotencyKey == "" {
				idemID, idErr := s.nextID()
				if idErr != nil {
					return idErr
				}
				idempotencyKey = "decision:" + string(idemID)
			}
			resID, idErr := s.nextID()
			if idErr != nil {
				return idErr
			}
			res := domain.QuotaReservation{
				ID: resID, TenantID: scope.TenantID, UserID: user.ID, InstanceID: &inst.ID,
				IdempotencyKey: idempotencyKey, Source: domain.ReservationSourceLive, Status: domain.ReservationActive,
				AmountBytes: requested, CreatedAt: now, ExpiresAt: now.Add(s.cfg.QuotaReservationTTL),
				RenewedAt: &now, LastActivityAt: &now, Version: 1,
			}
			if err := tx.Accounting().CreateReservation(ctx, scope, res); err != nil {
				if store.IsUniqueViolation(err) {
					existing, gErr := tx.Accounting().GetReservationByIdempotency(ctx, scope, idempotencyKey)
					if gErr == nil {
						resp.ReservationID = string(existing.ID)
						return reserveConnection()
					}
				}
				return err
			}
			resp.ReservationID = string(res.ID)
			_, err = s.auditTx(ctx, tx, domain.AuditAppend{
				TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("accounting"),
				Action: "quota.reservation.created", ResourceType: "quota_reservation", ResourceID: stringPtr(string(res.ID)),
				Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
					"user_id": string(user.ID), "instance_id": string(inst.ID), "amount_bytes": requested,
					"expires_at": res.ExpiresAt.UTC().Format(time.RFC3339Nano), "source": "live",
				}),
			})
			if err != nil {
				return err
			}
			return reserveConnection()
		}
		return reserveConnection()
	})
	if err != nil {
		return authd.CPDecisionResponse{}, err
	}
	if triggerSync {
		s.triggerAuthdSync()
	}
	return resp, nil
}

func (s *Service) dummyVerifyForUnknown(password string) bool {
	// Reuse the M2 dummy Argon2id hash to keep unknown-user attempts comparable.
	_, _ = crypto.VerifyPassword(password, s.dummyHash)
	return true
}

// --- audit ingest ---

func auditActionForDecision(ev authd.DecisionEvent) string {
	if ev.Outcome == "success" {
		return "auth.client.success"
	}
	switch ev.Reason {
	case authd.ReasonRateLimited:
		return "auth.client.rate_limited"
	case authd.ReasonMalformedRequest, authd.ReasonUnsupportedMethod, authd.ReasonWrongRoute,
		authd.ReasonUnsupportedMediaType, authd.ReasonPayloadTooLarge:
		return "auth.client.malformed"
	case authd.ReasonUnauthorizedInstance:
		return "auth.client.unauthorized"
	case authd.ReasonConnectionLimitReached, authd.ReasonConnectionLimitUnavailable:
		return "auth.client.concurrent_limit"
	case authd.ReasonDependencyUnavailable, authd.ReasonInternalError:
		return "auth.client.error"
	default:
		return "auth.client.failure"
	}
}

// IngestAuthdAuditEvents appends authd decision events to the tenant audit
// hash chain. No submitted auth values are accepted or persisted.
func (s *Service) IngestAuthdAuditEvents(ctx context.Context, events []authd.DecisionEvent) (int, error) {
	if len(events) > 100 {
		return 0, domain.ValidationError("events", "too many events in batch")
	}
	if len(events) == 0 {
		return 0, nil
	}
	instances, err := s.store.Instances().ListAll(ctx, 5000)
	if err != nil {
		return 0, err
	}
	byID := make(map[string]domain.HysteriaInstance, len(instances))
	for _, inst := range instances {
		byID[string(inst.ID)] = inst
	}
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		now := s.now()
		for _, ev := range events {
			if strings.TrimSpace(ev.EventID) == "" || len(ev.EventID) > 128 ||
				strings.TrimSpace(ev.Reason) == "" || len(ev.Reason) > 64 {
				return domain.ValidationError("events", "invalid decision event")
			}
			if ev.Outcome != "success" && ev.Outcome != "failure" && ev.Outcome != "denied" {
				return domain.ValidationError("events", "invalid outcome")
			}
			inst, ok := byID[ev.InstanceID]
			if !ok || string(inst.TenantID) != ev.TenantID {
				return domain.ValidationError("events", "unknown instance/tenant")
			}
			outcome := domain.AuditFailure
			if ev.Outcome == "success" {
				outcome = domain.AuditSuccess
			} else if ev.Outcome == "denied" {
				outcome = domain.AuditDenied
			}
			actorID := "authd"
			resourceID := ev.InstanceID
			meta := map[string]any{
				"event_id": ev.EventID, "reason": ev.Reason, "user_id": ev.UserID,
				"username": ev.Username, "client_addr": ev.ClientAddr,
				"credential_kind": ev.CredentialKind, "credential_version": ev.CredentialVersion,
				"connection_reservation_id": ev.ConnectionReservationID,
				"authd_timestamp":           ev.Timestamp.UTC().Format(time.RFC3339Nano),
			}
			if ev.UserID != "" {
				// Keep resource_type instance-focused so node audit queries work;
				// user id is also in metadata.
				meta["user_id"] = ev.UserID
			}
			_, err := s.auditTx(ctx, tx, domain.AuditAppend{
				TenantID: &inst.TenantID, TS: now, ActorType: domain.ActorSystem, ActorID: &actorID,
				Action: auditActionForDecision(ev), ResourceType: "hysteria_instance", ResourceID: &resourceID,
				Outcome: outcome, Metadata: profileAuditMetadata(meta),
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(events), nil
}

// --- signed authd state builder ---

type snapshotContent struct {
	TenantID   string               `json:"tenant_id"`
	InstanceID string               `json:"instance_id"`
	TTLSeconds int                  `json:"ttl_seconds"`
	Users      []authd.SnapshotUser `json:"users"`
}

func (s *Service) buildSnapshotUsersForInstance(ctx context.Context, scope domain.TenantScope, inst domain.HysteriaInstance, users []domain.ClientUser, creds map[domain.ID][]domain.UserCredential, now time.Time) ([]authd.SnapshotUser, error) {
	out := make([]authd.SnapshotUser, 0, len(users))
	for _, u := range users {
		su := authd.SnapshotUser{
			ID: string(u.ID), Username: u.Username, Status: string(u.Status), ExpiresAt: u.ExpiresAt,
		}
		var chosen *domain.UserCredential
		for i := range creds[u.ID] {
			c := creds[u.ID][i]
			if c.Status != domain.UserCredentialActive {
				continue
			}
			if chosen == nil || (c.Kind == domain.CredentialUserPass && chosen.Kind != domain.CredentialUserPass) {
				cp := c
				chosen = &cp
			}
		}
		if chosen != nil {
			verifierType := "hmac-sha256"
			if strings.HasPrefix(chosen.LookupHash, "$argon2id$") {
				verifierType = "argon2id"
			}
			su.Credential = &authd.SnapshotCredential{
				Kind: string(chosen.Kind), Version: chosen.Version, Status: string(chosen.Status),
				ExpiresAt: chosen.ExpiresAt, VerifierType: verifierType, Verifier: chosen.LookupHash,
			}
		}
		if sub, subErr := s.store.Subscriptions().GetActiveByUser(ctx, scope, u.ID); subErr == nil {
			su.SubscriptionID = string(sub.ID)
			su.MaxConcurrentConnections = sub.MaxConcurrentConnections
		} else if !domain.IsCode(subErr, domain.ProblemNotFound) {
			return nil, subErr
		}
		quotas, err := s.store.Accounting().ListEnabledQuotasForUser(ctx, scope, u.ID, u.AccessProfileID)
		if err != nil {
			return nil, err
		}
		for _, q := range quotas {
			used, ws, we, err := s.quotaUsedBytesTx(ctx, s.store, scope, u.ID, q, now)
			if err != nil {
				return nil, err
			}
			sq := authd.SnapshotQuota{
				ID: string(q.ID), SubjectType: string(q.SubjectType), Period: string(q.Period),
				LimitBytes: q.LimitBytes, ResetAnchor: q.ResetAnchor.UTC(), Action: string(q.Action),
				BaselineUsedBytes: used,
			}
			if ws != nil {
				sq.WindowStart = ws.UTC()
			}
			if we != nil {
				sq.WindowEnd = we.UTC()
			}
			su.Quotas = append(su.Quotas, sq)
		}
		reserved, err := s.store.Accounting().SumReservations(ctx, scope, u.ID)
		if err != nil {
			return nil, err
		}
		su.ReservedBytes = reserved
		gaps, err := s.store.Accounting().OpenGapsAffecting(ctx, scope, u.ID, inst.ID)
		if err != nil {
			return nil, err
		}
		su.GapBlocked = len(gaps) > 0
		out = append(out, su)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Username != out[j].Username {
			return out[i].Username < out[j].Username
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func buildSnapshotUsers(users []domain.ClientUser, creds map[domain.ID][]domain.UserCredential) []authd.SnapshotUser {
	out := make([]authd.SnapshotUser, 0, len(users))
	for _, u := range users {
		su := authd.SnapshotUser{
			ID: string(u.ID), Username: u.Username, Status: string(u.Status), ExpiresAt: u.ExpiresAt,
		}
		// Choose one active credential deterministically: userpass first, then proxy_password.
		var chosen *domain.UserCredential
		for i := range creds[u.ID] {
			c := creds[u.ID][i]
			if c.Status != domain.UserCredentialActive {
				continue
			}
			if chosen == nil || (c.Kind == domain.CredentialUserPass && chosen.Kind != domain.CredentialUserPass) {
				cp := c
				chosen = &cp
			}
		}
		if chosen != nil {
			verifierType := "hmac-sha256"
			if strings.HasPrefix(chosen.LookupHash, "$argon2id$") {
				verifierType = "argon2id"
			}
			su.Credential = &authd.SnapshotCredential{
				Kind: string(chosen.Kind), Version: chosen.Version, Status: string(chosen.Status),
				ExpiresAt: chosen.ExpiresAt, VerifierType: verifierType, Verifier: chosen.LookupHash,
			}
		}
		out = append(out, su)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Username != out[j].Username {
			return out[i].Username < out[j].Username
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// BuildAuthdState builds the signed per-instance authd state (snapshots +
// listener configuration) for all local HTTP-auth instances.
func (s *Service) BuildAuthdState(ctx context.Context) (authd.AuthdState, error) {
	return s.buildAuthdState(ctx, nil)
}

// BuildAuthdStateForServer builds the signed offline policy state restricted
// to one node. Each Agent can only fetch its own node's state.
func (s *Service) BuildAuthdStateForServer(ctx context.Context, serverID domain.ID) (authd.AuthdState, error) {
	if serverID == "" {
		return authd.AuthdState{}, domain.ValidationError("server_id", "is required")
	}
	return s.buildAuthdState(ctx, &serverID)
}

func (s *Service) buildAuthdState(ctx context.Context, serverID *domain.ID) (authd.AuthdState, error) {
	var state authd.AuthdState
	instances, err := s.store.Instances().ListAll(ctx, 5000)
	if err != nil {
		return state, err
	}
	privateKey := authd.DeriveSnapshotPrivateKey(s.master)
	pepper := authd.DeriveCredentialPepper(s.master)
	pepperHex := authd.CredentialPepperHex(pepper)
	publicKeyHex := authd.SnapshotPublicKeyHex(privateKey)
	now := s.now()

	// Cache tenant user/credential/policy data within one build.
	type tenantData struct {
		users  []domain.ClientUser
		creds  map[domain.ID][]domain.UserCredential
		loaded bool
	}
	tenants := make(map[domain.ID]*tenantData)
	loadTenant := func(tenantID domain.ID) (*tenantData, error) {
		if td, ok := tenants[tenantID]; ok && td.loaded {
			return td, nil
		}
		scope, err := domain.NewTenantScope(tenantID)
		if err != nil {
			return nil, err
		}
		users, err := s.store.Users().List(ctx, scope, 10000)
		if err != nil {
			return nil, err
		}
		creds := make(map[domain.ID][]domain.UserCredential, len(users))
		for _, u := range users {
			list, err := s.store.Credentials().ListByUser(ctx, scope, u.ID)
			if err != nil {
				return nil, err
			}
			creds[u.ID] = list
		}
		td := &tenantData{users: users, creds: creds, loaded: true}
		tenants[tenantID] = td
		return td, nil
	}

	// Sort instances by ID for deterministic revision.
	sort.Slice(instances, func(i, j int) bool { return instances[i].ID < instances[j].ID })
	var outInstances []authd.AuthdInstanceState
	for _, inst := range instances {
		if inst.Status == domain.InstanceDecommissioned {
			continue
		}
		if serverID != nil && inst.ServerID != *serverID {
			continue
		}
		scope, err := domain.NewTenantScope(inst.TenantID)
		if err != nil {
			return state, err
		}
		revs, err := s.store.Configurations().ListByInstance(ctx, scope, inst.ID)
		if err != nil {
			return state, err
		}
		var endpoint core.CallbackEndpoint
		found := false
		for _, rev := range revs {
			doc, dErr := s.decryptConfigDocument(ctx, scope, rev)
			if dErr != nil {
				continue
			}
			if doc.Input.Auth.Type != "http" || doc.Input.Auth.HTTP == nil {
				continue
			}
			ep, pErr := core.ParseCallbackEndpoint(doc.Input.Auth.HTTP.URL, true)
			if pErr != nil || ep.Username != string(inst.ID) {
				continue
			}
			endpoint = ep
			found = true
			break
		}
		if !found {
			continue
		}
		td, err := loadTenant(inst.TenantID)
		if err != nil {
			return state, err
		}
		ttl := authd.DefaultTTLSeconds
		if policy, pErr := s.store.AuthPolicies().GetEffectiveForInstance(ctx, scope, inst.ID); pErr == nil && policy.Mode == domain.AuthPolicyHTTP {
			if policy.OfflineSnapshotTTLSeconds >= 0 && policy.OfflineSnapshotTTLSeconds <= authd.DefaultTTLSeconds {
				ttl = policy.OfflineSnapshotTTLSeconds
			}
		}
		users, err := s.buildSnapshotUsersForInstance(ctx, scope, inst, td.users, td.creds, now)
		if err != nil {
			return state, err
		}
		content := snapshotContent{TenantID: string(inst.TenantID), InstanceID: string(inst.ID), TTLSeconds: ttl, Users: users}
		contentJSON, _ := json.Marshal(content)
		sum := sha256.Sum256(contentJSON)
		fingerprint := hex.EncodeToString(sum[:])

		s.authdState.mu.Lock()
		lastFP := s.authdState.lastFingerprint[string(inst.ID)]
		lastSnap := s.authdState.lastSnapshot[string(inst.ID)]
		lastIssued := s.authdState.lastIssued[string(inst.ID)]
		version := now.UnixNano()
		if version <= s.authdState.lastVersion[string(inst.ID)] {
			version = s.authdState.lastVersion[string(inst.ID)] + 1
		}
		refreshDue := ttl > 0 && now.Sub(lastIssued) >= time.Duration(ttl)*time.Second/2
		if lastFP == fingerprint && len(lastSnap.Payload) > 0 && !refreshDue {
			s.authdState.mu.Unlock()
			outInstances = append(outInstances, authd.AuthdInstanceState{
				InstanceID: string(inst.ID), InstanceName: inst.Name, TenantID: string(inst.TenantID),
				Port: endpoint.Port, SecretHash: authd.HashCallbackSecret(endpoint.Password), Snapshot: lastSnap,
			})
			continue
		}
		payload := authd.SnapshotPayload{
			Format: authd.SnapshotFormat, SnapshotID: string(inst.ID) + "-" + time.Unix(0, version).UTC().Format("20060102T150405.000000000Z"),
			TenantID: string(inst.TenantID), InstanceID: string(inst.ID), Version: version, IssuedAt: now.UTC(),
			TTLSeconds: ttl, Policy: authd.SnapshotPolicy{Mode: "http", FailClosed: true, OfflineSnapshotTTLSeconds: ttl},
			VerifierPepper: pepperHex, Users: users,
		}
		signed, signErr := authd.SignSnapshot(privateKey, payload)
		if signErr != nil {
			s.authdState.mu.Unlock()
			return state, signErr
		}
		s.authdState.lastFingerprint[string(inst.ID)] = fingerprint
		s.authdState.lastSnapshot[string(inst.ID)] = signed
		s.authdState.lastVersion[string(inst.ID)] = version
		s.authdState.lastIssued[string(inst.ID)] = now
		s.authdState.mu.Unlock()
		outInstances = append(outInstances, authd.AuthdInstanceState{
			InstanceID: string(inst.ID), InstanceName: inst.Name, TenantID: string(inst.TenantID),
			Port: endpoint.Port, SecretHash: authd.HashCallbackSecret(endpoint.Password), Snapshot: signed,
		})
	}
	state.PublicKey = publicKeyHex
	state.Instances = outInstances
	revInput := struct {
		PublicKey string                     `json:"public_key"`
		Instances []authd.AuthdInstanceState `json:"instances"`
	}{PublicKey: state.PublicKey, Instances: outInstances}
	raw, _ := json.Marshal(revInput)
	revSum := sha256.Sum256(raw)
	state.Revision = hex.EncodeToString(revSum[:])
	return state, nil
}

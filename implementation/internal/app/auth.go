package app

import (
	"context"
	"sort"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// BootstrapInput configures first-run installation bootstrap.
type BootstrapInput struct {
	TenantSlug       string
	TenantName       string
	AdminUsername    string
	AdminDisplayName string
	AdminEmail       string
	InstanceName     string
}

// BootstrapResult returns the one-time bootstrap credential exactly once.
type BootstrapResult struct {
	InstallationID  domain.ID
	TenantID        domain.ID
	AdministratorID domain.ID
	TenantSlug      string
	AdminUsername   string
	OneTimePassword string
	ExpiresAt       time.Time
}

// Bootstrap initializes the singleton installation, default tenant, built-in
// RBAC roles and one-time Owner administrator. It fails if already initialized.
func (s *Service) Bootstrap(ctx context.Context, input BootstrapInput) (BootstrapResult, error) {
	var result BootstrapResult
	if _, err := s.store.Installation().Get(ctx); err == nil {
		return result, domain.ConflictError("installation is already initialized")
	} else if !domain.IsCode(err, domain.ProblemNotFound) {
		return result, err
	}
	slug := strings.TrimSpace(input.TenantSlug)
	if slug == "" {
		slug = DefaultTenantSlug
	}
	if err := domain.ValidateTenantSlug(slug); err != nil {
		return result, err
	}
	tenantName := strings.TrimSpace(input.TenantName)
	if tenantName == "" {
		tenantName = DefaultBootstrapTenantName
	}
	username := strings.TrimSpace(input.AdminUsername)
	if username == "" {
		username = DefaultBootstrapAdminUsername
	}
	if err := domain.ValidateUsername("username", username); err != nil {
		return result, err
	}
	displayName := strings.TrimSpace(input.AdminDisplayName)
	if displayName == "" {
		displayName = DefaultBootstrapAdminDisplay
	}
	instanceName := strings.TrimSpace(input.InstanceName)
	if instanceName == "" {
		instanceName = DefaultBootstrapInstanceName
	}
	password, err := crypto.GenerateToken(24)
	if err != nil {
		return result, err
	}
	passwordHash, err := crypto.HashPassword(password, s.cfg.PasswordParams)
	if err != nil {
		return result, err
	}
	schemaVersion, err := s.store.SchemaVersion(ctx)
	if err != nil {
		return result, err
	}
	now := s.now()
	expiresAt := now.Add(s.cfg.BootstrapTTL)
	installationID, err := s.nextID()
	if err != nil {
		return result, err
	}
	tenantID, err := s.nextID()
	if err != nil {
		return result, err
	}
	adminID, err := s.nextID()
	if err != nil {
		return result, err
	}
	var email *string
	if strings.TrimSpace(input.AdminEmail) != "" {
		v := strings.TrimSpace(input.AdminEmail)
		email = &v
	}
	installation := domain.Installation{
		ID: installationID, Profile: domain.ProfileStandalone, InstanceName: instanceName,
		ProductVersion: s.version, SchemaVersion: schemaVersion, Timezone: "UTC", Settings: "{}",
		CreatedAt: now, UpdatedAt: now,
	}
	tenant := domain.Tenant{
		ID: tenantID, Slug: slug, Name: tenantName, Status: domain.TenantActive, Settings: "{}",
		CreatedAt: now, UpdatedAt: now,
	}
	admin := domain.Administrator{
		ID: adminID, TenantID: tenantID, Username: username, Email: email, DisplayName: displayName,
		PasswordHash: passwordHash, Status: domain.AdministratorActive, Locale: "en",
		MustChangePassword: true, BootstrapExpiresAt: &expiresAt,
		CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	scope, err := domain.NewTenantScope(tenantID)
	if err != nil {
		return result, err
	}
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Installation().Create(ctx, installation); err != nil {
			return err
		}
		if err := tx.Tenants().Create(ctx, tenant); err != nil {
			return err
		}
		if err := tx.Administrators().Create(ctx, scope, admin); err != nil {
			return err
		}
		perms, err := s.ensurePermissionsTx(ctx, tx)
		if err != nil {
			return err
		}
		if err := s.seedTenantRolesTx(ctx, tx, scope, perms); err != nil {
			return err
		}
		roles, err := tx.Roles().ListRoles(ctx, &scope)
		if err != nil {
			return err
		}
		var ownerRole domain.Role
		found := false
		for _, role := range roles {
			if role.Name == "Owner" {
				ownerRole = role
				found = true
				break
			}
		}
		if !found {
			return domain.NewError(domain.ProblemInternalError, "owner role missing after seeding")
		}
		bindingID, err := s.nextID()
		if err != nil {
			return err
		}
		binding := domain.RoleBinding{ID: bindingID, TenantID: tenantID, AdministratorID: adminID, RoleID: ownerRole.ID, CreatedAt: now}
		if err := tx.Roles().AssignRole(ctx, scope, binding); err != nil {
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &tenantID, ActorType: domain.ActorAdmin, ActorID: stringPtr(string(adminID)),
			Action: "installation.bootstrap", ResourceType: "installation", ResourceID: stringPtr(string(installationID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"tenant_slug": slug, "admin_username": username}),
		})
		return err
	})
	if err != nil {
		return result, err
	}
	result = BootstrapResult{
		InstallationID: installationID, TenantID: tenantID, AdministratorID: adminID,
		TenantSlug: slug, AdminUsername: username, OneTimePassword: password, ExpiresAt: expiresAt,
	}
	return result, nil
}

func stringPtr(v string) *string { return &v }

// LoginInput is the password login request body.
type LoginInput struct {
	TenantSlug string
	Username   string
	Password   string
	ClientIP   string
	UserAgent  string
}

// LoginResult is returned by Login/VerifyTOTP.
type LoginResult struct {
	RequiresTOTP       bool
	ChallengeID        string
	ChallengeExpiresAt time.Time
	SessionToken       string
	CSRFSecret         string
	Session            domain.AdminSession
	Admin              domain.Administrator
}

// Login verifies tenant/user/password. If TOTP is enabled it creates a pending
// challenge and returns RequiresTOTP without creating a session.
func (s *Service) Login(ctx context.Context, input LoginInput) (LoginResult, error) {
	var result LoginResult
	slug := strings.TrimSpace(input.TenantSlug)
	if slug == "" {
		slug = DefaultTenantSlug
	}
	username := strings.TrimSpace(input.Username)
	tenant, tenantErr := s.store.Tenants().GetBySlug(ctx, slug)
	if tenantErr != nil || tenant.Status != domain.TenantActive {
		s.dummyVerify(input.Password)
		return result, domain.NewError(domain.ProblemUnauthenticated, "invalid credentials")
	}
	scope, err := domain.NewTenantScope(tenant.ID)
	if err != nil {
		return result, domain.NewError(domain.ProblemUnauthenticated, "invalid credentials")
	}
	admin, adminErr := s.store.Administrators().GetByUsername(ctx, scope, username)
	now := s.now()
	if adminErr != nil {
		s.dummyVerify(input.Password)
		_, _ = s.AppendAudit(ctx, domain.AuditAppend{
			TenantID: &tenant.ID, ActorType: domain.ActorAdmin, Action: "auth.login", ResourceType: "administrator",
			Outcome: domain.AuditFailure, RequestID: nil, Metadata: `{"reason":"invalid_credentials"}`,
		})
		return result, domain.NewError(domain.ProblemUnauthenticated, "invalid credentials")
	}
	passwordOK, verifyErr := crypto.VerifyPassword(input.Password, admin.PasswordHash)
	if verifyErr != nil {
		passwordOK = false
	}
	if !passwordOK {
		_ = s.recordLoginFailure(ctx, scope, admin, now)
		return result, domain.NewError(domain.ProblemUnauthenticated, "invalid credentials")
	}
	if admin.LockedUntil != nil && now.Before(*admin.LockedUntil) {
		_, _ = s.AppendAudit(ctx, domain.AuditAppend{
			TenantID: &tenant.ID, ActorType: domain.ActorAdmin, ActorID: stringPtr(string(admin.ID)),
			Action: "auth.login", ResourceType: "administrator", ResourceID: stringPtr(string(admin.ID)),
			Outcome: domain.AuditFailure, Metadata: `{"reason":"account_locked"}`,
		})
		return result, domain.NewError(domain.ProblemUnauthenticated, "invalid credentials")
	}
	if admin.Status != domain.AdministratorActive || admin.DeletedAt != nil {
		_, _ = s.AppendAudit(ctx, domain.AuditAppend{
			TenantID: &tenant.ID, ActorType: domain.ActorAdmin, ActorID: stringPtr(string(admin.ID)),
			Action: "auth.login", ResourceType: "administrator", ResourceID: stringPtr(string(admin.ID)),
			Outcome: domain.AuditFailure, Metadata: `{"reason":"account_unavailable"}`,
		})
		return result, domain.NewError(domain.ProblemUnauthenticated, "invalid credentials")
	}
	if admin.MustChangePassword && admin.BootstrapExpiresAt != nil && !now.Before(*admin.BootstrapExpiresAt) {
		_, _ = s.AppendAudit(ctx, domain.AuditAppend{
			TenantID: &tenant.ID, ActorType: domain.ActorAdmin, ActorID: stringPtr(string(admin.ID)),
			Action: "auth.login", ResourceType: "administrator", ResourceID: stringPtr(string(admin.ID)),
			Outcome: domain.AuditFailure, Metadata: `{"reason":"bootstrap_expired"}`,
		})
		return result, domain.NewError(domain.ProblemUnauthenticated, "invalid credentials")
	}
	// Rehash on parameter change.
	if crypto.NeedsPasswordRehash(admin.PasswordHash, s.cfg.PasswordParams) {
		if newHash, err := crypto.HashPassword(input.Password, s.cfg.PasswordParams); err == nil {
			admin.PasswordHash = newHash
		}
	}
	admin.FailedLoginCount = 0
	admin.LockedUntil = nil
	admin.UpdatedAt = now
	admin.Version++
	if admin.TOTPEnabled {
		challengeToken, err := crypto.GenerateToken(32)
		if err != nil {
			return result, err
		}
		challengeID, err := s.nextID()
		if err != nil {
			return result, err
		}
		challenge := domain.TOTPChallenge{
			ID: challengeID, TenantID: tenant.ID, AdministratorID: admin.ID,
			ChallengeHash: s.hashToken(challengeToken), ExpiresAt: now.Add(s.cfg.TOTPChallengeTTL),
			AttemptsRemaining: s.cfg.TOTPChallengeAttempts, CreatedAt: now,
		}
		err = s.store.WithTx(ctx, func(tx store.Store) error {
			if err := tx.Administrators().Update(ctx, scope, admin); err != nil {
				return err
			}
			if err := tx.Challenges().Create(ctx, scope, challenge); err != nil {
				return err
			}
			_, err := s.auditTx(ctx, tx, domain.AuditAppend{
				TenantID: &tenant.ID, ActorType: domain.ActorAdmin, ActorID: stringPtr(string(admin.ID)),
				Action: "auth.login", ResourceType: "administrator", ResourceID: stringPtr(string(admin.ID)),
				Outcome: domain.AuditSuccess, Metadata: `{"stage":"password","totp_required":true}`,
			})
			return err
		})
		if err != nil {
			return result, err
		}
		result.RequiresTOTP = true
		result.ChallengeID = challengeToken
		result.ChallengeExpiresAt = challenge.ExpiresAt
		return result, nil
	}
	admin.LastLoginAt = &now
	var session domain.AdminSession
	var sessionToken, csrfSecret string
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Administrators().Update(ctx, scope, admin); err != nil {
			return err
		}
		var err error
		session, sessionToken, csrfSecret, err = s.createSessionTx(ctx, tx, scope, admin, domain.SessionPassword, input.ClientIP, input.UserAgent, now)
		if err != nil {
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &tenant.ID, ActorType: domain.ActorAdmin, ActorID: stringPtr(string(admin.ID)),
			Action: "auth.login", ResourceType: "administrator", ResourceID: stringPtr(string(admin.ID)),
			Outcome: domain.AuditSuccess, Metadata: `{"method":"password"}`,
		})
		return err
	})
	if err != nil {
		return result, err
	}
	result.SessionToken = sessionToken
	result.CSRFSecret = csrfSecret
	result.Session = session
	result.Admin = admin
	return result, nil
}

func (s *Service) dummyVerify(password string) {
	_, _ = crypto.VerifyPassword(password, s.dummyHash)
}

func (s *Service) recordLoginFailure(ctx context.Context, scope domain.TenantScope, admin domain.Administrator, now time.Time) error {
	admin.FailedLoginCount++
	alreadyLocked := admin.LockedUntil != nil && now.Before(*admin.LockedUntil)
	if !alreadyLocked && admin.FailedLoginCount >= s.cfg.MaxFailedLogins {
		until := now.Add(s.cfg.LockoutDuration)
		admin.LockedUntil = &until
	}
	admin.UpdatedAt = now
	admin.Version++
	if err := s.store.Administrators().Update(ctx, scope, admin); err != nil {
		return err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &admin.TenantID, ActorType: domain.ActorAdmin, ActorID: stringPtr(string(admin.ID)),
		Action: "auth.login", ResourceType: "administrator", ResourceID: stringPtr(string(admin.ID)),
		Outcome: domain.AuditFailure, Metadata: `{"reason":"invalid_credentials"}`,
	})
	return nil
}

func (s *Service) createSessionTx(ctx context.Context, tx store.Store, scope domain.TenantScope, admin domain.Administrator, method domain.SessionAuthMethod, clientIP, userAgent string, now time.Time) (domain.AdminSession, string, string, error) {
	var zero domain.AdminSession
	sessionToken, err := crypto.GenerateToken(32)
	if err != nil {
		return zero, "", "", err
	}
	csrfSecret, err := crypto.GenerateToken(32)
	if err != nil {
		return zero, "", "", err
	}
	sessionID, err := s.nextID()
	if err != nil {
		return zero, "", "", err
	}
	var ipHash *string
	if strings.TrimSpace(clientIP) != "" {
		h := s.hashSecret(clientIP)
		ipHash = &h
	}
	ua := userAgent
	if len(ua) > 512 {
		ua = ua[:512]
	}
	session := domain.AdminSession{
		ID: sessionID, TenantID: admin.TenantID, AdministratorID: admin.ID,
		TokenHash: s.hashToken(sessionToken), CSRFSecretHash: stringPtr(s.hashToken(csrfSecret)),
		CreatedAt: now, LastUsedAt: now, ExpiresAt: now.Add(s.cfg.SessionAbsoluteTimeout),
		IdleExpiresAt: now.Add(s.cfg.SessionIdleTimeout), IPHash: ipHash, UserAgent: ua, AuthMethod: method,
	}
	if err := session.Validate(); err != nil {
		return zero, "", "", err
	}
	if err := tx.Sessions().Create(ctx, scope, session); err != nil {
		return zero, "", "", err
	}
	return session, sessionToken, csrfSecret, nil
}

// VerifyTOTP completes a pending TOTP challenge (or consumes a recovery code).
func (s *Service) VerifyTOTP(ctx context.Context, challengeID, code, clientIP, userAgent string) (LoginResult, error) {
	var result LoginResult
	if strings.TrimSpace(challengeID) == "" {
		return result, domain.NewError(domain.ProblemUnauthenticated, "invalid challenge")
	}
	challenge, err := s.store.Challenges().GetByHash(ctx, s.hashToken(challengeID))
	if err != nil {
		return result, domain.NewError(domain.ProblemUnauthenticated, "invalid challenge")
	}
	now := s.now()
	if challenge.ConsumedAt != nil || !now.Before(challenge.ExpiresAt) || challenge.AttemptsRemaining <= 0 {
		return result, domain.NewError(domain.ProblemUnauthenticated, "invalid challenge")
	}
	scope, err := domain.NewTenantScope(challenge.TenantID)
	if err != nil {
		return result, domain.NewError(domain.ProblemUnauthenticated, "invalid challenge")
	}
	admin, err := s.store.Administrators().Get(ctx, scope, challenge.AdministratorID)
	if err != nil || admin.Status != domain.AdministratorActive || admin.DeletedAt != nil || !admin.TOTPEnabled {
		return result, domain.NewError(domain.ProblemUnauthenticated, "invalid challenge")
	}
	normalized := crypto.NormalizeTOTPCode(code)
	recoveryValue := strings.ToUpper(strings.TrimSpace(code))
	matchedCounter := int64(0)
	matched := false
	if len(normalized) == crypto.TOTPDigits {
		secret, err := s.decryptTOTPSecret(admin)
		if err == nil {
			last := int64(0)
			if admin.TOTPLastCounter != nil {
				last = *admin.TOTPLastCounter
			}
			matchedCounter, matched = crypto.ValidateTOTP(secret, normalized, now, s.cfg.TOTPCodeSkew, last)
		}
	}
	usedRecovery := !matched
	admin.FailedLoginCount = 0
	admin.LockedUntil = nil
	admin.LastLoginAt = &now
	admin.UpdatedAt = now
	admin.Version++
	var session domain.AdminSession
	var sessionToken, csrfSecret string
	method := domain.SessionPasswordAndTOTP
	metadata := `{"method":"password+totp"}`
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Challenges().Consume(ctx, scope, challenge.ID, now); err != nil {
			return domain.NewError(domain.ProblemUnauthenticated, "invalid challenge")
		}
		if usedRecovery {
			recoveryHash := s.hashSecret(recoveryValue)
			if err := tx.Administrators().ConsumeRecoveryCode(ctx, scope, admin.ID, recoveryHash, now); err != nil {
				return domain.NewError(domain.ProblemUnauthenticated, "invalid credentials")
			}
			metadata = `{"method":"password+recovery_code"}`
		} else {
			counter := matchedCounter
			admin.TOTPLastCounter = &counter
		}
		if err := tx.Administrators().Update(ctx, scope, admin); err != nil {
			return err
		}
		var err error
		session, sessionToken, csrfSecret, err = s.createSessionTx(ctx, tx, scope, admin, method, clientIP, userAgent, now)
		if err != nil {
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &challenge.TenantID, ActorType: domain.ActorAdmin, ActorID: stringPtr(string(admin.ID)),
			Action: "auth.login", ResourceType: "administrator", ResourceID: stringPtr(string(admin.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadata,
		})
		return err
	})
	if err != nil {
		_, _ = s.store.Challenges().DecrementAttempts(ctx, scope, challenge.ID)
		_, _ = s.AppendAudit(ctx, domain.AuditAppend{
			TenantID: &challenge.TenantID, ActorType: domain.ActorAdmin, ActorID: stringPtr(string(admin.ID)),
			Action: "auth.totp_verify", ResourceType: "administrator", ResourceID: stringPtr(string(admin.ID)),
			Outcome: domain.AuditFailure, Metadata: `{"reason":"invalid_credentials"}`,
		})
		return result, domain.NewError(domain.ProblemUnauthenticated, "invalid credentials")
	}
	result.SessionToken = sessionToken
	result.CSRFSecret = csrfSecret
	result.Session = session
	result.Admin = admin
	return result, nil
}

// VerifyCSRFToken checks a double-submit CSRF token against the current
// session's stored CSRF secret hash in constant time.
func (s *Service) VerifyCSRFToken(ctx context.Context, principal *Principal, token string) bool {
	if principal == nil || !principal.IsSession() || principal.SessionID == nil || strings.TrimSpace(token) == "" {
		return false
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return false
	}
	session, err := s.store.Sessions().GetByID(ctx, scope, *principal.SessionID)
	if err != nil || session.CSRFSecretHash == nil || session.AdministratorID != *principal.AdministratorID {
		return false
	}
	return s.verifyTokenHash(token, *session.CSRFSecretHash)
}

// Logout revokes the current session and audits the event.
func (s *Service) Logout(ctx context.Context, principal *Principal) error {
	if !principal.IsSession() {
		return domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	now := s.now()
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Sessions().Revoke(ctx, scope, *principal.SessionID, now); err != nil && !domain.IsCode(err, domain.ProblemNotFound) {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "auth.logout", ResourceType: "admin_session", ResourceID: stringPtr(string(*principal.SessionID)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
	return err
}

// ChangePasswordResult contains rotated session credentials after a password change.
type ChangePasswordResult struct {
	SessionToken string
	CSRFSecret   string
	Session      domain.AdminSession
}

// ChangePassword verifies current password, updates the hash, revokes other
// sessions, rotates the current session token, and returns new tokens.
func (s *Service) ChangePassword(ctx context.Context, principal *Principal, currentPassword, newPassword string) (ChangePasswordResult, error) {
	var result ChangePasswordResult
	if !principal.IsSession() || principal.AdministratorID == nil || principal.SessionID == nil {
		return result, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, err
	}
	admin, err := s.store.Administrators().Get(ctx, scope, *principal.AdministratorID)
	if err != nil {
		return result, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	ok, verifyErr := crypto.VerifyPassword(currentPassword, admin.PasswordHash)
	if verifyErr != nil || !ok {
		_, _ = s.AppendAudit(ctx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "auth.password_change", ResourceType: "administrator", ResourceID: stringPtr(string(admin.ID)),
			Outcome: domain.AuditFailure, Metadata: `{"reason":"current_password_invalid"}`,
		})
		return result, domain.NewError(domain.ProblemUnauthenticated, "current password is incorrect")
	}
	if err := crypto.ValidatePasswordPolicy(newPassword); err != nil {
		return result, domain.ValidationError("new_password", "%v", err)
	}
	if currentPassword == newPassword {
		return result, domain.ValidationError("new_password", "new password must differ from current password")
	}
	newHash, err := crypto.HashPassword(newPassword, s.cfg.PasswordParams)
	if err != nil {
		return result, err
	}
	now := s.now()
	admin.PasswordHash = newHash
	admin.PasswordChangedAt = &now
	admin.MustChangePassword = false
	admin.BootstrapExpiresAt = nil
	admin.UpdatedAt = now
	admin.Version++
	newSessionToken, err := crypto.GenerateToken(32)
	if err != nil {
		return result, err
	}
	newCSRF, err := crypto.GenerateToken(32)
	if err != nil {
		return result, err
	}
	current, err := s.store.Sessions().GetByID(ctx, scope, *principal.SessionID)
	if err != nil {
		return result, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	newIdle := now.Add(s.cfg.SessionIdleTimeout)
	if newIdle.After(current.ExpiresAt) {
		newIdle = current.ExpiresAt
	}
	var rotated domain.AdminSession
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Administrators().Update(ctx, scope, admin); err != nil {
			return err
		}
		if _, err := tx.Sessions().RevokeAllForAdministrator(ctx, scope, admin.ID, now, principal.SessionID); err != nil {
			return err
		}
		var err error
		rotated, err = tx.Sessions().RotateToken(ctx, scope, *principal.SessionID, s.hashToken(newSessionToken), s.hashToken(newCSRF), now, current.ExpiresAt, newIdle)
		if err != nil {
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "auth.password_change", ResourceType: "administrator", ResourceID: stringPtr(string(admin.ID)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
	if err != nil {
		return result, err
	}
	result.SessionToken = newSessionToken
	result.CSRFSecret = newCSRF
	result.Session = rotated
	return result, nil
}

// MeInfo is the sanitized current-admin response.
type MeInfo struct {
	Administrator      domain.Administrator
	Tenant             domain.Tenant
	Roles              []domain.Role
	Permissions        []string
	MustChangePassword bool
	TOTPEnabled        bool
}

// Me returns current principal profile, tenant and permissions without secrets.
func (s *Service) Me(ctx context.Context, principal *Principal) (MeInfo, error) {
	var info MeInfo
	if principal == nil || principal.AdministratorID == nil {
		return info, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return info, err
	}
	admin, err := s.store.Administrators().Get(ctx, scope, *principal.AdministratorID)
	if err != nil {
		return info, err
	}
	tenant, err := s.store.Tenants().Get(ctx, principal.TenantID)
	if err != nil {
		return info, err
	}
	perms, err := s.EffectivePermissions(ctx, principal)
	if err != nil {
		return info, err
	}
	codes := make([]string, 0, len(perms))
	for code := range perms {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	roles, err := s.adminRoles(ctx, s.store, scope, admin.ID)
	if err != nil {
		return info, err
	}
	info.Administrator = admin
	info.Tenant = tenant
	info.Roles = roles
	info.Permissions = codes
	info.MustChangePassword = admin.MustChangePassword
	info.TOTPEnabled = admin.TOTPEnabled
	return info, nil
}

// UpdateMe updates self display name and locale.
func (s *Service) UpdateMe(ctx context.Context, principal *Principal, displayName, locale string) (domain.Administrator, error) {
	if principal == nil || principal.AdministratorID == nil {
		return domain.Administrator{}, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.Administrator{}, err
	}
	admin, err := s.store.Administrators().Get(ctx, scope, *principal.AdministratorID)
	if err != nil {
		return domain.Administrator{}, err
	}
	if strings.TrimSpace(displayName) != "" {
		if len(displayName) > 200 {
			return domain.Administrator{}, domain.ValidationError("display_name", "must be at most 200 characters")
		}
		admin.DisplayName = strings.TrimSpace(displayName)
	}
	if strings.TrimSpace(locale) != "" {
		if len(locale) > 16 {
			return domain.Administrator{}, domain.ValidationError("locale", "invalid locale")
		}
		admin.Locale = strings.TrimSpace(locale)
	}
	now := s.now()
	admin.UpdatedAt = now
	admin.Version++
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Administrators().Update(ctx, scope, admin); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "auth.profile_update", ResourceType: "administrator", ResourceID: stringPtr(string(admin.ID)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
	return admin, err
}

// ListSessions returns sessions for the current administrator (sanitized by API).
func (s *Service) ListSessions(ctx context.Context, principal *Principal) ([]domain.AdminSession, error) {
	if !principal.IsSession() || principal.AdministratorID == nil {
		return nil, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	return s.store.Sessions().ListByAdministrator(ctx, scope, *principal.AdministratorID)
}

// RevokeSession revokes one of the current administrator's own sessions.
func (s *Service) RevokeSession(ctx context.Context, principal *Principal, sessionID domain.ID) error {
	if !principal.IsSession() || principal.AdministratorID == nil {
		return domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	session, err := s.store.Sessions().GetByID(ctx, scope, sessionID)
	if err != nil {
		return err
	}
	if session.AdministratorID != *principal.AdministratorID {
		return domain.NotFoundError("session not found")
	}
	now := s.now()
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Sessions().Revoke(ctx, scope, sessionID, now); err != nil && !domain.IsCode(err, domain.ProblemNotFound) {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "auth.session_revoke", ResourceType: "admin_session", ResourceID: stringPtr(string(sessionID)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
	return err
}

// TOTPSetupResult returns one-time provisioning material for TOTP setup.
type TOTPSetupResult struct {
	SecretBase32    string
	ProvisioningURI string
}

// SetupTOTP creates an encrypted pending TOTP secret for the current admin.
func (s *Service) SetupTOTP(ctx context.Context, principal *Principal) (TOTPSetupResult, error) {
	var result TOTPSetupResult
	if !principal.IsSession() || principal.AdministratorID == nil {
		return result, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, err
	}
	admin, err := s.store.Administrators().Get(ctx, scope, *principal.AdministratorID)
	if err != nil {
		return result, err
	}
	if admin.TOTPEnabled {
		return result, domain.ConflictError("TOTP is already enabled; disable it before setting up again")
	}
	secret, err := crypto.GenerateTOTPSecret()
	if err != nil {
		return result, err
	}
	blob, err := s.EncryptSecret(secret, SecretAAD(admin.TenantID, admin.ID, "totp_secret"))
	if err != nil {
		return result, err
	}
	now := s.now()
	admin.TOTPSecretCiphertext = blob
	admin.TOTPLastCounter = nil
	admin.UpdatedAt = now
	admin.Version++
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Administrators().Update(ctx, scope, admin); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "auth.totp_setup", ResourceType: "administrator", ResourceID: stringPtr(string(admin.ID)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
	if err != nil {
		return result, err
	}
	result.SecretBase32 = crypto.TOTPSecretBase32(secret)
	result.ProvisioningURI = crypto.TOTPProvisioningURI("H2MP", admin.Username, secret)
	return result, nil
}

func (s *Service) decryptTOTPSecret(admin domain.Administrator) ([]byte, error) {
	if len(admin.TOTPSecretCiphertext) == 0 {
		return nil, domain.ValidationError("totp", "TOTP is not configured")
	}
	return s.DecryptSecret(admin.TOTPSecretCiphertext, SecretAAD(admin.TenantID, admin.ID, "totp_secret"))
}

// EnableTOTP verifies a code against the pending secret, enables TOTP and
// returns single-use recovery codes once.
func (s *Service) EnableTOTP(ctx context.Context, principal *Principal, code string) ([]string, error) {
	if !principal.IsSession() || principal.AdministratorID == nil {
		return nil, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	admin, err := s.store.Administrators().Get(ctx, scope, *principal.AdministratorID)
	if err != nil {
		return nil, err
	}
	if admin.TOTPEnabled {
		return nil, domain.ConflictError("TOTP is already enabled")
	}
	secret, err := s.decryptTOTPSecret(admin)
	if err != nil {
		return nil, domain.ValidationError("totp", "TOTP setup has not been started")
	}
	normalized := crypto.NormalizeTOTPCode(code)
	counter, ok := crypto.ValidateTOTP(secret, normalized, s.now(), s.cfg.TOTPCodeSkew, 0)
	if !ok {
		return nil, domain.ValidationError("code", "invalid TOTP code")
	}
	recoveryCodes := make([]string, 0, s.cfg.RecoveryCodeCount)
	hashes := make([]string, 0, s.cfg.RecoveryCodeCount)
	for i := 0; i < s.cfg.RecoveryCodeCount; i++ {
		raw, err := crypto.GenerateToken(12)
		if err != nil {
			return nil, err
		}
		codeValue := strings.ToUpper(raw)
		recoveryCodes = append(recoveryCodes, codeValue)
		hashes = append(hashes, s.hashSecret(codeValue))
	}
	now := s.now()
	admin.TOTPEnabled = true
	admin.TOTPLastCounter = &counter
	admin.UpdatedAt = now
	admin.Version++
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Administrators().ReplaceRecoveryCodes(ctx, scope, admin.ID, hashes, now); err != nil {
			return err
		}
		if err := tx.Administrators().Update(ctx, scope, admin); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "auth.totp_enable", ResourceType: "administrator", ResourceID: stringPtr(string(admin.ID)),
			Outcome: domain.AuditSuccess, Metadata: `{"recovery_codes_issued":true}`,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	return recoveryCodes, nil
}

// DisableTOTP requires current password and a valid TOTP code; clears secret and recovery codes.
func (s *Service) DisableTOTP(ctx context.Context, principal *Principal, password, code string) error {
	if !principal.IsSession() || principal.AdministratorID == nil {
		return domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	admin, err := s.store.Administrators().Get(ctx, scope, *principal.AdministratorID)
	if err != nil {
		return err
	}
	ok, verifyErr := crypto.VerifyPassword(password, admin.PasswordHash)
	if verifyErr != nil || !ok {
		return domain.NewError(domain.ProblemUnauthenticated, "current password is incorrect")
	}
	if !admin.TOTPEnabled {
		return domain.ConflictError("TOTP is not enabled")
	}
	secret, err := s.decryptTOTPSecret(admin)
	if err != nil {
		return err
	}
	last := int64(0)
	if admin.TOTPLastCounter != nil {
		last = *admin.TOTPLastCounter
	}
	if _, valid := crypto.ValidateTOTP(secret, crypto.NormalizeTOTPCode(code), s.now(), s.cfg.TOTPCodeSkew, last); !valid {
		return domain.ValidationError("code", "invalid TOTP code")
	}
	now := s.now()
	admin.TOTPEnabled = false
	admin.TOTPSecretCiphertext = nil
	admin.TOTPLastCounter = nil
	admin.UpdatedAt = now
	admin.Version++
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Administrators().DeleteRecoveryCodes(ctx, scope, admin.ID); err != nil {
			return err
		}
		if err := tx.Administrators().Update(ctx, scope, admin); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "auth.totp_disable", ResourceType: "administrator", ResourceID: stringPtr(string(admin.ID)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
	return err
}

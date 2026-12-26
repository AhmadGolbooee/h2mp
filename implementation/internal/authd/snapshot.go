package authd

import (
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"h2mp.local/h2mp/internal/crypto"
)

// dummyArgonPHC is a valid Argon2id PHC string (zero hash) used to give
// unknown userpass attempts comparable work when a snapshot uses Argon2id.
const dummyArgonPHC = "$argon2id$v=19$m=65536,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// CacheOptions configures one per-instance offline snapshot cache.
type CacheOptions struct {
	InstanceID string
	TenantID   string
	PublicKey  ed25519.PublicKey
	Now        func() time.Time
	Monotonic  func() time.Duration
	MaxSkew    time.Duration
}

// SnapshotCache holds one verified snapshot for one instance. It is isolated
// per listener; applying an invalid snapshot leaves the prior valid snapshot
// untouched (safe replacement).
type SnapshotCache struct {
	mu         sync.RWMutex
	instanceID string
	tenantID   string
	publicKey  ed25519.PublicKey
	nowFn      func() time.Time
	monoFn     func() time.Duration
	maxSkew    time.Duration

	has             bool
	payload         SnapshotPayload
	pepper          []byte
	users           map[string]SnapshotUser
	hasArgon        bool
	wallDeadline    time.Time
	monoDeadline    time.Duration
	lastVersion     int64
	receivedAt      time.Time
	lastApplyReason string
}

// NewSnapshotCache validates options and returns an empty fail-closed cache.
func NewSnapshotCache(opts CacheOptions) (*SnapshotCache, error) {
	if strings.TrimSpace(opts.InstanceID) == "" {
		return nil, errors.New("authd: instance id is required")
	}
	if len(opts.PublicKey) != ed25519.PublicKeySize {
		return nil, errors.New("authd: snapshot public key is required")
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Monotonic == nil {
		start := time.Now()
		opts.Monotonic = func() time.Duration { return time.Since(start) }
	}
	if opts.MaxSkew <= 0 {
		opts.MaxSkew = MaxFutureSkewSeconds * time.Second
	}
	return &SnapshotCache{
		instanceID: opts.InstanceID, tenantID: opts.TenantID, publicKey: append(ed25519.PublicKey(nil), opts.PublicKey...),
		nowFn: opts.Now, monoFn: opts.Monotonic, maxSkew: opts.MaxSkew,
		users: make(map[string]SnapshotUser),
	}, nil
}

// Apply verifies and atomically installs a new snapshot. On any validation
// error the previous snapshot remains unchanged.
func (c *SnapshotCache) Apply(envelope SignedSnapshot) error {
	payload, err := VerifySnapshot(c.publicKey, envelope)
	if err != nil {
		return err
	}
	if payload.InstanceID != c.instanceID {
		return errors.New("authd: snapshot instance mismatch")
	}
	if c.tenantID != "" && payload.TenantID != c.tenantID {
		return errors.New("authd: snapshot tenant mismatch")
	}
	now := c.nowFn().UTC()
	mono := c.monoFn()
	c.mu.Lock()
	defer c.mu.Unlock()
	if payload.Version <= c.lastVersion {
		return errors.New("authd: snapshot version is not monotonic")
	}
	if payload.IssuedAt.After(now.Add(c.maxSkew)) {
		return errors.New("authd: snapshot issued in the future beyond skew")
	}
	ttl := time.Duration(payload.TTLSeconds) * time.Second
	wallDeadline := payload.IssuedAt.Add(ttl)
	monoDeadline := mono
	if ttl > 0 {
		if !now.Before(wallDeadline) {
			return errors.New("authd: snapshot is already expired")
		}
		remainingWall := wallDeadline.Sub(now)
		effective := remainingWall
		if ttl < effective {
			// Never extend validity beyond TTL seconds of monotonic receipt; this
			// caps wall-clock rollback and future-skew grace.
			effective = ttl
		}
		monoDeadline = mono + effective
	}
	pepper, err := DecodeVerifierPepper(payload.VerifierPepper)
	if err != nil {
		return err
	}
	users := make(map[string]SnapshotUser, len(payload.Users))
	hasArgon := false
	for _, u := range payload.Users {
		users[strings.ToLower(u.Username)] = u
		if u.Credential != nil && u.Credential.VerifierType == "argon2id" {
			hasArgon = true
		}
	}
	c.payload = payload
	c.pepper = pepper
	c.users = users
	c.hasArgon = hasArgon
	c.has = true
	c.wallDeadline = wallDeadline
	c.monoDeadline = monoDeadline
	c.lastVersion = payload.Version
	c.receivedAt = now
	c.lastApplyReason = ReasonOK
	return nil
}

// Status reports freshness, snapshot version and wall expiry for health.
func (c *SnapshotCache) Status() (fresh bool, reason string, version int64, expiresAt *time.Time) {
	now := c.nowFn().UTC()
	mono := c.monoFn()
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.has {
		return false, ReasonNoSnapshot, 0, nil
	}
	version = c.payload.Version
	exp := c.wallDeadline
	expiresAt = &exp
	if !now.Before(c.wallDeadline) {
		return false, ReasonSnapshotExpiredWall, version, expiresAt
	}
	if mono >= c.monoDeadline {
		return false, ReasonSnapshotExpiredMono, version, expiresAt
	}
	return true, ReasonOK, version, expiresAt
}

// IssuedAt returns the currently installed snapshot issue time (zero if none).
func (c *SnapshotCache) IssuedAt() time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.has {
		return time.Time{}
	}
	return c.payload.IssuedAt.UTC()
}

// Decide evaluates a callback auth string against the cached snapshot.
func (c *SnapshotCache) Decide(auth string) Decision {
	return c.decide(auth, OfflineLocalState{}, ReservationPolicy{}, nil, "")
}

// DecideWithLocal evaluates a callback using signed quotas plus local durable
// Agent accounting deltas and offline reservations. It preserves all M6
// credential/TTL/skew checks; quota-limited offline auth fails closed when
// local accounting state is unavailable or uncertain.
func (c *SnapshotCache) DecideWithLocal(auth string, local OfflineLocalState, policy ReservationPolicy, ledger *OfflineAccounting, decisionID string) Decision {
	return c.decide(auth, local, policy, ledger, decisionID)
}

func (c *SnapshotCache) decide(auth string, local OfflineLocalState, policy ReservationPolicy, ledger *OfflineAccounting, decisionID string) Decision {
	now := c.nowFn().UTC()
	mono := c.monoFn()
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.has {
		return Decision{Reason: ReasonNoSnapshot}
	}
	if !now.Before(c.wallDeadline) {
		return Decision{Reason: ReasonSnapshotExpiredWall}
	}
	if mono >= c.monoDeadline {
		return Decision{Reason: ReasonSnapshotExpiredMono}
	}
	payload := c.payload
	pepper := c.pepper
	users := c.users

	if auth == "" || len(auth) > MaxCallbackAuthBytes || strings.ContainsRune(auth, 0) {
		return Decision{Reason: ReasonBadCredential}
	}
	username, password, hasColon := strings.Cut(auth, ":")
	lowerUser := strings.ToLower(strings.TrimSpace(username))
	if hasColon {
		if len(lowerUser) > 0 && len(lowerUser) <= 64 {
			if user, ok := users[lowerUser]; ok {
				return c.decideUserpass(payload, pepper, user, password, now, local, policy, ledger, decisionID)
			}
		}
		// Unknown/invalid userpass: give comparable work if Argon2id users exist.
		if c.hasArgon {
			_, _ = crypto.VerifyPassword(password, dummyArgonPHC)
		}
	}
	// Try single-string proxy_password credentials across users in constant
	// work order. This includes all users so early match does not reveal list
	// position.
	candidateLookup := ProxyLookupHash(pepper, payload.TenantID, auth)
	var matched *SnapshotUser
	for i := range payload.Users {
		u := payload.Users[i]
		if u.Credential == nil || u.Credential.Kind != "proxy_password" || u.Credential.VerifierType != "hmac-sha256" {
			continue
		}
		if constantTimeEqual(u.Credential.Verifier, candidateLookup) {
			cp := u
			matched = &cp
		}
	}
	if matched != nil {
		return c.decideUser(payload, *matched, now, local, policy, ledger, decisionID)
	}
	if hasColon {
		if _, exists := users[lowerUser]; exists {
			return Decision{Reason: ReasonBadCredential}
		}
		return Decision{Reason: ReasonUnknownUser}
	}
	return Decision{Reason: ReasonUnknownUser}
}

func (c *SnapshotCache) decideUserpass(payload SnapshotPayload, pepper []byte, user SnapshotUser, password string, now time.Time, local OfflineLocalState, policy ReservationPolicy, ledger *OfflineAccounting, decisionID string) Decision {
	cred := user.Credential
	if cred == nil || cred.Kind != "userpass" {
		if c.hasArgon {
			_, _ = crypto.VerifyPassword(password, dummyArgonPHC)
		}
		return Decision{Reason: ReasonBadCredential}
	}
	var ok bool
	switch cred.VerifierType {
	case "argon2id":
		verified, err := crypto.VerifyPassword(password, cred.Verifier)
		ok = err == nil && verified
	case "hmac-sha256":
		ok = VerifyCredentialLookup(pepper, payload.TenantID, user.ID, user.Username, cred.Kind, cred.Version, password, cred.Verifier)
	default:
		ok = false
	}
	if !ok {
		return Decision{Reason: ReasonBadCredential}
	}
	return c.decideUser(payload, user, now, local, policy, ledger, decisionID)
}

func (c *SnapshotCache) decideUser(payload SnapshotPayload, user SnapshotUser, now time.Time, local OfflineLocalState, policy ReservationPolicy, ledger *OfflineAccounting, decisionID string) Decision {
	cred := user.Credential
	if cred == nil || cred.Status != "active" || cred.Version < 1 {
		return Decision{Reason: ReasonCredentialRevoked}
	}
	if cred.ExpiresAt != nil && !now.Before(*cred.ExpiresAt) {
		return Decision{Reason: ReasonCredentialExpired}
	}
	switch user.Status {
	case "active":
	case "disabled":
		return Decision{Reason: ReasonUserDisabled}
	case "expired":
		return Decision{Reason: ReasonUserExpired}
	case "deleted":
		return Decision{Reason: ReasonUserDeleted}
	case "quota_exceeded":
		return Decision{Reason: ReasonUserQuotaExceededStatus}
	default:
		return Decision{Reason: ReasonUserDisabled}
	}
	if user.ExpiresAt != nil && !now.Before(*user.ExpiresAt) {
		return Decision{Reason: ReasonUserExpired}
	}
	allow := Decision{
		Allow: true, UserID: user.ID, Username: user.Username,
		CredentialKind: cred.Kind, CredentialVersion: cred.Version, Reason: ReasonOK,
	}
	if user.MaxConcurrentConnections > 0 {
		// Exact cross-Interface atomic slot accounting lives in the live CP
		// reservation store. When CP is unreachable, limited subscriptions fail
		// closed instead of risking a multi-Interface/reconnect bypass.
		return Decision{UserID: user.ID, Username: user.Username, Reason: ReasonConnectionLimitUnavailable}
	}
	if len(user.Quotas) == 0 {
		return allow
	}
	if user.GapBlocked {
		return Decision{UserID: user.ID, Username: user.Username, Reason: ReasonAccountingGap}
	}
	if ledger == nil {
		return Decision{UserID: user.ID, Username: user.Username, Reason: ReasonInternalError}
	}
	decision, ready := ledger.DecideOffline(payload, user, local, policy, decisionID, now)
	if !ready {
		decision.UserID = user.ID
		decision.Username = user.Username
		return decision
	}
	decision.Allow = true
	decision.UserID = user.ID
	decision.Username = user.Username
	decision.CredentialKind = cred.Kind
	decision.CredentialVersion = cred.Version
	decision.Reason = ReasonOK
	return decision
}

func constantTimeEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// CredentialPepperHex returns the hex verifier pepper for snapshot building.
func CredentialPepperHex(pepper []byte) string { return hex.EncodeToString(pepper) }

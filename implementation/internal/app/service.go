// Package app implements the M2 identity, RBAC, API-key, audit and secret
// integration services over the M1 persistence contracts.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"h2mp.local/h2mp/internal/config"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/monitor"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
)

// RequestMeta carries request-scoped audit context (request id, resolved client
// IP, user agent) from the API middleware to service-layer audit appends.
type RequestMeta struct {
	RequestID string
	ClientIP  string
	UserAgent string
}

type requestMetaKey struct{}

// WithRequestMeta attaches request audit metadata to ctx.
func WithRequestMeta(ctx context.Context, meta RequestMeta) context.Context {
	return context.WithValue(ctx, requestMetaKey{}, meta)
}

// RequestMetaFrom returns request audit metadata from ctx when present.
func RequestMetaFrom(ctx context.Context) RequestMeta {
	if ctx == nil {
		return RequestMeta{}
	}
	meta, _ := ctx.Value(requestMetaKey{}).(RequestMeta)
	return meta
}

var auditRedactor = config.NewRedactor()

var sensitiveMetadataKeys = map[string]bool{
	"password": true, "current_password": true, "new_password": true, "passwd": true,
	"secret": true, "secret_base32": true, "totp_secret": true, "token": true,
	"session_token": true, "csrf": true, "csrf_token": true, "csrf_secret": true,
	"authorization": true, "cookie": true, "api_key": true, "apikey": true,
	"key": true, "private_key": true, "master_key": true, "recovery_codes": true,
	"recovery_code": true, "one_time_password": true, "credential": true,
}

func metadataJSON(values map[string]any) string {
	raw, err := json.Marshal(values)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

// sanitizeAuditMetadata removes secret-like fields and redacts secret-like
// values before audit persistence. Invalid JSON is rejected by domain validation.
func sanitizeAuditMetadata(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "{}"
	}
	var parsed any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return trimmed
	}
	clean := redactJSONValue(parsed)
	out, err := json.Marshal(clean)
	if err != nil {
		return "{}"
	}
	return string(out)
}

func redactJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			if sensitiveMetadataKeys[strings.ToLower(strings.TrimSpace(k))] {
				out[k] = "[REDACTED]"
				continue
			}
			out[k] = redactJSONValue(v)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = redactJSONValue(item)
		}
		return out
	case string:
		return auditRedactor.Redact(typed)
	default:
		return value
	}
}

func (s *Service) prepareAudit(ctx context.Context, input domain.AuditAppend) domain.AuditAppend {
	if input.TS.IsZero() {
		input.TS = s.now()
	}
	input.Metadata = sanitizeAuditMetadata(input.Metadata)
	meta := RequestMetaFrom(ctx)
	if meta.RequestID != "" && (input.RequestID == nil || *input.RequestID == "") {
		reqID := meta.RequestID
		input.RequestID = &reqID
	}
	if meta.ClientIP != "" && (input.IP == nil || *input.IP == "") {
		ip := meta.ClientIP
		input.IP = &ip
	}
	if meta.UserAgent != "" && input.UserAgent == "" {
		ua := meta.UserAgent
		if len(ua) > 512 {
			ua = ua[:512]
		}
		input.UserAgent = ua
	}
	return input
}

const (
	DefaultTenantSlug             = "default"
	DefaultSessionIdleTimeout     = 30 * time.Minute
	DefaultSessionAbsoluteTimeout = 12 * time.Hour
	DefaultBootstrapTTL           = 30 * time.Minute
	DefaultTOTPChallengeTTL       = 5 * time.Minute
	DefaultTOTPChallengeAttempts  = 5
	DefaultMaxFailedLogins        = 5
	DefaultLockoutDuration        = 15 * time.Minute
	DefaultRecoveryCodeCount      = 8
	DefaultTOTPCodeSkew           = 1
	DefaultCursorTTL              = 24 * time.Hour
	DefaultStepUpTTL              = 5 * time.Minute
	DefaultBootstrapTenantName    = "Default Tenant"
	DefaultBootstrapAdminUsername = "owner"
	DefaultBootstrapAdminDisplay  = "Owner"
	DefaultBootstrapInstanceName  = "H2MP"
)

// Config configures M2 application services.
type Config struct {
	PasswordParams         crypto.PasswordParams
	SessionIdleTimeout     time.Duration
	SessionAbsoluteTimeout time.Duration
	BootstrapTTL           time.Duration
	TOTPChallengeTTL       time.Duration
	TOTPChallengeAttempts  int
	MaxFailedLogins        int
	LockoutDuration        time.Duration
	RecoveryCodeCount      int
	TOTPCodeSkew           int
	CursorTTL              time.Duration
	StepUpTTL              time.Duration
	// M7 accounting/quota settings.
	AccountingPollInterval  time.Duration
	QuotaReservationBytes   int64
	QuotaReservationTTL     time.Duration
	QuotaReservationRenew   time.Duration
	AccountingSweepInterval time.Duration
	AccountingOnlineFresh   time.Duration
	// ConnectionReservationTTL is the lease for per-subscription concurrent
	// connection slots; Agent /online observations renew/reconcile them.
	ConnectionReservationTTL time.Duration
	// M9 local backup/restore directories (server-controlled, never user paths).
	BackupDir  string
	RestoreDir string
	// M12 remote update artifact storage directory (server-controlled).
	UpdateDir string
	// NotificationAllowLocal permits loopback HTTP webhook sinks for tests only.
	// Production configurations must leave this false.
	NotificationAllowLocal bool
	// PanelTLSCertPath/PanelTLSKeyPath are the fixed panel serving certificate
	// files when h2mp-server is started with TLS. When set, renewal of the
	// wizard-issued panel certificate refreshes these files atomically so the
	// running server's reloading TLS provider serves the renewed certificate.
	PanelTLSCertPath string
	PanelTLSKeyPath  string
}

// DefaultConfig returns secure M2 defaults.
func DefaultConfig() Config {
	return Config{
		PasswordParams:           crypto.DefaultPasswordParams,
		SessionIdleTimeout:       DefaultSessionIdleTimeout,
		SessionAbsoluteTimeout:   DefaultSessionAbsoluteTimeout,
		BootstrapTTL:             DefaultBootstrapTTL,
		TOTPChallengeTTL:         DefaultTOTPChallengeTTL,
		TOTPChallengeAttempts:    DefaultTOTPChallengeAttempts,
		MaxFailedLogins:          DefaultMaxFailedLogins,
		LockoutDuration:          DefaultLockoutDuration,
		RecoveryCodeCount:        DefaultRecoveryCodeCount,
		TOTPCodeSkew:             DefaultTOTPCodeSkew,
		CursorTTL:                DefaultCursorTTL,
		StepUpTTL:                DefaultStepUpTTL,
		AccountingPollInterval:   5 * time.Second,
		QuotaReservationBytes:    64 << 20,
		QuotaReservationTTL:      10 * time.Minute,
		QuotaReservationRenew:    5 * time.Minute,
		AccountingSweepInterval:  30 * time.Second,
		AccountingOnlineFresh:    30 * time.Second,
		ConnectionReservationTTL: 2 * time.Minute,
	}
}

// withAccountingDefaults fills zero M7 accounting fields for callers that
// construct Config without DefaultConfig (backward-compatible M0-M6 tests).
func withAccountingDefaults(c Config) Config {
	if c.AccountingPollInterval == 0 {
		c.AccountingPollInterval = 5 * time.Second
	}
	if c.QuotaReservationBytes == 0 {
		c.QuotaReservationBytes = 64 << 20
	}
	if c.QuotaReservationTTL == 0 {
		c.QuotaReservationTTL = 10 * time.Minute
	}
	if c.QuotaReservationRenew == 0 {
		c.QuotaReservationRenew = 5 * time.Minute
	}
	if c.AccountingSweepInterval == 0 {
		c.AccountingSweepInterval = 30 * time.Second
	}
	if c.AccountingOnlineFresh == 0 {
		c.AccountingOnlineFresh = 30 * time.Second
	}
	if c.ConnectionReservationTTL == 0 {
		c.ConnectionReservationTTL = 2 * time.Minute
	}
	if c.StepUpTTL == 0 {
		c.StepUpTTL = DefaultStepUpTTL
	}
	return c
}

func (c Config) validate() error {
	if err := crypto.ValidatePasswordParams(c.PasswordParams); err != nil {
		return err
	}
	if c.SessionIdleTimeout <= 0 || c.SessionAbsoluteTimeout <= 0 || c.SessionIdleTimeout > c.SessionAbsoluteTimeout {
		return errors.New("invalid session timeouts")
	}
	if c.BootstrapTTL <= 0 || c.TOTPChallengeTTL <= 0 || c.CursorTTL <= 0 {
		return errors.New("invalid TTL configuration")
	}
	if c.TOTPChallengeAttempts < 1 || c.MaxFailedLogins < 1 || c.RecoveryCodeCount < 1 || c.RecoveryCodeCount > 32 {
		return errors.New("invalid auth attempt/recovery configuration")
	}
	if c.TOTPCodeSkew < 0 || c.TOTPCodeSkew > 2 {
		return errors.New("invalid TOTP skew configuration")
	}
	if c.StepUpTTL < time.Minute || c.StepUpTTL > time.Hour {
		return errors.New("invalid step-up TTL configuration")
	}
	if c.AccountingPollInterval < time.Second || c.AccountingPollInterval > 5*time.Minute {
		return errors.New("invalid accounting poll interval")
	}
	if c.QuotaReservationBytes < 1 || c.QuotaReservationBytes > 1<<40 {
		return errors.New("invalid quota reservation bytes")
	}
	if c.QuotaReservationTTL < time.Second || c.QuotaReservationTTL > 24*time.Hour {
		return errors.New("invalid quota reservation TTL")
	}
	if c.QuotaReservationRenew <= 0 || c.QuotaReservationRenew > c.QuotaReservationTTL {
		return errors.New("invalid quota reservation renew interval")
	}
	if c.AccountingSweepInterval < time.Second || c.AccountingSweepInterval > time.Hour {
		return errors.New("invalid accounting sweep interval")
	}
	if c.AccountingOnlineFresh < time.Second || c.AccountingOnlineFresh > time.Hour {
		return errors.New("invalid online evidence freshness")
	}
	if c.ConnectionReservationTTL < 5*time.Second || c.ConnectionReservationTTL > time.Hour {
		return errors.New("invalid connection reservation TTL")
	}
	return nil
}

// Options wires persistence, clock/IDs, master key and config into Service.
type Options struct {
	Store     store.Store
	Clock     domain.Clock
	IDs       domain.IDGenerator
	MasterKey crypto.MasterKey
	Config    Config
	Version   string
}

// Service is the M2 application service root.
type Service struct {
	store            store.Store
	clock            domain.Clock
	ids              domain.IDGenerator
	cfg              Config
	master           crypto.MasterKey
	envelope         *crypto.EnvelopeCipher
	tokenPepper      []byte
	cursorKey        []byte
	dummyHash        string
	version          string
	opsEngine        *ops.Engine
	authdState       *authdServiceState
	authdCoord       AuthdCoordinator
	monitorCollector *monitor.Collector

	http01Mu       sync.RWMutex
	http01Tokens   map[string]string
	http01External bool
	manualDNSMu    sync.Mutex
	manualDNS      map[string]*manualDNSState
}

// New validates dependencies and constructs Service; missing master key fails closed.
func New(opts Options) (*Service, error) {
	if opts.Store == nil {
		return nil, errors.New("app: store is required")
	}
	if opts.MasterKey.IsZero() {
		return nil, errors.New("app: master key is required")
	}
	if opts.Clock == nil {
		opts.Clock = domain.SystemClock{}
	}
	if opts.IDs == nil {
		opts.IDs = domain.NewIDGenerator(opts.Clock)
	}
	if opts.Config.PasswordParams == (crypto.PasswordParams{}) {
		opts.Config = DefaultConfig()
	}
	opts.Config = withAccountingDefaults(opts.Config)
	if err := opts.Config.validate(); err != nil {
		return nil, fmt.Errorf("app: invalid config: %w", err)
	}
	if strings.TrimSpace(opts.Version) == "" {
		opts.Version = "0.0.0-m2"
	}
	dummySeed, err := crypto.GenerateToken(32)
	if err != nil {
		return nil, fmt.Errorf("app: generate dummy password seed: %w", err)
	}
	dummyHash, err := crypto.HashPassword(dummySeed, opts.Config.PasswordParams)
	if err != nil {
		return nil, fmt.Errorf("app: generate dummy password hash: %w", err)
	}
	svc := &Service{
		store:            opts.Store,
		clock:            opts.Clock,
		ids:              opts.IDs,
		cfg:              opts.Config,
		master:           opts.MasterKey,
		envelope:         crypto.NewEnvelopeCipher(opts.MasterKey),
		tokenPepper:      crypto.DeriveTokenPepper(opts.MasterKey),
		cursorKey:        crypto.DeriveCursorKey(opts.MasterKey),
		dummyHash:        dummyHash,
		version:          opts.Version,
		authdState:       newAuthdServiceState(),
		monitorCollector: &monitor.Collector{},
	}
	opsEngine, err := ops.New(ops.Options{
		Store: opts.Store, Clock: opts.Clock, IDs: opts.IDs,
		OnTerminalTask: svc.onTerminalTask,
	})
	if err != nil {
		return nil, fmt.Errorf("app: operations engine: %w", err)
	}
	svc.opsEngine = opsEngine
	return svc, nil
}

func (s *Service) now() time.Time { return s.clock.Now().UTC() }

func (s *Service) nextID() (domain.ID, error) { return s.ids.NewID() }

// Store exposes the underlying store for API read/integration helpers.
func (s *Service) Store() store.Store { return s.store }

// Ops returns the shared M4 operations engine.
func (s *Service) Ops() *ops.Engine { return s.opsEngine }

// IDs returns the service ID generator (used by the local Agent adapter).
func (s *Service) IDs() domain.IDGenerator { return s.ids }

// Config returns the active service configuration.
func (s *Service) Config() Config { return s.cfg }

// Version returns the platform version reported by /system/info.
func (s *Service) Version() string { return s.version }

// hashToken returns keyed HMAC-SHA-256 hex for a high-entropy token.
func (s *Service) hashToken(token string) string {
	return crypto.KeyedHashHex(s.tokenPepper, []byte(token))
}

// verifyTokenHash verifies token against a stored keyed hash in constant time.
func (s *Service) verifyTokenHash(token, storedHash string) bool {
	return crypto.VerifyKeyedHashHex(s.tokenPepper, []byte(token), storedHash)
}

// hashSecret returns keyed HMAC for secret material such as recovery codes.
func (s *Service) hashSecret(secret string) string {
	return crypto.KeyedHashHex(s.tokenPepper, []byte(secret))
}

// SecretAAD builds the envelope AAD binding a stored secret to tenant/record/field.
func SecretAAD(tenantID, recordID domain.ID, field string) []byte {
	return []byte("h2mp|secret|v1|tenant:" + string(tenantID) + "|record:" + string(recordID) + "|field:" + field)
}

// EncryptSecret encrypts plaintext under a record-bound AAD.
func (s *Service) EncryptSecret(plaintext, aad []byte) ([]byte, error) {
	return s.envelope.Encrypt(plaintext, aad)
}

// DecryptSecret decrypts blob with record-bound AAD; failures are returned without plaintext.
func (s *Service) DecryptSecret(blob, aad []byte) ([]byte, error) {
	return s.envelope.Decrypt(blob, aad)
}

// RewrapSecret re-wraps a secret DEK under newMaster, preserving payload ciphertext.
func (s *Service) RewrapSecret(blob, aad []byte, newMaster crypto.MasterKey) ([]byte, error) {
	return s.envelope.Rewrap(blob, aad, newMaster)
}

// MasterKey returns a redacted-safe copy of the configured master key (for rewrap helpers/tests).
func (s *Service) MasterKey() crypto.MasterKey { return s.master }

func (s *Service) cursor() *CursorCodec {
	return &CursorCodec{key: s.cursorKey, clock: s.clock, ttl: s.cfg.CursorTTL}
}

// auditTx appends an audit event through a transaction-bound store.
func (s *Service) auditTx(ctx context.Context, tx store.Store, input domain.AuditAppend) (domain.AuditEvent, error) {
	input = s.prepareAudit(ctx, input)
	return tx.Audit().Append(ctx, input)
}

// AppendAudit appends an audit event (standalone transaction).
func (s *Service) AppendAudit(ctx context.Context, input domain.AuditAppend) (domain.AuditEvent, error) {
	input = s.prepareAudit(ctx, input)
	return s.store.Audit().Append(ctx, input)
}

// ListAudit lists audit events for a tenant scope (or installation-level when nil).
func (s *Service) ListAudit(ctx context.Context, scope *domain.TenantScope, limit int) ([]domain.AuditEvent, error) {
	return s.store.Audit().List(ctx, scope, limit)
}

// VerifyAuditChain verifies the hash/sequence chain for a scope.
func (s *Service) VerifyAuditChain(ctx context.Context, scope *domain.TenantScope) error {
	return s.store.Audit().VerifyChain(ctx, scope)
}

// Health checks database connectivity for readiness.
func (s *Service) Health(ctx context.Context) error {
	return s.store.Ping(ctx)
}

// Package api implements the M2 /api/v1 HTTP surface: strict JSON handling,
// RFC 9457 problems, opaque session/API-key authentication, CSRF/Origin
// enforcement, RBAC checks, rate limits, idempotency and signed pagination.
package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/logging"
)

// AuthKind classifies endpoint authentication requirements.
type AuthKind int

const (
	authPublic AuthKind = iota
	authAny
	authSession
)

// Config configures the API handler. Zero values select secure defaults.
type Config struct {
	TrustedProxies               []netip.Prefix
	MaxBodyBytes                 int64
	SessionCookieName            string
	CSRFCookieName               string
	AllowedOrigins               []string
	LoginRateLimit               int
	LoginRateWindow              time.Duration
	TOTPRateLimit                int
	TOTPRateWindow               time.Duration
	PublicSubscriptionRateLimit  int
	PublicSubscriptionRateWindow time.Duration
	Logger                       logging.Logger
	LogBuffer                    *logging.Buffer
	Clock                        domain.Clock
}

const (
	DefaultMaxBodyBytes           = 1 << 20
	DefaultSessionCookie          = "h2mp_session"
	DefaultCSRFCookie             = "h2mp_csrf"
	DefaultLoginLimit             = 20
	DefaultLoginWindow            = time.Minute
	DefaultTOTPLimit              = 20
	DefaultTOTPWindow             = time.Minute
	DefaultSubscriptionRateLimit  = 60
	DefaultSubscriptionRateWindow = time.Minute
)

type route struct {
	Method          string
	Path            string
	Segments        []string
	Handler         http.HandlerFunc
	Auth            AuthKind
	Permission      string
	JSONBody        bool
	AllowMustChange bool
	Idempotent      bool
	CacheResponse   bool
	RateLimit       string
	Documented      bool
	OperationID     string
	Summary         string
	Tags            []string
	RequestBody     string
	SuccessStatus   int
	// MaxBodyBytes optionally overrides the global JSON body limit for a
	// bounded upload route (for example a signed update bundle).
	MaxBodyBytes int64
	// StepUp requires a valid recent session step-up re-authentication grant.
	StepUp bool
}

type ctxKey int

const (
	ctxKeyRequestID ctxKey = iota + 1
	ctxKeyClientIP
	ctxKeyPrincipal
	ctxKeyParams
	ctxKeyBody
)

// Handler is the /api/v1 HTTP handler.
type Handler struct {
	svc       *app.Service
	cfg       Config
	routes    []route
	limiter   *app.RateLimiter
	logger    logging.Logger
	openapi   []byte
	idemLocks keyedMutex
}

// New constructs the API handler over svc.
func New(svc *app.Service, cfg Config) (*Handler, error) {
	if svc == nil {
		return nil, errors.New("api: service is required")
	}
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = DefaultMaxBodyBytes
	}
	if cfg.SessionCookieName == "" {
		cfg.SessionCookieName = DefaultSessionCookie
	}
	if cfg.CSRFCookieName == "" {
		cfg.CSRFCookieName = DefaultCSRFCookie
	}
	if cfg.LoginRateLimit <= 0 {
		cfg.LoginRateLimit = DefaultLoginLimit
	}
	if cfg.LoginRateWindow <= 0 {
		cfg.LoginRateWindow = DefaultLoginWindow
	}
	if cfg.TOTPRateLimit <= 0 {
		cfg.TOTPRateLimit = DefaultTOTPLimit
	}
	if cfg.TOTPRateWindow <= 0 {
		cfg.TOTPRateWindow = DefaultTOTPWindow
	}
	if cfg.PublicSubscriptionRateLimit <= 0 {
		cfg.PublicSubscriptionRateLimit = DefaultSubscriptionRateLimit
	}
	if cfg.PublicSubscriptionRateWindow <= 0 {
		cfg.PublicSubscriptionRateWindow = DefaultSubscriptionRateWindow
	}
	if cfg.LogBuffer == nil {
		cfg.LogBuffer = logging.NewBuffer(500)
	}
	if cfg.Clock == nil {
		cfg.Clock = domain.SystemClock{}
	}
	logger := cfg.Logger
	if logger == nil {
		var err error
		logger, err = logging.New(io.Discard, logging.Options{Service: "h2mp-server"})
		if err != nil {
			return nil, err
		}
	}
	h := &Handler{
		svc:     svc,
		cfg:     cfg,
		limiter: app.NewRateLimiter(cfg.Clock),
		logger:  logger,
	}
	h.registerRoutes()
	doc, err := buildOpenAPI(h.routes)
	if err != nil {
		return nil, err
	}
	h.openapi = doc
	return h, nil
}

// Routes returns a copy of the registered route metadata (used by tests/docs).
func (h *Handler) Routes() []route {
	out := make([]route, len(h.routes))
	copy(out, h.routes)
	return out
}

func (h *Handler) register(rt route) {
	rt.Segments = splitPath(rt.Path)
	h.routes = append(h.routes, rt)
}

func splitPath(path string) []string {
	if path == "" || path == "/" {
		return nil
	}
	trimmed := strings.TrimPrefix(path, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

func matchSegments(pattern, actual []string) (map[string]string, bool) {
	if len(pattern) != len(actual) {
		return nil, false
	}
	var params map[string]string
	for i, seg := range pattern {
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			name := strings.TrimSuffix(strings.TrimPrefix(seg, "{"), "}")
			if actual[i] == "" {
				return nil, false
			}
			if params == nil {
				params = make(map[string]string)
			}
			params[name] = actual[i]
			continue
		}
		if seg != actual[i] {
			return nil, false
		}
	}
	return params, true
}

func (h *Handler) match(method, path string) (*route, map[string]string, []string) {
	segs := splitPath(path)
	var allowed []string
	seen := make(map[string]bool)
	for i := range h.routes {
		rt := &h.routes[i]
		params, ok := matchSegments(rt.Segments, segs)
		if !ok {
			continue
		}
		if rt.Method == method {
			return rt, params, nil
		}
		if !seen[rt.Method] {
			seen[rt.Method] = true
			allowed = append(allowed, rt.Method)
		}
	}
	return nil, nil, allowed
}

type statusWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (w *statusWriter) WriteHeader(status int) {
	if !w.wroteHeader {
		w.status = status
		w.wroteHeader = true
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// ServeHTTP executes the middleware pipeline and dispatches to a route.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	sw := &statusWriter{ResponseWriter: w}
	requestID := newRequestID()
	sw.Header().Set("X-Request-Id", requestID)
	setSecurityHeaders(sw, r)
	clientIP := resolveClientIP(r, h.cfg.TrustedProxies)
	meta := app.RequestMeta{RequestID: requestID, ClientIP: clientIP, UserAgent: r.UserAgent()}
	ctx := context.WithValue(r.Context(), ctxKeyRequestID, requestID)
	ctx = context.WithValue(ctx, ctxKeyClientIP, clientIP)
	ctx = app.WithRequestMeta(ctx, meta)
	r = r.WithContext(ctx)

	defer func() {
		if rec := recover(); rec != nil {
			h.logger.Error("panic_recovered", "request_id", requestID)
			if !sw.wroteHeader {
				h.writeProblem(sw, r, domain.NewError(domain.ProblemInternalError, "internal error"))
			}
		}
		durationMS := time.Since(start).Milliseconds()
		h.logger.Info("http_request", "request_id", requestID, "method", r.Method, "path", safeRequestPath(r.URL.Path),
			"status", sw.status, "remote_ip", clientIP, "duration_ms", durationMS)
		if h.cfg.LogBuffer != nil {
			h.cfg.LogBuffer.Add("info", "http_request", map[string]any{
				"request_id": requestID, "method": r.Method, "path": safeRequestPath(r.URL.Path),
				"status": sw.status, "remote_ip": clientIP, "duration_ms": durationMS,
			})
		}
	}()

	if methodMayHaveBody(r.Method) && r.Body != nil {
		bodyLimit := h.cfg.MaxBodyBytes
		if rtPeek, _, _ := h.match(r.Method, r.URL.Path); rtPeek != nil && rtPeek.MaxBodyBytes > bodyLimit {
			bodyLimit = rtPeek.MaxBodyBytes
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, bodyLimit+1))
		if err != nil {
			h.writeProblem(sw, r, domain.NewError(domain.ProblemPayloadTooLarge, "request body too large"))
			return
		}
		if int64(len(body)) > bodyLimit {
			writeProblemCode(sw, r, domain.ProblemPayloadTooLarge, "request body exceeds limit")
			return
		}
		ctx = context.WithValue(r.Context(), ctxKeyBody, body)
		r = r.WithContext(ctx)
		r.Body = io.NopCloser(bytes.NewReader(body))
	}

	rt, params, allowed := h.match(r.Method, r.URL.Path)
	if rt == nil {
		if len(allowed) > 0 {
			sw.Header().Set("Allow", strings.Join(allowed, ", "))
			writeProblemCode(sw, r, domain.ProblemMethodNotAllowed, "method not allowed")
			return
		}
		writeProblemCode(sw, r, domain.ProblemNotFound, "resource not found")
		return
	}
	ctx = context.WithValue(r.Context(), ctxKeyParams, params)
	r = r.WithContext(ctx)

	if rt.RateLimit != "" {
		if err := h.checkRateLimit(r, rt.RateLimit); err != nil {
			if retryAfter, ok := retryAfterHeader(err); ok {
				sw.Header().Set("Retry-After", retryAfter)
			}
			h.writeProblem(sw, r, err)
			return
		}
	}

	if rt.JSONBody || len(bodyFromContext(r.Context())) > 0 {
		if !isJSONContentType(r.Header.Get("Content-Type")) {
			writeProblemCode(sw, r, domain.ProblemUnsupportedMediaType, "Content-Type must be application/json")
			return
		}
	}

	var principal *app.Principal
	if rt.Auth != authPublic {
		var err error
		principal, err = h.authenticate(r)
		if err != nil {
			h.writeProblem(sw, r, err)
			return
		}
		ctx = context.WithValue(r.Context(), ctxKeyPrincipal, principal)
		r = r.WithContext(ctx)
		if rt.Auth == authSession && !principal.IsSession() {
			h.writeProblem(sw, r, domain.NewError(domain.ProblemForbidden, "session authentication required"))
			return
		}
		if principal.IsSession() && principal.MustChangePassword && !rt.AllowMustChange {
			h.auditDenied(r, principal, "password_change_required", nil)
			writeProblemCode(sw, r, domain.ProblemPasswordChangeRequired, "password change required before continuing")
			return
		}
		if rt.Permission != "" {
			if err := h.svc.Authorize(r.Context(), principal, rt.Permission); err != nil {
				h.auditDenied(r, principal, rt.Permission, err)
				h.writeProblem(sw, r, err)
				return
			}
		}
		if rt.StepUp && !principal.HasValidStepUp(h.cfg.Clock.Now().UTC()) {
			err := domain.NewError(domain.ProblemStepUpRequired, "recent step-up re-authentication is required")
			h.auditDenied(r, principal, "step_up_required", err)
			h.writeProblem(sw, r, err)
			return
		}
	}

	if isUnsafeMethod(r.Method) {
		requireOrigin := principal != nil && principal.IsSession()
		if err := h.validateOrigin(r, requireOrigin); err != nil {
			if principal != nil {
				h.auditDenied(r, principal, "origin_check", err)
			}
			h.writeProblem(sw, r, err)
			return
		}
		if principal != nil && principal.IsSession() {
			if err := h.validateCSRF(r, principal); err != nil {
				h.auditDenied(r, principal, "csrf_check", err)
				h.writeProblem(sw, r, err)
				return
			}
		}
	}

	if rt.Idempotent && rt.CacheResponse && principal != nil {
		if key := strings.TrimSpace(r.Header.Get("Idempotency-Key")); key != "" {
			h.serveIdempotent(sw, r, rt, principal, key)
			return
		}
	}
	rt.Handler(sw, r)
}

func methodMayHaveBody(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete:
		return true
	default:
		return false
	}
}

func isUnsafeMethod(method string) bool {
	return methodMayHaveBody(method)
}

func isJSONContentType(value string) bool {
	if strings.TrimSpace(value) == "" {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(value)
	return err == nil && strings.EqualFold(mediaType, "application/json")
}

func setSecurityHeaders(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	h.Set("Cache-Control", "no-store")
	h.Set("Pragma", "no-cache")
	h.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
	if r.TLS != nil {
		h.Set("Strict-Transport-Security", "max-age=31536000")
	}
}

func newRequestID() string {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "req_unavailable"
	}
	return "req_" + base64.RawURLEncoding.EncodeToString(buf)
}

func requestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(ctxKeyRequestID).(string)
	return v
}

func clientIPFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(ctxKeyClientIP).(string)
	return v
}

func principalFromContext(ctx context.Context) *app.Principal {
	if ctx == nil {
		return nil
	}
	v, _ := ctx.Value(ctxKeyPrincipal).(*app.Principal)
	return v
}

func paramsFromContext(ctx context.Context) map[string]string {
	if ctx == nil {
		return nil
	}
	v, _ := ctx.Value(ctxKeyParams).(map[string]string)
	return v
}

func pathParam(r *http.Request, name string) string {
	return paramsFromContext(r.Context())[name]
}

func bodyFromContext(ctx context.Context) []byte {
	if ctx == nil {
		return nil
	}
	v, _ := ctx.Value(ctxKeyBody).([]byte)
	return v
}

func subscriptionPathToken(path string) string {
	if !strings.HasPrefix(path, "/sub/v1/") {
		return ""
	}
	rest := strings.TrimPrefix(path, "/sub/v1/")
	if idx := strings.IndexByte(rest, '/'); idx >= 0 {
		rest = rest[:idx]
	}
	return rest
}

// safeRequestPath redacts subscription path tokens from logs/errors.
func safeRequestPath(path string) string {
	if strings.HasPrefix(path, "/sub/v1/") {
		rest := strings.TrimPrefix(path, "/sub/v1/")
		if idx := strings.IndexByte(rest, '/'); idx >= 0 {
			return "/sub/v1/[redacted]" + rest[idx:]
		}
		return "/sub/v1/[redacted]"
	}
	return path
}

func parseIP(value string) (netip.Addr, bool) {
	trimmed := strings.TrimSpace(value)
	if host, _, err := net.SplitHostPort(trimmed); err == nil {
		trimmed = host
	}
	trimmed = strings.TrimPrefix(strings.TrimSuffix(trimmed, "]"), "[")
	addr, err := netip.ParseAddr(trimmed)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func ipTrusted(addr netip.Addr, prefixes []netip.Prefix) bool {
	for _, prefix := range prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// resolveClientIP returns the direct peer address unless the peer is in the
// configured trusted proxy allowlist, in which case the rightmost untrusted
// X-Forwarded-For address is used (G-B18: trusted proxies disabled by default).
func resolveClientIP(r *http.Request, trusted []netip.Prefix) string {
	peerAddr, ok := parseIP(r.RemoteAddr)
	if !ok {
		return strings.TrimSpace(r.RemoteAddr)
	}
	if len(trusted) == 0 || !ipTrusted(peerAddr, trusted) {
		return peerAddr.String()
	}
	xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For"))
	if xff == "" {
		return peerAddr.String()
	}
	parts := strings.Split(xff, ",")
	client := peerAddr
	for i := len(parts) - 1; i >= 0; i-- {
		candidate, valid := parseIP(parts[i])
		if !valid {
			break
		}
		client = candidate
		if !ipTrusted(candidate, trusted) {
			return candidate.String()
		}
	}
	return client.String()
}

func (h *Handler) requestScheme(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	peerAddr, ok := parseIP(r.RemoteAddr)
	if ok && len(h.cfg.TrustedProxies) > 0 && ipTrusted(peerAddr, h.cfg.TrustedProxies) {
		if proto := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))); proto == "https" || proto == "http" {
			return proto
		}
	}
	return "http"
}

func originMatches(r *http.Request, scheme, origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if !strings.EqualFold(u.Scheme, scheme) || !strings.EqualFold(u.Host, r.Host) {
		return false
	}
	return true
}

func (h *Handler) validateOrigin(r *http.Request, requirePresence bool) error {
	scheme := h.requestScheme(r)
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin != "" {
		if origin == "null" {
			return domain.NewError(domain.ProblemForbidden, "cross-site request rejected")
		}
		if originMatches(r, scheme, origin) {
			return nil
		}
		for _, allowed := range h.cfg.AllowedOrigins {
			if strings.EqualFold(strings.TrimRight(allowed, "/"), strings.TrimRight(origin, "/")) {
				return nil
			}
		}
		return domain.NewError(domain.ProblemForbidden, "cross-site request rejected")
	}
	referer := strings.TrimSpace(r.Header.Get("Referer"))
	if referer != "" {
		u, err := url.Parse(referer)
		if err != nil || u.Host == "" || !strings.EqualFold(u.Scheme, scheme) || !strings.EqualFold(u.Host, r.Host) {
			return domain.NewError(domain.ProblemForbidden, "cross-site request rejected")
		}
		return nil
	}
	if requirePresence {
		return domain.NewError(domain.ProblemForbidden, "Origin or Referer header is required")
	}
	return nil
}

func (h *Handler) validateCSRF(r *http.Request, principal *app.Principal) error {
	cookie, err := r.Cookie(h.cfg.CSRFCookieName)
	if err != nil || cookie.Value == "" {
		return domain.NewError(domain.ProblemForbidden, "CSRF validation failed")
	}
	header := strings.TrimSpace(r.Header.Get("X-CSRF-Token"))
	if header == "" {
		return domain.NewError(domain.ProblemForbidden, "CSRF validation failed")
	}
	if subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(header)) != 1 {
		return domain.NewError(domain.ProblemForbidden, "CSRF validation failed")
	}
	if !h.svc.VerifyCSRFToken(r.Context(), principal, header) {
		return domain.NewError(domain.ProblemForbidden, "CSRF validation failed")
	}
	return nil
}

func (h *Handler) checkRateLimit(r *http.Request, kind string) error {
	ip := clientIPFromContext(r.Context())
	var key string
	var limit int
	var window time.Duration
	switch kind {
	case "login":
		key, limit, window = "login:"+ip, h.cfg.LoginRateLimit, h.cfg.LoginRateWindow
	case "totp":
		key, limit, window = "totp:"+ip, h.cfg.TOTPRateLimit, h.cfg.TOTPRateWindow
	case "stepup":
		key, limit, window = "stepup:"+ip, h.cfg.TOTPRateLimit, h.cfg.TOTPRateWindow
	case "public_subscription":
		token := subscriptionPathToken(r.URL.Path)
		sum := sha256.Sum256([]byte(token))
		key, limit, window = "subscription:"+hex.EncodeToString(sum[:])+":"+ip, h.cfg.PublicSubscriptionRateLimit, h.cfg.PublicSubscriptionRateWindow
	default:
		return nil
	}
	allowed, _, retryAfter := h.limiter.Allow(key, limit, window)
	if allowed {
		return nil
	}
	seconds := int(retryAfter.Seconds())
	if seconds < 1 {
		seconds = 1
	}
	return &rateLimitError{
		domainErr:  domain.NewError(domain.ProblemRateLimited, "rate limit exceeded; retry later"),
		retryAfter: seconds,
	}
}

type rateLimitError struct {
	domainErr  *domain.Error
	retryAfter int
}

func (e *rateLimitError) Error() string { return e.domainErr.Error() }

func (e *rateLimitError) Unwrap() error { return e.domainErr }

func (h *Handler) authenticate(r *http.Request) (*app.Principal, error) {
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if authHeader != "" {
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || strings.TrimSpace(parts[1]) == "" {
			return nil, domain.NewError(domain.ProblemUnauthenticated, "invalid credentials")
		}
		ip := clientIPFromContext(r.Context())
		principal, err := h.svc.AuthenticateAPIKey(r.Context(), strings.TrimSpace(parts[1]), &ip)
		if err != nil {
			return nil, domain.NewError(domain.ProblemUnauthenticated, "invalid credentials")
		}
		return principal, nil
	}
	cookie, err := r.Cookie(h.cfg.SessionCookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return nil, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	principal, err := h.svc.AuthenticateSession(r.Context(), cookie.Value)
	if err != nil {
		return nil, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	return principal, nil
}

func principalID(principal *app.Principal) string {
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

func (h *Handler) auditDenied(r *http.Request, principal *app.Principal, permission string, cause error) {
	if principal == nil {
		return
	}
	metadata := map[string]any{
		"permission": permission,
		"method":     r.Method,
		"path":       r.URL.Path,
	}
	if cause != nil {
		if code := domain.CodeOf(cause); code != "" {
			metadata["reason"] = string(code)
		}
	}
	raw, _ := json.Marshal(metadata)
	_, _ = h.svc.AppendAudit(r.Context(), domain.AuditAppend{
		TenantID: &principal.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "authz.denied", ResourceType: "endpoint", Outcome: domain.AuditDenied, Metadata: string(raw),
	})
}

type captureWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func newCaptureWriter() *captureWriter {
	return &captureWriter{header: make(http.Header)}
}

func (c *captureWriter) Header() http.Header { return c.header }

func (c *captureWriter) WriteHeader(status int) {
	if c.status == 0 {
		c.status = status
	}
}

func (c *captureWriter) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	return c.body.Write(b)
}

func (h *Handler) replayIdempotent(w http.ResponseWriter, record domain.IdempotencyRecord) {
	status := http.StatusOK
	if record.ResponseStatus != nil {
		status = *record.ResponseStatus
	}
	w.Header().Set("Idempotent-Replayed", "true")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(record.ResponseBody)
}

// retryAfterHeader extracts a rate-limit retry-after value when applicable.
func retryAfterHeader(err error) (string, bool) {
	var rl *rateLimitError
	if errors.As(err, &rl) {
		return strconv.Itoa(rl.retryAfter), true
	}
	return "", false
}

var _ = context.Background

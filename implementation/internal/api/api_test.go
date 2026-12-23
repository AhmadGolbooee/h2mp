package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/api"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/store"
	"h2mp.local/h2mp/internal/store/sqlite"
	"h2mp.local/h2mp/internal/testutil"
)

type apiEnv struct {
	t             *testing.T
	svc           *app.Service
	st            *sqlite.Store
	h             *api.Handler
	ts            *httptest.Server
	clock         *testutil.FixedClock
	boot          app.BootstrapResult
	appCfg        app.Config
	master        crypto.MasterKey
	ownerPassword string
}

func fastParams() crypto.PasswordParams {
	return crypto.PasswordParams{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}
}

func newAPIEnv(t *testing.T, tune func(*api.Config, *app.Config)) *apiEnv {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	clock := testutil.NewFixedClock(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "api.db"), store.Options{Clock: clock})
	testutil.RequireNoError(t, err, "open sqlite")
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.Migrate(ctx, 0); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	master, err := crypto.GenerateMasterKey()
	testutil.RequireNoError(t, err, "master")
	appCfg := app.DefaultConfig()
	appCfg.PasswordParams = fastParams()
	appCfg.SessionIdleTimeout = 5 * time.Minute
	appCfg.SessionAbsoluteTimeout = time.Hour
	appCfg.BootstrapTTL = 15 * time.Minute
	appCfg.TOTPChallengeTTL = 2 * time.Minute
	appCfg.TOTPChallengeAttempts = 3
	appCfg.MaxFailedLogins = 3
	appCfg.LockoutDuration = 10 * time.Minute
	appCfg.RecoveryCodeCount = 4
	appCfg.CursorTTL = time.Hour
	appCfg.BackupDir = filepath.Join(t.TempDir(), "backups")
	appCfg.RestoreDir = filepath.Join(t.TempDir(), "restore-workspace")
	apiCfg := api.Config{Clock: clock, LoginRateLimit: 100, TOTPRateLimit: 100}
	if tune != nil {
		tune(&apiCfg, &appCfg)
	}
	if apiCfg.Clock == nil {
		apiCfg.Clock = clock
	}
	svc, err := app.New(app.Options{Store: st, Clock: clock, MasterKey: master, Config: appCfg, Version: "api-test"})
	testutil.RequireNoError(t, err, "new service")
	h, err := api.New(svc, apiCfg)
	testutil.RequireNoError(t, err, "new handler")
	ts := httptest.NewTLSServer(h)
	t.Cleanup(ts.Close)
	return &apiEnv{t: t, svc: svc, st: st, h: h, ts: ts, clock: clock, appCfg: appCfg, master: master}
}

func (e *apiEnv) newClient() *http.Client {
	jar, err := cookiejar.New(nil)
	testutil.RequireNoError(e.t, err, "cookie jar")
	base := e.ts.Client()
	c := *base
	c.Jar = jar
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

func (e *apiEnv) csrfCookie(c *http.Client) string {
	u, _ := url.Parse(e.ts.URL)
	for _, cookie := range c.Jar.Cookies(u) {
		if cookie.Name == "h2mp_csrf" {
			return cookie.Value
		}
	}
	return ""
}

func (e *apiEnv) request(c *http.Client, method, path string, body any, opts ...func(*http.Request)) (*http.Response, []byte) {
	e.t.Helper()
	var reader io.Reader
	contentType := ""
	switch typed := body.(type) {
	case nil:
	case []byte:
		reader = bytes.NewReader(typed)
		contentType = "application/json"
	case string:
		reader = strings.NewReader(typed)
		contentType = "application/json"
	default:
		raw, err := json.Marshal(typed)
		testutil.RequireNoError(e.t, err, "marshal request body")
		reader = bytes.NewReader(raw)
		contentType = "application/json"
	}
	req, err := http.NewRequest(method, e.ts.URL+path, reader)
	testutil.RequireNoError(e.t, err, "new request")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for _, opt := range opts {
		opt(req)
	}
	resp, err := c.Do(req)
	testutil.RequireNoError(e.t, err, "http request "+method+" "+path)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	testutil.RequireNoError(e.t, err, "read response")
	return resp, raw
}

func withCSRF(e *apiEnv, c *http.Client) func(*http.Request) {
	return func(req *http.Request) {
		req.Header.Set("Origin", e.ts.URL)
		if token := e.csrfCookie(c); token != "" {
			req.Header.Set("X-CSRF-Token", token)
		}
	}
}

func withHeader(key, value string) func(*http.Request) {
	return func(req *http.Request) { req.Header.Set(key, value) }
}

func decodeBody[T any](t *testing.T, body []byte) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode response %s: %v", string(body), err)
	}
	return out
}

func expectProblem(t *testing.T, resp *http.Response, body []byte, status int, code string) api.Problem {
	t.Helper()
	if resp.StatusCode != status {
		t.Fatalf("status=%d want %d body=%s", resp.StatusCode, status, string(body))
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "application/problem+json") {
		t.Fatalf("content-type=%q want application/problem+json", ct)
	}
	var problem api.Problem
	if err := json.Unmarshal(body, &problem); err != nil {
		t.Fatalf("decode problem: %v body=%s", err, string(body))
	}
	if problem.Code != code {
		t.Fatalf("problem code=%q want %q body=%s", problem.Code, code, string(body))
	}
	if problem.Status != status || problem.Type == "" || problem.Title == "" || problem.RequestID == "" {
		t.Fatalf("incomplete problem: %+v", problem)
	}
	return problem
}

func (e *apiEnv) bootstrapOwner() {
	e.t.Helper()
	res, err := e.svc.Bootstrap(context.Background(), app.BootstrapInput{})
	testutil.RequireNoError(e.t, err, "bootstrap")
	e.boot = res
}

func (e *apiEnv) loggedInOwner() (*http.Client, string) {
	e.t.Helper()
	if e.boot.OneTimePassword == "" {
		e.bootstrapOwner()
	}
	password := "owner-http-passphrase"
	c := e.newClient()
	resp, body := e.request(c, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "owner", "password": e.boot.OneTimePassword})
	if resp.StatusCode != http.StatusOK {
		e.t.Fatalf("owner login status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = e.request(c, http.MethodPost, "/api/v1/auth/password/change",
		map[string]string{"current_password": e.boot.OneTimePassword, "new_password": password}, withCSRF(e, c))
	if resp.StatusCode != http.StatusOK {
		e.t.Fatalf("owner password change status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = e.request(c, http.MethodPost, "/api/v1/auth/step-up",
		map[string]string{"current_password": password}, withCSRF(e, c))
	if resp.StatusCode != http.StatusOK {
		e.t.Fatalf("owner step-up status=%d body=%s", resp.StatusCode, body)
	}
	e.ownerPassword = password
	return c, password
}

func TestLoginSetsSecureCookiesSecurityHeadersAndCookieFlags(t *testing.T) {
	e := newAPIEnv(t, nil)
	e.bootstrapOwner()
	c := e.newClient()
	resp, body := e.request(c, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "owner", "password": e.boot.OneTimePassword})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status=%d body=%s", resp.StatusCode, body)
	}
	if resp.Header.Get("X-Request-Id") == "" || !strings.HasPrefix(resp.Header.Get("X-Request-Id"), "req_") {
		t.Fatalf("missing request id header: %v", resp.Header)
	}
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "no-referrer",
		"Cache-Control":          "no-store",
	} {
		if got := resp.Header.Get(header); got != want {
			t.Fatalf("header %s=%q want %q", header, got, want)
		}
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("unexpected CSP: %q", csp)
	}
	cookies := resp.Cookies()
	var sessionCookie, csrfCookie *http.Cookie
	for _, cookie := range cookies {
		switch cookie.Name {
		case "h2mp_session":
			sessionCookie = cookie
		case "h2mp_csrf":
			csrfCookie = cookie
		}
	}
	if sessionCookie == nil || csrfCookie == nil {
		t.Fatalf("expected session+csrf cookies, got %v", cookies)
	}
	for _, cookie := range []*http.Cookie{sessionCookie, csrfCookie} {
		if !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.Domain != "" {
			t.Fatalf("cookie flags insecure for %s: %+v", cookie.Name, cookie)
		}
	}
	if !sessionCookie.HttpOnly {
		t.Fatal("session cookie must be HttpOnly")
	}
	if csrfCookie.HttpOnly {
		t.Fatal("CSRF cookie must be readable by the SPA")
	}
	if sessionCookie.Value == "" || csrfCookie.Value == "" || sessionCookie.Value == csrfCookie.Value {
		t.Fatal("tokens missing or not distinct")
	}
	resp, body = e.request(c, http.MethodGet, "/api/v1/auth/me", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("me status=%d body=%s", resp.StatusCode, body)
	}
	text := string(body)
	for _, forbidden := range []string{"password_hash", "$argon2id$", "totp_secret", "token_hash", "csrf_secret_hash", "recovery"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("me response leaked %q: %s", forbidden, text)
		}
	}
	me := decodeBody[map[string]any](t, body)
	if me["must_change_password"] != true {
		t.Fatalf("fresh bootstrap must flag must_change_password: %v", me["must_change_password"])
	}
	// Must-change-password blocks other endpoints, including session-authenticated GETs.
	resp, body = e.request(c, http.MethodGet, "/api/v1/roles", nil)
	expectProblem(t, resp, body, http.StatusForbidden, "password_change_required")
	// Profile self service and password change are allowed.
	resp, body = e.request(c, http.MethodPatch, "/api/v1/auth/me", map[string]string{"display_name": "Owner Prime"}, withCSRF(e, c))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch me status=%d body=%s", resp.StatusCode, body)
	}
}

func TestCSRFOriginValidationAndProblemFormats(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	// Missing Origin/Referer on session mutation is rejected.
	resp, body := e.request(owner, http.MethodPost, "/api/v1/roles", map[string]any{"name": "r1", "permissions": []string{"server:read"}})
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	// Wrong Origin rejected.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", map[string]any{"name": "r1", "permissions": []string{"server:read"}},
		withHeader("Origin", "https://evil.example"), func(req *http.Request) { req.Header.Set("X-CSRF-Token", e.csrfCookie(owner)) })
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	// Origin present but missing CSRF header/cookie.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", map[string]any{"name": "r1", "permissions": []string{"server:read"}},
		withHeader("Origin", e.ts.URL))
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	// Wrong CSRF header rejected.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", map[string]any{"name": "r1", "permissions": []string{"server:read"}},
		withHeader("Origin", e.ts.URL), withHeader("X-CSRF-Token", "wrong-token"))
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	// CSRF cookie tampered while header matches -> hash check fails.
	original := e.csrfCookie(owner)
	u, _ := url.Parse(e.ts.URL)
	for _, cookie := range owner.Jar.Cookies(u) {
		if cookie.Name == "h2mp_csrf" {
			cookie.Value = "forged-csrf-value"
			owner.Jar.SetCookies(u, []*http.Cookie{cookie})
		}
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", map[string]any{"name": "r1", "permissions": []string{"server:read"}},
		withHeader("Origin", e.ts.URL), withHeader("X-CSRF-Token", "forged-csrf-value"))
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	// Restore the real cookie; valid request succeeds.
	for _, cookie := range owner.Jar.Cookies(u) {
		if cookie.Name == "h2mp_csrf" {
			cookie.Value = original
			owner.Jar.SetCookies(u, []*http.Cookie{cookie})
		}
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", map[string]any{"name": "r1", "permissions": []string{"server:read"}}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("valid role create status=%d body=%s", resp.StatusCode, body)
	}
	// Unknown field, malformed JSON, trailing JSON, wrong content type -> problem+json.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", map[string]any{"name": "r2", "permissions": []string{"server:read"}, "extra": true}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", `{"name":`, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", `{"name":"a","permissions":["server:read"]}{"x":1}`, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	req, _ := http.NewRequest(http.MethodPost, e.ts.URL+"/api/v1/roles", strings.NewReader(`{"name":"ct","permissions":["server:read"]}`))
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("Origin", e.ts.URL)
	req.Header.Set("X-CSRF-Token", e.csrfCookie(owner))
	rawResp, err := owner.Do(req)
	testutil.RequireNoError(t, err, "wrong content type request")
	rawBody, _ := io.ReadAll(rawResp.Body)
	rawResp.Body.Close()
	expectProblem(t, rawResp, rawBody, http.StatusUnsupportedMediaType, "unsupported_media_type")
	// Oversized body (default 1 MiB limit).
	huge := `{"name":"` + strings.Repeat("a", api.DefaultMaxBodyBytes) + `","permissions":["server:read"]}`
	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", huge, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusRequestEntityTooLarge, "payload_too_large")
	// 404/405 problem+json with Allow header.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/does-not-exist", nil)
	problem := expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	if problem.Instance != "/api/v1/does-not-exist" {
		t.Fatalf("problem instance=%q", problem.Instance)
	}
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/auth/me", nil)
	expectProblem(t, resp, body, http.StatusMethodNotAllowed, "method_not_allowed")
	if allow := resp.Header.Get("Allow"); !strings.Contains(allow, "GET") || !strings.Contains(allow, "PATCH") {
		t.Fatalf("Allow header missing methods: %q", allow)
	}
	// Unauthenticated request has 401 problem+json.
	anon := e.newClient()
	resp, body = e.request(anon, http.MethodGet, "/api/v1/auth/me", nil)
	expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")
	// API key auth via Authorization wrong scheme rejected.
	resp, body = e.request(anon, http.MethodGet, "/api/v1/auth/me", nil, withHeader("Authorization", "Basic abc"))
	expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")
	// Logout clears cookies and revokes session.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/auth/logout", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout status=%d body=%s", resp.StatusCode, body)
	}
	cleared := false
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "h2mp_session" && cookie.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatalf("logout did not clear session cookie: %v", resp.Cookies())
	}
	// After logout, me is unauthenticated (jar processed deletion).
	resp, body = e.request(owner, http.MethodGet, "/api/v1/auth/me", nil)
	expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")
}

func TestLoginRateLimitAndGenericErrorsViaHTTP(t *testing.T) {
	e := newAPIEnv(t, func(ac *api.Config, appCfg *app.Config) {
		ac.LoginRateLimit = 3
		ac.LoginRateWindow = time.Minute
		appCfg.MaxFailedLogins = 100
	})
	e.bootstrapOwner()
	c := e.newClient()
	for i := 0; i < 3; i++ {
		resp, body := e.request(c, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "owner", "password": "wrong-password"})
		problem := expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")
		if problem.Detail != "invalid credentials" {
			t.Fatalf("login error detail not generic: %q", problem.Detail)
		}
	}
	resp, body := e.request(c, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "owner", "password": e.boot.OneTimePassword})
	expectProblem(t, resp, body, http.StatusTooManyRequests, "rate_limited")
	if ra := resp.Header.Get("Retry-After"); ra == "" || ra == "0" {
		t.Fatalf("missing/invalid Retry-After: %q", ra)
	}
	// Different client IP not limited when no trusted proxies (loopback peer same in httptest, so advance window).
	e.clock.Advance(time.Minute + time.Second)
	resp, body = e.request(c, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "owner", "password": e.boot.OneTimePassword})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login after window status=%d body=%s", resp.StatusCode, body)
	}
}

func TestLoginCSRFOriginForPublicLogin(t *testing.T) {
	e := newAPIEnv(t, nil)
	e.bootstrapOwner()
	c := e.newClient()
	// Cross-site Origin on login is rejected even though login is public.
	resp, body := e.request(c, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "owner", "password": e.boot.OneTimePassword},
		withHeader("Origin", "https://evil.example"))
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	// Same-origin login succeeds.
	resp, body = e.request(c, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "owner", "password": e.boot.OneTimePassword},
		withHeader("Origin", e.ts.URL))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status=%d body=%s", resp.StatusCode, body)
	}
}

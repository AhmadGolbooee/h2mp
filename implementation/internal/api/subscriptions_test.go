package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/api"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/logging"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/testutil"
)

type m8Fixture struct {
	instanceID string
	profileID  string
	userID     string
	username   string
	secret     string
	profileVer uint64
}

func setupM8Fixture(t *testing.T, e *apiEnv, owner *http.Client, username string, formats []string) m8Fixture {
	t.Helper()
	ctx := context.Background()
	if _, err := e.svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "0.8.0-m8", "linux", "amd64", ops.Capabilities()); err != nil {
		t.Fatalf("ensure local agent: %v", err)
	}
	cfg := map[string]any{
		"listen":             ":24443",
		"tls":                map[string]any{"sni_guard": "strict", "sans": []string{"vpn.example.com"}},
		"auth":               map[string]any{"type": "password", "password": "core-password-canary"},
		"traffic_stats_port": 29001,
	}
	resp, body := e.request(owner, http.MethodPost, "/api/v1/instances", map[string]any{"name": "m8-node", "config": cfg}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create instance: %d %s", resp.StatusCode, body)
	}
	var instResp struct {
		Instance struct {
			ID string `json:"id"`
		} `json:"instance"`
	}
	if err := json.Unmarshal(body, &instResp); err != nil || instResp.Instance.ID == "" {
		t.Fatalf("instance response: %s", body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/access-profiles", map[string]any{
		"name": "M8 Profile", "description": "M8", "client_template": map[string]any{"name": "edge", "server": "vpn.example.com", "alpn": []string{"h3"}},
		"subscription_formats": formats, "instance_ids": []string{instResp.Instance.ID}, "is_default": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create profile: %d %s", resp.StatusCode, body)
	}
	var profResp struct {
		ID          string   `json:"id"`
		InstanceIDs []string `json:"instance_ids"`
		Version     uint64   `json:"version"`
	}
	if err := json.Unmarshal(body, &profResp); err != nil || profResp.ID == "" {
		t.Fatalf("profile response: %s", body)
	}
	if len(profResp.InstanceIDs) != 1 || profResp.InstanceIDs[0] != instResp.Instance.ID {
		t.Fatalf("profile instance_ids=%v body=%s", profResp.InstanceIDs, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users", map[string]any{
		"username": username, "display_name": username, "access_profile_id": profResp.ID,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create user: %d %s", resp.StatusCode, body)
	}
	var userResp struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal(body, &userResp); err != nil || userResp.User.ID == "" || userResp.Secret == "" {
		t.Fatalf("user response: %s", body)
	}
	return m8Fixture{instanceID: instResp.Instance.ID, profileID: profResp.ID, userID: userResp.User.ID, username: username, secret: userResp.Secret, profileVer: profResp.Version}
}

type subscriptionEnvelope struct {
	Subscription struct {
		ID              string     `json:"id"`
		UserID          string     `json:"user_id"`
		AccessProfileID string     `json:"access_profile_id"`
		Label           string     `json:"label"`
		TokenPrefix     string     `json:"token_prefix"`
		Status          string     `json:"status"`
		Formats         []string   `json:"formats"`
		ExpiresAt       *time.Time `json:"expires_at"`
		FetchCount      int64      `json:"fetch_count"`
		Version         uint64     `json:"version"`
	} `json:"subscription"`
	Token       string `json:"token"`
	URLPath     string `json:"url_path"`
	SecretShown bool   `json:"secret_shown"`
}

func TestM8SubscriptionLifecyclePublicDeliveryAndEligibility(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, owner, "alice", []string{"uri", "clash", "singbox", "json"})
	ctx := context.Background()
	scope, err := domain.NewTenantScope(e.boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}

	// Create subscription: token shown once; formats default to profile formats.
	resp, body := e.request(owner, http.MethodPost, "/api/v1/subscriptions", map[string]any{"user_id": fx.userID}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create subscription: %d %s", resp.StatusCode, body)
	}
	created := decodeBody[subscriptionEnvelope](t, body)
	if !strings.HasPrefix(created.Token, "h2mp_sub_") || !strings.HasPrefix(created.URLPath, "/sub/v1/") || !created.SecretShown {
		t.Fatalf("create subscription response: %s", body)
	}
	if created.Subscription.TokenPrefix == "" || len(created.Subscription.Formats) != 4 || created.Subscription.Version != 1 {
		t.Fatalf("subscription metadata: %s", body)
	}
	if strings.Contains(string(body), "token_hash") || strings.Contains(string(body), fx.secret) {
		t.Fatalf("subscription response leaked internals/credential: %s", body)
	}
	token := created.Token
	subID := created.Subscription.ID

	// Multiple independent active subscriptions per user are supported.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/subscriptions", map[string]any{"user_id": fx.userID, "label": "second"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create second active subscription: %d %s", resp.StatusCode, body)
	}
	createdSecond := decodeBody[subscriptionEnvelope](t, body)
	if createdSecond.Subscription.ID == subID || createdSecond.Token == token || createdSecond.Subscription.Label != "second" {
		t.Fatalf("second subscription not independent: %s", body)
	}

	// GET/list return persistent recoverable subscription links but never the hash.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/subscriptions/"+subID, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"url_path":"/sub/v1/`+token+`"`) ||
		!strings.Contains(string(body), `"uri":"/sub/v1/`+token+`/uri"`) || strings.Contains(string(body), "token_hash") {
		t.Fatalf("get subscription persistent links: %d %s", resp.StatusCode, body)
	}
	var storedTokenCiphertext []byte
	if err := e.st.DB().QueryRowContext(ctx, `SELECT token_ciphertext FROM subscriptions WHERE id=?`, subID).Scan(&storedTokenCiphertext); err != nil {
		t.Fatalf("read token ciphertext: %v", err)
	}
	if len(storedTokenCiphertext) == 0 || strings.Contains(string(storedTokenCiphertext), token) {
		t.Fatalf("subscription token not encrypted at rest (len=%d)", len(storedTokenCiphertext))
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/subscriptions?user_id="+fx.userID+"&limit=10", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"id":"`+subID+`"`) ||
		!strings.Contains(string(body), `"url_path":"/sub/v1/`+token+`"`) || strings.Contains(string(body), "token_hash") {
		t.Fatalf("list subscriptions persistent links: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/subscriptions?unknown=1", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "invalid_query")
	resp, body = e.request(owner, http.MethodGet, "/api/v1/subscriptions?cursor=tampered.cursor", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "invalid_cursor")
	resp, body = e.request(owner, http.MethodGet, "/api/v1/subscriptions?sort=password", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")

	// Authenticated render: all four formats and no insecure flags.
	for _, format := range []string{"uri", "clash", "singbox", "json"} {
		resp, body = e.request(owner, http.MethodGet, "/api/v1/subscriptions/"+subID+"/render?format="+format, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("render %s: %d %s", format, resp.StatusCode, body)
		}
		if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Referrer-Policy") != "no-referrer" || resp.Header.Get("ETag") == "" {
			t.Fatalf("render %s headers: %v", format, resp.Header)
		}
		lower := strings.ToLower(string(body))
		for _, bad := range []string{"insecure: 1", `"insecure":true`, `"insecure": true`, "skip-cert-verify: true"} {
			if strings.Contains(lower, bad) {
				t.Fatalf("render %s emitted %q: %s", format, bad, body)
			}
		}
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/subscriptions/"+subID+"/render?format=bogus", nil)
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")

	// Public delivery: no auth required, safe headers, ETag/304, format content types.
	anon := e.newClient()
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token, nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("public default: %d %s", resp.StatusCode, body)
	}
	if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Referrer-Policy") != "no-referrer" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("public headers: %v", resp.Header)
	}
	etag := resp.Header.Get("ETag")
	if etag == "" || !strings.HasPrefix(etag, `"`) {
		t.Fatalf("etag=%q", etag)
	}
	if !strings.Contains(string(body), "hysteria2://alice:") || !strings.Contains(string(body), "sni=vpn.example.com") {
		t.Fatalf("public uri body: %s", body)
	}
	if strings.Contains(strings.ToLower(string(body)), "insecure") {
		t.Fatalf("public uri contains insecure: %s", body)
	}
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token, nil, withHeader("If-None-Match", etag))
	if resp.StatusCode != http.StatusNotModified || len(body) != 0 {
		t.Fatalf("If-None-Match status=%d body=%s", resp.StatusCode, body)
	}
	for format, wantType := range map[string]string{"uri": "text/plain", "clash": "text/yaml", "singbox": "application/json", "json": "application/json"} {
		resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token+"/"+format, nil)
		if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), wantType) {
			t.Fatalf("public %s: status=%d type=%q body=%s", format, resp.StatusCode, resp.Header.Get("Content-Type"), body)
		}
	}
	// QR endpoints (public PNG + SVG) are local and no-store.
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token+"/qr", nil)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" || !bytes.HasPrefix(body, []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("public QR png: %d type=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token+"/qr?format=svg&size=128", nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/svg+xml") || !strings.Contains(string(body), "<svg") {
		t.Fatalf("public QR svg: %d type=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	// Unknown/invalid token -> generic 404 with redacted problem instance.
	badToken := "h2mp_sub_00000000_" + strings.Repeat("A", 43)
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+badToken, nil)
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	if strings.Contains(string(body), badToken) || !strings.Contains(string(body), "/sub/v1/[redacted]") {
		t.Fatalf("problem leaked token: %s", body)
	}
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token+"/bogus", nil)
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	if strings.Contains(string(body), token) {
		t.Fatalf("problem leaked token: %s", body)
	}

	// PATCH requires If-Match; restrict formats so clash becomes unavailable.
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/subscriptions/"+subID, map[string]any{"formats": []string{"uri"}}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusPreconditionFailed, "precondition_failed")
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/subscriptions/"+subID, map[string]any{"formats": []string{"uri"}}, withCSRF(e, owner), withHeader("If-Match", `"1"`))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"version":2`) {
		t.Fatalf("patch subscription: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token+"/clash", nil)
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("default format after patch: %d %s", resp.StatusCode, body)
	}

	// Quota: zero blocking quota fails closed; notify_only is allowed.
	resp, body = e.request(owner, http.MethodPut, "/api/v1/users/"+fx.userID+"/quota", map[string]any{
		"quotas": []map[string]any{{"period": "daily", "limit_bytes": 0, "reset_anchor": "2026-01-01T00:00:00Z", "action": "disable"}},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("put blocking quota: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token, nil)
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	resp, body = e.request(owner, http.MethodPut, "/api/v1/users/"+fx.userID+"/quota", map[string]any{
		"quotas": []map[string]any{{"period": "daily", "limit_bytes": 0, "reset_anchor": "2026-01-01T00:00:00Z", "action": "notify_only"}},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("put notify_only quota: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("notify_only quota must not block: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPut, "/api/v1/users/"+fx.userID+"/quota", map[string]any{"quotas": []map[string]any{}}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("clear quota: %d %s", resp.StatusCode, body)
	}

	// Open accounting gap affecting the user/instance fails closed; resolving restores.
	agent, err := e.st.LocalAgents().GetLocalAgent(ctx, scope)
	if err != nil {
		t.Fatalf("get local agent: %v", err)
	}
	instID := domain.ID(fx.instanceID)
	userID := domain.ID(fx.userID)
	gapID, err := domain.NewID()
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.st.Accounting().RecordGap(ctx, scope, domain.AccountingGap{
		ID: gapID, TenantID: e.boot.TenantID, AgentID: agent.AgentID, InstanceID: &instID, UserID: &userID,
		Kind: "wal_overflow", Detail: "m8 gap", Status: domain.GapOpen, GapKey: "m8-gap-1", CreatedAt: e.clock.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("record gap: %v", err)
	}
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token, nil)
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/accounting/gaps/"+string(gapID)+"/resolve", map[string]any{
		"resolution": "m8 evidence", "evidence_sha256": strings.Repeat("ab", 32),
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resolve gap: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resolved gap should restore delivery: %d %s", resp.StatusCode, body)
	}

	// Disabled user fails closed.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users/"+fx.userID+"/disable", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disable user: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token, nil)
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users/"+fx.userID+"/enable", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enable user: %d %s", resp.StatusCode, body)
	}

	// Rotate: old token immediately invalid, new token works, expiry preserved.
	future := e.clock.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/subscriptions/"+subID, map[string]any{"expires_at": future}, withCSRF(e, owner), withHeader("If-Match", `"2"`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch expiry: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/subscriptions/"+subID+"/rotate", map[string]any{}, withCSRF(e, owner), withHeader("If-Match", `"3"`))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("rotate: %d %s", resp.StatusCode, body)
	}
	rotated := decodeBody[subscriptionEnvelope](t, body)
	if rotated.Token == token || rotated.Token == "" || !rotated.SecretShown || rotated.Subscription.ExpiresAt == nil {
		t.Fatalf("rotated response: %s", body)
	}
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+token, nil)
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+rotated.Token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rotated token delivery: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/subscriptions/"+subID, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"url_path":"/sub/v1/`+rotated.Token+`"`) ||
		strings.Contains(string(body), token+`"`) {
		t.Fatalf("rotated persistent links: %d %s", resp.StatusCode, body)
	}
	var rotatedCiphertext []byte
	if err := e.st.DB().QueryRowContext(ctx, `SELECT token_ciphertext FROM subscriptions WHERE id=?`, subID).Scan(&rotatedCiphertext); err != nil {
		t.Fatalf("read rotated token ciphertext: %v", err)
	}
	if len(rotatedCiphertext) == 0 || string(rotatedCiphertext) == string(storedTokenCiphertext) || strings.Contains(string(rotatedCiphertext), rotated.Token) {
		t.Fatalf("rotated token ciphertext invalid (len=%d)", len(rotatedCiphertext))
	}

	// Expiry fails closed once the clock passes expires_at.
	e.clock.Advance(25 * time.Hour)
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+rotated.Token, nil)
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	e.clock.Advance(-25 * time.Hour)

	// Revoke: idempotent, old token invalid; a new subscription can then be created.
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/subscriptions/"+subID, nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/subscriptions/"+subID, nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke idempotent: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+rotated.Token, nil)
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/subscriptions", map[string]any{"user_id": fx.userID, "formats": []string{"uri"}}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create after revoke: %d %s", resp.StatusCode, body)
	}

	// Audit log contains subscription events but never raw tokens.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/audit-events?limit=100", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("audit list: %d %s", resp.StatusCode, body)
	}
	auditText := string(body)
	if strings.Contains(auditText, token) || strings.Contains(auditText, rotated.Token) || strings.Contains(auditText, created.Token) {
		t.Fatalf("audit events leaked raw subscription token")
	}
	if !strings.Contains(auditText, "subscription.created") || !strings.Contains(auditText, "subscription.rotated") {
		t.Fatalf("audit events missing subscription lifecycle: %s", auditText)
	}
}

func TestM8SubscriptionRBACCrossTenantAndPublicRateLimit(t *testing.T) {
	e := newAPIEnv(t, func(ac *api.Config, _ *app.Config) {
		ac.PublicSubscriptionRateLimit = 2
		ac.PublicSubscriptionRateWindow = time.Minute
	})
	owner, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, owner, "bob", []string{"uri"})

	// Viewer-equivalent read-only API key: can read subscriptions but cannot create.
	resp, body := e.request(owner, http.MethodPost, "/api/v1/api-keys", map[string]any{
		"name": "sub-reader", "scopes": []string{"subscription:read", "server:read", "instance:read", "user:read"},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create read key: %d %s", resp.StatusCode, body)
	}
	key := decodeBody[struct {
		Key string `json:"key"`
	}](t, body).Key
	bearer := e.newClient()
	resp, body = e.request(bearer, http.MethodGet, "/api/v1/subscriptions", nil, withHeader("Authorization", "Bearer "+key))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("read key list: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(bearer, http.MethodPost, "/api/v1/subscriptions", map[string]any{"user_id": fx.userID}, withHeader("Authorization", "Bearer "+key))
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	resp, body = e.request(bearer, http.MethodGet, "/api/v1/system/health", nil, withHeader("Authorization", "Bearer "+key))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"ok"`) {
		t.Fatalf("system health via key: %d %s", resp.StatusCode, body)
	}

	// Create via owner; CSRF enforcement still applies to cookie session.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/subscriptions", map[string]any{"user_id": fx.userID})
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/subscriptions", map[string]any{"user_id": fx.userID}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create subscription: %d %s", resp.StatusCode, body)
	}
	created := decodeBody[subscriptionEnvelope](t, body)

	// Public rate limit: limit=2 per token+IP per window.
	anon := e.newClient()
	for i := 0; i < 2; i++ {
		resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+created.Token, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("public call %d: %d %s", i, resp.StatusCode, body)
		}
	}
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+created.Token, nil)
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("rate limit status=%d body=%s", resp.StatusCode, body)
	}

	// Cross-tenant: create a second tenant admin via direct store/service? Use another env's ID against this tenant.
	// A random valid ID must resolve as 404 (no existence oracle).
	otherSubID, _ := domain.NewID()
	resp, body = e.request(owner, http.MethodGet, "/api/v1/subscriptions/"+string(otherSubID), nil)
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/subscriptions/"+string(otherSubID), nil, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
}

func TestM8SubscriptionTokenRedactedFromLogs(t *testing.T) {
	var logBuf bytes.Buffer
	e := newAPIEnv(t, func(ac *api.Config, _ *app.Config) {
		logger, err := logging.New(&logBuf, logging.Options{Service: "h2mp-server", Version: "test"})
		testutil.RequireNoError(t, err, "logger")
		ac.Logger = logger
	})
	owner, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, owner, "carol", []string{"uri"})
	resp, body := e.request(owner, http.MethodPost, "/api/v1/subscriptions", map[string]any{"user_id": fx.userID}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create subscription: %d %s", resp.StatusCode, body)
	}
	created := decodeBody[subscriptionEnvelope](t, body)
	anon := e.newClient()
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+created.Token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("public delivery: %d %s", resp.StatusCode, body)
	}
	bad := "h2mp_sub_ffffffff_" + strings.Repeat("B", 43)
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+bad, nil)
	expectProblem(t, resp, body, http.StatusNotFound, "not_found")
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+created.Token+"/qr", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("public qr: %d", resp.StatusCode)
	}
	logText := logBuf.String()
	if !strings.Contains(logText, "/sub/v1/[redacted]") {
		t.Fatalf("expected redacted subscription path in logs, got %s", logText)
	}
	for _, secret := range []string{created.Token, bad, fx.secret} {
		if secret == "" {
			t.Fatal("empty secret canary")
		}
		if strings.Contains(logText, secret) {
			t.Fatalf("secret leaked into logs: %s", secret)
		}
	}
	if strings.Contains(string(body), created.Token) {
		t.Fatalf("QR response leaked token")
	}
}

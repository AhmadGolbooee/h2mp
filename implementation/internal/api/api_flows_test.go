package api_test

import (
	"encoding/base32"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/api"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/testutil"
)

func totpFromBase32(t *testing.T, encoded string) []byte {
	t.Helper()
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(encoded)
	testutil.RequireNoError(t, err, "decode totp secret")
	return raw
}

func totpForTime(t *testing.T, encoded string, now time.Time) string {
	t.Helper()
	secret := totpFromBase32(t, encoded)
	return crypto.TOTPCodeForCounter(secret, uint64(now.UTC().Unix()/30))
}

func TestAPITOTPEnrollmentLoginSessionsAndAuditAPI(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, ownerPassword := e.loggedInOwner()
	resp, body := e.request(owner, http.MethodPost, "/api/v1/auth/totp/setup", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("totp setup status=%d body=%s", resp.StatusCode, body)
	}
	setup := decodeBody[map[string]string](t, body)
	secret := setup["secret_base32"]
	if secret == "" || !strings.HasPrefix(setup["provisioning_uri"], "otpauth://totp/") {
		t.Fatalf("unexpected setup body: %v", setup)
	}
	code := totpForTime(t, secret, e.clock.Now())
	resp, body = e.request(owner, http.MethodPost, "/api/v1/auth/totp/enable", map[string]string{"code": "000000"}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/auth/totp/enable", map[string]string{"code": code}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("totp enable status=%d body=%s", resp.StatusCode, body)
	}
	enableBody := decodeBody[struct {
		TOTPEnabled   bool     `json:"totp_enabled"`
		RecoveryCodes []string `json:"recovery_codes"`
	}](t, body)
	if !enableBody.TOTPEnabled || len(enableBody.RecoveryCodes) != e.appCfg.RecoveryCodeCount {
		t.Fatalf("unexpected enable response: %+v", enableBody)
	}

	// New client: password login returns 202 challenge and no session cookie.
	second := e.newClient()
	resp, body = e.request(second, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "owner", "password": ownerPassword})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("totp login stage status=%d body=%s", resp.StatusCode, body)
	}
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "h2mp_session" || cookie.Name == "h2mp_csrf" {
			t.Fatalf("challenge response set auth cookie: %+v", cookie)
		}
	}
	challenge := decodeBody[struct {
		TOTPRequired bool   `json:"totp_required"`
		ChallengeID  string `json:"challenge_id"`
		ExpiresAt    string `json:"expires_at"`
	}](t, body)
	if !challenge.TOTPRequired || challenge.ChallengeID == "" {
		t.Fatalf("unexpected challenge: %+v", challenge)
	}
	resp, body = e.request(second, http.MethodGet, "/api/v1/auth/me", nil)
	expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")
	e.clock.Advance(30 * time.Second)
	code = totpForTime(t, secret, e.clock.Now())
	// Wrong code rejected with generic problem.
	resp, body = e.request(second, http.MethodPost, "/api/v1/auth/totp/verify", map[string]string{"challenge_id": challenge.ChallengeID, "code": "000000"})
	expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")
	resp, body = e.request(second, http.MethodPost, "/api/v1/auth/totp/verify", map[string]string{"challenge_id": challenge.ChallengeID, "code": code})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("totp verify status=%d body=%s", resp.StatusCode, body)
	}
	hasSession := false
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "h2mp_session" && cookie.Secure && cookie.HttpOnly {
			hasSession = true
		}
	}
	if !hasSession {
		t.Fatalf("totp verify did not set secure session cookie: %v", resp.Cookies())
	}
	resp, body = e.request(second, http.MethodGet, "/api/v1/auth/me", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"totp_enabled":true`) {
		t.Fatalf("me after totp status=%d body=%s", resp.StatusCode, body)
	}
	// List sessions and revoke the other session.
	resp, body = e.request(second, http.MethodGet, "/api/v1/auth/sessions", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list sessions status=%d body=%s", resp.StatusCode, body)
	}
	sessions := decodeBody[struct {
		Items []struct {
			ID      string `json:"id"`
			Current bool   `json:"current"`
		} `json:"items"`
	}](t, body)
	if len(sessions.Items) < 2 {
		t.Fatalf("expected >=2 sessions, got %+v", sessions)
	}
	var otherID, currentID string
	for _, s := range sessions.Items {
		if s.Current {
			currentID = s.ID
		} else {
			otherID = s.ID
		}
	}
	if otherID == "" || currentID == "" {
		t.Fatalf("session list missing current/other: %+v", sessions)
	}
	resp, body = e.request(second, http.MethodDelete, "/api/v1/auth/sessions/"+otherID, nil, withCSRF(e, second))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke other session status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/auth/me", nil)
	expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")
	// Own current session remains valid.
	resp, body = e.request(second, http.MethodGet, "/api/v1/auth/me", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("current session revoked accidentally: %d %s", resp.StatusCode, body)
	}

	// Audit query API with pagination and cursor tamper rejection.
	resp, body = e.request(second, http.MethodGet, "/api/v1/audit-events?limit=2", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("audit query status=%d body=%s", resp.StatusCode, body)
	}
	auditPage := decodeBody[struct {
		Items      []map[string]any `json:"items"`
		NextCursor string           `json:"next_cursor"`
	}](t, body)
	if len(auditPage.Items) != 2 || auditPage.NextCursor == "" {
		t.Fatalf("unexpected audit page: %+v", auditPage)
	}
	resp, body = e.request(second, http.MethodGet, "/api/v1/audit-events?cursor="+auditPage.NextCursor+"&limit=2", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("audit second page status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = e.request(second, http.MethodGet, "/api/v1/audit-events?cursor=tampered.cursor", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "invalid_cursor")
	resp, body = e.request(second, http.MethodGet, "/api/v1/audit-events?limit=9999", nil)
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "invalid_query")
	resp, body = e.request(second, http.MethodGet, "/api/v1/audit-events/verify", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"valid":true`) {
		t.Fatalf("verify audit status=%d body=%s", resp.StatusCode, body)
	}
	// Retrieve all audit events for secret canary scanning.
	resp, allBody := e.request(second, http.MethodGet, "/api/v1/audit-events?limit=200", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("audit all status=%d body=%s", resp.StatusCode, allBody)
	}
	auditText := string(allBody)
	for _, secretValue := range append([]string{e.boot.OneTimePassword, ownerPassword, secret, challenge.ChallengeID}, enableBody.RecoveryCodes...) {
		if secretValue != "" && strings.Contains(auditText, secretValue) {
			t.Fatalf("secret leaked in audit API response: %s", secretValue)
		}
	}
	// Disable TOTP via API (needs password + fresh code).
	e.clock.Advance(30 * time.Second)
	fresh := totpForTime(t, secret, e.clock.Now())
	resp, body = e.request(second, http.MethodPost, "/api/v1/auth/totp/disable", map[string]string{"password": ownerPassword, "code": fresh}, withCSRF(e, second))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("totp disable status=%d body=%s", resp.StatusCode, body)
	}
	third := e.newClient()
	resp, body = e.request(third, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "owner", "password": ownerPassword})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login after disable status=%d body=%s", resp.StatusCode, body)
	}
}

func TestAPIRBACAdminLifecycleAPIKeysAndIdempotency(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, ownerPassword := e.loggedInOwner()
	// Built-in roles.
	resp, body := e.request(owner, http.MethodGet, "/api/v1/roles", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list roles status=%d body=%s", resp.StatusCode, body)
	}
	rolesResp := decodeBody[struct {
		Items []struct {
			ID          string   `json:"id"`
			Name        string   `json:"name"`
			IsBuiltin   bool     `json:"is_builtin"`
			Permissions []string `json:"permissions"`
		} `json:"items"`
	}](t, body)
	roleIDs := map[string]string{}
	for _, role := range rolesResp.Items {
		roleIDs[role.Name] = role.ID
	}
	for _, name := range []string{"Owner", "Admin", "Operator", "Viewer", "Auditor"} {
		if roleIDs[name] == "" {
			t.Fatalf("missing builtin role %s", name)
		}
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/permissions", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"instance:config:write"`) {
		t.Fatalf("permissions status=%d body=%s", resp.StatusCode, body)
	}
	// Custom role create/get/update/delete and builtin immutability.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", map[string]any{"name": "Audit Only", "permissions": []string{"audit:read"}}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create role status=%d body=%s", resp.StatusCode, body)
	}
	custom := decodeBody[struct {
		ID          string   `json:"id"`
		Permissions []string `json:"permissions"`
	}](t, body)
	resp, body = e.request(owner, http.MethodGet, "/api/v1/roles/"+custom.ID, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "audit:read") {
		t.Fatalf("get role status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/roles/"+custom.ID, map[string]any{"description": "updated"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "updated") {
		t.Fatalf("patch role status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/roles/"+roleIDs["Viewer"], nil, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusConflict, "conflict")
	// Delete unused custom role.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", map[string]any{"name": "Unused", "permissions": []string{"server:read"}}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create unused role status=%d body=%s", resp.StatusCode, body)
	}
	unused := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/roles/"+unused.ID, nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete unused role status=%d body=%s", resp.StatusCode, body)
	}

	// Create viewer admin; response contains one-time password and no hash.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/admins", map[string]any{"username": "viewer-api", "role_ids": []string{roleIDs["Viewer"]}}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create viewer admin status=%d body=%s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), "password_hash") || strings.Contains(string(body), "$argon2id$") {
		t.Fatalf("create admin leaked password hash: %s", body)
	}
	createdAdmin := decodeBody[struct {
		Administrator struct {
			ID       string `json:"id"`
			Username string `json:"username"`
			Version  uint64 `json:"version"`
		} `json:"administrator"`
		OneTimePassword string `json:"one_time_password"`
		ExpiresAt       string `json:"expires_at"`
	}](t, body)
	if createdAdmin.OneTimePassword == "" || createdAdmin.Administrator.ID == "" || createdAdmin.ExpiresAt == "" {
		t.Fatalf("unexpected create admin response: %s", body)
	}
	viewerClient := e.newClient()
	resp, body = e.request(viewerClient, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "viewer-api", "password": createdAdmin.OneTimePassword})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("viewer login status=%d body=%s", resp.StatusCode, body)
	}
	viewerPassword := "viewer-api-passphrase"
	resp, body = e.request(viewerClient, http.MethodPost, "/api/v1/auth/password/change",
		map[string]string{"current_password": createdAdmin.OneTimePassword, "new_password": viewerPassword}, withCSRF(e, viewerClient))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("viewer password change status=%d body=%s", resp.StatusCode, body)
	}
	// RBAC enforcement via API.
	resp, body = e.request(viewerClient, http.MethodGet, "/api/v1/admins", nil)
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	resp, body = e.request(viewerClient, http.MethodPost, "/api/v1/roles", map[string]any{"name": "nope", "permissions": []string{"server:read"}}, withCSRF(e, viewerClient))
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	resp, body = e.request(viewerClient, http.MethodGet, "/api/v1/audit-events", nil)
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	resp, body = e.request(viewerClient, http.MethodGet, "/api/v1/system/info", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"bootstrapped":true`) || !strings.Contains(string(body), `"retention_defaults"`) {
		t.Fatalf("system info status=%d body=%s", resp.StatusCode, body)
	}
	// Authorization denials are audited.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/audit-events?action=authz.denied&outcome=denied&limit=50", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("denied audit query status=%d body=%s", resp.StatusCode, body)
	}
	denied := decodeBody[struct {
		Items []struct {
			Action   string `json:"action"`
			Outcome  string `json:"outcome"`
			Metadata string `json:"metadata"`
		} `json:"items"`
	}](t, body)
	if len(denied.Items) < 3 {
		t.Fatalf("expected withheld-request audit denials, got %d: %s", len(denied.Items), body)
	}

	// If-Match handling on admin PATCH.
	adminPath := "/api/v1/admins/" + createdAdmin.Administrator.ID
	resp, body = e.request(owner, http.MethodPatch, adminPath, map[string]any{"display_name": "Nope"}, withCSRF(e, owner), withHeader("If-Match", `"999"`))
	expectProblem(t, resp, body, http.StatusPreconditionFailed, "precondition_failed")
	resp, body = e.request(owner, http.MethodPatch, adminPath, map[string]any{"display_name": "Nope"}, withCSRF(e, owner), withHeader("If-Match", "weak"))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodGet, adminPath, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get admin status=%d body=%s", resp.StatusCode, body)
	}
	adminDetail := decodeBody[struct {
		Version uint64 `json:"version"`
	}](t, body)
	ifMatch := fmt.Sprintf(`"%d"`, adminDetail.Version)
	resp, body = e.request(owner, http.MethodPatch, adminPath, map[string]any{"display_name": "Viewer Prime"}, withCSRF(e, owner), withHeader("If-Match", ifMatch))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Viewer Prime") {
		t.Fatalf("patch admin status=%d body=%s", resp.StatusCode, body)
	}
	// Password reset revokes viewer session and returns one-time secret.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/admins/"+createdAdmin.Administrator.ID+"/reset-password", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reset password status=%d body=%s", resp.StatusCode, body)
	}
	resetBody := decodeBody[struct {
		OneTimePassword string `json:"one_time_password"`
	}](t, body)
	if resetBody.OneTimePassword == "" || strings.Contains(string(body), "password_hash") {
		t.Fatalf("unexpected reset body: %s", body)
	}
	resp, body = e.request(viewerClient, http.MethodGet, "/api/v1/auth/me", nil)
	expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")
	resp, body = e.request(owner, http.MethodPost, adminPath+"/disable", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("disable admin status=%d body=%s", resp.StatusCode, body)
	}
	// Self/last-owner protections.
	ownerListResp, ownerListBody := e.request(owner, http.MethodGet, "/api/v1/admins", nil)
	if ownerListResp.StatusCode != http.StatusOK {
		t.Fatalf("list admins status=%d body=%s", ownerListResp.StatusCode, ownerListBody)
	}
	list := decodeBody[struct {
		Items []struct {
			ID       string `json:"id"`
			Username string `json:"username"`
			Version  uint64 `json:"version"`
		} `json:"items"`
	}](t, ownerListBody)
	var ownerID string
	var ownerVersion uint64
	for _, admin := range list.Items {
		if admin.Username == "owner" {
			ownerID = admin.ID
			ownerVersion = admin.Version
		}
	}
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/admins/"+ownerID, nil, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusConflict, "conflict")
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/admins/"+ownerID, map[string]any{"role_ids": []string{roleIDs["Viewer"]}}, withCSRF(e, owner), withHeader("If-Match", fmt.Sprintf(`"%d"`, ownerVersion)))
	expectProblem(t, resp, body, http.StatusConflict, "conflict")

	// API keys: create (one-time secret), use as Bearer without CSRF, scope enforcement.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/api-keys", map[string]any{"name": "ro-key", "scopes": []string{"admin:list", "apikey:write"}}, withCSRF(e, owner), withHeader("Idempotency-Key", "key-idem-1"))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create api key status=%d body=%s", resp.StatusCode, body)
	}
	keyResp := decodeBody[struct {
		APIKey struct {
			ID     string   `json:"id"`
			Prefix string   `json:"prefix"`
			Scopes []string `json:"scopes"`
		} `json:"api_key"`
		Key string `json:"key"`
	}](t, body)
	if keyResp.Key == "" || keyResp.APIKey.ID == "" || strings.Contains(string(body), "key_hash") {
		t.Fatalf("unexpected api key response: %s", body)
	}
	// One-time-secret response is excluded from idempotency replay caching.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/api-keys", map[string]any{"name": "ro-key", "scopes": []string{"admin:list", "apikey:write"}}, withCSRF(e, owner), withHeader("Idempotency-Key", "key-idem-1"))
	if resp.StatusCode != http.StatusCreated || resp.Header.Get("Idempotent-Replayed") != "" {
		t.Fatalf("one-time response unexpectedly replayed: status=%d hdr=%q body=%s", resp.StatusCode, resp.Header.Get("Idempotent-Replayed"), body)
	}
	secondKey := decodeBody[struct {
		APIKey struct {
			ID string `json:"id"`
		} `json:"api_key"`
		Key string `json:"key"`
	}](t, body)
	if secondKey.Key == keyResp.Key {
		t.Fatal("one-time API key replay returned cached secret")
	}
	bearer := e.newClient()
	resp, body = e.request(bearer, http.MethodGet, "/api/v1/admins", nil, withHeader("Authorization", "Bearer "+keyResp.Key))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bearer admin list status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = e.request(bearer, http.MethodPost, "/api/v1/roles", map[string]any{"name": "nope", "permissions": []string{"server:read"}}, withHeader("Authorization", "Bearer "+keyResp.Key))
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	// Bearer mutation within scope does not need CSRF/Origin.
	resp, body = e.request(bearer, http.MethodPost, "/api/v1/api-keys", map[string]any{"name": "sub-key", "scopes": []string{"admin:list"}}, withHeader("Authorization", "Bearer "+keyResp.Key))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("bearer create sub key status=%d body=%s", resp.StatusCode, body)
	}
	sub := decodeBody[struct {
		APIKey struct {
			ID string `json:"id"`
		} `json:"api_key"`
		Key string `json:"key"`
	}](t, body)
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/api-keys/"+sub.APIKey.ID, nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke sub key status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = e.request(bearer, http.MethodGet, "/api/v1/auth/me", nil, withHeader("Authorization", "Bearer "+sub.Key))
	expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")
	// Session-only endpoints reject API keys.
	resp, body = e.request(bearer, http.MethodGet, "/api/v1/auth/sessions", nil, withHeader("Authorization", "Bearer "+keyResp.Key))
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")

	// Idempotent role creation replays; same key with different body conflicts.
	idemHeaders := []func(*http.Request){withCSRF(e, owner), withHeader("Idempotency-Key", "role-idem-1")}
	rolePayload := map[string]any{"name": "Idem Role", "permissions": []string{"server:read"}}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", rolePayload, idemHeaders...)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("idem role create status=%d body=%s", resp.StatusCode, body)
	}
	roleA := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", rolePayload, idemHeaders...)
	if resp.StatusCode != http.StatusCreated || resp.Header.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("idem replay status=%d hdr=%q body=%s", resp.StatusCode, resp.Header.Get("Idempotent-Replayed"), body)
	}
	roleB := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	if roleA.ID != roleB.ID {
		t.Fatalf("idempotent replay created different role: %s vs %s", roleA.ID, roleB.ID)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", map[string]any{"name": "Different Role", "permissions": []string{"server:read"}}, idemHeaders...)
	expectProblem(t, resp, body, http.StatusConflict, "idempotency_conflict")

	// Audit responses and error bodies never include secrets.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/audit-events?limit=200", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("audit all status=%d body=%s", resp.StatusCode, body)
	}
	auditText := string(body)
	for _, secretValue := range []string{e.boot.OneTimePassword, ownerPassword, viewerPassword, createdAdmin.OneTimePassword, resetBody.OneTimePassword, keyResp.Key, secondKey.Key, sub.Key} {
		if secretValue != "" && strings.Contains(auditText, secretValue) {
			t.Fatalf("secret leaked to audit API: %s", secretValue)
		}
	}
	_ = ownerPassword
}

func TestTrustedProxyDefaultDisabledAndExplicitAllowlist(t *testing.T) {
	// Default: X-Forwarded-For is ignored.
	e := newAPIEnv(t, nil)
	e.bootstrapOwner()
	c := e.newClient()
	resp, body := e.request(c, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "owner", "password": e.boot.OneTimePassword},
		withHeader("X-Forwarded-For", "203.0.113.200"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status=%d body=%s", resp.StatusCode, body)
	}
	scope, _ := domain.NewTenantScope(e.boot.TenantID)
	events, err := e.st.Audit().List(t.Context(), &scope, 100)
	testutil.RequireNoError(t, err, "list audit")
	found := false
	for _, ev := range events {
		if ev.Action == "auth.login" && ev.Outcome == domain.AuditSuccess {
			found = true
			if ev.IP == nil || *ev.IP == "203.0.113.200" {
				t.Fatalf("spoofed X-Forwarded-For was trusted by default: %+v", ev.IP)
			}
		}
	}
	if !found {
		t.Fatal("login audit missing")
	}

	// Explicit trusted proxy allowlist honors rightmost untrusted XFF address.
	e2 := newAPIEnv(t, func(ac *api.Config, _ *app.Config) {
		ac.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	})
	e2.bootstrapOwner()
	c2 := e2.newClient()
	resp, body = e2.request(c2, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "owner", "password": e2.boot.OneTimePassword},
		withHeader("X-Forwarded-For", "198.51.100.99, 203.0.113.55"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("trusted proxy login status=%d body=%s", resp.StatusCode, body)
	}
	scope2, _ := domain.NewTenantScope(e2.boot.TenantID)
	events2, err := e2.st.Audit().List(t.Context(), &scope2, 100)
	testutil.RequireNoError(t, err, "list audit 2")
	found = false
	for _, ev := range events2 {
		if ev.Action == "auth.login" && ev.Outcome == domain.AuditSuccess {
			found = true
			if ev.IP == nil || *ev.IP != "203.0.113.55" {
				t.Fatalf("trusted proxy XFF not resolved to rightmost untrusted: %v", ev.IP)
			}
		}
	}
	if !found {
		t.Fatal("login audit missing for trusted proxy")
	}
}

package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/authd"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
)

func TestUsersProfilesPoliciesCredentialsAndCoreCallbackWiring(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	ctx := context.Background()
	if _, err := e.svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "0.6.0", "linux", "amd64", ops.Capabilities()); err != nil {
		t.Fatalf("ensure local agent: %v", err)
	}

	// Unauthenticated rejected.
	resp, body := e.request(e.newClient(), http.MethodGet, "/api/v1/users", nil)
	expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")

	// Access profile create/get/update/version conflict.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/access-profiles", map[string]any{
		"name": "Default Profile", "description": "M6", "client_template": map[string]any{"alpn": []string{"h3"}},
		"subscription_formats": []string{"uri"}, "is_default": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create profile: %d %s", resp.StatusCode, body)
	}
	var profile struct {
		ID      string `json:"id"`
		Version uint64 `json:"version"`
	}
	_ = json.Unmarshal(body, &profile)
	if profile.ID == "" || profile.Version != 1 {
		t.Fatalf("profile response: %s", body)
	}
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/access-profiles/"+profile.ID, map[string]any{"description": "Updated"}, withCSRF(e, owner), withHeader("If-Match", `"1"`))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Updated") {
		t.Fatalf("update profile: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/access-profiles/"+profile.ID, map[string]any{"description": "Stale"}, withCSRF(e, owner), withHeader("If-Match", `"1"`))
	expectProblem(t, resp, body, http.StatusPreconditionFailed, "precondition_failed")

	// Auth policy create/update; fail_closed=false rejected.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/auth-policies", map[string]any{
		"name": "default-http", "mode": "http", "offline_snapshot_ttl_seconds": 900, "fail_closed": true, "priority": 1,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create policy: %d %s", resp.StatusCode, body)
	}
	var policy struct {
		ID      string `json:"id"`
		Version uint64 `json:"version"`
	}
	_ = json.Unmarshal(body, &policy)
	if policy.ID == "" {
		t.Fatalf("policy response: %s", body)
	}
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/auth-policies/"+policy.ID, map[string]any{"fail_closed": false}, withCSRF(e, owner), withHeader("If-Match", `"1"`))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/auth-policies/"+policy.ID, map[string]any{"offline_snapshot_ttl_seconds": 600}, withCSRF(e, owner), withHeader("If-Match", `"1"`))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"offline_snapshot_ttl_seconds":600`) {
		t.Fatalf("update policy: %d %s", resp.StatusCode, body)
	}

	// Create instance with HTTP auth: platform generates URL userinfo + port.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/instances", map[string]any{
		"name": "auth-node",
		"config": map[string]any{
			"listen": ":24443", "tls": map[string]any{"sni_guard": "strict", "sans": []string{"localhost", "127.0.0.1"}},
			"auth": map[string]any{"type": "http"}, "traffic_stats_port": 29001,
		},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create http instance: %d %s", resp.StatusCode, body)
	}
	var created struct {
		Instance struct {
			ID string `json:"id"`
		} `json:"instance"`
		Config struct {
			ConfigSHA256 string         `json:"config_sha256"`
			Input        map[string]any `json:"input"`
		} `json:"config"`
	}
	_ = json.Unmarshal(body, &created)
	if created.Instance.ID == "" || created.Config.ConfigSHA256 == "" {
		t.Fatalf("instance response: %s", body)
	}
	authInput := created.Config.Input["auth"].(map[string]any)
	redactedURL, _ := authInput["http_url"].(string)
	if strings.Contains(redactedURL, "@") || !strings.HasPrefix(redactedURL, "https://127.0.0.1:") {
		t.Fatalf("http_url not safely redacted: %q", redactedURL)
	}
	if authInput["http_credentials_configured"] != true {
		t.Fatalf("credentials flag missing: %+v", authInput)
	}
	scope, err := domain.NewTenantScope(e.boot.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	instanceID := domain.ID(created.Instance.ID)
	desired, err := e.svc.DesiredState(ctx, scope, instanceID, 1)
	if err != nil {
		t.Fatalf("desired state: %v", err)
	}
	if !strings.Contains(desired.ConfigYAML, "type: \"http\"") || !strings.Contains(desired.ConfigYAML, "insecure: false") {
		t.Fatalf("rendered YAML missing HTTP auth: %s", desired.ConfigYAML)
	}
	// Extract the generated callback URL/secret from desired YAML (not API).
	start := strings.Index(desired.ConfigYAML, `url: "`)
	if start < 0 {
		t.Fatalf("callback url missing from YAML: %s", desired.ConfigYAML)
	}
	line := desired.ConfigYAML[start+len(`url: "`):]
	line = line[:strings.Index(line, `"`)]
	ep, err := core.ParseCallbackEndpoint(line, true)
	if err != nil {
		t.Fatalf("generated callback URL invalid: %v", err)
	}
	if ep.Username != string(instanceID) || ep.Port < 20000 || ep.Port > 29999 || len(ep.Password) < 32 {
		t.Fatalf("callback endpoint unexpected: port=%d user=%s secretlen=%d", ep.Port, ep.Username, len(ep.Password))
	}
	secretCanary := ep.Password

	// Create generated userpass user; secret shown once and absent elsewhere.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users", map[string]any{
		"username": "alice", "display_name": "Alice", "access_profile_id": profile.ID, "auth_policy_id": policy.ID,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create user: %d %s", resp.StatusCode, body)
	}
	var userResp struct {
		User struct {
			ID       string `json:"id"`
			Username string `json:"username"`
			Version  uint64 `json:"version"`
		} `json:"user"`
		Credential struct {
			ID      string `json:"id"`
			Kind    string `json:"kind"`
			Version int64  `json:"version"`
		} `json:"credential"`
		Secret      string `json:"secret"`
		SecretShown bool   `json:"secret_shown"`
	}
	_ = json.Unmarshal(body, &userResp)
	if userResp.User.ID == "" || userResp.Secret == "" || !userResp.SecretShown || userResp.Credential.Kind != "userpass" || userResp.Credential.Version != 1 {
		t.Fatalf("create user response: %s", body)
	}
	aliceSecret := userResp.Secret
	aliceID := userResp.User.ID
	if strings.Contains(string(body), "lookup_hash") || strings.Contains(string(body), "secret_ciphertext") {
		t.Fatalf("credential internals exposed: %s", body)
	}
	// Duplicate username rejected.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users", map[string]any{"username": "alice", "access_profile_id": profile.ID}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusConflict, "conflict")
	// GET user returns metadata, never secret.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users/"+aliceID, nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), aliceSecret) || !strings.Contains(string(body), `"kind":"userpass"`) {
		t.Fatalf("get user: %d %s", resp.StatusCode, body)
	}
	// List also redacted.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/users", nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), aliceSecret) || !strings.Contains(string(body), `"username":"alice"`) {
		t.Fatalf("list users: %d %s", resp.StatusCode, body)
	}

	// Live CP decision: valid/wrong/unknown/disabled/rotate/expired/status.
	dec, err := e.svc.DecideClientAuth(ctx, string(instanceID), "192.0.2.1:1234", "alice:"+aliceSecret, 0)
	if err != nil || !dec.Allow || dec.ID != aliceID || dec.CredentialVersion != 1 {
		t.Fatalf("valid decision: %+v err=%v", dec, err)
	}
	dec, _ = e.svc.DecideClientAuth(ctx, string(instanceID), "192.0.2.1:1234", "alice:wrong", 0)
	if dec.Allow || dec.Reason != authd.ReasonBadCredential {
		t.Fatalf("wrong decision: %+v", dec)
	}
	dec, _ = e.svc.DecideClientAuth(ctx, string(instanceID), "192.0.2.1:1234", "nobody:whatever", 0)
	if dec.Allow || dec.Reason != authd.ReasonUnknownUser {
		t.Fatalf("unknown decision: %+v", dec)
	}
	// Disable -> denied; enable -> allowed.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users/"+aliceID+"/disable", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disable user: %d %s", resp.StatusCode, body)
	}
	dec, _ = e.svc.DecideClientAuth(ctx, string(instanceID), "192.0.2.1:1234", "alice:"+aliceSecret, 0)
	if dec.Allow || dec.Reason != authd.ReasonUserDisabled {
		t.Fatalf("disabled decision: %+v", dec)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users/"+aliceID+"/enable", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enable user: %d %s", resp.StatusCode, body)
	}
	// Rotate credential: old fails, new works, version increments, secret shown once.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users/"+aliceID+"/credentials/rotate", map[string]any{"kind": "userpass"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rotate credential: %d %s", resp.StatusCode, body)
	}
	var rot struct {
		Credential struct {
			Version int64 `json:"version"`
		} `json:"credential"`
		Secret      string `json:"secret"`
		SecretShown bool   `json:"secret_shown"`
	}
	_ = json.Unmarshal(body, &rot)
	if rot.Secret == "" || !rot.SecretShown || rot.Credential.Version != 2 || rot.Secret == aliceSecret {
		t.Fatalf("rotate response: %s", body)
	}
	dec, _ = e.svc.DecideClientAuth(ctx, string(instanceID), "192.0.2.1:1234", "alice:"+aliceSecret, 0)
	if dec.Allow || dec.Reason != authd.ReasonBadCredential {
		t.Fatalf("old credential still accepted: %+v", dec)
	}
	dec, _ = e.svc.DecideClientAuth(ctx, string(instanceID), "192.0.2.1:1234", "alice:"+rot.Secret, 0)
	if !dec.Allow || dec.CredentialVersion != 2 {
		t.Fatalf("rotated credential rejected: %+v", dec)
	}
	aliceSecret = rot.Secret

	// Human password credential uses Argon2id and is never returned/stored plaintext.
	const humanPassword = "human-password-12345"
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users", map[string]any{
		"username": "bob", "access_profile_id": profile.ID, "password": humanPassword,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated || strings.Contains(string(body), humanPassword) {
		t.Fatalf("create password user: %d %s", resp.StatusCode, body)
	}
	var bobResp struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
		Secret      string `json:"secret"`
		SecretShown bool   `json:"secret_shown"`
	}
	_ = json.Unmarshal(body, &bobResp)
	if bobResp.Secret != "" || bobResp.SecretShown {
		t.Fatalf("password user secret unexpectedly returned: %s", body)
	}
	dec, _ = e.svc.DecideClientAuth(ctx, string(instanceID), "192.0.2.2:1234", "bob:"+humanPassword, 0)
	if !dec.Allow || dec.ID != bobResp.User.ID {
		t.Fatalf("argon2id decision failed: %+v", dec)
	}
	// Plaintext password must not be persisted in credential fields.
	scopeBob, _ := domain.NewTenantScope(e.boot.TenantID)
	bobCred, err := e.st.Credentials().GetActiveForUser(ctx, scopeBob, domain.ID(bobResp.User.ID), domain.CredentialUserPass)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(bobCred.SecretCiphertext), humanPassword) || strings.Contains(bobCred.LookupHash, humanPassword) || !strings.HasPrefix(bobCred.LookupHash, "$argon2id$") {
		t.Fatal("human password not stored as one-way Argon2id verifier")
	}

	// Proxy-password single-string credential.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users", map[string]any{
		"username": "carol", "access_profile_id": profile.ID, "credential_kind": "proxy_password",
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create proxy user: %d %s", resp.StatusCode, body)
	}
	var carolResp struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(body, &carolResp)
	dec, _ = e.svc.DecideClientAuth(ctx, string(instanceID), "192.0.2.3:1234", carolResp.Secret, 0)
	if !dec.Allow || dec.ID != carolResp.User.ID || dec.CredentialKind != "proxy_password" {
		t.Fatalf("proxy credential decision failed: %+v", dec)
	}

	// Expiry/status checks.
	expiredAt := e.clock.Now().Add(-time.Minute)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users", map[string]any{
		"username": "dave", "access_profile_id": profile.ID, "expires_at": expiredAt,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create expired user: %d %s", resp.StatusCode, body)
	}
	var daveResp struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(body, &daveResp)
	dec, _ = e.svc.DecideClientAuth(ctx, string(instanceID), "192.0.2.4:1234", "dave:"+daveResp.Secret, 0)
	if dec.Allow || dec.Reason != authd.ReasonUserExpired {
		t.Fatalf("expired user accepted: %+v", dec)
	}
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/users/"+daveResp.User.ID, map[string]any{"status": "quota_exceeded"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set quota_exceeded status: %d %s", resp.StatusCode, body)
	}
	dec, _ = e.svc.DecideClientAuth(ctx, string(instanceID), "192.0.2.4:1234", "dave:"+daveResp.Secret, 0)
	if dec.Allow || dec.Reason != authd.ReasonUserQuotaExceededStatus {
		t.Fatalf("quota_exceeded status accepted: %+v", dec)
	}

	// Build signed authd state: snapshot verifies, no raw credentials.
	state, err := e.svc.BuildAuthdState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if state.PublicKey == "" || len(state.Instances) != 1 {
		t.Fatalf("authd state: %+v", state)
	}
	instState := state.Instances[0]
	if instState.InstanceID != string(instanceID) || instState.Port != ep.Port || instState.SecretHash == "" {
		t.Fatalf("authd instance state mismatch: %+v", instState)
	}
	pub, err := authd.ParseSnapshotPublicKey(state.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := authd.VerifySnapshot(pub, instState.Snapshot)
	if err != nil {
		t.Fatalf("signed snapshot verify: %v", err)
	}
	if payload.InstanceID != string(instanceID) || payload.TTLSeconds != 600 {
		t.Fatalf("snapshot payload mismatch: %+v", payload)
	}
	rawSnapshot, _ := json.Marshal(payload)
	for _, secret := range []string{secretCanary, aliceSecret, humanPassword, carolResp.Secret, daveResp.Secret} {
		if strings.Contains(string(rawSnapshot), secret) {
			t.Fatalf("snapshot leaked raw secret %q", secret)
		}
	}
	if !strings.Contains(string(rawSnapshot), "$argon2id$") {
		t.Fatal("snapshot missing argon2id verifier for human password")
	}

	// Authd decision event audit ingest + hash chain verification.
	ev := authd.DecisionEvent{
		EventID: "evt-test-1", InstanceID: string(instanceID), TenantID: string(e.boot.TenantID),
		UserID: aliceID, Username: "alice", Outcome: "success", Reason: authd.ReasonOK,
		ClientAddr: "192.0.2.1", CredentialKind: "userpass", CredentialVersion: 2, Timestamp: e.clock.Now().UTC(),
	}
	accepted, err := e.svc.IngestAuthdAuditEvents(ctx, []authd.DecisionEvent{ev})
	if err != nil || accepted != 1 {
		t.Fatalf("ingest audit: %d %v", accepted, err)
	}
	if err := e.svc.VerifyAuditChain(ctx, &scope); err != nil {
		t.Fatalf("audit chain invalid: %v", err)
	}
	events, err := e.st.Audit().List(ctx, &scope, 200)
	if err != nil {
		t.Fatal(err)
	}
	foundAuthAudit := false
	for _, a := range events {
		if a.Action == "auth.client.success" {
			foundAuthAudit = true
			if strings.Contains(a.Metadata, aliceSecret) || strings.Contains(a.Metadata, secretCanary) {
				t.Fatal("audit metadata leaked secret")
			}
		}
	}
	if !foundAuthAudit {
		t.Fatal("authd decision audit event missing")
	}

	// All API audit events also free of credential/callback secret canaries.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/audit-events?limit=200", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list audit: %d %s", resp.StatusCode, body)
	}
	for _, secret := range []string{secretCanary, aliceSecret, humanPassword, carolResp.Secret} {
		if strings.Contains(string(body), secret) {
			t.Fatalf("audit API leaked secret %q", secret)
		}
	}

	// Delete profile referenced by users conflicts; delete user soft-deletes and revokes.
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/access-profiles/"+profile.ID, nil, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusConflict, "conflict")
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/users/"+aliceID, nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete user: %d %s", resp.StatusCode, body)
	}
	dec, _ = e.svc.DecideClientAuth(ctx, string(instanceID), "192.0.2.1:1234", "alice:"+aliceSecret, 0)
	if dec.Allow || dec.Reason != authd.ReasonBadCredential {
		// Credential revoked; deleted user has no active credential so bad_credential is fail-closed.
		t.Fatalf("deleted user credential accepted: %+v", dec)
	}
	// Referenced policy delete conflicts; unreferenced policy deletes.
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/auth-policies/"+policy.ID, nil, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusConflict, "conflict")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/auth-policies", map[string]any{"name": "unused-policy"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create unused policy: %d %s", resp.StatusCode, body)
	}
	var unused struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(body, &unused)
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/auth-policies/"+unused.ID, nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete unreferenced policy: %d %s", resp.StatusCode, body)
	}
}

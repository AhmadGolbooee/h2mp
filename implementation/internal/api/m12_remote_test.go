package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
)

func TestM12RemoteServerEnrollmentTokenAndLifecycleAPI(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	resp, body := e.request(e.newClient(), http.MethodGet, "/api/v1/servers", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated server list: %d %s", resp.StatusCode, body)
	}
	// Create remote server record.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/servers", map[string]any{
		"name": "eu-edge-1", "location": "EU", "tags": []string{"edge", "eu"},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create remote server: %d %s", resp.StatusCode, body)
	}
	var created struct {
		ServerID string `json:"server_id"`
		Name     string `json:"name"`
		Kind     string `json:"kind"`
		Status   string `json:"status"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.ServerID == "" || created.Name != "eu-edge-1" || created.Kind != "remote" || created.Status != "pending" {
		t.Fatalf("create response: %s", body)
	}
	// Duplicate name conflict.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/servers", map[string]any{"name": "eu-edge-1"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate server: %d %s", resp.StatusCode, body)
	}
	// List contains the node and no enrollment material.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/servers", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), created.ServerID) || !strings.Contains(string(body), `"kind":"remote"`) {
		t.Fatalf("list servers: %d %s", resp.StatusCode, body)
	}
	// One-time token returned once with no-store.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/servers/"+created.ServerID+"/enrollment-tokens", map[string]any{"ttl_seconds": 600}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("create token: %d cache=%q %s", resp.StatusCode, resp.Header.Get("Cache-Control"), body)
	}
	var tokenResp struct {
		ServerID string `json:"server_id"`
		Token    string `json:"token"`
	}
	if err := json.Unmarshal(body, &tokenResp); err != nil || tokenResp.ServerID != created.ServerID || len(tokenResp.Token) < 32 {
		t.Fatalf("token response invalid: %s", body)
	}
	// Token plaintext is never returned again by server detail/list.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/servers/"+created.ServerID, nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), tokenResp.Token) {
		t.Fatalf("server detail leaked token: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/servers/"+created.ServerID+"/operations", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("server operations: %d %s", resp.StatusCode, body)
	}
	// Revocation is explicit and idempotent enough to leave history intact.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/servers/"+created.ServerID+"/agent/revoke", map[string]any{"reason": "compromised"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"revoked"`) {
		t.Fatalf("revoke server: %d %s", resp.StatusCode, body)
	}
	// A revoked server cannot issue a new token.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/servers/"+created.ServerID+"/enrollment-tokens", map[string]any{"ttl_seconds": 600}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("token for revoked server: %d %s", resp.StatusCode, body)
	}
	// Second server decommission path preserves record.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/servers", map[string]any{"name": "us-edge-1"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create second server: %d %s", resp.StatusCode, body)
	}
	var second struct {
		ServerID string `json:"server_id"`
	}
	_ = json.Unmarshal(body, &second)
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/servers/"+second.ServerID, map[string]any{"reason": "retired"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "decommissioned_at") {
		t.Fatalf("decommission: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/servers/"+second.ServerID, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"revoked"`) {
		t.Fatalf("decommissioned server disappeared: %d %s", resp.StatusCode, body)
	}
}

func TestM12RemoteServerCrossTenantIsolation(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	resp, body := e.request(owner, http.MethodPost, "/api/v1/servers", map[string]any{"name": "tenant-one-node"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create server: %d %s", resp.StatusCode, body)
	}
	var created struct {
		ServerID string `json:"server_id"`
	}
	_ = json.Unmarshal(body, &created)

	now := e.clock.Now().UTC()
	tenantID, _ := domain.NewID()
	adminID, _ := domain.NewID()
	password := "Other-Tenant-Owner-2026!"
	hash, err := crypto.HashPassword(password, e.appCfg.PasswordParams)
	if err != nil {
		t.Fatal(err)
	}
	tenant := domain.Tenant{ID: tenantID, Slug: "other", Name: "Other", Status: domain.TenantActive, Settings: "{}", CreatedAt: now, UpdatedAt: now}
	admin := domain.Administrator{ID: adminID, TenantID: tenantID, Username: "other-owner", DisplayName: "Other", PasswordHash: hash, Status: domain.AdministratorActive, Locale: "en", CreatedAt: now, UpdatedAt: now, Version: 1}
	scope, _ := domain.NewTenantScope(tenantID)
	if err := e.st.Tenants().Create(context.Background(), tenant); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Administrators().Create(context.Background(), scope, admin); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SeedTenantRBAC(context.Background(), scope); err != nil {
		t.Fatal(err)
	}
	role, err := e.svc.OwnerRole(context.Background(), scope)
	if err != nil {
		t.Fatal(err)
	}
	bindingID, _ := domain.NewID()
	if err := e.st.Roles().AssignRole(context.Background(), scope, domain.RoleBinding{ID: bindingID, TenantID: tenantID, AdministratorID: adminID, RoleID: role.ID, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	other := e.newClient()
	resp, body = e.request(other, http.MethodPost, "/api/v1/auth/login", map[string]string{"tenant_slug": "other", "username": "other-owner", "password": password})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("other tenant login: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(other, http.MethodGet, "/api/v1/servers/"+created.ServerID, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-tenant server read: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(other, http.MethodPost, "/api/v1/servers/"+created.ServerID+"/enrollment-tokens", map[string]any{"ttl_seconds": 600}, withCSRF(e, other))
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-tenant token creation: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(other, http.MethodGet, "/api/v1/servers", nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), created.ServerID) {
		t.Fatalf("cross-tenant list leaked server: %d %s", resp.StatusCode, body)
	}
	_ = time.Second
}

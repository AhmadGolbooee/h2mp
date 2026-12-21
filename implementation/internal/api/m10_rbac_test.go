package api_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestM10RBACAndTenantIsolation(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, owner, "m10rbac", []string{"uri"})

	createRole := func(name string, permissions []string) string {
		t.Helper()
		resp, body := e.request(owner, http.MethodPost, "/api/v1/roles", map[string]any{"name": name, "permissions": permissions}, withCSRF(e, owner))
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create role %s: %d %s", name, resp.StatusCode, body)
		}
		return decodeBody[struct {
			ID string `json:"id"`
		}](t, body).ID
	}
	createAdminClient := func(username string, roleIDs []string, password string) *http.Client {
		t.Helper()
		resp, body := e.request(owner, http.MethodPost, "/api/v1/admins", map[string]any{"username": username, "role_ids": roleIDs}, withCSRF(e, owner))
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create admin %s: %d %s", username, resp.StatusCode, body)
		}
		created := decodeBody[struct {
			OneTimePassword string `json:"one_time_password"`
		}](t, body)
		client := e.newClient()
		resp, body = e.request(client, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": username, "password": created.OneTimePassword})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("login %s: %d %s", username, resp.StatusCode, body)
		}
		resp, body = e.request(client, http.MethodPost, "/api/v1/auth/password/change", map[string]string{
			"current_password": created.OneTimePassword, "new_password": password,
		}, withCSRF(e, client))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("change password %s: %d %s", username, resp.StatusCode, body)
		}
		return client
	}
	requireForbidden := func(client *http.Client, method, path string, payload any) {
		t.Helper()
		resp, body := e.request(client, method, path, payload, withCSRF(e, client))
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 for %s %s: %d %s", method, path, resp.StatusCode, body)
		}
	}

	// Resource IDs owned by tenant A for cross-tenant IDOR checks.
	resp, body := e.request(owner, http.MethodPost, "/api/v1/certificates/generate", map[string]any{
		"name": "tenant A cert", "sans": []string{"vpn.example.com"},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("generate cert: %d %s", resp.StatusCode, body)
	}
	certID := decodeBody[struct {
		ID string `json:"id"`
	}](t, body).ID
	resp, body = e.request(owner, http.MethodPost, "/api/v1/firewall-rules", map[string]any{
		"rule_group": "rbac", "description": "rbac rule", "priority": 10, "family": "ipv4", "protocol": "udp",
		"port_start": 24444, "port_end": 24444, "action": "accept", "enabled": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create firewall rule: %d %s", resp.StatusCode, body)
	}
	ruleID := decodeBody[struct {
		ID string `json:"id"`
	}](t, body).ID
	resp, body = e.request(owner, http.MethodPost, "/api/v1/ports", map[string]any{
		"instance_id": fx.instanceID, "protocol": "udp", "purpose": "core", "port_start": 32000, "port_end": 32001,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("allocate port: %d %s", resp.StatusCode, body)
	}
	portID := decodeBody[struct {
		ID string `json:"id"`
	}](t, body).ID
	resp, body = e.request(owner, http.MethodPost, "/api/v1/hopping-profiles", map[string]any{
		"name": "tenant A hop", "instance_id": fx.instanceID, "port_start": 23000, "port_end": 23004,
		"interval_mode": "fixed", "interval_seconds": 30, "enabled": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create hopping: %d %s", resp.StatusCode, body)
	}
	hopID := decodeBody[struct {
		ID string `json:"id"`
	}](t, body).ID

	// Viewer can read M10 inventory/plan but cannot perform writes.
	viewerRole := createRole("M10 Viewer", []string{"certificate:read", "firewall:read", "instance:read"})
	viewer := createAdminClient("m10-viewer", []string{viewerRole}, "m10-viewer-passphrase")
	for _, path := range []string{"/api/v1/certificates", "/api/v1/certificates/" + certID, "/api/v1/firewall", "/api/v1/firewall-rules", "/api/v1/ports", "/api/v1/hopping-profiles"} {
		resp, body = e.request(viewer, http.MethodGet, path, nil)
		if resp.StatusCode != http.StatusOK || strings.Contains(string(body), "PRIVATE KEY") {
			t.Fatalf("viewer GET %s: %d %s", path, resp.StatusCode, body)
		}
	}
	requireForbidden(viewer, http.MethodPost, "/api/v1/certificates/generate", map[string]any{"name": "x", "sans": []string{"x.example.com"}})
	requireForbidden(viewer, http.MethodPost, "/api/v1/certificates/import", map[string]any{"name": "x", "cert_pem": "x", "key_pem": "x"})
	requireForbidden(viewer, http.MethodPost, "/api/v1/firewall-rules", map[string]any{"rule_group": "v", "description": "v", "priority": 1, "family": "ipv4", "protocol": "udp", "port_start": 1, "port_end": 1, "action": "accept"})
	requireForbidden(viewer, http.MethodPost, "/api/v1/firewall/apply", map[string]any{"confirm": true})
	requireForbidden(viewer, http.MethodPost, "/api/v1/ports", map[string]any{"protocol": "udp", "purpose": "core", "port_start": 33000, "port_end": 33001})
	requireForbidden(viewer, http.MethodPost, "/api/v1/hopping-profiles", map[string]any{"name": "v", "instance_id": fx.instanceID, "port_start": 25000, "port_end": 25002, "interval_mode": "fixed", "interval_seconds": 30})

	// Another tenant's owner cannot read, verify or mutate tenant A M10 resources.
	createTenantOwnerForAPI(t, e, "m10-tenant-b", "m10-owner-b", "m10-tenant-b-passphrase")
	tenantB := e.newClient()
	resp, body = e.request(tenantB, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"tenant_slug": "m10-tenant-b", "username": "m10-owner-b", "password": "m10-tenant-b-passphrase",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tenant B login: %d %s", resp.StatusCode, body)
	}
	for _, probe := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/certificates/" + certID},
		{http.MethodPost, "/api/v1/certificates/" + certID + "/verify"},
		{http.MethodGet, "/api/v1/firewall-rules/" + ruleID},
		{http.MethodPatch, "/api/v1/firewall-rules/" + ruleID},
		{http.MethodDelete, "/api/v1/ports/" + portID},
		{http.MethodGet, "/api/v1/hopping-profiles/" + hopID},
	} {
		var payload any
		if probe.method == http.MethodPatch {
			payload = map[string]any{"rule_group": "b", "description": "b", "priority": 1, "family": "ipv4", "protocol": "udp", "port_start": 24444, "port_end": 24444, "action": "accept"}
		}
		resp, body = e.request(tenantB, probe.method, probe.path, payload, withCSRF(e, tenantB))
		want := http.StatusNotFound
		if probe.method == http.MethodDelete {
			// ReleasePort looks up the tenant-scoped allocation, so cross-tenant is 404.
			want = http.StatusNotFound
		}
		if resp.StatusCode != want {
			t.Fatalf("tenant B %s %s: got %d want %d body=%s", probe.method, probe.path, resp.StatusCode, want, body)
		}
	}
}

package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestM9RBACSecretHandlingAndRecoveryKeyRedaction(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, owner, "rbacuser", []string{"uri"})

	// Built-in Viewer role exists for every seeded tenant.
	resp, body := e.request(owner, http.MethodGet, "/api/v1/roles", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Viewer") {
		t.Fatalf("roles: %d %s", resp.StatusCode, body)
	}
	var roles struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &roles); err != nil {
		t.Fatal(err)
	}
	viewerRoleID := ""
	for _, r := range roles.Items {
		if r.Name == "Viewer" {
			viewerRoleID = r.ID
		}
	}
	if viewerRoleID == "" {
		t.Fatal("viewer role not seeded")
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/admins", map[string]any{
		"username": "m9-viewer", "role_ids": []string{viewerRoleID},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create viewer: %d %s", resp.StatusCode, body)
	}
	created := decodeBody[struct {
		OneTimePassword string `json:"one_time_password"`
	}](t, body)
	viewer := e.newClient()
	resp, body = e.request(viewer, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "m9-viewer", "password": created.OneTimePassword,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("viewer login: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(viewer, http.MethodPost, "/api/v1/auth/password/change", map[string]string{
		"current_password": created.OneTimePassword, "new_password": "m9-viewer-passphrase-123",
	}, withCSRF(e, viewer))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("viewer password change: %d %s", resp.StatusCode, body)
	}

	// Writes and secrets are denied to a read-only role.
	resp, body = e.request(viewer, http.MethodPatch, "/api/v1/system/settings", map[string]any{"dashboard_refresh_seconds": 45}, withCSRF(e, viewer))
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	resp, body = e.request(viewer, http.MethodPost, "/api/v1/alert-rules", map[string]any{
		"name": "denied", "category": "resource", "metric": "cpu_percent", "comparator": "gt", "threshold": 1,
	}, withCSRF(e, viewer))
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	resp, body = e.request(viewer, http.MethodPost, "/api/v1/scheduled-jobs", map[string]any{
		"name": "denied", "kind": "alert_eval", "schedule_cron": "*/5 * * * *", "timezone": "UTC",
	}, withCSRF(e, viewer))
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	resp, body = e.request(viewer, http.MethodPost, "/api/v1/backups", map[string]any{
		"scope": "control_plane", "recovery_key": "viewer-should-not-backup",
	}, withCSRF(e, viewer))
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	resp, body = e.request(viewer, http.MethodPost, "/api/v1/users", map[string]any{
		"username": "viewer-created", "access_profile_id": fx.profileID,
	}, withCSRF(e, viewer))
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	// Owner backup operations accept a write-only recovery key; it is never stored or echoed.
	recoveryKey := "m9-canary-recovery-key-0123456789"
	resp, body = e.request(owner, http.MethodPost, "/api/v1/backups", map[string]any{
		"scope": "control_plane", "recovery_key": recoveryKey,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create backup: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), recoveryKey) {
		t.Fatalf("backup create echoed recovery key: %s", body)
	}
	backup := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/backups/"+backup.ID+"/verify", map[string]any{"recovery_key": recoveryKey}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), recoveryKey) || !strings.Contains(string(body), `"verified":true`) {
		t.Fatalf("verify backup: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/backups/"+backup.ID+"/restore/preview", map[string]any{"recovery_key": recoveryKey}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), recoveryKey) || !strings.Contains(string(body), `"key_verified":true`) {
		t.Fatalf("preview restore: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/backups", nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), recoveryKey) || strings.Contains(string(body), "archive_key") {
		t.Fatalf("list backups leaked key material: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/system/logs?limit=500", nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), recoveryKey) {
		t.Fatalf("logs leaked recovery key: %d %s", resp.StatusCode, body)
	}
	// Audit metadata must not contain the recovery key either.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/audit-events?limit=200", nil)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), recoveryKey) || strings.Contains(string(body), fx.secret) {
		t.Fatalf("audit leaked secret material: %d %s", resp.StatusCode, body)
	}
}

func TestM9TenantIsolationAcrossNewResources(t *testing.T) {
	e := newAPIEnv(t, nil)
	ownerA, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, ownerA, "isolationalice", []string{"uri"})

	// Tenant A creates one row in each major M9 resource.
	resp, body := e.request(ownerA, http.MethodPost, "/api/v1/user-groups", map[string]any{"name": "A-Secret-Group"}, withCSRF(e, ownerA))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create group: %d %s", resp.StatusCode, body)
	}
	group := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(ownerA, http.MethodPost, "/api/v1/users/"+fx.userID+"/notes", map[string]any{"body": "A tenant private note"}, withCSRF(e, ownerA))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create note: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(ownerA, http.MethodPost, "/api/v1/subscription-plans", map[string]any{
		"name": "A-Secret-Plan", "access_profile_id": fx.profileID, "formats": []string{"uri"},
	}, withCSRF(e, ownerA))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create plan: %d %s", resp.StatusCode, body)
	}
	plan := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(ownerA, http.MethodPost, "/api/v1/alert-rules", map[string]any{
		"name": "A-Secret-Rule", "category": "resource", "metric": "cpu_percent", "comparator": "gt", "threshold": 99,
	}, withCSRF(e, ownerA))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create rule: %d %s", resp.StatusCode, body)
	}
	rule := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(ownerA, http.MethodPost, "/api/v1/saved-views", map[string]any{
		"resource": "users", "name": "A-Secret-View", "filters": map[string]any{"status": "active"}, "columns": []string{"username"}, "page_size": 25,
	}, withCSRF(e, ownerA))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create saved view: %d %s", resp.StatusCode, body)
	}
	view := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(ownerA, http.MethodPost, "/api/v1/scheduled-jobs", map[string]any{
		"name": "A-Secret-Job", "kind": "alert_eval", "schedule_cron": "*/5 * * * *", "timezone": "UTC", "enabled": true, "payload": map[string]any{},
	}, withCSRF(e, ownerA))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create job: %d %s", resp.StatusCode, body)
	}
	job := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(ownerA, http.MethodPost, "/api/v1/backups", map[string]any{
		"scope": "control_plane", "recovery_key": "tenant-a-recovery-key-1234",
	}, withCSRF(e, ownerA))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create backup: %d %s", resp.StatusCode, body)
	}
	backup := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(ownerA, http.MethodPatch, "/api/v1/system/settings", map[string]any{
		"monitoring_enabled": true, "metrics_retention_days": 11, "alert_eval_interval_seconds": 60, "backup_retention_days": 30, "backup_schedule_cron": "0 2 * * *", "dashboard_refresh_seconds": 45,
	}, withCSRF(e, ownerA))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tenant A settings: %d %s", resp.StatusCode, body)
	}

	// Tenant B owner with identical role but separate scope.
	createTenantOwnerForAPI(t, e, "m9-tenant-b", "m9-owner-b", "m9-owner-b-passphrase-123")
	ownerB := e.newClient()
	resp, body = e.request(ownerB, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"tenant_slug": "m9-tenant-b", "username": "m9-owner-b", "password": "m9-owner-b-passphrase-123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tenant B login: %d %s", resp.StatusCode, body)
	}

	// Lists are scoped: none of tenant A's names/ids appear.
	for _, tc := range []struct {
		path    string
		forbids []string
	}{
		{"/api/v1/user-groups", []string{"A-Secret-Group", group.ID}},
		{"/api/v1/subscription-plans", []string{"A-Secret-Plan", plan.ID}},
		{"/api/v1/alert-rules", []string{"A-Secret-Rule", rule.ID}},
		{"/api/v1/saved-views?resource=users", []string{"A-Secret-View", view.ID}},
		{"/api/v1/scheduled-jobs", []string{"A-Secret-Job", job.ID}},
		{"/api/v1/backups", []string{backup.ID}},
	} {
		resp, body = e.request(ownerB, http.MethodGet, tc.path, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("tenant B GET %s: %d %s", tc.path, resp.StatusCode, body)
		}
		for _, forbidden := range tc.forbids {
			if strings.Contains(string(body), forbidden) {
				t.Fatalf("tenant B GET %s leaked %q: %s", tc.path, forbidden, body)
			}
		}
	}

	resp, body = e.request(ownerB, http.MethodGet, "/api/v1/search?q=isolationalice", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"items":[]`) {
		t.Fatalf("tenant B search leaked tenant A resources: %d %s", resp.StatusCode, body)
	}

	// Direct cross-tenant reads/writes are rejected as not found.
	crossChecks := []struct {
		method string
		path   string
		body   any
		status int
	}{
		{http.MethodGet, "/api/v1/users/" + fx.userID + "/detail", nil, http.StatusNotFound},
		{http.MethodGet, "/api/v1/users/" + fx.userID + "/notes", nil, http.StatusNotFound},
		{http.MethodPost, "/api/v1/users/" + fx.userID + "/notes", map[string]any{"body": "cross-tenant write"}, http.StatusNotFound},
		{http.MethodPatch, "/api/v1/user-groups/" + group.ID, map[string]any{"name": "Hijacked"}, http.StatusNotFound},
		{http.MethodDelete, "/api/v1/user-groups/" + group.ID, nil, http.StatusNotFound},
		{http.MethodPost, "/api/v1/subscription-plans/" + plan.ID + "/apply", map[string]any{"user_id": fx.userID}, http.StatusNotFound},
		{http.MethodPatch, "/api/v1/alert-rules/" + rule.ID, map[string]any{"name": "Hijacked"}, http.StatusNotFound},
		{http.MethodDelete, "/api/v1/saved-views/" + view.ID, nil, http.StatusNotFound},
		{http.MethodPost, "/api/v1/scheduled-jobs/" + job.ID + "/run", nil, http.StatusNotFound},
		{http.MethodGet, "/api/v1/backups/" + backup.ID, nil, http.StatusNotFound},
		{http.MethodPost, "/api/v1/backups/" + backup.ID + "/verify", map[string]any{"recovery_key": "tenant-a-recovery-key-1234"}, http.StatusNotFound},
	}
	for _, check := range crossChecks {
		var opts []func(*http.Request)
		if check.method != http.MethodGet {
			opts = append(opts, withCSRF(e, ownerB))
		}
		resp, body = e.request(ownerB, check.method, check.path, check.body, opts...)
		if resp.StatusCode != check.status {
			t.Fatalf("tenant B %s %s expected %d got %d: %s", check.method, check.path, check.status, resp.StatusCode, body)
		}
	}

	// Tenant B settings are independent (default refresh 30) and dashboard has no tenant A users.
	resp, body = e.request(ownerB, http.MethodGet, "/api/v1/system/settings", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"dashboard_refresh_seconds":30`) || strings.Contains(string(body), `"dashboard_refresh_seconds":45`) {
		t.Fatalf("tenant B settings: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(ownerB, http.MethodGet, "/api/v1/dashboard?range=7d", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"total_users":0`) {
		t.Fatalf("tenant B dashboard: %d %s", resp.StatusCode, body)
	}

	// Tenant A's own resources remain intact after B's attempts.
	resp, body = e.request(ownerA, http.MethodGet, "/api/v1/user-groups", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "A-Secret-Group") {
		t.Fatalf("tenant A group changed: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(ownerA, http.MethodGet, "/api/v1/users/"+fx.userID+"/notes", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "A tenant private note") || strings.Contains(string(body), "cross-tenant write") {
		t.Fatalf("tenant A notes changed: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(ownerA, http.MethodGet, "/api/v1/alert-rules", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "A-Secret-Rule") || strings.Contains(string(body), "Hijacked") {
		t.Fatalf("tenant A rule changed: %d %s", resp.StatusCode, body)
	}
}

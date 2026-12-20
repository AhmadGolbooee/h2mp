package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/testutil"
)

func TestAPIDelegationBoundariesEnforceRoleAndAdminEscalationChecks(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()

	createRole := func(name string, permissions []string) string {
		t.Helper()
		resp, body := e.request(owner, http.MethodPost, "/api/v1/roles", map[string]any{"name": name, "permissions": permissions}, withCSRF(e, owner))
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create role %s status=%d body=%s", name, resp.StatusCode, body)
		}
		var parsed struct {
			ID string `json:"id"`
		}
		testutil.RequireNoError(t, json.Unmarshal(body, &parsed), "decode role id")
		return parsed.ID
	}
	createAdminClient := func(username string, roleIDs []string, password string) *http.Client {
		t.Helper()
		resp, body := e.request(owner, http.MethodPost, "/api/v1/admins", map[string]any{"username": username, "role_ids": roleIDs}, withCSRF(e, owner))
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create admin %s status=%d body=%s", username, resp.StatusCode, body)
		}
		var created struct {
			OneTimePassword string `json:"one_time_password"`
		}
		testutil.RequireNoError(t, json.Unmarshal(body, &created), "decode created admin")
		client := e.newClient()
		resp, body = e.request(client, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": username, "password": created.OneTimePassword})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("login %s status=%d body=%s", username, resp.StatusCode, body)
		}
		resp, body = e.request(client, http.MethodPost, "/api/v1/auth/password/change", map[string]string{
			"current_password": created.OneTimePassword, "new_password": password,
		}, withCSRF(e, client))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("change password %s status=%d body=%s", username, resp.StatusCode, body)
		}
		return client
	}

	roleManagerRole := createRole("API Role Manager", []string{"role:write"})
	roleManager := createAdminClient("api-role-manager", []string{roleManagerRole}, "api-role-manager-passphrase")
	resp, body := e.request(roleManager, http.MethodPost, "/api/v1/roles", map[string]any{
		"name": "API Escalated", "permissions": []string{"role:write", "admin:write"},
	}, withCSRF(e, roleManager))
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	resp, body = e.request(roleManager, http.MethodPatch, "/api/v1/roles/"+roleManagerRole, map[string]any{
		"permissions": []string{"role:write", "admin:write"},
	}, withCSRF(e, roleManager))
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	resp, body = e.request(roleManager, http.MethodGet, "/api/v1/auth/me", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("role manager me status=%d body=%s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), `"admin:write"`) {
		t.Fatalf("role manager me includes admin:write: %s", body)
	}
	resp, body = e.request(roleManager, http.MethodPost, "/api/v1/roles", map[string]any{
		"name": "API Authorized Subrole", "permissions": []string{"role:write"},
	}, withCSRF(e, roleManager))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("authorized role delegation status=%d body=%s", resp.StatusCode, body)
	}

	// Admin role assignment beyond authority is rejected; within authority works.
	rolesResp, rolesBody := e.request(owner, http.MethodGet, "/api/v1/roles", nil)
	if rolesResp.StatusCode != http.StatusOK {
		t.Fatalf("list roles status=%d body=%s", rolesResp.StatusCode, rolesBody)
	}
	var roles struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	testutil.RequireNoError(t, json.Unmarshal(rolesBody, &roles), "decode roles")
	var ownerRoleID string
	for _, role := range roles.Items {
		if role.Name == "Owner" {
			ownerRoleID = role.ID
		}
	}
	delegatorRole := createRole("API Delegated Admin", []string{"admin:write", "admin:list"})
	delegator := createAdminClient("api-delegator", []string{delegatorRole}, "api-delegator-passphrase")
	resp, body = e.request(delegator, http.MethodPost, "/api/v1/admins", map[string]any{
		"username": "api-escalated-owner", "role_ids": []string{ownerRoleID},
	}, withCSRF(e, delegator))
	expectProblem(t, resp, body, http.StatusForbidden, "forbidden")
	resp, body = e.request(delegator, http.MethodPost, "/api/v1/admins", map[string]any{
		"username": "api-delegated-peer", "role_ids": []string{delegatorRole},
	}, withCSRF(e, delegator))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("authorized admin delegation status=%d body=%s", resp.StatusCode, body)
	}
}

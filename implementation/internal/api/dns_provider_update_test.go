package api_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestUpdateDNSProviderRotatesCredentialsWithoutLeakingSecrets(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	resp, body := e.request(owner, http.MethodPost, "/api/v1/dns-providers", map[string]any{
		"name": "wizard-cf", "type": "cloudflare",
		"credentials": map[string]any{"api_token": "old-cf-token"},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create dns provider: %d %s", resp.StatusCode, body)
	}
	created := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/dns-providers/"+created.ID, map[string]any{
		"name": "wizard-cf-renamed", "type": "cloudflare",
		"credentials": map[string]any{"api_token": "rotated-cf-token"},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update dns provider: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), "rotated-cf-token") || strings.Contains(string(body), "old-cf-token") {
		t.Fatalf("dns provider update response leaked token: %s", body)
	}
	updated := decodeBody[struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Status string `json:"status"`
	}](t, body)
	if updated.ID != created.ID || updated.Name != "wizard-cf-renamed" || updated.Status != "active" {
		t.Fatalf("unexpected updated provider: %+v", updated)
	}
	// Empty token is rejected and leaves the stored provider untouched.
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/dns-providers/"+created.ID, map[string]any{
		"credentials": map[string]any{"api_token": ""},
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodGet, "/api/v1/dns-providers/"+created.ID, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "wizard-cf-renamed") {
		t.Fatalf("provider not preserved after rejected update: %d %s", resp.StatusCode, body)
	}
}

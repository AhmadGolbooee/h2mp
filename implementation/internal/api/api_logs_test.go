package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/api"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/logging"
	"h2mp.local/h2mp/internal/testutil"
)

func TestAPILogsNeverContainSecrets(t *testing.T) {
	var logBuf bytes.Buffer
	e := newAPIEnv(t, func(ac *api.Config, _ *app.Config) {
		logger, err := logging.New(&logBuf, logging.Options{Service: "h2mp-server", Version: "test"})
		testutil.RequireNoError(t, err, "logger")
		ac.Logger = logger
	})
	owner, ownerPassword := e.loggedInOwner()
	csrfBefore := e.csrfCookie(owner)
	if csrfBefore == "" {
		t.Fatal("missing csrf cookie")
	}
	const wrongPasswordCanary = "WRONG_PASSWORD_CANARY_77aa"
	anon := e.newClient()
	resp, body := e.request(anon, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "owner", "password": wrongPasswordCanary})
	expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")

	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", map[string]any{"name": "log-role", "permissions": []string{"server:read"}}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create role status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/auth/totp/setup", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("totp setup status=%d body=%s", resp.StatusCode, body)
	}
	totpSetup := decodeBody[map[string]string](t, body)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/api-keys", map[string]any{"name": "log-key", "scopes": []string{"admin:list"}}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create api key status=%d body=%s", resp.StatusCode, body)
	}
	keyResp := decodeBody[struct {
		Key string `json:"key"`
	}](t, body)
	resp, body = e.request(owner, http.MethodGet, "/api/v1/audit-events?limit=5", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("audit status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/auth/logout", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout status=%d body=%s", resp.StatusCode, body)
	}
	logText := logBuf.String()
	if !strings.Contains(logText, `"http_request"`) {
		t.Fatalf("expected structured request logs, got %q", logText)
	}
	secrets := []string{e.boot.OneTimePassword, ownerPassword, wrongPasswordCanary, totpSetup["secret_base32"], keyResp.Key, csrfBefore}
	for _, secret := range secrets {
		if secret == "" {
			t.Fatal("empty secret canary")
		}
		if strings.Contains(logText, secret) {
			t.Fatalf("secret canary leaked into logs: %s", secret)
		}
	}
	// Every log line is valid JSON.
	for _, line := range strings.Split(strings.TrimSpace(logText), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			t.Fatalf("log line is not JSON: %q (%v)", line, err)
		}
	}
}

package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"h2mp.local/h2mp/internal/api"
	"h2mp.local/h2mp/internal/app"
)

func TestM13StepUpRequiredForSensitiveAPIAndReauthenticates(t *testing.T) {
	e := newAPIEnv(t, nil)
	_, password := e.loggedInOwner()
	fresh := e.newClient()
	resp, body := e.request(fresh, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "owner", "password": password})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("fresh login status=%d body=%s", resp.StatusCode, body)
	}
	planBody := map[string]any{"artifact_id": "missing-artifact", "canary_percent": 10}
	resp, body = e.request(fresh, http.MethodPost, "/api/v1/updates/plans", planBody, withCSRF(e, fresh))
	expectProblem(t, resp, body, http.StatusForbidden, "step_up_required")
	// Wrong password does not grant step-up.
	resp, body = e.request(fresh, http.MethodPost, "/api/v1/auth/step-up", map[string]string{"current_password": "wrong-password"}, withCSRF(e, fresh))
	expectProblem(t, resp, body, http.StatusUnauthorized, "unauthenticated")
	// Correct password grants step-up and the sensitive route proceeds past the gate.
	resp, body = e.request(fresh, http.MethodPost, "/api/v1/auth/step-up", map[string]string{"current_password": password}, withCSRF(e, fresh))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "step_up_expires_at") {
		t.Fatalf("step-up status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = e.request(fresh, http.MethodPost, "/api/v1/updates/plans", planBody, withCSRF(e, fresh))
	if resp.StatusCode == http.StatusForbidden && strings.Contains(string(body), "step_up_required") {
		t.Fatalf("step-up did not satisfy gate: %s", body)
	}
}

func TestM13NotificationChannelDeliveryAPIAndSecretRedaction(t *testing.T) {
	e := newAPIEnv(t, func(_ *api.Config, appCfg *app.Config) {
		appCfg.NotificationAllowLocal = true
	})
	owner, _ := e.loggedInOwner()
	var mu sync.Mutex
	var gotBody []byte
	var gotSignature string
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		gotBody = body
		gotSignature = r.Header.Get("X-H2MP-Signature")
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer sink.Close()
	secret := "m13-webhook-signing-secret"
	resp, body := e.request(owner, http.MethodPost, "/api/v1/notification-channels", map[string]any{
		"name": "local sink", "type": "webhook", "config": map[string]any{"url": sink.URL},
		"secret": secret, "min_severity": "info",
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create channel status=%d body=%s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), secret) {
		t.Fatal("channel secret leaked in API response")
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
		t.Fatalf("decode channel: %v %s", err, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/notification-channels/"+created.ID+"/test", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("test channel status=%d body=%s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), secret) {
		t.Fatal("channel secret leaked in test response")
	}
	mu.Lock()
	deliveredBody, signature := gotBody, gotSignature
	mu.Unlock()
	if len(deliveredBody) == 0 || !strings.Contains(string(deliveredBody), `"test":true`) || !strings.HasPrefix(signature, "sha256=") {
		t.Fatalf("sink did not receive signed test delivery: body=%s signature=%q", deliveredBody, signature)
	}
	// Private target is rejected at API validation.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/notification-channels", map[string]any{
		"name": "private", "type": "webhook", "config": map[string]any{"url": "https://10.0.0.5/hook"},
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodGet, "/api/v1/notification-channels/"+created.ID+"/deliveries", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"delivered"`) {
		t.Fatalf("delivery history status=%d body=%s", resp.StatusCode, body)
	}
}

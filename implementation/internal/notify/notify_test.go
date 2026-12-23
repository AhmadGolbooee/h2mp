package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestValidateWebhookURLRejectsSSRFAndUnsafeSchemes(t *testing.T) {
	cases := []string{
		"http://example.com/hook",
		"https://127.0.0.1/hook",
		"https://10.0.0.5/hook",
		"https://169.254.169.254/latest/meta-data",
		"https://user:pass@example.com/hook",
		"https://localhost/hook",
		"file:///etc/passwd",
	}
	for _, raw := range cases {
		if err := ValidateWebhookURL(raw, false); err == nil {
			t.Fatalf("expected rejection for %q", raw)
		}
	}
	if err := ValidateWebhookURL("https://93.184.216.34/hook", false); err != nil {
		t.Fatalf("public https target rejected: %v", err)
	}
	if err := ValidateWebhookURL("http://127.0.0.1:8080/hook", true); err != nil {
		t.Fatalf("explicit loopback test sink rejected: %v", err)
	}
}

func TestDeliverWebhookSignsPayloadAndRejectsRedirectsAndErrors(t *testing.T) {
	var gotBody []byte
	var gotSignature, gotTimestamp string
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		gotSignature = r.Header.Get("X-H2MP-Signature")
		gotTimestamp = r.Header.Get("X-H2MP-Timestamp")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer sink.Close()
	payload := []byte(`{"test":true}`)
	secret := []byte("test-secret")
	status, err := DeliverWebhook(context.Background(), sink.URL, payload, secret, true, 2*time.Second)
	if err != nil || status != http.StatusNoContent {
		t.Fatalf("deliver: status=%d err=%v", status, err)
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(gotTimestamp))
	_, _ = mac.Write([]byte("."))
	_, _ = mac.Write(payload)
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if gotSignature != want {
		t.Fatalf("signature=%q want %q", gotSignature, want)
	}
	if string(gotBody) != string(payload) {
		t.Fatalf("body=%q", gotBody)
	}

	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, sink.URL, http.StatusFound)
	}))
	defer redirect.Close()
	if _, err := DeliverWebhook(context.Background(), redirect.URL, payload, secret, true, 2*time.Second); err == nil {
		t.Fatal("redirect was followed instead of rejected")
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer failing.Close()
	status, err = DeliverWebhook(context.Background(), failing.URL, payload, secret, true, 2*time.Second)
	if err == nil || status != http.StatusInternalServerError || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("expected HTTP 500 failure, status=%d err=%v", status, err)
	}
}

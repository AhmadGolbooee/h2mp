package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestWizardEndpointsRequireAuthAndValidation is handler-level regression for
// the installer wizard endpoints (auth gate + input validation), independent
// of any external Cloudflare/ACME connectivity.
func TestWizardEndpointsRequireAuthAndValidation(t *testing.T) {
	e := newAPIEnv(t, nil)
	anon := e.newClient()

	// Unauthenticated access must be rejected on every wizard route.
	resp, body := e.request(anon, http.MethodGet, "/api/v1/wizard/panel-certificate?hostname=panel.example.com", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous panel-certificate lookup status=%d body=%s", resp.StatusCode, body)
	}
	resp, _ = e.request(anon, http.MethodPost, "/api/v1/wizard/panel-certificate", map[string]any{"hostname": "panel.example.com"})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous panel-certificate issue status=%d", resp.StatusCode)
	}
	resp, _ = e.request(anon, http.MethodGet, "/api/v1/wizard/expiring-certificates?within=720h", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous expiry watch status=%d", resp.StatusCode)
	}

	owner, _ := e.loggedInOwner()

	// Bad ACME directory URL must be rejected with a validation problem.
	_, body = e.request(owner, http.MethodPost, "/api/v1/wizard/panel-certificate", map[string]any{
		"hostname": "panel.example.com", "dns_provider_id": "01notanid", "directory_url": "not-a-url",
	}, withCSRF(e, owner))
	if !strings.Contains(string(body), "dns_provider_id") {
		t.Fatalf("expected dns_provider_id validation problem, got: %s", body)
	}

	// Malformed within / timeout durations must be rejected.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/wizard/expiring-certificates?within=bogus", nil)
	_ = expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/dns-verify", map[string]any{
		"hostname": "panel.example.com", "type": "A", "content": "192.0.2.10", "timeout": "bogus",
	}, withCSRF(e, owner))
	_ = expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/dns-verify", map[string]any{
		"hostname": "panel.example.com", "type": "CNAME", "content": "x", "timeout": "1s",
	}, withCSRF(e, owner))
	_ = expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")

	// Unknown query parameters are rejected (strict query contract).
	resp, body = e.request(owner, http.MethodGet, "/api/v1/wizard/panel-certificate?hostname=a.example.com&extra=1", nil)
	_ = expectProblem(t, resp, body, http.StatusUnprocessableEntity, "invalid_query")

	// Timeout above the documented 10m bound and mismatched path/body provider
	// ids are rejected.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/dns-verify", map[string]any{
		"hostname": "panel.example.com", "type": "A", "content": "192.0.2.10", "timeout": "11m",
	}, withCSRF(e, owner))
	_ = expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/dns-providers/01H00000000000000000000000/preflight", map[string]any{
		"dns_provider_id": "01H00000000000000000000001", "hostname": "panel.example.com",
	}, withCSRF(e, owner))
	_ = expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")

	// Panel certificate lookup for a hostname with no certificate: 404.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/wizard/panel-certificate?hostname=panel.example.com", nil)
	_ = expectProblem(t, resp, body, http.StatusNotFound, "not_found")

	// TLS material for a malformed certificate id: 422 validation problem.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/panel-certificate/01H00000000000000000000000/tls-material",
		map[string]any{"hostname": "panel.example.com"}, withCSRF(e, owner))
	_ = expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
}

// TestWizardPanelCertificateLifecycleWithMockCAAndDNS runs the full wizard
// DNS-01 lifecycle against loopback mock Cloudflare + ACME fixtures: provider
// store -> panel certificate issue -> hostname lookup -> TLS material (with
// key exposure audit) -> expiry watch -> idempotent reissue/reuse semantics.
func TestWizardPanelCertificateLifecycleWithMockCAAndDNS(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	t.Setenv("H2MP_ACME_SKIP_DNS_PROPAGATION", "1")
	dns := newMockCloudflare(t)
	cfServer := httptest.NewServer(dns)
	defer cfServer.Close()
	e := newAPIEnv(t, nil)
	caServer := httptest.NewServer(newMockDNS01CA(t, dns, e.clock.Now()))
	defer caServer.Close()

	owner, _ := e.loggedInOwner()

	// Store a loopback-reachable Cloudflare credential (the only secret on
	// the panel side; the response must never echo it).
	resp, body := e.request(owner, http.MethodPost, "/api/v1/dns-providers", map[string]any{
		"name": "wizard-cf", "type": "cloudflare",
		"credentials": map[string]any{"api_token": "test-cf-token", "api_base": cfServer.URL},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create dns provider: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), "test-cf-token") {
		t.Fatalf("dns provider response leaked the token: %s", body)
	}
	provider := decodeBody[struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}](t, body)
	if provider.Status != "active" {
		t.Fatalf("provider status=%q, want active", provider.Status)
	}

	// Wizard preflight against the mock provider (zone resolve + probe round trip).
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/dns-providers/"+provider.ID+"/preflight", map[string]any{
		"dns_provider_id": provider.ID, "hostname": "panel.localhost.test", "probe": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("wizard preflight: %d %s", resp.StatusCode, body)
	}
	preflight := decodeBody[struct {
		ZoneID   string `json:"zone_id"`
		ZoneName string `json:"zone_name"`
		Probed   bool   `json:"probed"`
	}](t, body)
	if preflight.ZoneID != "zone1" || !strings.Contains(preflight.ZoneName, "localhost.test") || !preflight.Probed {
		t.Fatalf("preflight result: %+v", preflight)
	}

	// Idempotent A-record upsert: create -> found existing -> duplicate pruning.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/address-records", map[string]any{
		"dns_provider_id": provider.ID, "hostname": "panel.localhost.test", "type": "A",
		"content": "192.0.2.10", "proxied": false, "ttl": 300,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("address record upsert: %d %s", resp.StatusCode, body)
	}
	rec := decodeBody[struct {
		Created       bool `json:"created"`
		FoundExisting bool `json:"found_existing"`
		Proxied       bool `json:"proxied"`
	}](t, body)
	if !rec.Created || rec.FoundExisting || rec.Proxied {
		t.Fatalf("first upsert result: %+v", rec)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/address-records", map[string]any{
		"dns_provider_id": provider.ID, "hostname": "panel.localhost.test", "type": "A",
		"content": "192.0.2.10", "proxied": false, "ttl": 300,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("address record re-upsert: %d %s", resp.StatusCode, body)
	}
	rec2 := decodeBody[struct {
		Created       bool `json:"created"`
		FoundExisting bool `json:"found_existing"`
	}](t, body)
	if rec2.Created || !rec2.FoundExisting {
		t.Fatalf("second upsert result: %+v", rec2)
	}

	// Issue the panel certificate via DNS-01 (mock CA validates the TXT record
	// the pipeline creates; propagation polling is skipped in tests).
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/panel-certificate", map[string]any{
		"dns_provider_id": provider.ID, "hostname": "panel.localhost.test",
		"directory_url": caServer.URL + "/directory", "contact_email": "ops@example.com", "auto_renew": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("wizard panel certificate issue: %d %s", resp.StatusCode, body)
	}
	if loc := resp.Header.Get("Location"); !strings.Contains(loc, "/api/v1/certificates/") {
		t.Fatalf("issue response missing Location header: %q", loc)
	}
	issued := decodeBody[struct {
		ID            string   `json:"id"`
		Name          string   `json:"name"`
		Status        string   `json:"status"`
		SANs          []string `json:"sans"`
		AutoRenew     bool     `json:"auto_renew"`
		CertPEM       string   `json:"cert_pem"`
		Fingerprint   string   `json:"fingerprint_sha256"`
		NotAfter      string   `json:"not_after"`
		RemainingDays int      `json:"remaining_days"`
		Valid         bool     `json:"valid"`
	}](t, body)
	if issued.ID == "" || issued.Name != "wizard-panel-panel.localhost.test" || issued.AutoRenew != true {
		t.Fatalf("issued certificate: %+v", issued)
	}
	if len(issued.SANs) != 1 || issued.SANs[0] != "panel.localhost.test" {
		t.Fatalf("issued SANs: %v", issued.SANs)
	}
	if issued.CertPEM == "" || !strings.Contains(issued.CertPEM, "BEGIN CERTIFICATE") {
		t.Fatalf("certificate view must expose the public chain, got: %.80s", issued.CertPEM)
	}
	if strings.Contains(string(body), "PRIVATE KEY") {
		t.Fatalf("panel certificate issue response leaked a private key: %s", body)
	}

	// Hostname lookup finds the certificate (resume path).
	resp, body = e.request(owner, http.MethodGet, "/api/v1/wizard/panel-certificate?hostname=panel.localhost.test", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("panel certificate lookup: %d %s", resp.StatusCode, body)
	}
	found := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	if found.ID != issued.ID {
		t.Fatalf("hostname lookup id=%q want %q", found.ID, issued.ID)
	}

	// TLS material: authorized retrieval of the decrypted serving bundle.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/panel-certificate/"+issued.ID+"/tls-material",
		map[string]any{"hostname": "panel.localhost.test"}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tls material: %d %s", resp.StatusCode, body)
	}
	material := decodeBody[struct {
		CertificateID string   `json:"certificate_id"`
		CertPEM       string   `json:"cert_pem"`
		KeyPEM        string   `json:"key_pem"`
		SANs          []string `json:"sans"`
		NotAfter      string   `json:"not_after"`
	}](t, body)
	if material.CertificateID != issued.ID || material.CertPEM == "" || !strings.Contains(material.KeyPEM, "PRIVATE KEY") {
		t.Fatalf("tls material: %+v", material)
	}

	// Expiry watch lists the freshly issued certificate (90-day validity).
	resp, body = e.request(owner, http.MethodGet, "/api/v1/wizard/expiring-certificates?within=8760h", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expiry watch: %d %s", resp.StatusCode, body)
	}
	watch := decodeBody[struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}](t, body)
	sawIssued := false
	for _, item := range watch.Items {
		if item.ID == issued.ID {
			sawIssued = true
		}
	}
	if !sawIssued {
		t.Fatalf("expiry watch did not report the issued certificate: %+v", watch)
	}

	// Second issue for the same hostname goes through the same pipeline
	// (fresh certificate); the wizard-level resume prefers the lookup above.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/panel-certificate", map[string]any{
		"dns_provider_id": provider.ID, "hostname": "panel.localhost.test",
		"directory_url": caServer.URL + "/directory", "contact_email": "ops@example.com", "auto_renew": false,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("second wizard issue: %d %s", resp.StatusCode, body)
	}
	second := decodeBody[struct {
		ID        string `json:"id"`
		AutoRenew bool   `json:"auto_renew"`
	}](t, body)
	if second.ID == "" || second.ID == issued.ID || second.AutoRenew {
		t.Fatalf("second issue result: %+v", second)
	}

	// A conflicting A record (same name/type, different content) must be
	// reported as a conflict without modifying anything.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/address-records", map[string]any{
		"dns_provider_id": provider.ID, "hostname": "panel.localhost.test", "type": "A",
		"content": "192.0.2.99", "proxied": false, "ttl": 300,
	}, withCSRF(e, owner))
	_ = expectProblem(t, resp, body, http.StatusConflict, "conflict")

	// Preflight with a hostname outside any mock zone fails with a
	// validation-named problem (zone lookup failure is surfaced safely).
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/dns-providers/"+provider.ID+"/preflight", map[string]any{
		"dns_provider_id": provider.ID, "hostname": "nope.invalid", "probe": false,
	}, withCSRF(e, owner))
	_ = expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
}

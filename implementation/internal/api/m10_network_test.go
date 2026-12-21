package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/core"
)

func TestM10CertificatesImportGenerateVerifyAndAssignment(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, owner, "m10cert", []string{"uri"})

	// Generate a server certificate whose SAN matches the instance config.
	resp, body := e.request(owner, http.MethodPost, "/api/v1/certificates/generate", map[string]any{
		"name": "M10 generated", "sans": []string{"vpn.example.com"}, "auto_renew": false,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated || strings.Contains(string(body), "key_pem") || strings.Contains(string(body), "private") {
		t.Fatalf("generate cert: %d %s", resp.StatusCode, body)
	}
	generated := decodeBody[struct {
		ID                string `json:"id"`
		FingerprintSHA256 string `json:"fingerprint_sha256"`
		Verification      string `json:"verification_status"`
	}](t, body)
	if generated.ID == "" || generated.FingerprintSHA256 == "" || generated.Verification != "valid" {
		t.Fatalf("generated cert: %+v", generated)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/certificates", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), generated.ID) || strings.Contains(string(body), "key_ciphertext") {
		t.Fatalf("list certificates: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/certificates/"+generated.ID+"/verify", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"valid":true`) || !strings.Contains(string(body), `"key_match":true`) {
		t.Fatalf("verify cert: %d %s", resp.StatusCode, body)
	}

	// Import a fresh ECDSA bundle and verify one-time private-key handling.
	now := e.clock.Now().UTC()
	material, err := core.GenerateSelfSigned([]string{"vpn.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/certificates/import", map[string]any{
		"name": "M10 imported", "cert_pem": material.CertPEM, "key_pem": material.KeyPEM,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated || strings.Contains(string(body), material.KeyPEM) || strings.Contains(string(body), "key_pem") {
		t.Fatalf("import cert: %d %s", resp.StatusCode, body)
	}
	imported := decodeBody[struct {
		ID     string `json:"id"`
		Origin string `json:"origin"`
	}](t, body)
	if imported.ID == "" || imported.Origin != "imported" {
		t.Fatalf("imported cert: %+v", imported)
	}
	// Wrong key / invalid PEM rejected without leaking input.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/certificates/import", map[string]any{
		"name": "bad", "cert_pem": material.CertPEM, "key_pem": "not a key",
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/certificates/import", map[string]any{
		"name": "bad", "cert_pem": "not a cert", "key_pem": material.KeyPEM,
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")

	// Preview and assign the generated certificate to the instance.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/certificates/"+generated.ID+"/assignment/preview", map[string]any{"instance_id": fx.instanceID}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"compatible":true`) || !strings.Contains(string(body), `"changes_certificate":true`) {
		t.Fatalf("assignment preview: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/certificates/"+generated.ID+"/assign", map[string]any{"instance_id": fx.instanceID, "confirm": true}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted || !strings.Contains(string(body), `"status":"queued"`) {
		t.Fatalf("assign cert: %d %s", resp.StatusCode, body)
	}
	var accepted struct {
		OperationID string `json:"operation_id"`
	}
	if err := json.Unmarshal(body, &accepted); err != nil || accepted.OperationID == "" {
		t.Fatalf("assign response: %s", body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/instances/"+fx.instanceID+"/config/revisions", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), generated.FingerprintSHA256) {
		t.Fatalf("certificate config revision: %d %s", resp.StatusCode, body)
	}
	var revisions struct {
		Revisions []struct {
			Generation   int64  `json:"generation"`
			ConfigSHA256 string `json:"config_sha256"`
			Certificate  struct {
				FingerprintSHA256 string `json:"fingerprint_sha256"`
			} `json:"certificate"`
		} `json:"revisions"`
	}
	if err := json.Unmarshal(body, &revisions); err != nil || len(revisions.Revisions) < 2 {
		t.Fatalf("decode config revisions: %v %s", err, body)
	}
	// Certificate-only revision must keep the rendered config hash (Core mtime
	// hot-reload path) while changing the certificate fingerprint.
	var oldSHA, newSHA, oldFP, newFP string
	for _, rev := range revisions.Revisions {
		if rev.Generation == 1 {
			oldSHA, oldFP = rev.ConfigSHA256, rev.Certificate.FingerprintSHA256
		}
		if rev.Generation == 2 {
			newSHA, newFP = rev.ConfigSHA256, rev.Certificate.FingerprintSHA256
		}
	}
	if oldSHA == "" || oldSHA != newSHA || newFP != generated.FingerprintSHA256 || oldFP == newFP {
		t.Fatalf("certificate-only revision hash mismatch: old=%s/%s new=%s/%s", oldSHA, oldFP, newSHA, newFP)
	}
	// Confirmation is mandatory.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/certificates/"+generated.ID+"/assign", map[string]any{"instance_id": fx.instanceID}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
}

func TestM10FirewallRulesPortsAndHoppingLifecycle(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, owner, "m10ops", []string{"uri"})

	// Create a managed accept rule and inspect the deterministic plan.
	resp, body := e.request(owner, http.MethodPost, "/api/v1/firewall-rules", map[string]any{
		"rule_group": "m10", "description": "core listener", "priority": 100, "family": "ipv4", "protocol": "udp",
		"port_start": 24443, "port_end": 24443, "action": "accept", "enabled": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated || strings.Contains(string(body), "nft ") {
		t.Fatalf("create firewall rule: %d %s", resp.StatusCode, body)
	}
	rule := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodGet, "/api/v1/firewall", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "table inet h2mp") || !strings.Contains(string(body), "udp dport 24443 accept") || !strings.Contains(string(body), `"actual_known":false`) {
		t.Fatalf("firewall plan: %d %s", resp.StatusCode, body)
	}
	// Raw nft/drop is not representable through the typed managed API.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/firewall-rules", map[string]any{
		"rule_group": "bad", "description": "bad", "family": "ipv4", "protocol": "udp", "port_start": 1, "port_end": 1, "action": "drop", "enabled": true,
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/firewall-rules", map[string]any{
		"rule_group": "bad", "description": "bad", "family": "ipv4", "protocol": "udp", "port_start": 1, "port_end": 1, "action": "redirect", "enabled": true,
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	// Apply requires explicit confirmation and returns the operations task.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/firewall/apply", map[string]any{}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/firewall/apply", map[string]any{"confirm": true}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted || !strings.Contains(string(body), `"status":"queued"`) {
		t.Fatalf("apply firewall: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/firewall/observe", map[string]any{}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("observe firewall: %d %s", resp.StatusCode, body)
	}

	// Port inventory: reserve, conflict, check, release.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/ports", map[string]any{
		"instance_id": fx.instanceID, "protocol": "udp", "purpose": "core", "port_start": 30000, "port_end": 30005,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("allocate port: %d %s", resp.StatusCode, body)
	}
	alloc := decodeBody[struct {
		ID          string `json:"id"`
		PortEnd     int    `json:"port_end"`
		CheckStatus string `json:"check_status"`
	}](t, body)
	if alloc.ID == "" || alloc.PortEnd != 30005 || alloc.CheckStatus != "unknown" {
		t.Fatalf("port allocation: %+v", alloc)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/ports", map[string]any{
		"protocol": "udp", "purpose": "core", "port_start": 30002, "port_end": 30003,
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusConflict, "conflict")
	resp, body = e.request(owner, http.MethodGet, "/api/v1/ports?instance_id="+fx.instanceID, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), alloc.ID) {
		t.Fatalf("list ports: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/ports/"+alloc.ID+"/check", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("check port: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/ports/"+alloc.ID, nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("release port: %d %s", resp.StatusCode, body)
	}

	resp, body = e.request(owner, http.MethodDelete, "/api/v1/firewall-rules/"+rule.ID, nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete firewall rule: %d %s", resp.StatusCode, body)
	}
}

func TestM10HoppingLifecycle(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, owner, "m10hop", []string{"uri"})

	// Hopping profile: create, preview, apply, disable, rollback conflict.
	resp, body := e.request(owner, http.MethodPost, "/api/v1/hopping-profiles", map[string]any{
		"name": "M10 hop", "instance_id": fx.instanceID, "port_start": 20000, "port_end": 20010,
		"interval_mode": "fixed", "interval_seconds": 30, "enabled": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create hopping: %d %s", resp.StatusCode, body)
	}
	profile := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/hopping-profiles/"+profile.ID+"/preview", nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"base_port":24443`) || !strings.Contains(string(body), "redirect") {
		t.Fatalf("preview hopping: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/hopping-profiles/"+profile.ID+"/apply", map[string]any{"confirm": true}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("apply hopping: %d %s", resp.StatusCode, body)
	}
	// A second mutation against the same server target is deliberately rejected
	// while the apply operation is still active.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/hopping-profiles/"+profile.ID+"/disable", map[string]any{"confirm": true}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusConflict, "conflict")
	resp, body = e.request(owner, http.MethodDelete, "/api/v1/hopping-profiles/"+profile.ID, nil, withCSRF(e, owner))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete hopping: %d %s", resp.StatusCode, body)
	}
}

func TestM10HoppingDisable(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	fx := setupM8Fixture(t, e, owner, "m10hopdisable", []string{"uri"})
	resp, body := e.request(owner, http.MethodPost, "/api/v1/hopping-profiles", map[string]any{
		"name": "M10 disable hop", "instance_id": fx.instanceID, "port_start": 21000, "port_end": 21005,
		"interval_mode": "random", "min_interval_seconds": 15, "max_interval_seconds": 45, "enabled": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create hopping: %d %s", resp.StatusCode, body)
	}
	profile := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/hopping-profiles/"+profile.ID+"/disable", map[string]any{"confirm": true}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("disable hopping: %d %s", resp.StatusCode, body)
	}
}

func TestM10ACMEInputValidationAndCertificateRedaction(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	// Plain HTTP non-loopback directory URLs are rejected.
	resp, body := e.request(owner, http.MethodPost, "/api/v1/acme-accounts", map[string]any{
		"name": "bad", "directory_url": "http://example.com/directory", "contact_email": "ops@example.com",
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/acme-accounts", map[string]any{
		"name": "staging", "directory_url": "https://acme-staging-v02.api.letsencrypt.org/directory", "contact_email": "ops@example.com",
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated || strings.Contains(string(body), "account_key") || strings.Contains(string(body), "PRIVATE KEY") {
		t.Fatalf("create ACME account: %d %s", resp.StatusCode, body)
	}
	account := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodGet, "/api/v1/acme-accounts", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), account.ID) || strings.Contains(string(body), "PRIVATE KEY") {
		t.Fatalf("list ACME accounts: %d %s", resp.StatusCode, body)
	}
	// Wildcard/HTTP-01 invalid domain returns 422 before any network call.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/certificates/acme/issue", map[string]any{
		"name": "wild", "account_id": account.ID, "domains": []string{"*.example.com"}, "http01_listen": ":80",
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	// Malformed cert import remains a validation error, not an oracle.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/certificates/import", map[string]any{
		"name": "none", "cert_pem": "-----BEGIN CERTIFICATE-----\nbm90LWEtY2VydA==\n-----END CERTIFICATE-----", "key_pem": "x",
	}, withCSRF(e, owner))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
}

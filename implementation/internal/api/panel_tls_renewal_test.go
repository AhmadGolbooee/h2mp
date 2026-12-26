package api_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/api"
	"h2mp.local/h2mp/internal/app"
)

func TestWizardPanelCertificateRenewalRefreshesPanelTLSFiles(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	t.Setenv("H2MP_ACME_SKIP_DNS_PROPAGATION", "1")
	dns := newMockCloudflare(t)
	cfServer := httptest.NewServer(dns)
	defer cfServer.Close()
	dir := t.TempDir()
	certPath := filepath.Join(dir, "panel.crt")
	keyPath := filepath.Join(dir, "panel.key")
	e := newAPIEnv(t, func(_ *api.Config, appCfg *app.Config) {
		appCfg.PanelTLSCertPath = certPath
		appCfg.PanelTLSKeyPath = keyPath
	})
	caServer := httptest.NewServer(newMockDNS01CA(t, dns, e.clock.Now()))
	defer caServer.Close()
	owner, _ := e.loggedInOwner()

	resp, body := e.request(owner, http.MethodPost, "/api/v1/dns-providers", map[string]any{
		"name": "wizard-cf", "type": "cloudflare",
		"credentials": map[string]any{"api_token": "test-cf-token", "api_base": cfServer.URL},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create dns provider: %d %s", resp.StatusCode, body)
	}
	provider := decodeBody[struct {
		ID string `json:"id"`
	}](t, body)
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/panel-certificate", map[string]any{
		"dns_provider_id": provider.ID, "hostname": "panel.localhost.test",
		"directory_url": caServer.URL + "/directory", "contact_email": "ops@example.com", "auto_renew": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("issue panel certificate: %d %s", resp.StatusCode, body)
	}
	issued := decodeBody[struct {
		ID          string `json:"id"`
		Fingerprint string `json:"fingerprint_sha256"`
	}](t, body)

	renew := func() (string, string) {
		t.Helper()
		resp, body := e.request(owner, http.MethodPost, "/api/v1/certificates/"+issued.ID+"/renew",
			map[string]any{"challenge": "dns01"}, withCSRF(e, owner))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("renew panel certificate: %d %s", resp.StatusCode, body)
		}
		if strings.Contains(string(body), "PRIVATE KEY") {
			t.Fatalf("renew response leaked private key material")
		}
		renewed := decodeBody[struct {
			Certificate struct {
				Fingerprint string `json:"fingerprint_sha256"`
				CertPEM     string `json:"cert_pem"`
			} `json:"certificate"`
		}](t, body)
		return renewed.Certificate.Fingerprint, renewed.Certificate.CertPEM
	}

	firstFP, firstPEM := renew()
	if firstFP == issued.Fingerprint {
		t.Fatal("renewal did not issue a fresh certificate")
	}
	if got, err := os.ReadFile(certPath); err != nil || string(got) != firstPEM {
		t.Fatalf("panel certificate file not refreshed after renewal: err=%v", err)
	}
	if got, err := os.ReadFile(keyPath); err != nil || !strings.Contains(string(got), "PRIVATE KEY") {
		t.Fatalf("panel key file not refreshed after renewal: err=%v", err)
	}
	// A second renewal exercises the existing-file hostname guard.
	secondFP, secondPEM := renew()
	if secondFP == firstFP {
		t.Fatal("second renewal did not issue a fresh certificate")
	}
	if got, err := os.ReadFile(certPath); err != nil || string(got) != secondPEM {
		t.Fatalf("panel certificate file not refreshed after second renewal: err=%v", err)
	}
}

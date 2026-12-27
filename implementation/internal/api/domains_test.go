package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
)

func TestDomainSeparationProvisioningApexSubscriptionsAndRegeneration(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	t.Setenv("H2MP_ACME_SKIP_DNS_PROPAGATION", "1")
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	ctx := context.Background()
	if _, err := e.svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "0.8.0-m8", "linux", "amd64", ops.Capabilities()); err != nil {
		t.Fatalf("ensure local agent: %v", err)
	}
	dns := newMockCloudflare(t)
	cfServer := httptest.NewServer(dns)
	defer cfServer.Close()
	caServer := httptest.NewServer(newMockDNS01CA(t, dns, e.clock.Now()))
	defer caServer.Close()

	// DNS provider.
	resp, body := e.request(owner, http.MethodPost, "/api/v1/dns-providers", map[string]any{
		"name": "domain-cf", "type": "cloudflare",
		"credentials": map[string]any{"api_token": "test-cf-token", "api_base": cfServer.URL},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create provider: %d %s", resp.StatusCode, body)
	}
	var provider struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &provider); err != nil || provider.ID == "" {
		t.Fatalf("provider response: %s", body)
	}

	// Existing Hysteria instance with legacy hostname SAN.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/instances", map[string]any{
		"name": "domain-edge",
		"config": map[string]any{
			"listen":             ":24443",
			"tls":                map[string]any{"sni_guard": "strict", "sans": []string{"legacy.example.test"}},
			"auth":               map[string]any{"type": "password", "password": "core-password-canary"},
			"traffic_stats_port": 29001,
		},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create instance: %d %s", resp.StatusCode, body)
	}
	var instResp struct {
		Instance struct {
			ID string `json:"id"`
		} `json:"instance"`
	}
	if err := json.Unmarshal(body, &instResp); err != nil || instResp.Instance.ID == "" {
		t.Fatalf("instance response: %s", body)
	}
	instanceID := instResp.Instance.ID

	// Existing profile/user/subscription must be preserved across domain setup.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/access-profiles", map[string]any{
		"name": "Domain Profile", "description": "preserve",
		"client_template":      map[string]any{"name": "edge", "server": "legacy.example.test", "alpn": []string{"h3"}},
		"subscription_formats": []string{"uri"}, "instance_ids": []string{instanceID}, "is_default": true,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create profile: %d %s", resp.StatusCode, body)
	}
	var profile struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &profile); err != nil || profile.ID == "" {
		t.Fatalf("profile response: %s", body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/users", map[string]any{
		"username": "domainuser", "display_name": "Domain User", "access_profile_id": profile.ID,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create user: %d %s", resp.StatusCode, body)
	}
	var userResp struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	if err := json.Unmarshal(body, &userResp); err != nil || userResp.User.ID == "" {
		t.Fatalf("user response: %s", body)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/subscriptions", map[string]any{
		"user_id": userResp.User.ID, "formats": []string{"uri"},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create subscription: %d %s", resp.StatusCode, body)
	}
	var subResp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &subResp); err != nil || subResp.Token == "" {
		t.Fatalf("subscription response: %s", body)
	}
	// Legacy subscription renders with its old SAN before domain setup.
	anon := e.newClient()
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+subResp.Token+"/uri", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "legacy.example.test") {
		t.Fatalf("legacy subscription render: %d %s", resp.StatusCode, body)
	}

	// Provision separated apex + random 5-char panel subdomain + certs.
	setupBody := map[string]any{
		"apex_domain": "localhost.test", "dns_provider_id": provider.ID,
		"ipv4": "203.0.113.10", "directory_url": caServer.URL + "/directory",
		"contact_email": "ops@example.com", "auto_renew": true, "verify_dns": false,
	}
	resp, body = e.request(owner, http.MethodPut, "/api/v1/domains/configuration", setupBody, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("setup domain: %d %s", resp.StatusCode, body)
	}
	var setup app.DomainSetupResult
	if err := json.Unmarshal(body, &setup); err != nil {
		t.Fatalf("decode setup: %v body=%s", err, body)
	}
	if setup.Mapping.ApexDomain != "localhost.test" || !domain.ValidPanelLabel(setup.Mapping.PanelLabel) {
		t.Fatalf("mapping=%+v", setup.Mapping)
	}
	if setup.Mapping.PanelHostname != setup.Mapping.PanelLabel+".localhost.test" {
		t.Fatalf("panel hostname=%q label=%q", setup.Mapping.PanelHostname, setup.Mapping.PanelLabel)
	}
	if len(setup.PanelCertificate.SANs) != 1 || setup.PanelCertificate.SANs[0] != setup.Mapping.PanelHostname {
		t.Fatalf("panel cert SANs=%v", setup.PanelCertificate.SANs)
	}
	if len(setup.ApexCertificate.SANs) != 1 || setup.ApexCertificate.SANs[0] != "localhost.test" {
		t.Fatalf("apex cert SANs=%v", setup.ApexCertificate.SANs)
	}
	if len(setup.DNSRecords) != 2 {
		t.Fatalf("dns records=%+v", setup.DNSRecords)
	}
	for _, rec := range setup.DNSRecords {
		if rec.Hostname != "localhost.test" && rec.Hostname != setup.Mapping.PanelHostname {
			t.Fatalf("unexpected DNS host %+v", rec)
		}
	}
	if len(setup.InstanceMigrations) != 1 || setup.InstanceMigrations[0].Generation != 2 {
		t.Fatalf("instance migrations=%+v", setup.InstanceMigrations)
	}
	// Verify the migrated revision uses apex SAN + trusted apex certificate.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/instances/"+instanceID+"/config", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get config: %d %s", resp.StatusCode, body)
	}
	var cfgView struct {
		Revisions []struct {
			Generation  int64 `json:"generation"`
			Certificate struct {
				SANs        []string `json:"sans"`
				Fingerprint string   `json:"fingerprint_sha256"`
			} `json:"certificate"`
			Input map[string]any `json:"input"`
		} `json:"revisions"`
	}
	if err := json.Unmarshal(body, &cfgView); err != nil || len(cfgView.Revisions) == 0 {
		t.Fatalf("config response: %s", body)
	}
	var apexRevFound bool
	for _, rev := range cfgView.Revisions {
		tls, _ := rev.Input["tls"].(map[string]any)
		sans, _ := tls["sans"].([]any)
		for _, raw := range sans {
			if raw == "localhost.test" && rev.Certificate.Fingerprint == setup.ApexCertificate.FingerprintSHA256 {
				apexRevFound = true
			}
		}
	}
	if !apexRevFound {
		t.Fatalf("no migrated revision with apex SAN and apex cert: %s", body)
	}

	// Existing subscription token remains valid and now renders using the apex
	// domain (never the panel hostname or legacy SAN).
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+subResp.Token+"/uri", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("post-domain subscription render: %d %s", resp.StatusCode, body)
	}
	text := string(body)
	if !strings.Contains(text, "@localhost.test:24443") || !strings.Contains(text, "sni=localhost.test") {
		t.Fatalf("subscription does not use apex: %s", text)
	}
	if strings.Contains(text, setup.Mapping.PanelHostname) || strings.Contains(text, "legacy.example.test") {
		t.Fatalf("subscription leaked panel/legacy host: %s", text)
	}

	// Idempotent re-run reuses the same panel label/certs and creates no new
	// instance migration.
	resp, body = e.request(owner, http.MethodPut, "/api/v1/domains/configuration", setupBody, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("idempotent setup: %d %s", resp.StatusCode, body)
	}
	var setup2 app.DomainSetupResult
	if err := json.Unmarshal(body, &setup2); err != nil {
		t.Fatalf("decode setup2: %v", err)
	}
	if setup2.Mapping.PanelLabel != setup.Mapping.PanelLabel ||
		setup2.PanelCertificate.ID != setup.PanelCertificate.ID ||
		setup2.ApexCertificate.ID != setup.ApexCertificate.ID ||
		len(setup2.InstanceMigrations) != 0 {
		t.Fatalf("idempotent re-run diverged: old=%+v new=%+v", setup, setup2)
	}

	// Collision check: a manual label with existing DNS records is rejected and
	// the existing mapping remains untouched.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/wizard/address-records", map[string]any{
		"dns_provider_id": provider.ID, "hostname": "abcde.localhost.test",
		"type": "A", "content": "203.0.113.99", "proxied": false, "ttl": 300,
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("seed collision record: %d %s", resp.StatusCode, body)
	}
	collisionBody := map[string]any{
		"apex_domain": "localhost.test", "panel_label": "abcde", "dns_provider_id": provider.ID,
		"ipv4": "203.0.113.10", "auto_renew": true,
	}
	resp, body = e.request(owner, http.MethodPut, "/api/v1/domains/configuration", collisionBody, withCSRF(e, owner))
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected collision 409, got %d %s", resp.StatusCode, body)
	}
	// Mapping preserved.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/domains/configuration", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), setup.Mapping.PanelHostname) {
		t.Fatalf("mapping not preserved after failed collision: %d %s", resp.StatusCode, body)
	}

	// Regeneration creates a new random 5-char panel label + cert, preserves the
	// apex subscription URL and does not duplicate instance config revisions.
	resp, body = e.request(owner, http.MethodPost, "/api/v1/domains/panel-label/regenerate", map[string]any{}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("regenerate: %d %s", resp.StatusCode, body)
	}
	var regen app.DomainSetupResult
	if err := json.Unmarshal(body, &regen); err != nil {
		t.Fatalf("decode regenerate: %v", err)
	}
	if regen.Mapping.PanelLabel == setup.Mapping.PanelLabel || !domain.ValidPanelLabel(regen.Mapping.PanelLabel) ||
		regen.PanelCertificate.ID == setup.PanelCertificate.ID {
		t.Fatalf("regenerate did not rotate panel label/cert: old=%+v new=%+v", setup.Mapping, regen.Mapping)
	}
	if len(regen.InstanceMigrations) != 0 {
		t.Fatalf("regenerate unexpectedly migrated instances: %+v", regen.InstanceMigrations)
	}
	resp, body = e.request(anon, http.MethodGet, "/sub/v1/"+subResp.Token+"/uri", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "@localhost.test:24443") {
		t.Fatalf("subscription after regeneration: %d %s", resp.StatusCode, body)
	}

	// Certificate invalidation is visible and fails closed in verification:
	// point the panel mapping at the apex-only certificate.
	scope, _ := domain.NewTenantScope(e.boot.TenantID)
	mapping, err := e.st.DomainMappings().Get(ctx, scope)
	if err != nil {
		t.Fatalf("get mapping: %v", err)
	}
	apexCertID := setup.ApexCertificate.ID
	mapping.PanelCertificateID = &apexCertID
	mapping.UpdatedAt = e.clock.Now().UTC()
	if err := e.st.DomainMappings().Upsert(ctx, scope, mapping); err != nil {
		t.Fatalf("corrupt panel cert mapping: %v", err)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/domains/verification", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("verify domain: %d %s", resp.StatusCode, body)
	}
	var verify app.DomainVerificationView
	if err := json.Unmarshal(body, &verify); err != nil {
		t.Fatalf("decode verification: %v", err)
	}
	if verify.Valid || len(verify.CertificateErrors) == 0 {
		t.Fatalf("missing panel certificate must invalidate verification: %+v", verify)
	}
	// Existing instance remains apex-ready in verification.
	for _, check := range verify.Instances {
		if !check.HasApexSAN || !check.CertificateOK {
			t.Fatalf("instance apex check failed unexpectedly: %+v", check)
		}
	}
}

func TestControlPlanePanelOnlySetupCreatesOnlyPanelRecords(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	t.Setenv("H2MP_ACME_SKIP_DNS_PROPAGATION", "1")
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	dns := newMockCloudflare(t)
	cfServer := httptest.NewServer(dns)
	defer cfServer.Close()
	caServer := httptest.NewServer(newMockDNS01CA(t, dns, e.clock.Now()))
	defer caServer.Close()

	resp, body := e.request(owner, http.MethodPost, "/api/v1/dns-providers", map[string]any{
		"name": "domain-cf-panel-only", "type": "cloudflare",
		"credentials": map[string]any{"api_token": "test-cf-token", "api_base": cfServer.URL},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create provider: %d %s", resp.StatusCode, body)
	}
	var provider struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &provider); err != nil || provider.ID == "" {
		t.Fatalf("provider: %s", body)
	}
	setupBody := map[string]any{
		"apex_domain": "localhost.test", "panel_label": "panel", "dns_provider_id": provider.ID,
		"ipv4": "203.0.113.10", "ipv6": "2001:db8::10", "panel_only": true,
		"directory_url": caServer.URL + "/directory", "contact_email": "ops@example.com",
		"auto_renew": true, "verify_dns": false,
	}
	resp, body = e.request(owner, http.MethodPut, "/api/v1/domains/configuration", setupBody, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("panel-only setup: %d %s", resp.StatusCode, body)
	}
	var setup app.DomainSetupResult
	if err := json.Unmarshal(body, &setup); err != nil {
		t.Fatalf("decode setup: %v body=%s", err, body)
	}
	if len(setup.DNSRecords) != 2 {
		t.Fatalf("panel-only must create only panel records, got %d: %+v", len(setup.DNSRecords), setup.DNSRecords)
	}
	for _, rec := range setup.DNSRecords {
		if rec.Hostname != setup.Mapping.PanelHostname {
			t.Fatalf("panel-only created non-panel record: %+v", rec)
		}
		if rec.Purpose == "" {
			t.Fatalf("record missing purpose: %+v", rec)
		}
	}
	if setup.Mapping.PanelHostname != "panel.localhost.test" {
		t.Fatalf("panel hostname=%q", setup.Mapping.PanelHostname)
	}
	// Apex certificate is still issued for Hysteria2 on the remote node.
	if len(setup.ApexCertificate.SANs) != 1 || setup.ApexCertificate.SANs[0] != "localhost.test" {
		t.Fatalf("apex cert SANs=%v", setup.ApexCertificate.SANs)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/domains/configuration", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get config: %d %s", resp.StatusCode, body)
	}
	var cfgView app.DomainConfigurationView
	if err := json.Unmarshal(body, &cfgView); err != nil || !cfgView.PanelOnly {
		t.Fatalf("configuration panel_only=%v err=%v body=%s", cfgView.PanelOnly, err, body)
	}
	// Re-run preserves panel-only semantics and does not create apex records.
	resp, body = e.request(owner, http.MethodPut, "/api/v1/domains/configuration", setupBody, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("panel-only idempotent setup: %d %s", resp.StatusCode, body)
	}
	var setup2 app.DomainSetupResult
	if err := json.Unmarshal(body, &setup2); err != nil || len(setup2.DNSRecords) != 2 {
		t.Fatalf("panel-only rerun records=%+v err=%v", setup2.DNSRecords, err)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/domains/verification", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("verify domain: %d %s", resp.StatusCode, body)
	}
	var verify app.DomainVerificationView
	if err := json.Unmarshal(body, &verify); err != nil || !verify.PanelOnly {
		t.Fatalf("verification panel_only=%v err=%v body=%s", verify.PanelOnly, err, body)
	}
	for _, errMsg := range verify.DNSErrors {
		if strings.Contains(errMsg, "localhost.test") && !strings.Contains(errMsg, "panel.localhost.test") {
			t.Fatalf("panel-only verification must not require apex DNS: %+v", verify.DNSErrors)
		}
	}
}

func TestDomainSetupCreatesFourPurposefulRecordsAndExplicitPanelSubdomain(t *testing.T) {
	t.Setenv("H2MP_ACME_ALLOW_LOOPBACK", "1")
	t.Setenv("H2MP_ACME_SKIP_DNS_PROPAGATION", "1")
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	ctx := context.Background()
	if _, err := e.svc.Ops().EnsureLocalAgent(ctx, "default", "local", agentproto.ProtocolVersion, "0.8.0-m8", "linux", "amd64", ops.Capabilities()); err != nil {
		t.Fatalf("ensure local agent: %v", err)
	}
	dns := newMockCloudflare(t)
	cfServer := httptest.NewServer(dns)
	defer cfServer.Close()
	caServer := httptest.NewServer(newMockDNS01CA(t, dns, e.clock.Now()))
	defer caServer.Close()

	resp, body := e.request(owner, http.MethodPost, "/api/v1/dns-providers", map[string]any{
		"name": "domain-cf4", "type": "cloudflare",
		"credentials": map[string]any{"api_token": "test-cf-token", "api_base": cfServer.URL},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create provider: %d %s", resp.StatusCode, body)
	}
	var provider struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &provider); err != nil || provider.ID == "" {
		t.Fatalf("provider: %s", body)
	}

	// Explicit multi-label panel subdomain (arbitrary subdomain, not only the
	// legacy 5-character label), dual-stack so all four required address
	// records are created and verified.
	setupBody := map[string]any{
		"apex_domain": "localhost.test", "panel_label": "panel.eu", "dns_provider_id": provider.ID,
		"ipv4": "203.0.113.10", "ipv6": "2001:db8::10", "directory_url": caServer.URL + "/directory",
		"contact_email": "ops@example.com", "auto_renew": true, "verify_dns": false,
	}
	resp, body = e.request(owner, http.MethodPut, "/api/v1/domains/configuration", setupBody, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("setup domain four records: %d %s", resp.StatusCode, body)
	}
	var setup app.DomainSetupResult
	if err := json.Unmarshal(body, &setup); err != nil {
		t.Fatalf("decode setup: %v body=%s", err, body)
	}
	if setup.Mapping.ApexDomain != "localhost.test" || setup.Mapping.PanelLabel != "panel.eu" ||
		setup.Mapping.PanelHostname != "panel.eu.localhost.test" {
		t.Fatalf("mapping=%+v", setup.Mapping)
	}
	if len(setup.DNSRecords) != 4 {
		t.Fatalf("expected four DNS records, got %d: %+v", len(setup.DNSRecords), setup.DNSRecords)
	}
	seen := map[string]app.DomainDNSRecordResult{}
	for _, rec := range setup.DNSRecords {
		key := rec.Type + ":" + rec.Hostname
		seen[key] = rec
		if rec.Purpose == "" {
			t.Fatalf("record missing purpose: %+v", rec)
		}
		if rec.Type == "A" && rec.Content != "203.0.113.10" {
			t.Fatalf("A content mismatch: %+v", rec)
		}
		if rec.Type == "AAAA" && rec.Content != "2001:db8::10" {
			t.Fatalf("AAAA content mismatch: %+v", rec)
		}
	}
	for _, key := range []string{
		"A:localhost.test", "AAAA:localhost.test", "A:panel.eu.localhost.test", "AAAA:panel.eu.localhost.test",
	} {
		if _, ok := seen[key]; !ok {
			t.Fatalf("missing required record %s in %+v", key, setup.DNSRecords)
		}
	}
	if seen["A:localhost.test"].Proxied || seen["AAAA:localhost.test"].Proxied {
		t.Fatalf("apex records must stay DNS-only for Hysteria2 UDP: %+v", setup.DNSRecords)
	}
	if setup.Mapping.PanelHostname == setup.Mapping.ApexDomain {
		t.Fatal("panel hostname must remain separate from configuration/apex domain")
	}
	if len(setup.PanelCertificate.SANs) != 1 || setup.PanelCertificate.SANs[0] != "panel.eu.localhost.test" {
		t.Fatalf("panel cert SANs=%v", setup.PanelCertificate.SANs)
	}
	if len(setup.ApexCertificate.SANs) != 1 || setup.ApexCertificate.SANs[0] != "localhost.test" {
		t.Fatalf("apex cert SANs=%v", setup.ApexCertificate.SANs)
	}
	// Idempotent re-run creates no duplicate records and keeps the same mapping/certs.
	resp, body = e.request(owner, http.MethodPut, "/api/v1/domains/configuration", setupBody, withCSRF(e, owner))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("idempotent setup: %d %s", resp.StatusCode, body)
	}
	var setup2 app.DomainSetupResult
	if err := json.Unmarshal(body, &setup2); err != nil {
		t.Fatalf("decode setup2: %v", err)
	}
	if setup2.Mapping.PanelHostname != setup.Mapping.PanelHostname ||
		setup2.PanelCertificate.ID != setup.PanelCertificate.ID ||
		setup2.ApexCertificate.ID != setup.ApexCertificate.ID ||
		len(setup2.DNSRecords) != 4 {
		t.Fatalf("idempotent rerun diverged: old=%+v new=%+v", setup, setup2)
	}
	// Invalid panel subdomain is rejected without mutating the mapping.
	badBody := map[string]any{
		"apex_domain": "localhost.test", "panel_label": "Bad_Label", "dns_provider_id": provider.ID,
		"ipv4": "203.0.113.10", "auto_renew": true,
	}
	resp, body = e.request(owner, http.MethodPut, "/api/v1/domains/configuration", badBody, withCSRF(e, owner))
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid panel subdomain status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/domains/configuration", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "panel.eu.localhost.test") {
		t.Fatalf("mapping not preserved after invalid subdomain: %d %s", resp.StatusCode, body)
	}
}

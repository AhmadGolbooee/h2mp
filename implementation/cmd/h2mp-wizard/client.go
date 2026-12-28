package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// ---- minimal loopback panel API client (reuse of the CLI client surface) ----

// wizardAPIClient is a thin REST client over the loopback panel API. It
// authenticates either with an admin API key (Bearer) or via a session
// established with the one-time bootstrap password.
type wizardAPIClient struct {
	base    string
	http    *http.Client
	apiKey  string
	session *wizardSession
}

type wizardSession struct {
	SessionToken string `json:"session_token"`
	CSRFToken    string `json:"csrf_token"`
}

func newAPIClient(base string, apiKey string) *wizardAPIClient {
	transport := &http.Transport{
		// Loopback installs may present certificates for the public panel
		// hostname; the wizard verifies TLS against system roots for non-loop
		// hosts and accepts the loopback's own trust decision otherwise.
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
	}
	if isLoopbackBase(base) {
		// The panel on 127.0.0.1 serves either plain HTTP (pre-TLS stage) or a
		// certificate for the public hostname; both are fine for the wizard.
		transport.TLSClientConfig.InsecureSkipVerify = true //nolint:gosec // loopback-only bootstrap connection
	}
	return &wizardAPIClient{
		base:   strings.TrimRight(base, "/"),
		http:   &http.Client{Transport: transport, Timeout: 120 * time.Second},
		apiKey: apiKey,
	}
}

func isLoopbackBase(base string) bool {
	u, err := url.Parse(base)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// withBase returns a client for a new base URL that preserves the current
// authenticated session and API key. The TLS stage restarts the panel on the
// public HTTPS listener, so later stages (firewall rules) must not keep using
// the pre-TLS loopback HTTP address.
func (c *wizardAPIClient) withBase(base string) *wizardAPIClient {
	next := newAPIClient(base, c.apiKey)
	next.session = c.session
	return next
}

// login establishes a session with the admin credential. A TOTP-enabled
// administrator gets 202 + {totp_required, challenge_id}; the wizard then
// prompts for the 6-digit code and completes via /auth/totp/verify.
func (c *wizardAPIClient) login(tenantSlug, username, password string) error {
	body := map[string]any{"tenant_slug": tenantSlug, "username": username, "password": password}
	resp, err := c.doRaw(http.MethodPost, "/api/v1/auth/login", body, nil, false)
	if err != nil {
		return err
	}
	var challenge struct {
		TOTPRequired bool   `json:"totp_required"`
		ChallengeID  string `json:"challenge_id"`
	}
	_ = json.Unmarshal(resp.body, &challenge)
	if challenge.TOTPRequired {
		return &totpChallengeError{ChallengeID: challenge.ChallengeID}
	}
	var sessionToken, csrfToken string
	for _, ck := range resp.cookies {
		switch ck.Name {
		case "h2mp_session":
			sessionToken = ck.Value
		case "h2mp_csrf":
			csrfToken = ck.Value
		}
	}
	if sessionToken == "" {
		return errors.New("login succeeded but no session cookie was returned")
	}
	c.session = &wizardSession{SessionToken: sessionToken, CSRFToken: csrfToken}
	return nil
}

// totpChallengeError signals that this administrator requires a TOTP code.
type totpChallengeError struct{ ChallengeID string }

func (e *totpChallengeError) Error() string { return "administrator requires TOTP verification" }

// verifyTOTP completes a TOTP login challenge and stores the new session.
func (c *wizardAPIClient) verifyTOTP(challengeID, code string) error {
	body := map[string]any{"challenge_id": challengeID, "code": code}
	resp, err := c.doRaw(http.MethodPost, "/api/v1/auth/totp/verify", body, nil, false)
	if err != nil {
		return err
	}
	var sessionToken, csrfToken string
	for _, ck := range resp.cookies {
		switch ck.Name {
		case "h2mp_session":
			sessionToken = ck.Value
		case "h2mp_csrf":
			csrfToken = ck.Value
		}
	}
	if sessionToken == "" {
		return errors.New("TOTP verification succeeded but no session cookie was returned")
	}
	c.session = &wizardSession{SessionToken: sessionToken, CSRFToken: csrfToken}
	return nil
}

// changePassword rotates the one-time bootstrap password immediately after
// login (must_change_password gate). New password comes from env/fd/stdin.
// The panel rotates the session on success, so the response cookies must be
// adopted or every subsequent call would use the stale token.
func (c *wizardAPIClient) changePassword(current, new string) error {
	body := map[string]any{"current_password": current, "new_password": new}
	resp, err := c.doRaw(http.MethodPost, "/api/v1/auth/password/change", body, nil, true)
	if err != nil {
		return err
	}
	var sessionToken, csrfToken string
	for _, ck := range resp.cookies {
		switch ck.Name {
		case "h2mp_session":
			sessionToken = ck.Value
		case "h2mp_csrf":
			csrfToken = ck.Value
		}
	}
	if sessionToken != "" {
		if c.session == nil {
			c.session = &wizardSession{}
		}
		c.session.SessionToken = sessionToken
		if csrfToken != "" {
			c.session.CSRFToken = csrfToken
		}
	}
	return nil
}

func (c *wizardAPIClient) doRaw(method, path string, body any, headers map[string]string, useAuth bool) (*apiResponse, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
		reader = strings.NewReader(string(raw))
	}
	req, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", "h2mp-wizard")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if useAuth {
		if c.apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+c.apiKey)
		} else if c.session != nil {
			req.Header.Set("Cookie", "h2mp_session="+c.session.SessionToken+"; h2mp_csrf="+c.session.CSRFToken)
			if method != http.MethodGet && method != http.MethodHead {
				req.Header.Set("X-CSRF-Token", c.session.CSRFToken)
				req.Header.Set("Origin", c.base)
			}
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request to %s failed: %w", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	out := &apiResponse{status: resp.StatusCode, body: raw, cookies: resp.Cookies()}
	if resp.StatusCode >= 400 {
		var problem struct {
			Title  string `json:"title"`
			Detail string `json:"detail"`
			Code   string `json:"code"`
		}
		_ = json.Unmarshal(raw, &problem)
		if problem.Detail != "" {
			return out, fmt.Errorf("%s %s failed (%d %s): %s", method, path, resp.StatusCode, problem.Title, problem.Detail)
		}
		return out, fmt.Errorf("%s %s failed with status %d", method, path, resp.StatusCode)
	}
	return out, nil
}

func (c *wizardAPIClient) do(method, path string, body any, out any) error {
	resp, err := c.doRaw(method, path, body, nil, true)
	if err != nil {
		return err
	}
	if out != nil {
		if err := json.Unmarshal(resp.body, out); err != nil {
			return fmt.Errorf("decode response from %s: %w", path, err)
		}
	}
	return nil
}

type apiResponse struct {
	status  int
	body    []byte
	cookies []*http.Cookie
}

// ---- typed API surface used by the wizard stages ----

type dnsProviderOut struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Status string `json:"status"`
}

type acmeAccountOut struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	DirectoryURL string `json:"directory_url"`
}

type certificateOut struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Status    string   `json:"status"`
	SANs      []string `json:"sans"`
	NotAfter  string   `json:"not_after"`
	AutoRenew bool     `json:"auto_renew"`
}

type serverOut struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

func (c *wizardAPIClient) listDNSProviders() ([]dnsProviderOut, error) {
	var out struct {
		Items []dnsProviderOut `json:"items"`
	}
	err := c.do(http.MethodGet, "/api/v1/dns-providers", nil, &out)
	return out.Items, err
}

func (c *wizardAPIClient) createDNSProvider(name, token, apiBase string) (dnsProviderOut, error) {
	var out dnsProviderOut
	creds := map[string]any{"api_token": token}
	if apiBase != "" {
		// Mirror the wizard-side provider endpoint so panel-side issuance
		// talks to the same API (loopback fixtures / air-gapped installs).
		creds["api_base"] = apiBase
	}
	body := map[string]any{
		"name": name, "type": "cloudflare",
		"credentials": creds,
	}
	err := c.do(http.MethodPost, "/api/v1/dns-providers", body, &out)
	return out, err
}

func (c *wizardAPIClient) updateDNSProvider(id, name, token, apiBase string) (dnsProviderOut, error) {
	var out dnsProviderOut
	creds := map[string]any{"api_token": token}
	if apiBase != "" {
		creds["api_base"] = apiBase
	}
	body := map[string]any{"name": name, "type": "cloudflare", "credentials": creds}
	err := c.do(http.MethodPatch, "/api/v1/dns-providers/"+id, body, &out)
	return out, err
}

func (c *wizardAPIClient) preflight(providerID, hostname string, probe bool) (map[string]any, error) {
	var out map[string]any
	body := map[string]any{"dns_provider_id": providerID, "hostname": hostname, "probe": probe}
	err := c.do(http.MethodPost, "/api/v1/wizard/dns-providers/"+providerID+"/preflight", body, &out)
	return out, err
}

func (c *wizardAPIClient) upsertAddressRecord(providerID, hostname, rtype, content string, proxied bool, ttl int) (map[string]any, error) {
	var out map[string]any
	body := map[string]any{
		"dns_provider_id": providerID, "hostname": hostname, "type": rtype,
		"content": content, "proxied": proxied, "ttl": ttl,
	}
	err := c.do(http.MethodPost, "/api/v1/wizard/address-records", body, &out)
	return out, err
}

func (c *wizardAPIClient) dnsVerify(hostname, rtype, content string, proxied bool, timeout time.Duration) error {
	var out map[string]any
	body := map[string]any{
		"hostname": hostname, "type": rtype, "content": content,
		"proxied": proxied, "timeout": timeout.String(),
	}
	return c.do(http.MethodPost, "/api/v1/wizard/dns-verify", body, &out)
}

func (c *wizardAPIClient) issuePanelCertificate(providerID, hostname, accountID, directory, email string, autoRenew bool) (certificateOut, error) {
	return c.issuePanelCertificateChallenge(providerID, hostname, "", "dns01", "", accountID, directory, email, autoRenew)
}

func (c *wizardAPIClient) issuePanelCertificateChallenge(providerID, hostname, name, challenge, http01Listen, accountID, directory, email string, autoRenew bool) (certificateOut, error) {
	var out certificateOut
	body := map[string]any{
		"hostname": hostname, "auto_renew": autoRenew,
	}
	if providerID != "" {
		body["dns_provider_id"] = providerID
	}
	if name != "" {
		body["name"] = name
	}
	if challenge != "" {
		body["challenge"] = challenge
	}
	if http01Listen != "" {
		body["http01_listen"] = http01Listen
	}
	if accountID != "" {
		body["acme_account_id"] = accountID
	}
	if directory != "" {
		body["directory_url"] = directory
	}
	if email != "" {
		body["contact_email"] = email
	}
	err := c.do(http.MethodPost, "/api/v1/wizard/panel-certificate", body, &out)
	return out, err
}

type manualDNSChallengeOut struct {
	ID        string `json:"id"`
	Hostname  string `json:"hostname"`
	Name      string `json:"name"`
	TXTName   string `json:"txt_name"`
	TXTValue  string `json:"txt_value"`
	ExpiresAt string `json:"expires_at"`
}

func (c *wizardAPIClient) prepareManualDNSChallenge(hostname, name, directory, email string, autoRenew bool) (manualDNSChallengeOut, error) {
	var out manualDNSChallengeOut
	body := map[string]any{"hostname": hostname, "name": name, "auto_renew": autoRenew}
	if directory != "" {
		body["directory_url"] = directory
	}
	if email != "" {
		body["contact_email"] = email
	}
	err := c.do(http.MethodPost, "/api/v1/wizard/manual-dns-challenge", body, &out)
	return out, err
}

func (c *wizardAPIClient) completeManualDNSChallenge(id string) (certificateOut, error) {
	var out certificateOut
	err := c.do(http.MethodPost, "/api/v1/wizard/manual-dns-challenge/"+url.PathEscape(id)+"/complete", map[string]any{}, &out)
	return out, err
}

func (c *wizardAPIClient) findPanelCertificate(hostname string) (certificateOut, error) {
	var out certificateOut
	err := c.do(http.MethodGet, "/api/v1/wizard/panel-certificate?hostname="+urlQueryEscape(hostname), nil, &out)
	return out, err
}

func (c *wizardAPIClient) panelTLSMaterial(certID, hostname string) (map[string]any, error) {
	var out map[string]any
	body := map[string]any{"hostname": hostname}
	err := c.do(http.MethodPost, "/api/v1/wizard/panel-certificate/"+certID+"/tls-material", body, &out)
	return out, err
}

func (c *wizardAPIClient) listServers() ([]serverOut, error) {
	var out struct {
		Items []serverOut `json:"items"`
	}
	err := c.do(http.MethodGet, "/api/v1/servers", nil, &out)
	return out.Items, err
}

func (c *wizardAPIClient) createEnrollmentToken(serverID string, ttlSeconds int) (map[string]any, error) {
	var out map[string]any
	body := map[string]any{"ttl_seconds": ttlSeconds}
	err := c.do(http.MethodPost, "/api/v1/servers/"+serverID+"/enrollment-tokens", body, &out)
	return out, err
}

func (c *wizardAPIClient) listFirewallRules() ([]map[string]any, error) {
	var out struct {
		Items []map[string]any `json:"items"`
	}
	err := c.do(http.MethodGet, "/api/v1/firewall-rules", nil, &out)
	return out.Items, err
}

func (c *wizardAPIClient) createFirewallRule(rtype, family, action string, port int, description string) (map[string]any, error) {
	var out map[string]any
	body := map[string]any{
		"rule_group": "wizard-web", "description": description, "priority": 100,
		"family": family, "protocol": rtype, "port_start": port, "port_end": port,
		"action": action, "enabled": true,
	}
	err := c.do(http.MethodPost, "/api/v1/firewall-rules", body, &out)
	return out, err
}

func (c *wizardAPIClient) applyFirewall() (operationOut, error) {
	var out operationOut
	body := map[string]any{"confirm": true}
	err := c.do(http.MethodPost, "/api/v1/firewall/apply", body, &out)
	return out, err
}

type operationOut struct {
	OperationID string `json:"operation_id"`
	ID          string `json:"id"`
	Status      string `json:"status"`
}

// taskID returns the operation identifier from either the API accepted
// envelope ({"operation_id":...}) or a serialized domain.OperationTask
// ({"id":...}), as returned by /firewall/reconcile's task field.
func (o operationOut) taskID() string {
	if o.OperationID != "" {
		return o.OperationID
	}
	return o.ID
}

func (c *wizardAPIClient) getOperation(id string) (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodGet, "/api/v1/operations/"+id, nil, &out)
	return out, err
}

// waitOperation polls a queued operation until it reaches a terminal status
// (domain.OperationTaskStatus enum) or times out.
func (c *wizardAPIClient) waitOperation(id string, within time.Duration) error {
	if id == "" {
		return errors.New("no operation id")
	}
	terminal := map[string]error{
		"succeeded": nil, "rolled_back": errors.New("operation was rolled back"),
		"failed": errors.New("operation failed"), "cancelled": errors.New("operation was cancelled"),
		"failed_rollback": errors.New("operation failed and rollback failed"),
	}
	deadline := time.Now().Add(within)
	var last error
	for {
		op, err := c.getOperation(id)
		if err == nil {
			status := str(op["status"])
			if termErr, ok := terminal[status]; ok {
				return termErr
			}
			last = nil
		} else {
			last = err
		}
		if time.Now().After(deadline) {
			if last != nil {
				return fmt.Errorf("operation %s did not finish within %s: %w", id, within, last)
			}
			return fmt.Errorf("operation %s did not finish within %s", id, within)
		}
		time.Sleep(2 * time.Second)
	}
}

// expiringCertificates lists certificates expiring within the window.
func (c *wizardAPIClient) expiringCertificates(within time.Duration) ([]certificateOut, error) {
	var out struct {
		Items []certificateOut `json:"items"`
	}
	err := c.do(http.MethodGet, "/api/v1/wizard/expiring-certificates?within="+within.String(), nil, &out)
	return out.Items, err
}

func ensureCtx2() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	_ = cancel // bounded single-call context; provider calls are short
	return ctx
}

func urlQueryEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "%", "%25"), " ", "%20")
}

// ---- prompt / secret helpers (mirrors internal/cli conventions) ----

func promptLine(r *bufio.Reader, w io.Writer, label, def string) string {
	if def != "" {
		fmt.Fprintf(w, "%s [%s]: ", label, def)
	} else {
		fmt.Fprintf(w, "%s: ", label)
	}
	line, err := r.ReadString('\n')
	if err != nil && line == "" {
		return def
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return def
	}
	return line
}

func readSecretEnv(name string) (string, error) {
	value := strings.TrimRight(os.Getenv(name), "\r\n")
	if value == "" {
		return "", fmt.Errorf("environment variable %s is empty or unset", name)
	}
	return value, nil
}

func readSecretFD(fd int) (string, error) {
	f := borrowedSecretFD(fd)
	if f == nil {
		return "", errors.New("invalid secret file descriptor")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 4096))
	if err != nil {
		return "", fmt.Errorf("read secret from fd %d: %w", fd, err)
	}
	value := strings.TrimRight(string(raw), "\r\n")
	if value == "" {
		return "", fmt.Errorf("secret from fd %d is empty", fd)
	}
	return value, nil
}

// borrowedSecretFiles keeps os.NewFile wrappers for caller-owned descriptors
// alive until process exit. os.NewFile installs a finalizer; closing or
// collecting that wrapper could later close an unrelated fd that reused the
// same number (identical rationale to internal/cli's borrowedSecretFile). The
// caller retains ownership of the descriptor.
var borrowedSecretFiles struct {
	mu    sync.Mutex
	files []*os.File
}

func borrowedSecretFD(fd int) *os.File {
	f := os.NewFile(uintptr(fd), "wizard-secret-fd")
	if f == nil {
		return nil
	}
	borrowedSecretFiles.mu.Lock()
	borrowedSecretFiles.files = append(borrowedSecretFiles.files, f)
	borrowedSecretFiles.mu.Unlock()
	return f
}

func readSecretStdin(r *bufio.Reader, w io.Writer, purpose string) (string, error) {
	fmt.Fprintf(w, "%s: ", purpose)
	line, err := r.ReadString('\n')
	if err != nil {
		return "", fmt.Errorf("read %s: %w", purpose, err)
	}
	value := strings.TrimRight(line, "\r\n")
	if value == "" {
		return "", fmt.Errorf("%s is empty", purpose)
	}
	return value, nil
}

// ensureCtx builds a bounded context for interactive stages.
func ensureCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 15*time.Minute)
}

type domainMappingOut struct {
	ApexDomain    string `json:"apex_domain"`
	PanelLabel    string `json:"panel_label"`
	PanelHostname string `json:"panel_hostname"`
	Version       int64  `json:"version"`
}

type domainDNSRecordOut struct {
	Hostname string `json:"hostname"`
	Type     string `json:"type"`
	Content  string `json:"content"`
	Proxied  bool   `json:"proxied"`
	Created  bool   `json:"created"`
	Existing bool   `json:"existing"`
	Purpose  string `json:"purpose"`
	Verified bool   `json:"verified"`
}

type domainInstanceMigrationOut struct {
	InstanceID   string `json:"instance_id"`
	InstanceName string `json:"instance_name"`
	Generation   int64  `json:"generation"`
	Applied      bool   `json:"applied"`
	OperationID  string `json:"operation_id,omitempty"`
	ApplyError   string `json:"apply_error,omitempty"`
}

type domainSetupResultOut struct {
	Mapping            domainMappingOut             `json:"mapping"`
	PanelCertificate   certificateOut               `json:"panel_certificate"`
	ApexCertificate    certificateOut               `json:"apex_certificate"`
	DNSRecords         []domainDNSRecordOut         `json:"dns_records"`
	InstanceMigrations []domainInstanceMigrationOut `json:"instance_migrations"`
}

func (c *wizardAPIClient) setupDomainConfiguration(apex, panelLabel, providerID, ipv4, ipv6 string, panelProxied, panelOnly bool, directory, email string) (domainSetupResultOut, error) {
	return c.setupDomainConfigurationWithMethod(apex, panelLabel, "cloudflare", providerID, "", ipv4, ipv6, panelProxied, panelOnly, directory, email)
}

func (c *wizardAPIClient) setupDomainConfigurationWithMethod(apex, panelLabel, dnsMethod, providerID, http01Listen, ipv4, ipv6 string, panelProxied, panelOnly bool, directory, email string) (domainSetupResultOut, error) {
	var out domainSetupResultOut
	body := map[string]any{
		"apex_domain": apex, "dns_method": dnsMethod,
		"ipv4": ipv4, "ipv6": ipv6, "panel_proxied": panelProxied,
		"panel_only":    panelOnly,
		"directory_url": directory, "contact_email": email,
		"auto_renew": true, "verify_dns": true, "dns_timeout": "2m",
	}
	if providerID != "" {
		body["dns_provider_id"] = providerID
	}
	if http01Listen != "" {
		body["http01_listen"] = http01Listen
	}
	if panelLabel != "" {
		body["panel_label"] = panelLabel
	}
	err := c.do(http.MethodPut, "/api/v1/domains/configuration", body, &out)
	return out, err
}

func (c *wizardAPIClient) verifyDomainConfiguration() (map[string]any, error) {
	var out map[string]any
	err := c.do(http.MethodGet, "/api/v1/domains/verification", nil, &out)
	return out, err
}

type firewallReconcileRequest struct {
	ServerID         string `json:"server_id,omitempty"`
	PanelHTTPPort    int    `json:"panel_http_port,omitempty"`
	PanelHTTPSPort   int    `json:"panel_https_port,omitempty"`
	AgentGatewayPort int    `json:"agent_gateway_port,omitempty"`
	IncludePanel     bool   `json:"include_panel"`
	Confirm          bool   `json:"confirm"`
}

type firewallRequiredPortOut struct {
	ServerID               string `json:"server_id"`
	ServerName             string `json:"server_name"`
	ServerKind             string `json:"server_kind"`
	Role                   string `json:"role"`
	Protocol               string `json:"protocol"`
	Port                   int    `json:"port"`
	PortEnd                int    `json:"port_end"`
	InstanceName           string `json:"instance_name"`
	Purpose                string `json:"purpose"`
	Action                 string `json:"action"`
	RedirectToPort         int    `json:"redirect_to_port"`
	LocalRuleStatus        string `json:"local_rule_status"`
	LocalListenerStatus    string `json:"local_listener_status"`
	ProviderFirewallStatus string `json:"provider_firewall_status"`
	OverallStatus          string `json:"overall_status"`
	Detail                 string `json:"detail"`
}

type firewallPortReportOut struct {
	ServerID                  string                    `json:"server_id"`
	ServerName                string                    `json:"server_name"`
	ServerKind                string                    `json:"server_kind"`
	ProviderFirewallSupported bool                      `json:"provider_firewall_supported"`
	ProviderFirewallDetail    string                    `json:"provider_firewall_detail"`
	Ports                     []firewallRequiredPortOut `json:"ports"`
	Conflicts                 []string                  `json:"conflicts"`
	Warnings                  []string                  `json:"warnings"`
}

type firewallReconcileResultOut struct {
	Report    firewallPortReportOut `json:"report"`
	Task      *operationOut         `json:"task,omitempty"`
	Conflicts []string              `json:"conflicts"`
}

func (c *wizardAPIClient) reconcileFirewall(req firewallReconcileRequest) (firewallReconcileResultOut, error) {
	var out firewallReconcileResultOut
	req.Confirm = true
	err := c.do(http.MethodPost, "/api/v1/firewall/reconcile", req, &out)
	return out, err
}

func (c *wizardAPIClient) firewallReconciliationReport(serverID string) (firewallPortReportOut, error) {
	var out firewallPortReportOut
	path := "/api/v1/firewall/reconciliation"
	if serverID != "" {
		path += "?server_id=" + urlQueryEscape(serverID)
	}
	err := c.do(http.MethodGet, path, nil, &out)
	return out, err
}

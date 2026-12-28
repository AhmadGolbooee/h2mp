package api

import (
	"net/http"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
)

// Wizard endpoints (installer campaign). These compose the wizard support
// service; request shapes mirror the service inputs with string IDs.

type wizardProviderPreflightRequest struct {
	DNSProviderID string `json:"dns_provider_id"`
	Hostname      string `json:"hostname"`
	Probe         bool   `json:"probe"`
}

type wizardAddressRecordRequest struct {
	DNSProviderID string `json:"dns_provider_id"`
	Hostname      string `json:"hostname"`
	Type          string `json:"type"`
	Content       string `json:"content"`
	Proxied       bool   `json:"proxied"`
	TTL           int    `json:"ttl"`
}

type wizardDNSVerifyRequest struct {
	Hostname string `json:"hostname"`
	Type     string `json:"type"`
	Content  string `json:"content"`
	Proxied  bool   `json:"proxied"`
	Timeout  string `json:"timeout"`
}

type wizardPanelIssueRequest struct {
	ACMEAccountID string `json:"acme_account_id"`
	DNSProviderID string `json:"dns_provider_id"`
	Hostname      string `json:"hostname"`
	DirectoryURL  string `json:"directory_url"`
	ContactEmail  string `json:"contact_email"`
	AutoRenew     bool   `json:"auto_renew"`
	Name          string `json:"name"`
	Challenge     string `json:"challenge"`
	HTTP01Listen  string `json:"http01_listen"`
}

type wizardManualDNSChallengeRequest struct {
	Hostname           string `json:"hostname"`
	Name               string `json:"name"`
	ACMEAccountID      string `json:"acme_account_id"`
	DirectoryURL       string `json:"directory_url"`
	ContactEmail       string `json:"contact_email"`
	AutoRenew          bool   `json:"auto_renew"`
	PropagationTimeout string `json:"propagation_timeout"`
}

type wizardManualDNSCompleteRequest struct {
	Timeout string `json:"timeout"`
}

type wizardTLSMaterialRequest struct {
	Hostname string `json:"hostname"`
}

func (h *Handler) handleWizardProviderPreflight(w http.ResponseWriter, r *http.Request) {
	pathID, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req wizardProviderPreflightRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	providerID := pathID
	if raw := strings.TrimSpace(req.DNSProviderID); raw != "" {
		parsed, parseErr := domain.ParseID(raw)
		if parseErr != nil {
			h.writeProblem(w, r, domain.ValidationError("dns_provider_id", "invalid DNS provider id"))
			return
		}
		if parsed != pathID {
			h.writeProblem(w, r, domain.ValidationError("dns_provider_id", "must match the path provider id"))
			return
		}
	}
	result, err := h.svc.WizardProviderPreflight(r.Context(), principalFromContext(r.Context()), app.WizardProviderPreflightInput{
		DNSProviderID: providerID, Hostname: req.Hostname, Probe: req.Probe,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleWizardAddressRecord(w http.ResponseWriter, r *http.Request) {
	var req wizardAddressRecordRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	providerID, err := domain.ParseID(strings.TrimSpace(req.DNSProviderID))
	if err != nil {
		h.writeProblem(w, r, domain.ValidationError("dns_provider_id", "invalid DNS provider id"))
		return
	}
	result, err := h.svc.WizardAddressRecordUpsert(r.Context(), principalFromContext(r.Context()), app.WizardAddressRecordInput{
		DNSProviderID: providerID, Hostname: req.Hostname, Type: req.Type,
		Content: req.Content, Proxied: req.Proxied, TTL: req.TTL,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleWizardDNSVerify(w http.ResponseWriter, r *http.Request) {
	var req wizardDNSVerifyRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var timeout time.Duration
	if raw := strings.TrimSpace(req.Timeout); raw != "" {
		parsed, parseErr := time.ParseDuration(raw)
		if parseErr != nil || parsed <= 0 || parsed > 10*time.Minute {
			h.writeProblem(w, r, domain.ValidationError("timeout", "must be a positive Go duration up to 10m such as 90s"))
			return
		}
		timeout = parsed
	}
	result, err := h.svc.WizardDNSVerify(r.Context(), principalFromContext(r.Context()), app.WizardDNSVerifyInput{
		Hostname: req.Hostname, Type: req.Type, Content: req.Content, Proxied: req.Proxied, Timeout: timeout,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleWizardPanelIssue(w http.ResponseWriter, r *http.Request) {
	var req wizardPanelIssueRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var accountID domain.ID
	if raw := strings.TrimSpace(req.ACMEAccountID); raw != "" {
		parsed, parseErr := domain.ParseID(raw)
		if parseErr != nil {
			h.writeProblem(w, r, domain.ValidationError("acme_account_id", "invalid ACME account id"))
			return
		}
		accountID = parsed
	}
	var providerID domain.ID
	if raw := strings.TrimSpace(req.DNSProviderID); raw != "" {
		parsed, parseErr := domain.ParseID(raw)
		if parseErr != nil {
			h.writeProblem(w, r, domain.ValidationError("dns_provider_id", "invalid DNS provider id"))
			return
		}
		providerID = parsed
	}
	view, err := h.svc.WizardPanelCertificateIssue(r.Context(), principalFromContext(r.Context()), app.WizardPanelCertInput{
		ACMEAccountID: accountID, DNSProviderID: providerID, Hostname: req.Hostname,
		DirectoryURL: req.DirectoryURL, ContactEmail: req.ContactEmail, AutoRenew: req.AutoRenew,
		Name: req.Name, Challenge: req.Challenge, HTTP01Listen: req.HTTP01Listen,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/certificates/"+string(view.ID))
	writeJSON(w, http.StatusCreated, view)
}

func (h *Handler) handleWizardManualDNSChallenge(w http.ResponseWriter, r *http.Request) {
	var req wizardManualDNSChallengeRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var accountID domain.ID
	if raw := strings.TrimSpace(req.ACMEAccountID); raw != "" {
		parsed, parseErr := domain.ParseID(raw)
		if parseErr != nil {
			h.writeProblem(w, r, domain.ValidationError("acme_account_id", "invalid ACME account id"))
			return
		}
		accountID = parsed
	}
	var propagation time.Duration
	if raw := strings.TrimSpace(req.PropagationTimeout); raw != "" {
		parsed, parseErr := time.ParseDuration(raw)
		if parseErr != nil || parsed <= 0 || parsed > 10*time.Minute {
			h.writeProblem(w, r, domain.ValidationError("propagation_timeout", "must be a positive Go duration up to 10m such as 5m"))
			return
		}
		propagation = parsed
	}
	view, err := h.svc.WizardManualDNSChallengePrepare(r.Context(), principalFromContext(r.Context()), app.WizardManualDNSChallengeInput{
		Hostname: req.Hostname, Name: req.Name, ACMEAccountID: accountID,
		DirectoryURL: req.DirectoryURL, ContactEmail: req.ContactEmail, AutoRenew: req.AutoRenew,
		PropagationTimeout: propagation,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, view)
}

func (h *Handler) handleWizardManualDNSComplete(w http.ResponseWriter, r *http.Request) {
	challengeID, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.WizardManualDNSChallengeComplete(r.Context(), principalFromContext(r.Context()), string(challengeID))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/certificates/"+string(view.ID))
	writeJSON(w, http.StatusCreated, view)
}

func (h *Handler) handleWizardPanelMaterial(w http.ResponseWriter, r *http.Request) {
	certID, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req wizardTLSMaterialRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	material, err := h.svc.WizardPanelTLSMaterial(r.Context(), principalFromContext(r.Context()), certID, req.Hostname)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, material)
}

func (h *Handler) handleWizardPanelCertForHostname(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "hostname"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	hostname := strings.TrimSpace(r.URL.Query().Get("hostname"))
	if hostname == "" {
		h.writeProblem(w, r, domain.ValidationError("hostname", "query parameter is required"))
		return
	}
	view, err := h.svc.WizardPanelCertificateForHostname(r.Context(), principalFromContext(r.Context()), hostname)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleWizardExpiryWatch(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "within"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	within := 30 * 24 * time.Hour
	if raw := strings.TrimSpace(r.URL.Query().Get("within")); raw != "" {
		parsed, parseErr := time.ParseDuration(raw)
		if parseErr != nil || parsed <= 0 || parsed > 365*24*time.Hour {
			h.writeProblem(w, r, domain.ValidationError("within", "must be a positive duration up to 8760h"))
			return
		}
		within = parsed
	}
	items, err := h.svc.WizardCertificateExpiryWatch(r.Context(), principalFromContext(r.Context()), within)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

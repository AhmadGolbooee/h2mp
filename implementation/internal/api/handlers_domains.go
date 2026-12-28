package api

import (
	"net/http"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
)

type domainSetupRequest struct {
	ApexDomain    string `json:"apex_domain"`
	PanelLabel    string `json:"panel_label"`
	PanelHostname string `json:"panel_hostname"`
	Regenerate    bool   `json:"regenerate"`
	DNSMethod     string `json:"dns_method"`
	DNSProviderID string `json:"dns_provider_id"`
	HTTP01Listen  string `json:"http01_listen"`
	IPv4          string `json:"ipv4"`
	IPv6          string `json:"ipv6"`
	PanelProxied  bool   `json:"panel_proxied"`
	PanelOnly     bool   `json:"panel_only"`
	ACMEAccountID string `json:"acme_account_id"`
	DirectoryURL  string `json:"directory_url"`
	ContactEmail  string `json:"contact_email"`
	AutoRenew     *bool  `json:"auto_renew"`
	VerifyDNS     bool   `json:"verify_dns"`
	DNSTimeout    string `json:"dns_timeout"`
}

func (req domainSetupRequest) toInput() (app.DomainSetupInput, error) {
	var in app.DomainSetupInput
	in.ApexDomain = strings.TrimSpace(req.ApexDomain)
	in.DNSMethod = strings.ToLower(strings.TrimSpace(req.DNSMethod))
	in.HTTP01Listen = strings.TrimSpace(req.HTTP01Listen)
	in.PanelLabel = strings.TrimSpace(req.PanelLabel)
	in.PanelHostname = strings.TrimSpace(req.PanelHostname)
	in.Regenerate = req.Regenerate
	in.IPv4 = strings.TrimSpace(req.IPv4)
	in.IPv6 = strings.TrimSpace(req.IPv6)
	in.PanelProxied = req.PanelProxied
	in.PanelOnly = req.PanelOnly
	in.DirectoryURL = strings.TrimSpace(req.DirectoryURL)
	in.ContactEmail = strings.TrimSpace(req.ContactEmail)
	in.VerifyDNS = req.VerifyDNS
	in.AutoRenew = true
	if req.AutoRenew != nil {
		in.AutoRenew = *req.AutoRenew
	}
	if raw := strings.TrimSpace(req.DNSProviderID); raw != "" {
		id, err := domain.ParseID(raw)
		if err != nil {
			return in, domain.ValidationError("dns_provider_id", "invalid DNS provider id")
		}
		in.DNSProviderID = id
	}
	if raw := strings.TrimSpace(req.ACMEAccountID); raw != "" {
		id, err := domain.ParseID(raw)
		if err != nil {
			return in, domain.ValidationError("acme_account_id", "invalid ACME account id")
		}
		in.ACMEAccountID = id
	}
	if raw := strings.TrimSpace(req.DNSTimeout); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed <= 0 || parsed > 10*time.Minute {
			return in, domain.ValidationError("dns_timeout", "must be a positive Go duration up to 10m such as 120s")
		}
		in.DNSTimeout = parsed
	}
	return in, nil
}

func (h *Handler) handleGetDomainConfiguration(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GetDomainConfiguration(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleSetupDomainConfiguration(w http.ResponseWriter, r *http.Request) {
	var req domainSetupRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	input, err := req.toInput()
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	result, err := h.svc.SetupDomainConfiguration(r.Context(), principalFromContext(r.Context()), input)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleRegenerateDomainPanelLabel(w http.ResponseWriter, r *http.Request) {
	var req domainSetupRequest
	if err := decodeJSON(r, &req, false); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	req.Regenerate = true
	req.PanelLabel = ""
	req.PanelHostname = ""
	input, err := req.toInput()
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	result, err := h.svc.SetupDomainConfiguration(r.Context(), principalFromContext(r.Context()), input)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleVerifyDomainConfiguration(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.VerifyDomainConfiguration(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, view)
}

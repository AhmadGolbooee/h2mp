package api

import (
	"net/http"
	"strings"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// --- certificates / ACME ---

type certificateImportRequest struct {
	Name       string  `json:"name"`
	CertPEM    string  `json:"cert_pem"`
	KeyPEM     string  `json:"key_pem"`
	InstanceID *string `json:"instance_id"`
	AutoRenew  bool    `json:"auto_renew"`
}

type certificateGenerateRequest struct {
	Name      string   `json:"name"`
	SANs      []string `json:"sans"`
	AutoRenew bool     `json:"auto_renew"`
}

type certificateAssignmentRequest struct {
	InstanceID string `json:"instance_id"`
	Confirm    bool   `json:"confirm"`
}

type acmeAccountRequest struct {
	Name         string `json:"name"`
	DirectoryURL string `json:"directory_url"`
	ContactEmail string `json:"contact_email"`
}

type acmeIssueRequest struct {
	Name          string   `json:"name"`
	AccountID     string   `json:"account_id"`
	Domains       []string `json:"domains"`
	HTTP01Listen  string   `json:"http01_listen"`
	Challenge     string   `json:"challenge"`
	DNSProviderID string   `json:"dns_provider_id"`
	AutoRenew     bool     `json:"auto_renew"`
}

type acmeRenewRequest struct {
	HTTP01Listen  string `json:"http01_listen"`
	Challenge     string `json:"challenge"`
	DNSProviderID string `json:"dns_provider_id"`
	Apply         bool   `json:"apply"`
	Confirm       bool   `json:"confirm"`
}

func (h *Handler) handleListCertificates(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "status", "origin", "instance_id", "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 100, 500)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	filter := store.CertificateFilter{Status: r.URL.Query().Get("status"), Origin: r.URL.Query().Get("origin"), Limit: limit}
	if raw := r.URL.Query().Get("instance_id"); raw != "" {
		id, parseErr := domain.ParseID(raw)
		if parseErr != nil {
			h.writeProblem(w, r, domain.ValidationError("instance_id", "invalid instance id"))
			return
		}
		filter.InstanceID = &id
	}
	items, err := h.svc.ListCertificates(r.Context(), principalFromContext(r.Context()), filter)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleGetCertificate(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GetCertificate(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleImportCertificate(w http.ResponseWriter, r *http.Request) {
	var req certificateImportRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.ImportCertificate(r.Context(), principalFromContext(r.Context()), app.CertificateImportInput{
		Name: req.Name, CertPEM: req.CertPEM, KeyPEM: req.KeyPEM, InstanceID: req.InstanceID, AutoRenew: req.AutoRenew,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/certificates/"+string(view.ID))
	writeJSON(w, http.StatusCreated, view)
}

func (h *Handler) handleGenerateCertificate(w http.ResponseWriter, r *http.Request) {
	var req certificateGenerateRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GenerateCertificate(r.Context(), principalFromContext(r.Context()), app.CertificateGenerateInput{Name: req.Name, SANs: req.SANs, AutoRenew: req.AutoRenew})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/certificates/"+string(view.ID))
	writeJSON(w, http.StatusCreated, view)
}

func (h *Handler) handleVerifyCertificate(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.VerifyCertificate(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleDeleteCertificate(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DeleteCertificate(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

func (h *Handler) handlePreviewCertificateAssignment(w http.ResponseWriter, r *http.Request) {
	certID, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req certificateAssignmentRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	instanceID, err := domain.ParseID(req.InstanceID)
	if err != nil {
		h.writeProblem(w, r, domain.ValidationError("instance_id", "invalid instance id"))
		return
	}
	view, err := h.svc.PreviewCertificateAssignment(r.Context(), principalFromContext(r.Context()), certID, instanceID)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleAssignCertificate(w http.ResponseWriter, r *http.Request) {
	certID, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req certificateAssignmentRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if !req.Confirm {
		h.writeProblem(w, r, domain.ValidationError("confirm", "explicit confirmation is required"))
		return
	}
	instanceID, err := domain.ParseID(req.InstanceID)
	if err != nil {
		h.writeProblem(w, r, domain.ValidationError("instance_id", "invalid instance id"))
		return
	}
	task, err := h.svc.AssignCertificate(r.Context(), principalFromContext(r.Context()), certID, instanceID, headerIdempotencyKey(r))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, operationAccepted(task))
}

func (h *Handler) handleRemoveCertificateAssignment(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.RemoveCertificateAssignment(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

func (h *Handler) handleListACMEAccounts(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 100, 500)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListACMEAccounts(r.Context(), principalFromContext(r.Context()), limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleCreateACMEAccount(w http.ResponseWriter, r *http.Request) {
	var req acmeAccountRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.CreateACMEAccount(r.Context(), principalFromContext(r.Context()), app.ACMEAccountInput{Name: req.Name, DirectoryURL: req.DirectoryURL, ContactEmail: req.ContactEmail})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/acme-accounts/"+string(view.ID))
	writeJSON(w, http.StatusCreated, view)
}

func (h *Handler) handleIssueACMECertificate(w http.ResponseWriter, r *http.Request) {
	var req acmeIssueRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	accountID, err := domain.ParseID(req.AccountID)
	if err != nil {
		h.writeProblem(w, r, domain.ValidationError("account_id", "invalid account id"))
		return
	}
	var dnsProviderID *domain.ID
	if raw := strings.TrimSpace(req.DNSProviderID); raw != "" {
		id, parseErr := domain.ParseID(raw)
		if parseErr != nil {
			h.writeProblem(w, r, domain.ValidationError("dns_provider_id", "invalid DNS provider id"))
			return
		}
		dnsProviderID = &id
	}
	result, err := h.svc.IssueACMECertificate(r.Context(), principalFromContext(r.Context()), app.ACMEIssueInput{
		Name: req.Name, AccountID: accountID, Domains: req.Domains, HTTP01Listen: req.HTTP01Listen,
		Challenge: req.Challenge, DNSProviderID: dnsProviderID, AutoRenew: req.AutoRenew,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/certificates/"+string(result.Certificate.ID))
	writeJSON(w, http.StatusCreated, result)
}

func (h *Handler) handleRenewCertificate(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req acmeRenewRequest
	if err := decodeJSON(r, &req, false); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if req.Apply && !req.Confirm {
		h.writeProblem(w, r, domain.ValidationError("confirm", "explicit confirmation is required to apply a renewed certificate"))
		return
	}
	var dnsProviderID *domain.ID
	if raw := strings.TrimSpace(req.DNSProviderID); raw != "" {
		parsed, parseErr := domain.ParseID(raw)
		if parseErr != nil {
			h.writeProblem(w, r, domain.ValidationError("dns_provider_id", "invalid DNS provider id"))
			return
		}
		dnsProviderID = &parsed
	}
	result, err := h.svc.RenewCertificate(r.Context(), principalFromContext(r.Context()), id, app.ACMERenewInput{
		HTTP01Listen: req.HTTP01Listen, Challenge: req.Challenge, DNSProviderID: dnsProviderID,
		Apply: req.Apply, IdempotencyKey: headerIdempotencyKey(r),
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// --- firewall ---

type firewallRuleRequest struct {
	ServerID       *string  `json:"server_id"`
	InstanceID     *string  `json:"instance_id"`
	RuleGroup      string   `json:"rule_group"`
	Description    string   `json:"description"`
	Priority       int      `json:"priority"`
	Family         string   `json:"family"`
	Protocol       string   `json:"protocol"`
	PortStart      int      `json:"port_start"`
	PortEnd        int      `json:"port_end"`
	Action         string   `json:"action"`
	SourceCIDRs    []string `json:"source_cidrs"`
	RedirectToPort *int     `json:"redirect_to_port"`
	Enabled        *bool    `json:"enabled"`
}

type firewallConfirmRequest struct {
	ServerID *string `json:"server_id"`
	Confirm  bool    `json:"confirm"`
}

type firewallRollbackRequest struct {
	ServerID   *string `json:"server_id"`
	SnapshotID string  `json:"snapshot_id"`
	Confirm    bool    `json:"confirm"`
}

func parseOptionalServerID(raw string) (*domain.ID, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	id, err := domain.ParseID(raw)
	if err != nil {
		return nil, domain.ValidationError("server_id", "invalid server id")
	}
	return &id, nil
}

func (h *Handler) handleListFirewallRules(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "limit", "server_id"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 200, 500)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	serverID, err := parseOptionalServerID(r.URL.Query().Get("server_id"))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListFirewallRulesForServer(r.Context(), principalFromContext(r.Context()), serverID, limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleGetFirewallRule(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	scope, err := domain.NewTenantScope(principalFromContext(r.Context()).TenantID)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	rule, err := h.svc.Store().Firewall().GetRule(r.Context(), scope, id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

func firewallInput(req firewallRuleRequest) app.FirewallRuleInput {
	return app.FirewallRuleInput{
		ServerID: req.ServerID, InstanceID: req.InstanceID, RuleGroup: req.RuleGroup, Description: req.Description, Priority: req.Priority,
		Family: req.Family, Protocol: req.Protocol, PortStart: req.PortStart, PortEnd: req.PortEnd, Action: req.Action,
		SourceCIDRs: req.SourceCIDRs, RedirectToPort: req.RedirectToPort, Enabled: req.Enabled,
	}
}

func (h *Handler) handleCreateFirewallRule(w http.ResponseWriter, r *http.Request) {
	var req firewallRuleRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	rule, err := h.svc.CreateFirewallRule(r.Context(), principalFromContext(r.Context()), firewallInput(req))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/firewall-rules/"+string(rule.ID))
	writeJSON(w, http.StatusCreated, rule)
}

func (h *Handler) handleUpdateFirewallRule(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req firewallRuleRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	rule, err := h.svc.UpdateFirewallRule(r.Context(), principalFromContext(r.Context()), id, firewallInput(req))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

func (h *Handler) handleDeleteFirewallRule(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DeleteFirewallRule(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

func (h *Handler) handleFirewallPlan(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "server_id"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	serverID, err := parseOptionalServerID(r.URL.Query().Get("server_id"))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.PlanFirewallForServer(r.Context(), principalFromContext(r.Context()), serverID)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleFirewallObserve(w http.ResponseWriter, r *http.Request) {
	var req firewallConfirmRequest
	if err := decodeJSON(r, &req, false); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var serverID *domain.ID
	if req.ServerID != nil {
		parsed, err := parseOptionalServerID(*req.ServerID)
		if err != nil {
			h.writeProblem(w, r, err)
			return
		}
		serverID = parsed
	}
	task, err := h.svc.ObserveFirewallForServer(r.Context(), principalFromContext(r.Context()), serverID)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, operationAccepted(task))
}

func (h *Handler) handleFirewallApply(w http.ResponseWriter, r *http.Request) {
	var req firewallConfirmRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if !req.Confirm {
		h.writeProblem(w, r, domain.ValidationError("confirm", "explicit confirmation is required"))
		return
	}
	var serverID *domain.ID
	if req.ServerID != nil {
		parsed, err := parseOptionalServerID(*req.ServerID)
		if err != nil {
			h.writeProblem(w, r, err)
			return
		}
		serverID = parsed
	}
	task, err := h.svc.ApplyFirewallForServer(r.Context(), principalFromContext(r.Context()), serverID, nil, headerIdempotencyKey(r))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, operationAccepted(task))
}

func (h *Handler) handleFirewallRollback(w http.ResponseWriter, r *http.Request) {
	var req firewallRollbackRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if !req.Confirm {
		h.writeProblem(w, r, domain.ValidationError("confirm", "explicit confirmation is required"))
		return
	}
	var serverID *domain.ID
	if req.ServerID != nil {
		parsed, err := parseOptionalServerID(*req.ServerID)
		if err != nil {
			h.writeProblem(w, r, err)
			return
		}
		serverID = parsed
	}
	task, err := h.svc.RollbackFirewallForServer(r.Context(), principalFromContext(r.Context()), serverID, req.SnapshotID)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, operationAccepted(task))
}

type firewallReconcileRequest struct {
	ServerID         string `json:"server_id"`
	PanelHTTPPort    int    `json:"panel_http_port"`
	PanelHTTPSPort   int    `json:"panel_https_port"`
	AgentGatewayPort int    `json:"agent_gateway_port"`
	IncludePanel     bool   `json:"include_panel"`
	Confirm          bool   `json:"confirm"`
}

func (h *Handler) handleFirewallReconcile(w http.ResponseWriter, r *http.Request) {
	var req firewallReconcileRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if !req.Confirm {
		h.writeProblem(w, r, domain.ValidationError("confirm", "explicit confirmation is required"))
		return
	}
	result, err := h.svc.ReconcileFirewall(r.Context(), principalFromContext(r.Context()), app.FirewallReconcileInput{
		ServerID: req.ServerID, PanelHTTPPort: req.PanelHTTPPort, PanelHTTPSPort: req.PanelHTTPSPort,
		AgentGatewayPort: req.AgentGatewayPort, IncludePanel: req.IncludePanel,
	}, headerIdempotencyKey(r))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	status := http.StatusOK
	if result.Task != nil {
		status = http.StatusAccepted
	}
	writeJSON(w, status, result)
}

func (h *Handler) handleFirewallReconciliationReport(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "server_id"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	serverID, err := parseOptionalServerID(r.URL.Query().Get("server_id"))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	report, err := h.svc.FirewallPortReportForServer(r.Context(), principalFromContext(r.Context()), serverID)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// --- ports ---

type portAllocationRequest struct {
	InstanceID *string `json:"instance_id"`
	Protocol   string  `json:"protocol"`
	Purpose    string  `json:"purpose"`
	PoolStart  int     `json:"pool_start"`
	PoolEnd    int     `json:"pool_end"`
	Count      int     `json:"count"`
	PortStart  int     `json:"port_start"`
	PortEnd    int     `json:"port_end"`
}

func (h *Handler) handleListPorts(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "instance_id", "protocol", "purpose", "status", "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 200, 500)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	filter := store.PortAllocationFilter{Protocol: r.URL.Query().Get("protocol"), Purpose: r.URL.Query().Get("purpose"), Status: r.URL.Query().Get("status"), Limit: limit}
	if raw := r.URL.Query().Get("instance_id"); raw != "" {
		id, parseErr := domain.ParseID(raw)
		if parseErr != nil {
			h.writeProblem(w, r, domain.ValidationError("instance_id", "invalid instance id"))
			return
		}
		filter.InstanceID = &id
	}
	items, err := h.svc.ListPorts(r.Context(), principalFromContext(r.Context()), filter)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleCreatePortAllocation(w http.ResponseWriter, r *http.Request) {
	var req portAllocationRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	alloc, err := h.svc.CreatePortAllocation(r.Context(), principalFromContext(r.Context()), app.PortAllocationInput{
		InstanceID: req.InstanceID, Protocol: req.Protocol, Purpose: req.Purpose, PoolStart: req.PoolStart,
		PoolEnd: req.PoolEnd, Count: req.Count, PortStart: req.PortStart, PortEnd: req.PortEnd,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/ports/"+string(alloc.ID))
	writeJSON(w, http.StatusCreated, alloc)
}

func (h *Handler) handleReleasePort(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.ReleasePort(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

func (h *Handler) handleCheckPort(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	task, err := h.svc.CheckPortAvailability(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, operationAccepted(task))
}

func (h *Handler) handlePortHistory(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 100, 500)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.PortHistory(r.Context(), principalFromContext(r.Context()), limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

// --- hopping ---

type hoppingRequest struct {
	Name               string `json:"name"`
	InstanceID         string `json:"instance_id"`
	PortSet            string `json:"port_set"`
	PortStart          int    `json:"port_start"`
	PortEnd            int    `json:"port_end"`
	IntervalMode       string `json:"interval_mode"`
	IntervalSeconds    *int   `json:"interval_seconds"`
	MinIntervalSeconds *int   `json:"min_interval_seconds"`
	MaxIntervalSeconds *int   `json:"max_interval_seconds"`
	Enabled            *bool  `json:"enabled"`
}

func (h *Handler) handleListHoppingProfiles(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "instance_id", "include_deleted", "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 100, 500)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var instanceID *domain.ID
	if raw := r.URL.Query().Get("instance_id"); raw != "" {
		id, parseErr := domain.ParseID(raw)
		if parseErr != nil {
			h.writeProblem(w, r, domain.ValidationError("instance_id", "invalid instance id"))
			return
		}
		instanceID = &id
	}
	includeDeleted := r.URL.Query().Get("include_deleted") == "true" || r.URL.Query().Get("include_deleted") == "1"
	items, err := h.svc.ListHoppingProfiles(r.Context(), principalFromContext(r.Context()), instanceID, includeDeleted, limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func hoppingInput(req hoppingRequest) app.HoppingProfileInput {
	return app.HoppingProfileInput{
		Name: req.Name, InstanceID: req.InstanceID, PortSet: req.PortSet,
		PortStart: req.PortStart, PortEnd: req.PortEnd,
		IntervalMode: req.IntervalMode, IntervalSeconds: req.IntervalSeconds,
		MinIntervalSeconds: req.MinIntervalSeconds, MaxIntervalSeconds: req.MaxIntervalSeconds, Enabled: req.Enabled,
	}
}

func (h *Handler) handleCreateHoppingProfile(w http.ResponseWriter, r *http.Request) {
	var req hoppingRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	profile, err := h.svc.CreateHoppingProfile(r.Context(), principalFromContext(r.Context()), hoppingInput(req))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/hopping-profiles/"+string(profile.ID))
	writeJSON(w, http.StatusCreated, profile)
}

func (h *Handler) handleGetHoppingProfile(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	profile, err := h.svc.GetHoppingProfile(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func (h *Handler) handleUpdateHoppingProfile(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req hoppingRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	profile, err := h.svc.UpdateHoppingProfile(r.Context(), principalFromContext(r.Context()), id, hoppingInput(req))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func (h *Handler) handleDeleteHoppingProfile(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DeleteHoppingProfile(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

func (h *Handler) handlePreviewHoppingProfile(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.PreviewHoppingProfile(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleApplyHoppingProfile(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req firewallConfirmRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if !req.Confirm {
		h.writeProblem(w, r, domain.ValidationError("confirm", "explicit confirmation is required"))
		return
	}
	task, err := h.svc.ApplyHoppingProfile(r.Context(), principalFromContext(r.Context()), id, headerIdempotencyKey(r))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, operationAccepted(task))
}

func (h *Handler) handleDisableHoppingProfile(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req firewallConfirmRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if !req.Confirm {
		h.writeProblem(w, r, domain.ValidationError("confirm", "explicit confirmation is required"))
		return
	}
	task, err := h.svc.DisableHoppingProfile(r.Context(), principalFromContext(r.Context()), id, headerIdempotencyKey(r))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, operationAccepted(task))
}

func (h *Handler) handleRollbackHoppingProfile(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req firewallConfirmRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if !req.Confirm {
		h.writeProblem(w, r, domain.ValidationError("confirm", "explicit confirmation is required"))
		return
	}
	task, err := h.svc.RollbackHoppingProfile(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, operationAccepted(task))
}

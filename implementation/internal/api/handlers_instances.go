package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
)

type createInstanceRequest struct {
	Name     string          `json:"name"`
	ServerID *string         `json:"server_id,omitempty"`
	Config   json.RawMessage `json:"config"`
}

type applyInstanceConfigRequest struct {
	Generation int64 `json:"generation"`
}

func (h *Handler) instanceScope(r *http.Request) (*app.Principal, domain.TenantScope, error) {
	principal := principalFromContext(r.Context())
	if principal == nil {
		return nil, domain.TenantScope{}, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, domain.TenantScope{}, err
	}
	return principal, scope, nil
}

func headerIdempotencyKey(r *http.Request) *string {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		return nil
	}
	return &key
}

func (h *Handler) handleCreateInstance(w http.ResponseWriter, r *http.Request) {
	principal, _, err := h.instanceScope(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req createInstanceRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if len(req.Config) == 0 {
		h.writeProblem(w, r, domain.ValidationError("config", "config is required"))
		return
	}
	cfg, err := core.ParseConfigInput(req.Config)
	if err != nil {
		h.writeProblem(w, r, domain.ValidationError("config", "%s", coreErrorDetail(err)))
		return
	}
	view, err := h.svc.CreateInstance(r.Context(), principal, app.CreateInstanceInput{Name: req.Name, ServerID: req.ServerID, Config: cfg})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/instances/"+string(view.Instance.ID))
	writeJSON(w, http.StatusCreated, view)
}

func (h *Handler) handleListInstances(w http.ResponseWriter, r *http.Request) {
	principal, _, err := h.instanceScope(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := rejectUnknownQuery(r, "limit", "cursor", "sort", "status", "server_id", "enabled"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := queryPageLimit(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	enabled, err := queryBool(r, "enabled")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	q := r.URL.Query()
	page, err := h.svc.ListInstancesPage(r.Context(), principal, app.InstanceListInput{
		PageInput: app.PageInput{Limit: limit, Cursor: q.Get("cursor"), Sort: q.Get("sort")},
		Status:    q.Get("status"), ServerID: q.Get("server_id"), Enabled: enabled,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listResponse[app.InstanceView]{Items: page.Items, NextCursor: page.NextCursor})
}

func (h *Handler) handleGetInstance(w http.ResponseWriter, r *http.Request) {
	principal, _, err := h.instanceScope(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GetInstance(r.Context(), principal, id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleGetInstanceStatus(w http.ResponseWriter, r *http.Request) {
	principal, _, err := h.instanceScope(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GetInstanceStatus(r.Context(), principal, id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleGetInstanceConfig(w http.ResponseWriter, r *http.Request) {
	principal, _, err := h.instanceScope(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GetInstanceConfig(r.Context(), principal, id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handlePutInstanceConfig(w http.ResponseWriter, r *http.Request) {
	principal, _, err := h.instanceScope(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	cfg, err := core.ParseConfigInput(bodyFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, domain.ValidationError("config", "%s", coreErrorDetail(err)))
		return
	}
	meta, err := h.svc.CreateConfigRevision(r.Context(), principal, id, cfg)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/instances/"+string(id)+"/config")
	writeJSON(w, http.StatusCreated, meta)
}

func (h *Handler) handleValidateInstanceConfig(w http.ResponseWriter, r *http.Request) {
	principal, _, err := h.instanceScope(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	for key := range r.URL.Query() {
		if key != "against" {
			h.writeProblem(w, r, domain.NewError(domain.ProblemInvalidQuery, "unsupported query parameter"))
			return
		}
	}
	cfg, err := core.ParseConfigInput(bodyFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, domain.ValidationError("config", "%s", coreErrorDetail(err)))
		return
	}
	out, err := h.svc.ValidateInstanceConfigAgainst(r.Context(), principal, id, cfg, r.URL.Query().Get("against"))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) handleDeleteInstance(w http.ResponseWriter, r *http.Request) {
	principal, _, err := h.instanceScope(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DecommissionInstance(r.Context(), principal, id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

type rollbackInstanceConfigRequest struct {
	Generation int64 `json:"generation"`
}

func (h *Handler) handleRollbackInstanceConfig(w http.ResponseWriter, r *http.Request) {
	principal, _, err := h.instanceScope(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req rollbackInstanceConfigRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if req.Generation < 1 {
		h.writeProblem(w, r, domain.ValidationError("generation", "must be >= 1"))
		return
	}
	task, err := h.svc.RollbackInstanceConfig(r.Context(), principal, id, req.Generation, headerIdempotencyKey(r))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, operationAccepted(task))
}

func (h *Handler) handleApplyInstanceConfig(w http.ResponseWriter, r *http.Request) {
	principal, _, err := h.instanceScope(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req applyInstanceConfigRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if req.Generation < 1 {
		h.writeProblem(w, r, domain.ValidationError("generation", "must be >= 1"))
		return
	}
	task, err := h.svc.ApplyInstanceConfig(r.Context(), principal, id, req.Generation, headerIdempotencyKey(r))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, operationAccepted(task))
}

func (h *Handler) handleInstanceAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principal, _, err := h.instanceScope(r)
		if err != nil {
			h.writeProblem(w, r, err)
			return
		}
		id, err := parsePathID(r)
		if err != nil {
			h.writeProblem(w, r, err)
			return
		}
		task, err := h.svc.InstanceAction(r.Context(), principal, id, action, headerIdempotencyKey(r))
		if err != nil {
			h.writeProblem(w, r, err)
			return
		}
		writeJSON(w, http.StatusAccepted, operationAccepted(task))
	}
}

type operationAcceptedDTO struct {
	OperationID string            `json:"operation_id"`
	Status      string            `json:"status"`
	Links       map[string]string `json:"links"`
}

func operationAccepted(task domain.OperationTask) operationAcceptedDTO {
	self := "/api/v1/operations/" + string(task.ID)
	return operationAcceptedDTO{OperationID: string(task.ID), Status: string(task.Status), Links: map[string]string{"self": self}}
}

func (h *Handler) handleListCoreVersions(w http.ResponseWriter, r *http.Request) {
	versions, err := h.svc.ListCoreVersions(r.Context())
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(versions))
}

func (h *Handler) handleCoreCapabilities(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.CoreCapabilities(strings.TrimSpace(r.URL.Query().Get("version")))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func coreErrorDetail(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if strings.Contains(strings.ToLower(msg), "password") || strings.Contains(msg, "secret") || strings.Contains(msg, "key") {
		return "invalid configuration"
	}
	return msg
}

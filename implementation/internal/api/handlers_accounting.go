package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
)

func parseParamID(r *http.Request, name string) (domain.ID, error) {
	id, err := domain.ParseID(pathParam(r, name))
	if err != nil {
		return "", domain.ValidationError(name, "invalid id")
	}
	return id, nil
}

type putQuotaRequest struct {
	Quotas      []app.QuotaInput `json:"quotas"`
	Period      string           `json:"period"`
	LimitBytes  *int64           `json:"limit_bytes"`
	ResetAnchor string           `json:"reset_anchor"`
	Action      string           `json:"action"`
	Enabled     *bool            `json:"enabled"`
}

func (h *Handler) handleGetUserQuota(w http.ResponseWriter, r *http.Request) {
	id, err := parseParamID(r, "id")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.GetUserQuotas(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handlePutUserQuota(w http.ResponseWriter, r *http.Request) {
	id, err := parseParamID(r, "id")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req putQuotaRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	inputs := req.Quotas
	if len(inputs) == 0 && strings.TrimSpace(req.Period) != "" {
		if req.LimitBytes == nil {
			h.writeProblem(w, r, domain.ValidationError("limit_bytes", "is required"))
			return
		}
		inputs = []app.QuotaInput{{
			Period: req.Period, LimitBytes: *req.LimitBytes, ResetAnchor: req.ResetAnchor,
			Action: req.Action, Enabled: req.Enabled,
		}}
	}
	if inputs == nil {
		inputs = []app.QuotaInput{}
	}
	items, err := h.svc.ReplaceUserQuotas(r.Context(), principalFromContext(r.Context()), id, inputs)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleGetUserUsage(w http.ResponseWriter, r *http.Request) {
	id, err := parseParamID(r, "id")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GetUserUsage(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type resetUsageRequest struct {
	Reason string `json:"reason"`
}

func (h *Handler) handleResetUserUsage(w http.ResponseWriter, r *http.Request) {
	id, err := parseParamID(r, "id")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req resetUsageRequest
	if err := decodeJSON(r, &req, false); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.ResetUserUsage(r.Context(), principalFromContext(r.Context()), id, req.Reason)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleKickUser(w http.ResponseWriter, r *http.Request) {
	id, err := parseParamID(r, "id")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	tasks, err := h.svc.KickUser(r.Context(), principalFromContext(r.Context()), id, "manual")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	out := make([]operationDTO, 0, len(tasks))
	for _, task := range tasks {
		out = append(out, newOperationDTO(task))
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"tasks": out, "scope": "user_auth_id_all_connections"})
}

func (h *Handler) handleListInstanceSessions(w http.ResponseWriter, r *http.Request) {
	id, err := parseParamID(r, "id")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListInstanceSessions(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleKickInstanceSession(w http.ResponseWriter, r *http.Request) {
	instanceID, err := parseParamID(r, "id")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	sessionID, err := parseParamID(r, "session_id")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	tasks, err := h.svc.KickInstanceSession(r.Context(), principalFromContext(r.Context()), instanceID, sessionID)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	out := make([]operationDTO, 0, len(tasks))
	for _, task := range tasks {
		out = append(out, newOperationDTO(task))
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"tasks": out, "auth_id_scope": true})
}

func parseUsageQuery(r *http.Request) (app.UsageQuery, error) {
	q := r.URL.Query()
	out := app.UsageQuery{Granularity: q.Get("granularity")}
	parseIDQuery := func(name string) (*domain.ID, error) {
		raw := strings.TrimSpace(q.Get(name))
		if raw == "" {
			return nil, nil
		}
		id, err := domain.ParseID(raw)
		if err != nil {
			return nil, domain.ValidationError(name, "invalid id")
		}
		return &id, nil
	}
	var err error
	if out.UserID, err = parseIDQuery("user_id"); err != nil {
		return out, err
	}
	if out.ServerID, err = parseIDQuery("server_id"); err != nil {
		return out, err
	}
	if out.InstanceID, err = parseIDQuery("instance_id"); err != nil {
		return out, err
	}
	parseTimeQuery := func(name string) (*time.Time, error) {
		raw := strings.TrimSpace(q.Get(name))
		if raw == "" {
			return nil, nil
		}
		t, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return nil, domain.ValidationError(name, "must be RFC3339")
		}
		t = t.UTC()
		return &t, nil
	}
	if out.From, err = parseTimeQuery("from"); err != nil {
		return out, err
	}
	if out.To, err = parseTimeQuery("to"); err != nil {
		return out, err
	}
	return out, nil
}

func (h *Handler) handleQueryUsage(w http.ResponseWriter, r *http.Request) {
	q, err := parseUsageQuery(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.QueryUsage(r.Context(), principalFromContext(r.Context()), q)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleExportUsage(w http.ResponseWriter, r *http.Request) {
	q, err := parseUsageQuery(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	format := r.URL.Query().Get("format")
	contentType, data, err := h.svc.ExportUsage(r.Context(), principalFromContext(r.Context()), q, format)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="usage.`+map[bool]string{true: "csv", false: "json"}[strings.Contains(contentType, "csv")]+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (h *Handler) handleListAccountingGaps(w http.ResponseWriter, r *http.Request) {
	limit := 200
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 500 {
			h.writeProblem(w, r, domain.ValidationError("limit", "must be 1-500"))
			return
		}
		limit = v
	}
	items, err := h.svc.ListAccountingGaps(r.Context(), principalFromContext(r.Context()), r.URL.Query().Get("status"), limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

type resolveGapRequest struct {
	Resolution     string `json:"resolution"`
	EvidenceSHA256 string `json:"evidence_sha256"`
}

func (h *Handler) handleResolveAccountingGap(w http.ResponseWriter, r *http.Request) {
	id, err := parseParamID(r, "id")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req resolveGapRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	gap, err := h.svc.ResolveAccountingGap(r.Context(), principalFromContext(r.Context()), id, req.Resolution, req.EvidenceSHA256)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, gap)
}

func (h *Handler) handleAccountingSweep(w http.ResponseWriter, r *http.Request) {
	result, err := h.svc.SweepAccounting(r.Context())
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/logging"
)

func parseOptionalTime(raw, field string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t, err = time.Parse(time.RFC3339, raw)
	}
	if err != nil {
		return nil, domain.ValidationError(field, "must be an RFC3339 timestamp")
	}
	t = t.UTC()
	return &t, nil
}

func parseLimitQuery(r *http.Request, def, max int) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("limit"))
	if raw == "" {
		return def, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 1 || v > max {
		return 0, domain.NewError(domain.ProblemInvalidQuery, "limit out of range")
	}
	return v, nil
}

// --- preferences / saved views / dashboard / search ---

func (h *Handler) handleGetDashboardPreference(w http.ResponseWriter, r *http.Request) {
	view, err := h.svc.GetDashboardPreference(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type dashboardPreferenceRequest struct {
	Dashboard      json.RawMessage `json:"dashboard"`
	RefreshSeconds *int            `json:"refresh_seconds"`
}

func (h *Handler) handleUpdateDashboardPreference(w http.ResponseWriter, r *http.Request) {
	var req dashboardPreferenceRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.UpdateDashboardPreference(r.Context(), principalFromContext(r.Context()), app.UpdateDashboardPreferenceInput{
		Dashboard: req.Dashboard, RefreshSeconds: req.RefreshSeconds,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleListSavedViews(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "resource"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListSavedViews(r.Context(), principalFromContext(r.Context()), r.URL.Query().Get("resource"))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

type savedViewRequest struct {
	Resource  string          `json:"resource"`
	Name      string          `json:"name"`
	Filters   json.RawMessage `json:"filters"`
	Sort      string          `json:"sort"`
	Columns   json.RawMessage `json:"columns"`
	PageSize  int             `json:"page_size"`
	IsDefault bool            `json:"is_default"`
}

func (h *Handler) handleCreateSavedView(w http.ResponseWriter, r *http.Request) {
	var req savedViewRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.CreateSavedView(r.Context(), principalFromContext(r.Context()), app.SavedViewInput{
		Resource: req.Resource, Name: req.Name, Filters: req.Filters, Sort: req.Sort, Columns: req.Columns,
		PageSize: req.PageSize, IsDefault: req.IsDefault,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/saved-views/"+string(view.ID))
	writeJSON(w, http.StatusCreated, view)
}

func (h *Handler) handleUpdateSavedView(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req savedViewRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.UpdateSavedView(r.Context(), principalFromContext(r.Context()), id, app.SavedViewInput{
		Resource: req.Resource, Name: req.Name, Filters: req.Filters, Sort: req.Sort, Columns: req.Columns,
		PageSize: req.PageSize, IsDefault: req.IsDefault,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleDeleteSavedView(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DeleteSavedView(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

func (h *Handler) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "range", "from", "to"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	q := r.URL.Query()
	from, err := parseOptionalTime(q.Get("from"), "from")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	to, err := parseOptionalTime(q.Get("to"), "to")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.Dashboard(r.Context(), principalFromContext(r.Context()), app.DashboardQuery{Range: q.Get("range"), From: from, To: to})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleGlobalSearch(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "q", "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 10, 25)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	result, err := h.svc.GlobalSearch(r.Context(), principalFromContext(r.Context()), r.URL.Query().Get("q"), limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// --- user groups / notes ---

type userGroupRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (h *Handler) handleListUserGroups(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 100, 500)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListUserGroups(r.Context(), principalFromContext(r.Context()), limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleCreateUserGroup(w http.ResponseWriter, r *http.Request) {
	var req userGroupRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	group, err := h.svc.CreateUserGroup(r.Context(), principalFromContext(r.Context()), app.UserGroupInput{Name: req.Name, Description: req.Description})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/user-groups/"+string(group.ID))
	writeJSON(w, http.StatusCreated, group)
}

func (h *Handler) handleGetUserGroup(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	group, members, err := h.svc.GetUserGroup(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"group": group, "member_ids": members})
}

func (h *Handler) handleUpdateUserGroup(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	expected, err := parseIfMatch(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req userGroupRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	group, err := h.svc.UpdateUserGroup(r.Context(), principalFromContext(r.Context()), id, app.UserGroupInput{Name: req.Name, Description: req.Description}, expected)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, group)
}

func (h *Handler) handleDeleteUserGroup(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DeleteUserGroup(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

type groupMembersRequest struct {
	UserIDs []string `json:"user_ids"`
}

func (h *Handler) handleReplaceGroupMembers(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req groupMembersRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if req.UserIDs == nil {
		req.UserIDs = []string{}
	}
	members, err := h.svc.ReplaceUserGroupMembers(r.Context(), principalFromContext(r.Context()), id, req.UserIDs)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"group_id": string(id), "member_ids": members})
}

type userNoteRequest struct {
	Body string `json:"body"`
}

func (h *Handler) handleListUserNotes(w http.ResponseWriter, r *http.Request) {
	userID, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := rejectUnknownQuery(r, "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 50, 200)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListUserNotes(r.Context(), principalFromContext(r.Context()), userID, limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleCreateUserNote(w http.ResponseWriter, r *http.Request) {
	userID, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req userNoteRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	note, err := h.svc.CreateUserNote(r.Context(), principalFromContext(r.Context()), userID, app.UserNoteInput{Body: req.Body})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/users/"+string(userID)+"/notes/"+string(note.ID))
	writeJSON(w, http.StatusCreated, note)
}

func (h *Handler) handleUpdateUserNote(w http.ResponseWriter, r *http.Request) {
	noteID, err := parseParamID(r, "note_id")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	expected, err := parseIfMatch(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req userNoteRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	note, err := h.svc.UpdateUserNote(r.Context(), principalFromContext(r.Context()), noteID, app.UserNoteInput{Body: req.Body}, expected)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, note)
}

func (h *Handler) handleDeleteUserNote(w http.ResponseWriter, r *http.Request) {
	noteID, err := parseParamID(r, "note_id")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DeleteUserNote(r.Context(), principalFromContext(r.Context()), noteID); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

func (h *Handler) handleGetUserDetail(w http.ResponseWriter, r *http.Request) {
	userID, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GetUserDetail(r.Context(), principalFromContext(r.Context()), userID)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleGetUserTimeline(w http.ResponseWriter, r *http.Request) {
	userID, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.GetUserTimeline(r.Context(), principalFromContext(r.Context()), userID)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

type bulkUsersRequest struct {
	Action          string           `json:"action"`
	UserIDs         []string         `json:"user_ids"`
	AccessProfileID string           `json:"access_profile_id"`
	Quotas          []app.QuotaInput `json:"quotas"`
}

func (h *Handler) handleBulkUsersPreview(w http.ResponseWriter, r *http.Request) {
	var req bulkUsersRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	preview, err := h.svc.PreviewBulkUsers(r.Context(), principalFromContext(r.Context()), app.BulkUserInput{
		Action: req.Action, UserIDs: req.UserIDs, AccessProfileID: req.AccessProfileID, Quotas: req.Quotas,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (h *Handler) handleBulkUsersExecute(w http.ResponseWriter, r *http.Request) {
	var req bulkUsersRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	result, err := h.svc.ExecuteBulkUsers(r.Context(), principalFromContext(r.Context()), app.BulkUserInput{
		Action: req.Action, UserIDs: req.UserIDs, AccessProfileID: req.AccessProfileID, Quotas: req.Quotas,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type importUsersRequest struct {
	Rows []app.ImportUserRow `json:"rows"`
}

func (h *Handler) handleImportUsers(dryRun bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req importUsersRequest
		if err := decodeJSON(r, &req, true); err != nil {
			h.writeProblem(w, r, err)
			return
		}
		result, err := h.svc.ImportUsers(r.Context(), principalFromContext(r.Context()), req.Rows, dryRun)
		if err != nil {
			h.writeProblem(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	}
}

func (h *Handler) handleExportUsers(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "format", "fields"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	format := r.URL.Query().Get("format")
	var fields []string
	if raw := strings.TrimSpace(r.URL.Query().Get("fields")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if part = strings.TrimSpace(part); part != "" {
				fields = append(fields, part)
			}
		}
	}
	contentType, data, err := h.svc.ExportUsers(r.Context(), principalFromContext(r.Context()), format, fields)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	ext := "json"
	if strings.Contains(contentType, "csv") {
		ext = "csv"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="users.`+ext+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// --- system logs/settings/config templates/security dashboard ---

func (h *Handler) handleSystemLogs(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "level", "q", "from", "to", "limit", "offset"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.Authorize(r.Context(), principalFromContext(r.Context()), "diagnostics:read"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 100, 500)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	offset := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		v, convErr := strconv.Atoi(raw)
		if convErr != nil || v < 0 {
			h.writeProblem(w, r, domain.NewError(domain.ProblemInvalidQuery, "offset must be non-negative"))
			return
		}
		offset = v
	}
	from, err := parseOptionalTime(r.URL.Query().Get("from"), "from")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	to, err := parseOptionalTime(r.URL.Query().Get("to"), "to")
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	entries, total := h.cfg.LogBuffer.Entries(logging.Filter{
		Level: r.URL.Query().Get("level"), Query: r.URL.Query().Get("q"), From: from, To: to, Limit: limit, Offset: offset,
	})
	writeJSON(w, http.StatusOK, map[string]any{"items": entries, "total": total, "limit": limit, "offset": offset, "bounded_ring": true})
}

func (h *Handler) handleGetSystemSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := h.svc.GetSystemSettings(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (h *Handler) handleUpdateSystemSettings(w http.ResponseWriter, r *http.Request) {
	var req app.SystemSettings
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	settings, err := h.svc.UpdateSystemSettings(r.Context(), principalFromContext(r.Context()), req)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (h *Handler) handleListConfigTemplates(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListConfigTemplates(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleSecurityDashboard(w http.ResponseWriter, r *http.Request) {
	view, err := h.svc.SecurityDashboard(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

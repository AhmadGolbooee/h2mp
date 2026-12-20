package api

import (
	"net/http"
	"strconv"
	"strings"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
)

func parsePathID(r *http.Request) (domain.ID, error) {
	id, err := domain.ParseID(pathParam(r, "id"))
	if err != nil {
		return "", domain.ValidationError("id", "invalid id")
	}
	return id, nil
}

func parseIfMatch(r *http.Request) (*domain.Version, error) {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" {
		return nil, nil
	}
	if raw == "*" || strings.HasPrefix(raw, "W/") {
		return nil, domain.ValidationError("If-Match", "must be a strong entity version")
	}
	trimmed := strings.Trim(raw, `"`)
	if strings.ContainsAny(trimmed, `,"`) {
		return nil, domain.ValidationError("If-Match", "must be a single entity version")
	}
	parsed, err := strconv.ParseUint(trimmed, 10, 64)
	if err != nil || parsed == 0 {
		return nil, domain.ValidationError("If-Match", "must be a positive version number")
	}
	v := domain.Version(parsed)
	return &v, nil
}

type createAdminRequest struct {
	Username    string   `json:"username"`
	DisplayName string   `json:"display_name"`
	Email       string   `json:"email"`
	RoleIDs     []string `json:"role_ids"`
}

func parseRoleIDs(raw []string) ([]domain.ID, error) {
	ids := make([]domain.ID, 0, len(raw))
	for _, value := range raw {
		id, err := domain.ParseID(value)
		if err != nil {
			return nil, domain.ValidationError("role_ids", "invalid role id")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (h *Handler) handleListAdmins(w http.ResponseWriter, r *http.Request) {
	details, err := h.svc.ListAdminsWithRoles(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items := make([]adminDetailDTO, 0, len(details))
	for _, d := range details {
		items = append(items, newAdminDetailDTO(d))
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleCreateAdmin(w http.ResponseWriter, r *http.Request) {
	var req createAdminRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	roleIDs, err := parseRoleIDs(req.RoleIDs)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	principal := principalFromContext(r.Context())
	admin, password, err := h.svc.CreateAdmin(r.Context(), principal, app.CreateAdminInput{
		Username: req.Username, DisplayName: req.DisplayName, Email: req.Email, RoleIDs: roleIDs,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	detail := app.AdminDetail{Administrator: admin}
	if loaded, loadErr := h.svc.GetAdminWithRoles(r.Context(), principal, admin.ID); loadErr == nil {
		detail = loaded
	}
	w.Header().Set("Location", "/api/v1/admins/"+string(admin.ID))
	writeJSON(w, http.StatusCreated, map[string]any{
		"administrator":        newAdminDetailDTO(detail),
		"one_time_password":    password,
		"must_change_password": true,
		"expires_at":           admin.BootstrapExpiresAt,
	})
}

func (h *Handler) handleGetAdmin(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	detail, err := h.svc.GetAdminWithRoles(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, newAdminDetailDTO(detail))
}

type updateAdminRequest struct {
	DisplayName *string  `json:"display_name"`
	Email       *string  `json:"email"`
	Locale      *string  `json:"locale"`
	RoleIDs     []string `json:"role_ids"`
}

func (h *Handler) handleUpdateAdmin(w http.ResponseWriter, r *http.Request) {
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
	var req updateAdminRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	input := app.UpdateAdminInput{
		DisplayName: req.DisplayName, Email: req.Email, Locale: req.Locale, ExpectedVersion: expected,
	}
	if req.RoleIDs != nil {
		roleIDs, err := parseRoleIDs(req.RoleIDs)
		if err != nil {
			h.writeProblem(w, r, err)
			return
		}
		input.RoleIDs = &roleIDs
	}
	if input.DisplayName == nil && input.Email == nil && input.Locale == nil && input.RoleIDs == nil {
		h.writeProblem(w, r, domain.ValidationError("body", "no updatable fields provided"))
		return
	}
	principal := principalFromContext(r.Context())
	admin, err := h.svc.UpdateAdmin(r.Context(), principal, id, input)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	detail := app.AdminDetail{Administrator: admin}
	if loaded, loadErr := h.svc.GetAdminWithRoles(r.Context(), principal, admin.ID); loadErr == nil {
		detail = loaded
	}
	writeJSON(w, http.StatusOK, newAdminDetailDTO(detail))
}

func (h *Handler) handleDeleteAdmin(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DeleteAdmin(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

func (h *Handler) handleDisableAdmin(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DisableAdmin(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

func (h *Handler) handleResetAdminPassword(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	password, err := h.svc.ResetAdminPassword(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"one_time_password":    password,
		"must_change_password": true,
	})
}

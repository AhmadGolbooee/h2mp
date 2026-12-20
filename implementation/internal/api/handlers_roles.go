package api

import (
	"net/http"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
)

func (h *Handler) handleListPermissions(w http.ResponseWriter, r *http.Request) {
	perms, err := h.svc.ListPermissions(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(perms))
}

func (h *Handler) handleListRoles(w http.ResponseWriter, r *http.Request) {
	roles, err := h.svc.ListRoles(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items := make([]roleDTO, 0, len(roles))
	for _, role := range roles {
		items = append(items, newRoleDTO(role))
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

type createRoleRequest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
}

func (h *Handler) handleCreateRole(w http.ResponseWriter, r *http.Request) {
	var req createRoleRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	role, err := h.svc.CreateRole(r.Context(), principalFromContext(r.Context()), app.CreateRoleInput{
		Name: req.Name, Description: req.Description, Permissions: req.Permissions,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/roles/"+string(role.Role.ID))
	writeJSON(w, http.StatusCreated, newRoleDTO(role))
}

func (h *Handler) handleGetRole(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	role, err := h.svc.GetRole(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, newRoleDTO(role))
}

type updateRoleRequest struct {
	Name        *string   `json:"name"`
	Description *string   `json:"description"`
	Permissions *[]string `json:"permissions"`
}

func (h *Handler) handleUpdateRole(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req updateRoleRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if req.Name == nil && req.Description == nil && req.Permissions == nil {
		h.writeProblem(w, r, domain.ValidationError("body", "no updatable fields provided"))
		return
	}
	role, err := h.svc.UpdateRole(r.Context(), principalFromContext(r.Context()), id, app.UpdateRoleInput{
		Name: req.Name, Description: req.Description, Permissions: req.Permissions,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, newRoleDTO(role))
}

func (h *Handler) handleDeleteRole(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.DeleteRole(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

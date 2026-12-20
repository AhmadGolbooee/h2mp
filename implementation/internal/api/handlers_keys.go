package api

import (
	"net/http"
	"time"

	"h2mp.local/h2mp/internal/app"
)

func (h *Handler) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := h.svc.ListAPIKeys(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items := make([]apiKeyDTO, 0, len(keys))
	for _, key := range keys {
		items = append(items, newAPIKeyDTO(key))
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

type createAPIKeyRequest struct {
	Name      string     `json:"name"`
	Scopes    []string   `json:"scopes"`
	ExpiresAt *time.Time `json:"expires_at"`
}

func (h *Handler) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	var req createAPIKeyRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	key, plaintext, err := h.svc.CreateAPIKey(r.Context(), principalFromContext(r.Context()), app.CreateAPIKeyInput{
		Name: req.Name, Scopes: req.Scopes, ExpiresAt: req.ExpiresAt,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/api-keys/"+string(key.ID))
	writeJSON(w, http.StatusCreated, map[string]any{
		"api_key": newAPIKeyDTO(key),
		"key":     plaintext,
	})
}

func (h *Handler) handleGetAPIKey(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	key, err := h.svc.GetAPIKey(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, newAPIKeyDTO(key))
}

func (h *Handler) handleRotateAPIKey(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	key, plaintext, err := h.svc.RotateAPIKey(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/api-keys/"+string(key.ID))
	writeJSON(w, http.StatusCreated, map[string]any{
		"api_key": newAPIKeyDTO(key),
		"key":     plaintext,
	})
}

func (h *Handler) handleRevokeAPIKey(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := h.svc.RevokeAPIKey(r.Context(), principalFromContext(r.Context()), id); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeNoContent(w)
}

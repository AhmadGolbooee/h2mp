package api

import (
	"net/http"
	"time"

	"h2mp.local/h2mp/internal/app"
)

type createRemoteServerRequest struct {
	Name     string   `json:"name"`
	Location string   `json:"location,omitempty"`
	Tags     []string `json:"tags,omitempty"`
}

type enrollmentTokenRequest struct {
	TTLSeconds int `json:"ttl_seconds,omitempty"`
}

type revokeServerRequest struct {
	Reason string `json:"reason,omitempty"`
}

func (h *Handler) handleListServers(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListServers(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleGetServer(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GetServer(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleGetServerLive(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GetServerLive(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleGetServerHealth(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GetServerHealth(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleGetServerAgent(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GetServerAgent(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleCreateRemoteServer(w http.ResponseWriter, r *http.Request) {
	var req createRemoteServerRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.CreateRemoteServer(r.Context(), principalFromContext(r.Context()), app.CreateRemoteServerInput{
		Name: req.Name, Location: req.Location, Tags: req.Tags,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/servers/"+view.ServerID)
	writeJSON(w, http.StatusCreated, view)
}

func (h *Handler) handleCreateEnrollmentToken(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req enrollmentTokenRequest
	if err := decodeJSON(r, &req, false); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	ttl := time.Duration(req.TTLSeconds) * time.Second
	view, err := h.svc.CreateEnrollmentToken(r.Context(), principalFromContext(r.Context()), id, ttl)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, view)
}

func (h *Handler) handleRevokeServerAgent(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req revokeServerRequest
	if err := decodeJSON(r, &req, false); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.RevokeServerAgent(r.Context(), principalFromContext(r.Context()), id, req.Reason)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleDecommissionServer(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req revokeServerRequest
	if err := decodeJSON(r, &req, false); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.DecommissionServer(r.Context(), principalFromContext(r.Context()), id, req.Reason)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleListServerOperations(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := queryPageLimit(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListServerOperations(r.Context(), principalFromContext(r.Context()), id, limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleSystemHealth(w http.ResponseWriter, r *http.Request) {
	view, err := h.svc.SystemHealth(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

var _ app.ServerView

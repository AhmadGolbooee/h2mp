package api

import (
	"net/http"

	"h2mp.local/h2mp/internal/app"
)

func (h *Handler) handleListServers(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListLocalServers(r.Context(), principalFromContext(r.Context()))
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
	view, err := h.svc.GetLocalServer(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleGetServerHealth(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GetLocalServerHealth(r.Context(), principalFromContext(r.Context()), id)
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
	view, err := h.svc.GetLocalServerAgent(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleSystemHealth(w http.ResponseWriter, r *http.Request) {
	view, err := h.svc.SystemHealth(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

var _ app.LocalServerView

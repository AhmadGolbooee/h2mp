package api

import (
	"net/http"

	"h2mp.local/h2mp/internal/domain"
)

func (h *Handler) handleMonitoringLive(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GetMonitoringLive(r.Context(), principalFromContext(r.Context()))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) handleGetInstanceLive(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GetInstanceLive(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, view)
}

var _ = domain.ID("")

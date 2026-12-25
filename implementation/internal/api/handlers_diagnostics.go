package api

import "net/http"

func (h *Handler) handleInstanceDiagnostics(w http.ResponseWriter, r *http.Request) {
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
	view, err := h.svc.InstanceDiagnostics(r.Context(), principal, id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

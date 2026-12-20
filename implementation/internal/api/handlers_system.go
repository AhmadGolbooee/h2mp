package api

import (
	"net/http"

	"h2mp.local/h2mp/internal/config"
	"h2mp.local/h2mp/internal/domain"
)

func (h *Handler) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (h *Handler) handleReadyz(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Health(r.Context()); err != nil {
		writeProblemBody(w, http.StatusServiceUnavailable, NewProblem(domain.ProblemServiceUnavailable, "database unavailable", r.URL.Path, requestIDFromContext(r.Context())))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ready"})
}

func (h *Handler) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(h.openapi)
}

func (h *Handler) handleSystemInfo(w http.ResponseWriter, r *http.Request) {
	installation, err := h.svc.Store().Installation().Get(r.Context())
	if err != nil {
		if domain.IsCode(err, domain.ProblemNotFound) {
			writeJSON(w, http.StatusOK, map[string]any{"version": h.svc.Version(), "bootstrapped": false, "retention_defaults": config.DefaultRetention()})
			return
		}
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":            h.svc.Version(),
		"bootstrapped":       true,
		"instance_name":      installation.InstanceName,
		"profile":            string(installation.Profile),
		"schema_version":     installation.SchemaVersion,
		"timezone":           installation.Timezone,
		"retention_defaults": config.DefaultRetention(),
	})
}

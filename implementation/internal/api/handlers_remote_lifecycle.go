package api

import (
	"encoding/base64"
	"net/http"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
)

func (h *Handler) handleCreateNodeBackup(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.CreateNodeBackup(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/operations/"+view.OperationTaskID)
	writeJSON(w, http.StatusAccepted, view)
}

func (h *Handler) handleListNodeBackups(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 100, 200)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListNodeBackups(r.Context(), principalFromContext(r.Context()), id, limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

type remoteRestoreRequest struct {
	Confirmation string `json:"confirmation"`
}

func (h *Handler) handleRestoreNodeBackup(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req remoteRestoreRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.CreateNodeRestore(r.Context(), principalFromContext(r.Context()), id, req.Confirmation)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/operations/"+view.OperationTaskID)
	writeJSON(w, http.StatusAccepted, view)
}

type uploadUpdateBundleRequest struct {
	PublicKeyHex  string `json:"public_key_hex"`
	ArchiveBase64 string `json:"archive_base64"`
}

func (h *Handler) handleUploadUpdateBundle(w http.ResponseWriter, r *http.Request) {
	var req uploadUpdateBundleRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if len(req.ArchiveBase64) > 90*1024*1024 {
		h.writeProblem(w, r, domain.NewError(domain.ProblemPayloadTooLarge, "archive exceeds limit"))
		return
	}
	archive, err := base64.StdEncoding.DecodeString(req.ArchiveBase64)
	if err != nil {
		h.writeProblem(w, r, domain.ValidationError("archive_base64", "invalid base64"))
		return
	}
	view, err := h.svc.UploadUpdateBundle(r.Context(), principalFromContext(r.Context()), req.PublicKeyHex, archive)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/updates/bundles/"+view.ID)
	writeJSON(w, http.StatusCreated, view)
}

func (h *Handler) handleListUpdateBundles(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 50, 100)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListUpdateArtifacts(r.Context(), principalFromContext(r.Context()), limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

type updatePlanRequest struct {
	ArtifactID     string   `json:"artifact_id"`
	CanaryPercent  int      `json:"canary_percent,omitempty"`
	ServerIDs      []string `json:"server_ids,omitempty"`
	HealthGateSecs int      `json:"health_gate_seconds,omitempty"`
}

func (h *Handler) handleCreateUpdatePlan(w http.ResponseWriter, r *http.Request) {
	var req updatePlanRequest
	if err := decodeJSON(r, &req, true); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.CreateUpdatePlan(r.Context(), principalFromContext(r.Context()), app.UpdatePlanInput{
		ArtifactID: req.ArtifactID, CanaryPercent: req.CanaryPercent,
		ServerIDs: req.ServerIDs, HealthGateSecs: req.HealthGateSecs,
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/updates/plans/"+view.ID)
	writeJSON(w, http.StatusCreated, view)
}

func (h *Handler) handleListUpdatePlans(w http.ResponseWriter, r *http.Request) {
	if err := rejectUnknownQuery(r, "limit"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := parseLimitQuery(r, 50, 100)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items, err := h.svc.ListUpdatePlans(r.Context(), principalFromContext(r.Context()), limit)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listOf(items))
}

func (h *Handler) handleGetUpdatePlan(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.GetUpdatePlan(r.Context(), principalFromContext(r.Context()), id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type abortUpdatePlanRequest struct {
	Reason string `json:"reason,omitempty"`
}

func (h *Handler) handleAbortUpdatePlan(w http.ResponseWriter, r *http.Request) {
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req abortUpdatePlanRequest
	if err := decodeJSON(r, &req, false); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	view, err := h.svc.AbortUpdatePlan(r.Context(), principalFromContext(r.Context()), id, req.Reason)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

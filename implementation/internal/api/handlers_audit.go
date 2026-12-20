package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
)

func (h *Handler) handleListAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var input app.AuditQueryInput
	input.ActorType = q.Get("actor_type")
	input.ActorID = q.Get("actor_id")
	input.Action = q.Get("action")
	input.ResourceType = q.Get("resource_type")
	input.ResourceID = q.Get("resource_id")
	input.Outcome = q.Get("outcome")
	input.Cursor = q.Get("cursor")
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 200 {
			writeProblemCode(w, r, domain.ProblemInvalidQuery, "limit must be between 1 and 200")
			return
		}
		input.Limit = limit
	}
	parseTimeParam := func(name string) (*time.Time, error) {
		raw := strings.TrimSpace(q.Get(name))
		if raw == "" {
			return nil, nil
		}
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return nil, domain.ValidationError(name, "must be RFC3339 timestamp")
		}
		return &parsed, nil
	}
	var err error
	if input.From, err = parseTimeParam("from"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if input.To, err = parseTimeParam("to"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	page, err := h.svc.QueryAudit(r.Context(), principalFromContext(r.Context()), input)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	events := page.Events
	if events == nil {
		events = []domain.AuditEvent{}
	}
	writeJSON(w, http.StatusOK, listResponse[domain.AuditEvent]{Items: events, NextCursor: page.NextCursor})
}

func (h *Handler) handleVerifyAudit(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.VerifyAudit(r.Context(), principalFromContext(r.Context())); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true})
}

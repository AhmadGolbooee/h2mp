package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
)

type operationDTO struct {
	ID             domain.ID                  `json:"id"`
	Type           string                     `json:"type"`
	TargetType     string                     `json:"target_type"`
	TargetID       string                     `json:"target_id"`
	ServerID       *domain.ID                 `json:"server_id,omitempty"`
	Status         domain.OperationTaskStatus `json:"status"`
	Attempt        int                        `json:"attempt"`
	MaxAttempts    int                        `json:"max_attempts"`
	IdempotencyKey *string                    `json:"idempotency_key,omitempty"`
	Parameters     json.RawMessage            `json:"parameters"`
	Preconditions  json.RawMessage            `json:"preconditions"`
	Result         json.RawMessage            `json:"result,omitempty"`
	ErrorCode      *string                    `json:"error_code,omitempty"`
	ErrorMessage   *string                    `json:"error_message,omitempty"`
	Deadline       *time.Time                 `json:"deadline,omitempty"`
	CreatedAt      time.Time                  `json:"created_at"`
	StartedAt      *time.Time                 `json:"started_at,omitempty"`
	CompletedAt    *time.Time                 `json:"completed_at,omitempty"`
}

func rawJSONObject(raw string) json.RawMessage {
	if strings.TrimSpace(raw) == "" {
		return json.RawMessage(`{}`)
	}
	if !json.Valid([]byte(raw)) {
		return json.RawMessage(`{}`)
	}
	return json.RawMessage(raw)
}

func newOperationDTO(task domain.OperationTask) operationDTO {
	dto := operationDTO{
		ID: task.ID, Type: task.Type, TargetType: task.TargetType, TargetID: task.TargetID,
		ServerID: task.ServerID, Status: task.Status, Attempt: task.Attempt, MaxAttempts: task.MaxAttempts,
		IdempotencyKey: task.IdempotencyKey, Parameters: rawJSONObject(task.Parameters),
		Preconditions: rawJSONObject(task.Preconditions), ErrorCode: task.ErrorCode, ErrorMessage: task.ErrorMessage,
		Deadline: task.Deadline, CreatedAt: task.CreatedAt, StartedAt: task.StartedAt, CompletedAt: task.CompletedAt,
	}
	if task.Result != nil && json.Valid([]byte(*task.Result)) {
		dto.Result = json.RawMessage(*task.Result)
	}
	return dto
}

func (h *Handler) operationScope(r *http.Request) (domain.TenantScope, error) {
	principal := principalFromContext(r.Context())
	if principal == nil {
		return domain.TenantScope{}, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	return domain.NewTenantScope(principal.TenantID)
}

func (h *Handler) operationActor(r *http.Request) ops.Actor {
	principal := principalFromContext(r.Context())
	if principal == nil {
		return ops.Actor{}
	}
	return ops.Actor{Type: principal.ActorType, ID: principal.ActorID()}
}

func (h *Handler) handleListOperations(w http.ResponseWriter, r *http.Request) {
	principal := principalFromContext(r.Context())
	if _, err := h.operationScope(r); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	if err := rejectUnknownQuery(r, "limit", "cursor", "sort", "status", "type", "target_id"); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	limit, err := queryPageLimit(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	q := r.URL.Query()
	page, err := h.svc.ListOperationsPage(r.Context(), principal, app.OperationListInput{
		PageInput: app.PageInput{Limit: limit, Cursor: q.Get("cursor"), Sort: q.Get("sort")},
		Status:    q.Get("status"), Type: q.Get("type"), TargetID: q.Get("target_id"),
	})
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	items := make([]operationDTO, 0, len(page.Items))
	for _, task := range page.Items {
		items = append(items, newOperationDTO(task))
	}
	writeJSON(w, http.StatusOK, listResponse[operationDTO]{Items: items, NextCursor: page.NextCursor})
}

func (h *Handler) handleGetOperation(w http.ResponseWriter, r *http.Request) {
	scope, err := h.operationScope(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	task, err := h.svc.Ops().Get(r.Context(), scope, id)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, newOperationDTO(task))
}

func (h *Handler) handleCancelOperation(w http.ResponseWriter, r *http.Request) {
	scope, err := h.operationScope(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	task, err := h.svc.Ops().Cancel(r.Context(), scope, id, h.operationActor(r))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, newOperationDTO(task))
}

type retryOperationRequest struct {
	IdempotencyKey *string `json:"idempotency_key"`
}

func (h *Handler) handleRetryOperation(w http.ResponseWriter, r *http.Request) {
	scope, err := h.operationScope(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	var req retryOperationRequest
	if err := decodeJSON(r, &req, false); err != nil {
		h.writeProblem(w, r, err)
		return
	}
	task, err := h.svc.Ops().Retry(r.Context(), scope, id, req.IdempotencyKey, h.operationActor(r))
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/operations/"+string(task.ID))
	writeJSON(w, http.StatusCreated, newOperationDTO(task))
}

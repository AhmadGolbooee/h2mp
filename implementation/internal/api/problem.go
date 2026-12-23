package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"h2mp.local/h2mp/internal/domain"
)

// Problem is an RFC 9457 application/problem+json response body.
type Problem struct {
	Type      string       `json:"type"`
	Title     string       `json:"title"`
	Status    int          `json:"status"`
	Code      string       `json:"code"`
	Detail    string       `json:"detail,omitempty"`
	Instance  string       `json:"instance,omitempty"`
	RequestID string       `json:"request_id,omitempty"`
	Errors    []FieldError `json:"errors,omitempty"`
}

// FieldError describes a single validation failure.
type FieldError struct {
	Path    string `json:"path"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

var problemStatus = map[domain.ProblemCode]int{
	domain.ProblemValidationFailed:       http.StatusUnprocessableEntity,
	domain.ProblemInvalidQuery:           http.StatusUnprocessableEntity,
	domain.ProblemInvalidCursor:          http.StatusUnprocessableEntity,
	domain.ProblemAccountLocked:          http.StatusLocked,
	domain.ProblemUnauthenticated:        http.StatusUnauthorized,
	domain.ProblemForbidden:              http.StatusForbidden,
	domain.ProblemNotFound:               http.StatusNotFound,
	domain.ProblemConflict:               http.StatusConflict,
	domain.ProblemStaleGeneration:        http.StatusConflict,
	domain.ProblemPreconditionFailed:     http.StatusPreconditionFailed,
	domain.ProblemIdempotencyConflict:    http.StatusConflict,
	domain.ProblemRateLimited:            http.StatusTooManyRequests,
	domain.ProblemQuotaExceeded:          http.StatusTooManyRequests,
	domain.ProblemInternalError:          http.StatusInternalServerError,
	domain.ProblemSchemaNewer:            http.StatusConflict,
	domain.ProblemChecksumMismatch:       http.StatusConflict,
	domain.ProblemMigrationFailed:        http.StatusInternalServerError,
	domain.ProblemConstraintViolation:    http.StatusConflict,
	domain.ProblemUnsupportedMediaType:   http.StatusUnsupportedMediaType,
	domain.ProblemPayloadTooLarge:        http.StatusRequestEntityTooLarge,
	domain.ProblemMethodNotAllowed:       http.StatusMethodNotAllowed,
	domain.ProblemPasswordChangeRequired: http.StatusForbidden,
	domain.ProblemStepUpRequired:         http.StatusForbidden,
	domain.ProblemServiceUnavailable:     http.StatusServiceUnavailable,
}

var problemTitles = map[domain.ProblemCode]string{
	domain.ProblemValidationFailed:       "Validation failed",
	domain.ProblemInvalidQuery:           "Invalid query",
	domain.ProblemInvalidCursor:          "Invalid cursor",
	domain.ProblemAccountLocked:          "Account locked",
	domain.ProblemUnauthenticated:        "Authentication required",
	domain.ProblemForbidden:              "Forbidden",
	domain.ProblemNotFound:               "Not found",
	domain.ProblemConflict:               "Conflict",
	domain.ProblemStaleGeneration:        "Stale generation",
	domain.ProblemPreconditionFailed:     "Precondition failed",
	domain.ProblemIdempotencyConflict:    "Idempotency conflict",
	domain.ProblemRateLimited:            "Rate limit exceeded",
	domain.ProblemQuotaExceeded:          "Quota exceeded",
	domain.ProblemInternalError:          "Internal error",
	domain.ProblemSchemaNewer:            "Schema newer than server",
	domain.ProblemChecksumMismatch:       "Integrity check failed",
	domain.ProblemMigrationFailed:        "Migration failed",
	domain.ProblemConstraintViolation:    "Constraint violation",
	domain.ProblemUnsupportedMediaType:   "Unsupported media type",
	domain.ProblemPayloadTooLarge:        "Payload too large",
	domain.ProblemMethodNotAllowed:       "Method not allowed",
	domain.ProblemPasswordChangeRequired: "Password change required",
	domain.ProblemStepUpRequired:         "Step-up authentication required",
	domain.ProblemServiceUnavailable:     "Service unavailable",
}

func statusForCode(code domain.ProblemCode) int {
	if status, ok := problemStatus[code]; ok {
		return status
	}
	return http.StatusInternalServerError
}

func titleForCode(code domain.ProblemCode) string {
	if title, ok := problemTitles[code]; ok {
		return title
	}
	return http.StatusText(statusForCode(code))
}

// NewProblem builds a problem body without writing it.
func NewProblem(code domain.ProblemCode, detail, instance, requestID string) Problem {
	status := statusForCode(code)
	return Problem{
		Type:      "https://h2mp.example/problems/" + string(code),
		Title:     titleForCode(code),
		Status:    status,
		Code:      string(code),
		Detail:    detail,
		Instance:  instance,
		RequestID: requestID,
	}
}

func writeProblemBody(w http.ResponseWriter, status int, problem Problem) {
	body, err := json.Marshal(problem)
	if err != nil {
		body = []byte(`{"type":"https://h2mp.example/problems/internal_error","title":"Internal error","status":500,"code":"internal_error"}`)
		status = http.StatusInternalServerError
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// writeProblem maps a domain error to a safe RFC 9457 response. Unknown errors
// are logged with the request id and returned as generic internal errors.
func (h *Handler) writeProblem(w http.ResponseWriter, r *http.Request, err error) {
	requestID := requestIDFromContext(r.Context())
	instance := safeRequestPath(r.URL.Path)
	var typed *domain.Error
	if errors.As(err, &typed) {
		code := typed.Code
		status := statusForCode(code)
		detail := typed.Message
		problem := NewProblem(code, detail, instance, requestID)
		if typed.Field != "" {
			problem.Errors = []FieldError{{Path: typed.Field, Code: string(code), Message: typed.Message}}
		}
		if status >= 500 {
			problem.Detail = "internal error"
			problem.Errors = nil
			if h != nil && h.logger != nil {
				h.logger.Error("request_failed", "request_id", requestID, "code", string(code), "status", status)
			}
		}
		writeProblemBody(w, status, problem)
		return
	}
	if h != nil && h.logger != nil {
		h.logger.Error("request_failed", "request_id", requestID, "error", err.Error())
	}
	writeProblemBody(w, http.StatusInternalServerError, NewProblem(domain.ProblemInternalError, "internal error", instance, requestID))
}

func writeProblemCode(w http.ResponseWriter, r *http.Request, code domain.ProblemCode, detail string) {
	writeProblemBody(w, statusForCode(code), NewProblem(code, detail, safeRequestPath(r.URL.Path), requestIDFromContext(r.Context())))
}

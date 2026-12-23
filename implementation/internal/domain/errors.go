package domain

import (
	"errors"
	"fmt"
)

// ProblemCode is a stable API/domain error code.
type ProblemCode string

const (
	ProblemValidationFailed       ProblemCode = "validation_failed"
	ProblemInvalidQuery           ProblemCode = "invalid_query"
	ProblemInvalidCursor          ProblemCode = "invalid_cursor"
	ProblemAccountLocked          ProblemCode = "account_locked"
	ProblemUnsupportedMediaType   ProblemCode = "unsupported_media_type"
	ProblemPayloadTooLarge        ProblemCode = "payload_too_large"
	ProblemMethodNotAllowed       ProblemCode = "method_not_allowed"
	ProblemPasswordChangeRequired ProblemCode = "password_change_required"
	ProblemStepUpRequired         ProblemCode = "step_up_required"
	ProblemServiceUnavailable     ProblemCode = "service_unavailable"
	ProblemUnauthenticated        ProblemCode = "unauthenticated"
	ProblemForbidden              ProblemCode = "forbidden"
	ProblemNotFound               ProblemCode = "not_found"
	ProblemConflict               ProblemCode = "conflict"
	ProblemStaleGeneration        ProblemCode = "stale_generation"
	ProblemPreconditionFailed     ProblemCode = "precondition_failed"
	ProblemIdempotencyConflict    ProblemCode = "idempotency_conflict"
	ProblemRateLimited            ProblemCode = "rate_limited"
	ProblemQuotaExceeded          ProblemCode = "quota_exceeded"
	ProblemInternalError          ProblemCode = "internal_error"
	ProblemSchemaNewer            ProblemCode = "schema_newer"
	ProblemChecksumMismatch       ProblemCode = "checksum_mismatch"
	ProblemMigrationFailed        ProblemCode = "migration_failed"
	ProblemConstraintViolation    ProblemCode = "constraint_violation"
)

// Error is a typed domain/store error carrying a stable problem code.
type Error struct {
	Code    ProblemCode
	Message string
	Field   string
	Err     error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Field != "" {
		if e.Err != nil {
			return fmt.Sprintf("%s: %s: %v", e.Code, e.Field, e.Err)
		}
		return fmt.Sprintf("%s: %s: %s", e.Code, e.Field, e.Message)
	}
	if e.Err != nil && e.Message != "" {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Err)
	}
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Code, e.Err)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// NewError creates a typed domain error.
func NewError(code ProblemCode, message string) *Error {
	return &Error{Code: code, Message: message}
}

// NewErrorf creates a typed domain error with a formatted message.
func NewErrorf(code ProblemCode, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// ValidationError creates a validation_failed error for a field.
func ValidationError(field, format string, args ...any) *Error {
	return &Error{Code: ProblemValidationFailed, Field: field, Message: fmt.Sprintf(format, args...)}
}

// NotFoundError creates a not_found error.
func NotFoundError(message string) *Error {
	return &Error{Code: ProblemNotFound, Message: message}
}

// ConflictError creates a conflict error.
func ConflictError(message string) *Error {
	return &Error{Code: ProblemConflict, Message: message}
}

// WrapError attaches a problem code/message to an underlying error.
func WrapError(code ProblemCode, message string, err error) *Error {
	return &Error{Code: code, Message: message, Err: err}
}

// CodeOf returns the problem code of err, or "" if err is nil or not typed.
func CodeOf(err error) ProblemCode {
	if err == nil {
		return ""
	}
	var typed *Error
	if errors.As(err, &typed) {
		return typed.Code
	}
	return ""
}

// IsCode reports whether err carries code.
func IsCode(err error, code ProblemCode) bool {
	return CodeOf(err) == code
}

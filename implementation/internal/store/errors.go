package store

import (
	"database/sql"
	"errors"
	"strings"

	"h2mp.local/h2mp/internal/domain"
)

// MapError converts driver/SQL errors into stable domain errors without
// exposing SQL statements in messages.
func MapError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return domain.NotFoundError("resource not found")
	}
	var existing *domain.Error
	if errors.As(err, &existing) {
		return err
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "unique constraint") || strings.Contains(msg, "duplicate key") || strings.Contains(msg, "23505"):
		return domain.WrapError(domain.ProblemConflict, "constraint conflict", err)
	case strings.Contains(msg, "foreign key") || strings.Contains(msg, "check constraint") ||
		strings.Contains(msg, "not null constraint") || strings.Contains(msg, "23503") ||
		strings.Contains(msg, "23514") || strings.Contains(msg, "23502"):
		return domain.WrapError(domain.ProblemConstraintViolation, "constraint violation", err)
	default:
		return err
	}
}

// IsUniqueViolation reports driver-independent unique-constraint violations.
func IsUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") || strings.Contains(msg, "duplicate key") || strings.Contains(msg, "23505")
}

// IsNoRows reports the database/sql no-rows condition.
func IsNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// NewNotFoundError returns a domain not_found error.
func NewNotFoundError() error { return domain.NotFoundError("resource not found") }

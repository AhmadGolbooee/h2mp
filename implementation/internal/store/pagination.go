package store

import (
	"time"

	"h2mp.local/h2mp/internal/domain"
)

// UserFilter selects client users with keyset pagination and allowlisted
// filters. BeforeTS/BeforeID define the cursor boundary.
type UserFilter struct {
	Status          *domain.UserStatus
	AccessProfileID *domain.ID
	GroupID         *domain.ID
	BeforeTS        *time.Time
	BeforeID        *domain.ID
	Ascending       bool
	Limit           int
}

// InstanceFilter selects Hysteria instances with keyset pagination.
type InstanceFilter struct {
	Status    *domain.InstanceStatus
	ServerID  *domain.ID
	Enabled   *bool
	BeforeTS  *time.Time
	BeforeID  *domain.ID
	Ascending bool
	Limit     int
}

// OperationTaskFilter selects operation tasks with keyset pagination.
type OperationTaskFilter struct {
	Status    *domain.OperationTaskStatus
	Type      *string
	TargetID  *string
	ServerID  *domain.ID
	BeforeTS  *time.Time
	BeforeID  *domain.ID
	Ascending bool
	Limit     int
}

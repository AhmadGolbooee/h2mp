package domain

import (
	"strings"
	"time"
)

// OperationTaskStatus is the closed OperationTask state enum.
type OperationTaskStatus string

const (
	TaskQueued         OperationTaskStatus = "queued"
	TaskLeased         OperationTaskStatus = "leased"
	TaskDispatched     OperationTaskStatus = "dispatched"
	TaskRunning        OperationTaskStatus = "running"
	TaskSucceeded      OperationTaskStatus = "succeeded"
	TaskFailed         OperationTaskStatus = "failed"
	TaskCancelled      OperationTaskStatus = "cancelled"
	TaskRollingBack    OperationTaskStatus = "rolling_back"
	TaskRolledBack     OperationTaskStatus = "rolled_back"
	TaskFailedRollback OperationTaskStatus = "failed_rollback"
)

var validOperationTaskStatuses = map[OperationTaskStatus]bool{
	TaskQueued: true, TaskLeased: true, TaskDispatched: true, TaskRunning: true,
	TaskSucceeded: true, TaskFailed: true, TaskCancelled: true,
	TaskRollingBack: true, TaskRolledBack: true, TaskFailedRollback: true,
}

func (s OperationTaskStatus) Valid() bool { return validOperationTaskStatuses[s] }

func (s OperationTaskStatus) IsTerminal() bool {
	switch s {
	case TaskSucceeded, TaskFailed, TaskCancelled, TaskRolledBack, TaskFailedRollback:
		return true
	default:
		return false
	}
}

var operationTaskTransitions = map[OperationTaskStatus]map[OperationTaskStatus]bool{
	TaskQueued:         {TaskLeased: true, TaskCancelled: true},
	TaskLeased:         {TaskDispatched: true, TaskQueued: true, TaskFailed: true, TaskCancelled: true},
	TaskDispatched:     {TaskRunning: true, TaskQueued: true, TaskFailed: true, TaskCancelled: true},
	TaskRunning:        {TaskSucceeded: true, TaskFailed: true, TaskRollingBack: true},
	TaskRollingBack:    {TaskRolledBack: true, TaskFailedRollback: true},
	TaskSucceeded:      {},
	TaskFailed:         {},
	TaskCancelled:      {},
	TaskRolledBack:     {},
	TaskFailedRollback: {},
}

// CanTransitionTo reports whether from -> to is an allowed OperationTask transition.
func (s OperationTaskStatus) CanTransitionTo(to OperationTaskStatus) bool {
	if !s.Valid() || !to.Valid() {
		return false
	}
	return operationTaskTransitions[s][to]
}

// ValidateOperationTaskTransition validates a state transition.
func ValidateOperationTaskTransition(from, to OperationTaskStatus) error {
	if !from.Valid() {
		return ValidationError("status", "invalid operation task status %q", from)
	}
	if !to.Valid() {
		return ValidationError("status", "invalid operation task status %q", to)
	}
	if !from.CanTransitionTo(to) {
		return ConflictError("invalid operation task transition " + string(from) + " -> " + string(to))
	}
	return nil
}

// OperationTask is a durable, typed host/platform operation task.
type OperationTask struct {
	ID             ID                  `json:"id"`
	TenantID       ID                  `json:"tenant_id"`
	Type           string              `json:"type"`
	TargetType     string              `json:"target_type"`
	TargetID       string              `json:"target_id"`
	ServerID       *ID                 `json:"server_id,omitempty"`
	Parameters     string              `json:"parameters"`
	IdempotencyKey *string             `json:"idempotency_key,omitempty"`
	Status         OperationTaskStatus `json:"status"`
	Attempt        int                 `json:"attempt"`
	MaxAttempts    int                 `json:"max_attempts"`
	LeaseOwner     *string             `json:"lease_owner,omitempty"`
	LeaseExpiresAt *time.Time          `json:"lease_expires_at,omitempty"`
	Deadline       *time.Time          `json:"deadline,omitempty"`
	Preconditions  string              `json:"preconditions"`
	Result         *string             `json:"result,omitempty"`
	ErrorCode      *string             `json:"error_code,omitempty"`
	ErrorMessage   *string             `json:"error_message,omitempty"`
	RollbackOf     *ID                 `json:"rollback_of,omitempty"`
	CreatedBy      *ID                 `json:"created_by,omitempty"`
	CreatedAt      time.Time           `json:"created_at"`
	StartedAt      *time.Time          `json:"started_at,omitempty"`
	CompletedAt    *time.Time          `json:"completed_at,omitempty"`
}

func (t OperationTask) Validate() error {
	if err := t.ID.Validate("id"); err != nil {
		return err
	}
	if err := t.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if strings.TrimSpace(t.Type) == "" {
		return ValidationError("type", "must not be empty")
	}
	if strings.TrimSpace(t.TargetType) == "" || strings.TrimSpace(t.TargetID) == "" {
		return ValidationError("target", "target_type and target_id must be non-empty")
	}
	if t.ServerID != nil {
		if err := t.ServerID.Validate("server_id"); err != nil {
			return err
		}
	}
	if err := ValidateJSONObject("parameters", t.Parameters, true); err != nil {
		return err
	}
	if err := ValidateJSONObject("preconditions", t.Preconditions, true); err != nil {
		return err
	}
	if !t.Status.Valid() {
		return ValidationError("status", "invalid operation task status")
	}
	if t.Attempt < 0 {
		return ValidationError("attempt", "must be non-negative")
	}
	if t.MaxAttempts < 1 {
		return ValidationError("max_attempts", "must be >= 1")
	}
	if t.CreatedAt.IsZero() {
		return ValidationError("created_at", "must be set")
	}
	if t.RollbackOf != nil {
		if err := t.RollbackOf.Validate("rollback_of"); err != nil {
			return err
		}
	}
	return nil
}

// AgentAssignmentStatus is the delivery state of an assignment to an agent.
type AgentAssignmentStatus string

const (
	AssignmentPending        AgentAssignmentStatus = "pending"
	AssignmentDelivered      AgentAssignmentStatus = "delivered"
	AssignmentAcked          AgentAssignmentStatus = "acked"
	AssignmentResultReported AgentAssignmentStatus = "result_reported"
	AssignmentExpired        AgentAssignmentStatus = "expired"
)

func (s AgentAssignmentStatus) Valid() bool {
	switch s {
	case AssignmentPending, AssignmentDelivered, AssignmentAcked, AssignmentResultReported, AssignmentExpired:
		return true
	default:
		return false
	}
}

// AgentAssignment is one delivery attempt for an OperationTask.
type AgentAssignment struct {
	ID              ID                    `json:"id"`
	TenantID        ID                    `json:"tenant_id"`
	ServerID        ID                    `json:"server_id"`
	AgentID         ID                    `json:"agent_id"`
	OperationTaskID ID                    `json:"operation_task_id"`
	Status          AgentAssignmentStatus `json:"status"`
	Attempt         int                   `json:"attempt"`
	DeliveredAt     *time.Time            `json:"delivered_at,omitempty"`
	LeaseExpiresAt  *time.Time            `json:"lease_expires_at,omitempty"`
	CreatedAt       time.Time             `json:"created_at"`
}

func (a AgentAssignment) Validate() error {
	if err := a.ID.Validate("id"); err != nil {
		return err
	}
	if err := a.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := a.ServerID.Validate("server_id"); err != nil {
		return err
	}
	if err := a.AgentID.Validate("agent_id"); err != nil {
		return err
	}
	if err := a.OperationTaskID.Validate("operation_task_id"); err != nil {
		return err
	}
	if !a.Status.Valid() {
		return ValidationError("status", "invalid agent assignment status")
	}
	if a.Attempt < 1 {
		return ValidationError("attempt", "must be >= 1")
	}
	if a.CreatedAt.IsZero() {
		return ValidationError("created_at", "must be set")
	}
	return nil
}

// CredentialStatus is a revocable credential status.
type CredentialStatus string

const (
	CredentialActive  CredentialStatus = "active"
	CredentialRevoked CredentialStatus = "revoked"
)

func (s CredentialStatus) Valid() bool { return s == CredentialActive || s == CredentialRevoked }

func (s CredentialStatus) CanTransitionTo(to CredentialStatus) bool {
	return s.Valid() && to.Valid() && (s == to || (s == CredentialActive && to == CredentialRevoked))
}

// BackupStatus is a backup lifecycle status.
type BackupStatus string

const (
	BackupCreating  BackupStatus = "creating"
	BackupCompleted BackupStatus = "completed"
	BackupVerified  BackupStatus = "verified"
	BackupFailed    BackupStatus = "failed"
	BackupDeleting  BackupStatus = "deleting"
	BackupDeleted   BackupStatus = "deleted"
)

func (s BackupStatus) Valid() bool {
	switch s {
	case BackupCreating, BackupCompleted, BackupVerified, BackupFailed, BackupDeleting, BackupDeleted:
		return true
	default:
		return false
	}
}

func (s BackupStatus) CanTransitionTo(to BackupStatus) bool {
	if !s.Valid() || !to.Valid() {
		return false
	}
	switch s {
	case BackupCreating:
		return to == BackupCompleted || to == BackupFailed || to == BackupDeleting
	case BackupCompleted:
		return to == BackupVerified || to == BackupFailed || to == BackupDeleting
	case BackupVerified:
		return to == BackupDeleting
	case BackupFailed:
		return to == BackupDeleting
	case BackupDeleting:
		return to == BackupDeleted
	default:
		return false
	}
}

// RestoreStatus is a restore operation lifecycle status.
type RestoreStatus string

const (
	RestorePlanned    RestoreStatus = "planned"
	RestoreValidating RestoreStatus = "validating"
	RestoreStaging    RestoreStatus = "staging"
	RestoreApplying   RestoreStatus = "applying"
	RestoreSucceeded  RestoreStatus = "succeeded"
	RestoreFailed     RestoreStatus = "failed"
	RestoreRolledBack RestoreStatus = "rolled_back"
)

func (s RestoreStatus) Valid() bool {
	switch s {
	case RestorePlanned, RestoreValidating, RestoreStaging, RestoreApplying, RestoreSucceeded, RestoreFailed, RestoreRolledBack:
		return true
	default:
		return false
	}
}

func (s RestoreStatus) CanTransitionTo(to RestoreStatus) bool {
	if !s.Valid() || !to.Valid() {
		return false
	}
	switch s {
	case RestorePlanned:
		return to == RestoreValidating || to == RestoreFailed
	case RestoreValidating:
		return to == RestoreStaging || to == RestoreFailed
	case RestoreStaging:
		return to == RestoreApplying || to == RestoreFailed
	case RestoreApplying:
		return to == RestoreSucceeded || to == RestoreFailed || to == RestoreRolledBack
	case RestoreFailed:
		return to == RestoreRolledBack
	default:
		return false
	}
}

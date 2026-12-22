package ops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

const (
	DefaultLeaseDuration = 30 * time.Second
	DefaultMaxPollWait   = 25 * time.Second
	DefaultMaxPollItems  = 4
	DefaultMaxAttempts   = 3
	MaxAttemptsLimit     = 10
)

// Options configures the operations engine.
type Options struct {
	Store         store.Store
	Clock         domain.Clock
	IDs           domain.IDGenerator
	LeaseDuration time.Duration
	MaxPollWait   time.Duration
	MaxPollItems  int
	MaxAttempts   int
	// OnTerminalTask is invoked inside the result transaction when a task
	// reaches a terminal agent-reported state (success/failure/retry). It is
	// used by M5 to update instance/config state atomically with the result.
	OnTerminalTask func(ctx context.Context, tx store.Store, scope domain.TenantScope, task domain.OperationTask) error
}

// Engine is the M4 durable operations engine.
type Engine struct {
	store          store.Store
	clock          domain.Clock
	ids            domain.IDGenerator
	leaseDuration  time.Duration
	maxPollWait    time.Duration
	maxPollItems   int
	maxAttempts    int
	onTerminalTask func(ctx context.Context, tx store.Store, scope domain.TenantScope, task domain.OperationTask) error
}

// New validates options and creates an Engine.
func New(opts Options) (*Engine, error) {
	if opts.Store == nil {
		return nil, errors.New("ops: store is required")
	}
	if opts.Clock == nil {
		opts.Clock = domain.SystemClock{}
	}
	if opts.IDs == nil {
		opts.IDs = domain.NewIDGenerator(opts.Clock)
	}
	if opts.LeaseDuration <= 0 {
		opts.LeaseDuration = DefaultLeaseDuration
	}
	if opts.MaxPollWait <= 0 || opts.MaxPollWait > DefaultMaxPollWait {
		opts.MaxPollWait = DefaultMaxPollWait
	}
	if opts.MaxPollItems <= 0 || opts.MaxPollItems > 20 {
		opts.MaxPollItems = DefaultMaxPollItems
	}
	if opts.MaxAttempts <= 0 || opts.MaxAttempts > MaxAttemptsLimit {
		opts.MaxAttempts = DefaultMaxAttempts
	}
	return &Engine{store: opts.Store, clock: opts.Clock, ids: opts.IDs, leaseDuration: opts.LeaseDuration, maxPollWait: opts.MaxPollWait, maxPollItems: opts.MaxPollItems, maxAttempts: opts.MaxAttempts, onTerminalTask: opts.OnTerminalTask}, nil
}

func (e *Engine) notifyTerminal(ctx context.Context, tx store.Store, scope domain.TenantScope, taskID domain.ID) error {
	if e.onTerminalTask == nil {
		return nil
	}
	task, err := tx.Tasks().Get(ctx, scope, taskID)
	if err != nil {
		return err
	}
	if !task.Status.IsTerminal() {
		return nil
	}
	return e.onTerminalTask(ctx, tx, scope, task)
}

func (e *Engine) now() time.Time { return e.clock.Now().UTC() }

func (e *Engine) nextID() (domain.ID, error) { return e.ids.NewID() }

// MaxPollWaitSeconds returns the configured maximum long-poll wait.
func (e *Engine) MaxPollWaitSeconds() int { return int(e.maxPollWait / time.Second) }

// MaxPollItems returns the configured maximum assignments per poll.
func (e *Engine) MaxPollItems() int { return e.maxPollItems }

// Actor identifies who caused an operation transition for audit.
type Actor struct {
	Type domain.AuditActorType
	ID   *string
}

func systemActor() Actor {
	id := "operations"
	return Actor{Type: domain.ActorSystem, ID: &id}
}

type requestIDContextKey struct{}

// WithRequestID attaches a request correlation ID for audit records.
func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDContextKey{}, requestID)
}

func requestIDFromContext(ctx context.Context) *string {
	if ctx == nil {
		return nil
	}
	if id, ok := ctx.Value(requestIDContextKey{}).(string); ok && strings.TrimSpace(id) != "" {
		return &id
	}
	return nil
}

func (e *Engine) appendAudit(ctx context.Context, tx store.Store, tenantID domain.ID, actor Actor, action, taskID string, outcome domain.AuditOutcome, metadata map[string]any) error {
	if actor.Type == "" || !actor.Type.Valid() {
		actor = systemActor()
	}
	if metadata == nil {
		metadata = map[string]any{}
	}
	raw, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	resourceID := taskID
	_, err = tx.Audit().Append(ctx, domain.AuditAppend{
		TenantID: &tenantID, TS: e.now(), ActorType: actor.Type, ActorID: actor.ID,
		Action: action, ResourceType: "operation_task", ResourceID: &resourceID,
		Outcome: outcome, RequestID: requestIDFromContext(ctx), Metadata: string(raw),
	})
	return err
}

// EnsureLocalAgent resolves tenant slug and creates/reuses the local Agent identity.
func (e *Engine) EnsureLocalAgent(ctx context.Context, tenantSlug, serverName, protocolVersion, agentVersion, osName, arch string, capabilities []string) (domain.LocalAgent, error) {
	if strings.TrimSpace(tenantSlug) == "" {
		tenantSlug = "default"
	}
	tenant, err := e.store.Tenants().GetBySlug(ctx, tenantSlug)
	if err != nil {
		return domain.LocalAgent{}, err
	}
	if tenant.Status != domain.TenantActive {
		return domain.LocalAgent{}, domain.ConflictError("tenant is not active")
	}
	scope, err := domain.NewTenantScope(tenant.ID)
	if err != nil {
		return domain.LocalAgent{}, err
	}
	return e.store.LocalAgents().EnsureLocalAgent(ctx, scope, serverName, protocolVersion, agentVersion, osName, arch, capabilities)
}

// HeartbeatRequest updates local Agent heartbeat metadata.
func (e *Engine) Heartbeat(ctx context.Context, scope domain.TenantScope, identity domain.LocalAgent, req agentproto.HeartbeatRequest) (domain.LocalAgent, error) {
	if req.Sequence < 0 {
		return domain.LocalAgent{}, domain.ValidationError("sequence", "must be non-negative")
	}
	if strings.TrimSpace(req.AgentVersion) == "" || len(req.AgentVersion) > 64 {
		return domain.LocalAgent{}, domain.ValidationError("agent_version", "invalid agent version")
	}
	if !agentproto.ValidateProtocol(req.ProtocolVersion) {
		return domain.LocalAgent{}, domain.NewError(agentproto.ProblemProtocolMismatch, "unsupported protocol version")
	}
	if len(req.Capabilities) > 32 {
		return domain.LocalAgent{}, domain.ValidationError("capabilities", "too many capabilities")
	}
	for _, capability := range req.Capabilities {
		if !KnownTaskType(capability) {
			return domain.LocalAgent{}, domain.ValidationError("capabilities", "unsupported capability")
		}
	}
	if req.ClockOffsetMS != nil && (*req.ClockOffsetMS < -86400000 || *req.ClockOffsetMS > 86400000) {
		return domain.LocalAgent{}, domain.ValidationError("clock_offset_ms", "out of range")
	}
	osName, arch := identity.OS, identity.Arch
	if req.Host != nil {
		if req.Host.OS != "" {
			osName = req.Host.OS
		}
		if req.Host.Arch != "" {
			arch = req.Host.Arch
		}
	}
	bufferDepth := int64(0)
	if req.Buffers != nil && req.Buffers.AuditPending > 0 {
		bufferDepth = int64(req.Buffers.AuditPending)
	}
	if err := e.store.LocalAgents().UpdateAgentHeartbeat(ctx, scope, identity.AgentID, e.now(), req.ProtocolVersion, req.AgentVersion, osName, arch, req.Capabilities, req.ClockOffsetMS, bufferDepth, "online"); err != nil {
		return domain.LocalAgent{}, err
	}
	return e.store.LocalAgents().GetAgent(ctx, scope, identity.AgentID)
}

// EnqueueInput describes a typed operation task creation request.
type EnqueueInput struct {
	Type           string
	TargetType     string
	TargetID       string
	ServerID       *domain.ID
	Parameters     string
	Preconditions  string
	IdempotencyKey *string
	MaxAttempts    int
	Deadline       *time.Time
	CreatedBy      *domain.ID
	Actor          Actor
}

func canonicalJSONEqual(a, b string) bool {
	var av, bv any
	if json.Unmarshal([]byte(a), &av) != nil || json.Unmarshal([]byte(b), &bv) != nil {
		return a == b
	}
	ac, _ := json.Marshal(av)
	bc, _ := json.Marshal(bv)
	return string(ac) == string(bc)
}

// Enqueue validates and durably creates a queued task, enforcing idempotency.
func (e *Engine) Enqueue(ctx context.Context, scope domain.TenantScope, input EnqueueInput) (domain.OperationTask, error) {
	return e.enqueue(ctx, e.store, scope, input)
}

// EnqueueOn creates a task using the provided transaction-bound store so
// callers can update related business state atomically with task creation.
func (e *Engine) EnqueueOn(ctx context.Context, tx store.Store, scope domain.TenantScope, input EnqueueInput) (domain.OperationTask, error) {
	if tx == nil {
		return domain.OperationTask{}, errors.New("ops: transaction store is required")
	}
	return e.enqueue(ctx, tx, scope, input)
}

func (e *Engine) enqueue(ctx context.Context, base store.Store, scope domain.TenantScope, input EnqueueInput) (domain.OperationTask, error) {
	var zero domain.OperationTask
	if err := scope.Validate(); err != nil {
		return zero, err
	}
	params, err := ValidateTaskParameters(input.Type, input.Parameters)
	if err != nil {
		return zero, err
	}
	preconditions, err := ValidatePreconditions(input.Preconditions)
	if err != nil {
		return zero, err
	}
	if err := ValidateTarget(input.TargetType, input.TargetID); err != nil {
		return zero, err
	}
	maxAttempts := input.MaxAttempts
	if maxAttempts == 0 {
		maxAttempts = e.maxAttempts
	}
	if maxAttempts < 1 || maxAttempts > MaxAttemptsLimit {
		return zero, domain.ValidationError("max_attempts", "must be between 1 and %d", MaxAttemptsLimit)
	}
	now := e.now()
	if input.Deadline != nil && !input.Deadline.After(now) {
		return zero, domain.ValidationError("deadline", "must be in the future")
	}
	var idempotencyKey *string
	if input.IdempotencyKey != nil {
		key := strings.TrimSpace(*input.IdempotencyKey)
		if len(key) < 1 || len(key) > 200 {
			return zero, domain.ValidationError("idempotency_key", "must be 1-200 characters")
		}
		for _, ch := range key {
			if ch < 0x21 || ch > 0x7e {
				return zero, domain.ValidationError("idempotency_key", "contains invalid characters")
			}
		}
		idempotencyKey = &key
	}
	serverID := input.ServerID
	if serverID == nil {
		if local, localErr := base.LocalAgents().GetLocalAgent(ctx, scope); localErr == nil {
			id := local.ServerID
			serverID = &id
		}
	}
	if serverID == nil {
		return zero, domain.ValidationError("server_id", "local server identity is required")
	}
	if input.IdempotencyKey != nil {
		existing, getErr := base.Tasks().GetByIdempotencyKey(ctx, scope, *idempotencyKey)
		if getErr == nil {
			if existing.Type == input.Type && existing.TargetType == input.TargetType && existing.TargetID == input.TargetID &&
				canonicalJSONEqual(existing.Parameters, params) && canonicalJSONEqual(existing.Preconditions, preconditions) {
				return existing, nil
			}
			return zero, domain.NewError(domain.ProblemIdempotencyConflict, "idempotency key was used with a different request")
		}
		if !domain.IsCode(getErr, domain.ProblemNotFound) {
			return zero, getErr
		}
	}
	id, err := e.nextID()
	if err != nil {
		return zero, err
	}
	actor := input.Actor
	if actor.Type == "" {
		actor = systemActor()
	}
	task := domain.OperationTask{
		ID: id, TenantID: scope.TenantID, Type: input.Type, TargetType: input.TargetType, TargetID: input.TargetID,
		ServerID: serverID, Parameters: params, Preconditions: preconditions, IdempotencyKey: idempotencyKey,
		Status: domain.TaskQueued, Attempt: 0, MaxAttempts: maxAttempts, Deadline: input.Deadline,
		CreatedBy: input.CreatedBy, CreatedAt: now,
	}
	err = base.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Tasks().Create(ctx, scope, task); err != nil {
			return err
		}
		return e.appendAudit(ctx, tx, scope.TenantID, actor, "operation.enqueued", string(task.ID), domain.AuditSuccess, map[string]any{
			"type": input.Type, "target_type": input.TargetType, "max_attempts": maxAttempts,
		})
	})
	if err != nil {
		if idempotencyKey != nil && domain.IsCode(err, domain.ProblemConflict) {
			if existing, getErr := base.Tasks().GetByIdempotencyKey(ctx, scope, *idempotencyKey); getErr == nil {
				if existing.Type == input.Type && existing.TargetType == input.TargetType && existing.TargetID == input.TargetID &&
					canonicalJSONEqual(existing.Parameters, params) && canonicalJSONEqual(existing.Preconditions, preconditions) {
					return existing, nil
				}
				return zero, domain.NewError(domain.ProblemIdempotencyConflict, "idempotency key was used with a different request")
			}
		}
		return zero, err
	}
	return task, nil
}

// Get returns one task.
func (e *Engine) Get(ctx context.Context, scope domain.TenantScope, id domain.ID) (domain.OperationTask, error) {
	return e.store.Tasks().Get(ctx, scope, id)
}

// List returns recent tasks for the tenant.
func (e *Engine) List(ctx context.Context, scope domain.TenantScope, limit int) ([]domain.OperationTask, error) {
	return e.store.Tasks().List(ctx, scope, limit)
}

func leaseOwner(agentID domain.ID) string { return "agent:" + string(agentID) }

func (e *Engine) assignmentDTO(task domain.OperationTask, assignment domain.AgentAssignment) agentproto.Assignment {
	params := json.RawMessage(task.Parameters)
	if len(params) == 0 {
		params = json.RawMessage(`{}`)
	}
	pre := json.RawMessage(task.Preconditions)
	if len(pre) == 0 {
		pre = json.RawMessage(`{}`)
	}
	out := agentproto.Assignment{
		AssignmentID: string(assignment.ID), TaskID: string(task.ID), Attempt: assignment.Attempt,
		LeaseID: string(assignment.ID), Type: task.Type, TargetType: task.TargetType, TargetID: task.TargetID,
		Parameters: params, Preconditions: pre, Deadline: task.Deadline, IdempotencyKey: task.IdempotencyKey,
		IssuedAt: assignment.CreatedAt, ServerID: string(assignment.ServerID),
	}
	return out
}

func (e *Engine) expireStale(ctx context.Context, scope domain.TenantScope, now time.Time) error {
	tasks, err := e.store.Tasks().List(ctx, scope, 500)
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if task.Status.IsTerminal() {
			continue
		}
		if task.Deadline != nil && !now.Before(*task.Deadline) {
			code := "deadline_exceeded"
			msg := "operation deadline exceeded"
			target := domain.TaskCancelled
			if task.Status == domain.TaskLeased || task.Status == domain.TaskDispatched || task.Status == domain.TaskRunning {
				target = domain.TaskFailed
			}
			if err := e.store.WithTx(ctx, func(tx store.Store) error {
				if _, err := tx.Tasks().Finish(ctx, scope, task.ID, target, nil, &code, &msg); err != nil {
					return err
				}
				if err := e.appendAudit(ctx, tx, scope.TenantID, systemActor(), "operation.expired", string(task.ID), domain.AuditFailure, map[string]any{"reason": code}); err != nil {
					return err
				}
				return e.notifyTerminal(ctx, tx, scope, task.ID)
			}); err != nil && !domain.IsCode(err, domain.ProblemConflict) {
				return err
			}
			continue
		}
		if (task.Status == domain.TaskLeased || task.Status == domain.TaskDispatched) && task.LeaseExpiresAt != nil && now.After(*task.LeaseExpiresAt) && task.Attempt >= task.MaxAttempts {
			code := "lease_expired"
			msg := "operation lease expired after max attempts"
			if err := e.store.WithTx(ctx, func(tx store.Store) error {
				if _, err := tx.Tasks().Finish(ctx, scope, task.ID, domain.TaskFailed, nil, &code, &msg); err != nil {
					return err
				}
				if assignments, listErr := tx.Assignments().ListByTask(ctx, scope, task.ID); listErr == nil {
					for _, assignment := range assignments {
						if assignment.Status != domain.AssignmentResultReported && assignment.Status != domain.AssignmentExpired {
							_ = tx.Assignments().UpdateStatus(ctx, scope, assignment.ID, domain.AssignmentExpired, assignment.DeliveredAt, assignment.LeaseExpiresAt)
						}
					}
				}
				if err := e.appendAudit(ctx, tx, scope.TenantID, systemActor(), "operation.expired", string(task.ID), domain.AuditFailure, map[string]any{"reason": code, "attempt": task.Attempt}); err != nil {
					return err
				}
				return e.notifyTerminal(ctx, tx, scope, task.ID)
			}); err != nil && !domain.IsCode(err, domain.ProblemConflict) {
				return err
			}
		}
	}
	return nil
}

// Poll leases/redelivers up to maxItems assignments to the local Agent.
func (e *Engine) Poll(ctx context.Context, scope domain.TenantScope, identity domain.LocalAgent, wait time.Duration, maxItems int) ([]agentproto.Assignment, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if wait < 0 {
		wait = 0
	}
	if wait > e.maxPollWait {
		wait = e.maxPollWait
	}
	if maxItems <= 0 {
		maxItems = 1
	}
	if maxItems > e.maxPollItems {
		maxItems = e.maxPollItems
	}
	deadline := time.Now().Add(wait)
	for {
		if err := e.expireStale(ctx, scope, e.now()); err != nil {
			return nil, err
		}
		assignments, err := e.pollOnce(ctx, scope, identity, maxItems)
		if err != nil {
			return nil, err
		}
		if len(assignments) > 0 || !time.Now().Before(deadline) || wait == 0 {
			return assignments, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func (e *Engine) pollOnce(ctx context.Context, scope domain.TenantScope, identity domain.LocalAgent, maxItems int) ([]agentproto.Assignment, error) {
	var out []agentproto.Assignment
	now := e.now()
	includeUnassigned := false
	if srv, err := e.store.Servers().Get(ctx, scope, identity.ServerID); err == nil && srv.Kind == domain.ServerKindLocal {
		includeUnassigned = true
	}
	// Re-deliver running assignments whose lease expired to the same agent so a
	// restarted Agent can re-report its journaled result without re-execution.
	tasks, err := e.store.Tasks().List(ctx, scope, 200)
	if err != nil {
		return nil, err
	}
	owner := leaseOwner(identity.AgentID)
	for _, task := range tasks {
		if len(out) >= maxItems {
			break
		}
		if task.ServerID != nil && *task.ServerID != identity.ServerID {
			continue
		}
		if task.ServerID == nil && !includeUnassigned {
			continue
		}
		if task.Status != domain.TaskRunning || task.LeaseOwner == nil || *task.LeaseOwner != owner || task.LeaseExpiresAt == nil || !now.After(*task.LeaseExpiresAt) {
			continue
		}
		assignment, getErr := e.store.Assignments().GetByTaskAttempt(ctx, scope, task.ID, task.Attempt)
		if getErr != nil || assignment.AgentID != identity.AgentID || assignment.Status == domain.AssignmentResultReported || assignment.Status == domain.AssignmentExpired {
			continue
		}
		out = append(out, e.assignmentDTO(task, assignment))
	}
	if len(out) >= maxItems {
		return out, nil
	}
	remaining := maxItems - len(out)
	claimed, err := e.store.Tasks().ClaimForServer(ctx, scope, identity.ServerID, owner, remaining, e.leaseDuration, includeUnassigned)
	if err != nil {
		return nil, err
	}
	for _, task := range claimed {
		if task.Deadline != nil && !now.Before(*task.Deadline) {
			code := "deadline_exceeded"
			msg := "operation deadline exceeded before dispatch"
			_ = e.store.WithTx(ctx, func(tx store.Store) error {
				if _, err := tx.Tasks().Finish(ctx, scope, task.ID, domain.TaskFailed, nil, &code, &msg); err != nil {
					return err
				}
				if err := e.appendAudit(ctx, tx, scope.TenantID, systemActor(), "operation.expired", string(task.ID), domain.AuditFailure, map[string]any{"reason": code}); err != nil {
					return err
				}
				return e.notifyTerminal(ctx, tx, scope, task.ID)
			})
			continue
		}
		assignmentID, err := e.nextID()
		if err != nil {
			return nil, err
		}
		assignment := domain.AgentAssignment{
			ID: assignmentID, TenantID: scope.TenantID, ServerID: identity.ServerID, AgentID: identity.AgentID,
			OperationTaskID: task.ID, Status: domain.AssignmentDelivered, Attempt: task.Attempt,
			DeliveredAt: &now, LeaseExpiresAt: task.LeaseExpiresAt, CreatedAt: now,
		}
		err = e.store.WithTx(ctx, func(tx store.Store) error {
			prev, listErr := tx.Assignments().ListByTask(ctx, scope, task.ID)
			if listErr == nil {
				for _, old := range prev {
					if old.Attempt < task.Attempt && old.Status != domain.AssignmentResultReported && old.Status != domain.AssignmentExpired {
						_ = tx.Assignments().UpdateStatus(ctx, scope, old.ID, domain.AssignmentExpired, old.DeliveredAt, old.LeaseExpiresAt)
					}
				}
			}
			if err := tx.Assignments().Create(ctx, scope, assignment); err != nil {
				return err
			}
			if _, err := tx.Tasks().SetStatus(ctx, scope, task.ID, domain.TaskDispatched); err != nil {
				return err
			}
			return e.appendAudit(ctx, tx, scope.TenantID, Actor{Type: domain.ActorAgent, ID: stringPtr(string(identity.AgentID))}, "operation.dispatched", string(task.ID), domain.AuditSuccess, map[string]any{"attempt": task.Attempt})
		})
		if err != nil {
			if domain.IsCode(err, domain.ProblemConflict) {
				continue
			}
			return nil, err
		}
		dispatched := task
		dispatched.Status = domain.TaskDispatched
		out = append(out, e.assignmentDTO(dispatched, assignment))
	}
	return out, nil
}

func stringPtr(v string) *string { return &v }

func (e *Engine) verifyLease(ctx context.Context, tx store.Store, scope domain.TenantScope, identity domain.LocalAgent, taskID domain.ID, attempt int, leaseID string) (domain.OperationTask, domain.AgentAssignment, error) {
	task, err := tx.Tasks().Get(ctx, scope, taskID)
	if err != nil {
		return task, domain.AgentAssignment{}, domain.NewError(domain.ProblemNotFound, "task not found")
	}
	if task.ServerID != nil && *task.ServerID != identity.ServerID {
		return task, domain.AgentAssignment{}, domain.NewError(agentproto.ProblemLeaseMismatch, "task belongs to another server")
	}
	if task.LeaseOwner == nil || *task.LeaseOwner != leaseOwner(identity.AgentID) {
		return task, domain.AgentAssignment{}, domain.NewError(agentproto.ProblemLeaseMismatch, "task is not leased to this agent")
	}
	if task.Attempt != attempt {
		return task, domain.AgentAssignment{}, domain.NewError(agentproto.ProblemLeaseMismatch, "attempt mismatch")
	}
	assignment, err := tx.Assignments().GetByTaskAttempt(ctx, scope, taskID, attempt)
	if err != nil || string(assignment.ID) != leaseID || assignment.AgentID != identity.AgentID {
		return task, assignment, domain.NewError(agentproto.ProblemLeaseMismatch, "lease mismatch")
	}
	return task, assignment, nil
}

// Ack marks a dispatched task running for the owning agent (idempotent).
func (e *Engine) Ack(ctx context.Context, scope domain.TenantScope, identity domain.LocalAgent, taskID domain.ID, attempt int, leaseID string) (agentproto.AckResponse, error) {
	var out agentproto.AckResponse
	err := e.store.WithTx(ctx, func(tx store.Store) error {
		task, assignment, err := e.verifyLease(ctx, tx, scope, identity, taskID, attempt, leaseID)
		if err != nil {
			return err
		}
		now := e.now()
		if task.LeaseExpiresAt != nil && now.After(*task.LeaseExpiresAt) && !task.Status.IsTerminal() && task.Status != domain.TaskRunning {
			return domain.NewError(agentproto.ProblemLeaseExpired, "lease expired")
		}
		switch task.Status {
		case domain.TaskDispatched:
			updated, err := tx.Tasks().SetStatus(ctx, scope, task.ID, domain.TaskRunning)
			if err != nil {
				return err
			}
			if err := tx.Assignments().UpdateStatus(ctx, scope, assignment.ID, domain.AssignmentAcked, assignment.DeliveredAt, assignment.LeaseExpiresAt); err != nil {
				return err
			}
			if err := e.appendAudit(ctx, tx, scope.TenantID, Actor{Type: domain.ActorAgent, ID: stringPtr(string(identity.AgentID))}, "operation.acked", string(task.ID), domain.AuditSuccess, map[string]any{"attempt": attempt}); err != nil {
				return err
			}
			out = agentproto.AckResponse{TaskID: string(task.ID), Attempt: attempt, Status: string(updated.Status), Stored: false}
			return nil
		case domain.TaskRunning:
			if assignment.Status != domain.AssignmentAcked {
				if err := tx.Assignments().UpdateStatus(ctx, scope, assignment.ID, domain.AssignmentAcked, assignment.DeliveredAt, assignment.LeaseExpiresAt); err != nil {
					return err
				}
			}
			out = agentproto.AckResponse{TaskID: string(task.ID), Attempt: attempt, Status: string(task.Status), Stored: true}
			return nil
		case domain.TaskSucceeded, domain.TaskFailed, domain.TaskCancelled, domain.TaskRolledBack, domain.TaskFailedRollback:
			return domain.NewError(agentproto.ProblemTaskTerminal, "task is already terminal")
		default:
			return domain.NewError(agentproto.ProblemLeaseMismatch, "task is not dispatched")
		}
	})
	return out, err
}

// ResultInput is the Agent result report.
type ResultInput struct {
	TaskID       domain.ID
	Attempt      int
	LeaseID      string
	Success      bool
	Result       json.RawMessage
	ErrorClass   string
	ErrorCode    string
	ErrorMessage string
}

func canonicalStoredResult(raw *string) string {
	if raw == nil {
		return ""
	}
	var parsed any
	if err := json.Unmarshal([]byte(*raw), &parsed); err != nil {
		return *raw
	}
	data, _ := json.Marshal(parsed)
	return string(data)
}

func retryKey(original *string, attempt int) *string {
	if original == nil {
		return nil
	}
	derived := *original + ":retry:" + strconv.Itoa(attempt+1)
	if len(derived) > 200 {
		sum := sha256.Sum256([]byte(derived))
		derived = "retry-" + hex.EncodeToString(sum[:16])
	}
	return &derived
}

// ReportResult applies an Agent result with duplicate/conflict handling and retry classification.
func (e *Engine) ReportResult(ctx context.Context, scope domain.TenantScope, identity domain.LocalAgent, input ResultInput) (agentproto.ResultResponse, error) {
	var out agentproto.ResultResponse
	if len(input.ErrorMessage) > 512 {
		input.ErrorMessage = input.ErrorMessage[:512]
	}
	if len(input.ErrorCode) > 64 || ValidateErrorCode(input.ErrorCode) != nil {
		return out, domain.ValidationError("error_code", "invalid error code")
	}
	if !input.Success {
		if !agentproto.ValidErrorClass(input.ErrorClass) {
			return out, domain.ValidationError("error_class", "invalid error class")
		}
	}
	resultCanonical := "{}"
	if len(input.Result) > 0 {
		canonical, err := CanonicalResult(input.Result, agentproto.MaxResultBytes)
		if err != nil {
			return out, domain.ValidationError("result", "invalid result payload")
		}
		resultCanonical = canonical
	}
	var retryTaskID string
	err := e.store.WithTx(ctx, func(tx store.Store) error {
		task, assignment, err := e.verifyLease(ctx, tx, scope, identity, input.TaskID, input.Attempt, input.LeaseID)
		if err != nil {
			return err
		}
		now := e.now()
		if task.Status.IsTerminal() {
			expectedStatus := domain.TaskFailed
			if input.Success {
				expectedStatus = domain.TaskSucceeded
			}
			same := task.Status == expectedStatus && derefString(task.ErrorCode) == input.ErrorCode && derefString(task.ErrorMessage) == input.ErrorMessage
			if same && input.Success {
				same = canonicalStoredResult(task.Result) == resultCanonical
			}
			if same {
				out = agentproto.ResultResponse{TaskID: string(task.ID), Attempt: input.Attempt, Status: string(task.Status), Stored: true}
				if task.Result != nil {
					var payload map[string]any
					if json.Unmarshal([]byte(*task.Result), &payload) == nil {
						if rid, ok := payload["retry_task_id"].(string); ok {
							out.RetryTaskID = rid
						}
					}
				}
				return nil
			}
			return domain.NewError(agentproto.ProblemDuplicateResult, "conflicting result for terminal task")
		}
		if task.Status != domain.TaskRunning && task.LeaseExpiresAt != nil && now.After(*task.LeaseExpiresAt) {
			return domain.NewError(agentproto.ProblemLeaseExpired, "lease expired")
		}
		switch task.Status {
		case domain.TaskDispatched:
			if _, err := tx.Tasks().SetStatus(ctx, scope, task.ID, domain.TaskRunning); err != nil {
				return err
			}
		case domain.TaskRunning:
		default:
			return domain.NewError(agentproto.ProblemLeaseMismatch, "task is not running")
		}
		actor := Actor{Type: domain.ActorAgent, ID: stringPtr(string(identity.AgentID))}
		if input.Success {
			if _, err := tx.Tasks().Finish(ctx, scope, task.ID, domain.TaskSucceeded, &resultCanonical, nil, nil); err != nil {
				return err
			}
			if err := tx.Assignments().UpdateStatus(ctx, scope, assignment.ID, domain.AssignmentResultReported, assignment.DeliveredAt, assignment.LeaseExpiresAt); err != nil {
				return err
			}
			if err := e.appendAudit(ctx, tx, scope.TenantID, actor, "operation.completed", string(task.ID), domain.AuditSuccess, map[string]any{"attempt": input.Attempt}); err != nil {
				return err
			}
			if err := e.notifyTerminal(ctx, tx, scope, task.ID); err != nil {
				return err
			}
			out = agentproto.ResultResponse{TaskID: string(task.ID), Attempt: input.Attempt, Status: string(domain.TaskSucceeded), Stored: false}
			return nil
		}
		// Failure classification with bounded transient retry.
		errorCode := input.ErrorCode
		if errorCode == "" {
			errorCode = "operation_failed"
		}
		errorMessage := input.ErrorMessage
		if errorMessage == "" {
			errorMessage = "operation failed"
		}
		if input.ErrorClass == agentproto.ErrorClassTransient && task.Attempt < task.MaxAttempts {
			remaining := task.MaxAttempts - task.Attempt
			newID, err := e.nextID()
			if err != nil {
				return err
			}
			retryTaskID = string(newID)
			failurePayload, _ := json.Marshal(map[string]any{
				"error_class": input.ErrorClass, "error_code": errorCode, "retry_task_id": retryTaskID,
			})
			payload := string(failurePayload)
			if _, err := tx.Tasks().Finish(ctx, scope, task.ID, domain.TaskFailed, &payload, &errorCode, &errorMessage); err != nil {
				return err
			}
			retryTask := domain.OperationTask{
				ID: newID, TenantID: scope.TenantID, Type: task.Type, TargetType: task.TargetType, TargetID: task.TargetID,
				ServerID: task.ServerID, Parameters: task.Parameters, Preconditions: task.Preconditions,
				IdempotencyKey: retryKey(task.IdempotencyKey, task.Attempt), Status: domain.TaskQueued,
				Attempt: 0, MaxAttempts: remaining, Deadline: task.Deadline, CreatedBy: task.CreatedBy, CreatedAt: now,
			}
			if err := tx.Tasks().Create(ctx, scope, retryTask); err != nil {
				return err
			}
			if err := tx.Assignments().UpdateStatus(ctx, scope, assignment.ID, domain.AssignmentResultReported, assignment.DeliveredAt, assignment.LeaseExpiresAt); err != nil {
				return err
			}
			if err := e.appendAudit(ctx, tx, scope.TenantID, actor, "operation.failed", string(task.ID), domain.AuditFailure, map[string]any{"attempt": input.Attempt, "error_class": input.ErrorClass, "error_code": errorCode, "retry_task_id": retryTaskID}); err != nil {
				return err
			}
			if err := e.appendAudit(ctx, tx, scope.TenantID, actor, "operation.retry_enqueued", retryTaskID, domain.AuditSuccess, map[string]any{"original_task_id": string(task.ID)}); err != nil {
				return err
			}
			if err := e.notifyTerminal(ctx, tx, scope, task.ID); err != nil {
				return err
			}
			out = agentproto.ResultResponse{TaskID: string(task.ID), Attempt: input.Attempt, Status: string(domain.TaskFailed), Stored: false, RetryTaskID: retryTaskID}
			return nil
		}
		var payloadPtr *string
		if len(input.Result) > 0 {
			payload := resultCanonical
			payloadPtr = &payload
		}
		if _, err := tx.Tasks().Finish(ctx, scope, task.ID, domain.TaskFailed, payloadPtr, &errorCode, &errorMessage); err != nil {
			return err
		}
		if err := tx.Assignments().UpdateStatus(ctx, scope, assignment.ID, domain.AssignmentResultReported, assignment.DeliveredAt, assignment.LeaseExpiresAt); err != nil {
			return err
		}
		if err := e.appendAudit(ctx, tx, scope.TenantID, actor, "operation.failed", string(task.ID), domain.AuditFailure, map[string]any{"attempt": input.Attempt, "error_class": input.ErrorClass, "error_code": errorCode}); err != nil {
			return err
		}
		if err := e.notifyTerminal(ctx, tx, scope, task.ID); err != nil {
			return err
		}
		out = agentproto.ResultResponse{TaskID: string(task.ID), Attempt: input.Attempt, Status: string(domain.TaskFailed), Stored: false}
		return nil
	})
	return out, err
}

func derefString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// Cancel cancels a non-running active task safely.
func (e *Engine) Cancel(ctx context.Context, scope domain.TenantScope, taskID domain.ID, actor Actor) (domain.OperationTask, error) {
	var out domain.OperationTask
	if actor.Type == "" {
		actor = systemActor()
	}
	err := e.store.WithTx(ctx, func(tx store.Store) error {
		task, err := tx.Tasks().Get(ctx, scope, taskID)
		if err != nil {
			return err
		}
		if task.Status.IsTerminal() {
			return domain.ConflictError("task is already terminal")
		}
		if task.Status == domain.TaskRunning || task.Status == domain.TaskRollingBack {
			return domain.ConflictError("running operation cannot be cancelled safely")
		}
		code := "cancelled"
		msg := "operation cancelled"
		finished, err := tx.Tasks().Finish(ctx, scope, taskID, domain.TaskCancelled, nil, &code, &msg)
		if err != nil {
			return err
		}
		if assignments, listErr := tx.Assignments().ListByTask(ctx, scope, taskID); listErr == nil {
			for _, assignment := range assignments {
				if assignment.Status != domain.AssignmentResultReported && assignment.Status != domain.AssignmentExpired {
					_ = tx.Assignments().UpdateStatus(ctx, scope, assignment.ID, domain.AssignmentExpired, assignment.DeliveredAt, assignment.LeaseExpiresAt)
				}
			}
		}
		if err := e.appendAudit(ctx, tx, scope.TenantID, actor, "operation.cancelled", string(taskID), domain.AuditSuccess, map[string]any{}); err != nil {
			return err
		}
		if err := e.notifyTerminal(ctx, tx, scope, taskID); err != nil {
			return err
		}
		out = finished
		return nil
	})
	return out, err
}

// Retry clones a failed/cancelled terminal task as a new queued task.
func (e *Engine) Retry(ctx context.Context, scope domain.TenantScope, taskID domain.ID, idempotencyKey *string, actor Actor) (domain.OperationTask, error) {
	var out domain.OperationTask
	if actor.Type == "" {
		actor = systemActor()
	}
	err := e.store.WithTx(ctx, func(tx store.Store) error {
		original, err := tx.Tasks().Get(ctx, scope, taskID)
		if err != nil {
			return err
		}
		switch original.Status {
		case domain.TaskFailed, domain.TaskCancelled, domain.TaskRolledBack, domain.TaskFailedRollback:
		case domain.TaskSucceeded:
			return domain.ConflictError("succeeded operation does not need retry")
		default:
			return domain.ConflictError("operation is still active")
		}
		params, err := ValidateTaskParameters(original.Type, original.Parameters)
		if err != nil {
			return err
		}
		pre, err := ValidatePreconditions(original.Preconditions)
		if err != nil {
			return err
		}
		id, err := e.nextID()
		if err != nil {
			return err
		}
		now := e.now()
		var deadline *time.Time
		if original.Deadline != nil && original.Deadline.After(now) {
			deadline = original.Deadline
		}
		if idempotencyKey != nil {
			key := strings.TrimSpace(*idempotencyKey)
			if len(key) < 1 || len(key) > 200 {
				return domain.ValidationError("idempotency_key", "must be 1-200 characters")
			}
			if existing, getErr := tx.Tasks().GetByIdempotencyKey(ctx, scope, key); getErr == nil {
				if existing.Type == original.Type && existing.TargetType == original.TargetType && existing.TargetID == original.TargetID && canonicalJSONEqual(existing.Parameters, params) {
					out = existing
					return nil
				}
				return domain.NewError(domain.ProblemIdempotencyConflict, "idempotency key was used with a different request")
			} else if !domain.IsCode(getErr, domain.ProblemNotFound) {
				return getErr
			}
			idempotencyKey = &key
		}
		retry := domain.OperationTask{
			ID: id, TenantID: scope.TenantID, Type: original.Type, TargetType: original.TargetType, TargetID: original.TargetID,
			ServerID: original.ServerID, Parameters: params, Preconditions: pre, IdempotencyKey: idempotencyKey,
			Status: domain.TaskQueued, Attempt: 0, MaxAttempts: original.MaxAttempts, Deadline: deadline,
			CreatedBy: original.CreatedBy, CreatedAt: now,
		}
		if err := tx.Tasks().Create(ctx, scope, retry); err != nil {
			return err
		}
		if err := e.appendAudit(ctx, tx, scope.TenantID, actor, "operation.retry_enqueued", string(retry.ID), domain.AuditSuccess, map[string]any{"original_task_id": string(original.ID), "manual": true}); err != nil {
			return err
		}
		out = retry
		return nil
	})
	return out, err
}

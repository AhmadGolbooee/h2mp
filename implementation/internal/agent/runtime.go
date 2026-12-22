package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/logging"
	"h2mp.local/h2mp/internal/ops"
)

var safeTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)

// Options configures the Agent runtime. Zero values select secure defaults.
type Options struct {
	Config                 Config
	Logger                 logging.Logger
	Clock                  domain.Clock
	IDs                    domain.IDGenerator
	Client                 CPClient
	HelperFactory          HelperFactory
	BackoffBase            time.Duration
	BackoffMax             time.Duration
	CoreHealthTimeout      time.Duration
	CoreHealthPoll         time.Duration
	AccountingWALMaxEvents int
	AccountingWALMaxBytes  int
	AccountingWALMaxGaps   int
}

// Runtime is the unprivileged local Agent loop.
type Runtime struct {
	cfg                 Config
	logger              logging.Logger
	clock               domain.Clock
	ids                 domain.IDGenerator
	client              CPClient
	helper              *helperSession
	journal             *Journal
	audit               *AuditBuffer
	cache               *StateCache
	identity            identityState
	startedAt           time.Time
	backoffBase         time.Duration
	backoffMax          time.Duration
	state               string
	lastErrorCode       string
	lastHeartbeat       *time.Time
	lastPoll            *time.Time
	sequence            int64
	hbInterval          time.Duration
	pollWait            time.Duration
	shortPoll           bool
	serverMaxItems      int
	statusPath          string
	coreHealthTimeout   time.Duration
	coreHealthPoll      time.Duration
	accounting          *accountingManager
	authdSync           *authdSyncer
	accountingMaxEvents int
	accountingMaxBytes  int
	accountingMaxGaps   int
}

// NewRuntime validates options and constructs a Runtime without starting it.
func NewRuntime(opts Options) (*Runtime, error) {
	if err := opts.Config.Validate(); err != nil {
		return nil, err
	}
	if opts.Clock == nil {
		opts.Clock = domain.SystemClock{}
	}
	if opts.IDs == nil {
		opts.IDs = domain.NewIDGenerator(opts.Clock)
	}
	logger := opts.Logger
	if logger == nil {
		var err error
		logger, err = logging.New(io.Discard, logging.Options{Service: "h2mp-agent", Version: Version})
		if err != nil {
			return nil, err
		}
	}
	client := opts.Client
	if client == nil {
		var err error
		if opts.Config.IsRemote() {
			client, err = NewRemoteHTTPClient(opts.Config, time.Duration(opts.Config.RequestTimeoutSeconds)*time.Second, opts.Clock, opts.IDs)
		} else {
			client, err = NewHTTPClient(opts.Config.ServerSocket, time.Duration(opts.Config.RequestTimeoutSeconds)*time.Second, opts.Clock, opts.IDs)
		}
		if err != nil {
			return nil, err
		}
	}
	backoffBase := opts.BackoffBase
	if backoffBase <= 0 {
		backoffBase = time.Second
	}
	backoffMax := opts.BackoffMax
	if backoffMax <= 0 {
		backoffMax = time.Duration(opts.Config.MaxBackoffSeconds) * time.Second
	}
	if backoffMax < backoffBase {
		backoffMax = backoffBase
	}
	healthTimeout := opts.CoreHealthTimeout
	if healthTimeout <= 0 {
		healthTimeout = 8 * time.Second
	}
	healthPoll := opts.CoreHealthPoll
	if healthPoll <= 0 {
		healthPoll = 100 * time.Millisecond
	}
	rt := &Runtime{
		cfg: opts.Config, logger: logger, clock: opts.Clock, ids: opts.IDs, client: client,
		helper:      newHelperSession(opts.Config.HelperSocket, time.Duration(opts.Config.HelperTimeoutSeconds)*time.Second, opts.HelperFactory),
		backoffBase: backoffBase, backoffMax: backoffMax,
		state: "starting", hbInterval: time.Duration(opts.Config.HeartbeatIntervalSeconds) * time.Second,
		pollWait: time.Duration(opts.Config.PollWaitSeconds) * time.Second, serverMaxItems: ops.DefaultMaxPollItems,
		statusPath:        filepath.Join(opts.Config.StateDir, "status.json"),
		coreHealthTimeout: healthTimeout, coreHealthPoll: healthPoll,
		accountingMaxEvents: opts.AccountingWALMaxEvents, accountingMaxBytes: opts.AccountingWALMaxBytes, accountingMaxGaps: opts.AccountingWALMaxGaps,
	}
	return rt, nil
}

func (rt *Runtime) now() time.Time { return rt.clock.Now().UTC() }

func (rt *Runtime) pendingUsage() int {
	if rt.accounting == nil {
		return 0
	}
	return rt.accounting.PendingCount()
}

type statusFile struct {
	AgentVersion    string     `json:"agent_version"`
	ProtocolVersion string     `json:"protocol_version"`
	State           string     `json:"state"`
	AgentID         string     `json:"agent_id,omitempty"`
	ServerID        string     `json:"server_id,omitempty"`
	Capabilities    []string   `json:"capabilities"`
	LastHeartbeatAt *time.Time `json:"last_heartbeat_at,omitempty"`
	LastPollAt      *time.Time `json:"last_poll_at,omitempty"`
	LastErrorCode   string     `json:"last_error_code,omitempty"`
	PendingAudit    int        `json:"pending_audit"`
	PendingUsage    int        `json:"pending_usage"`
	JournalEntries  int        `json:"journal_entries"`
	StartedAt       time.Time  `json:"started_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func (rt *Runtime) writeStatus() {
	status := statusFile{
		AgentVersion: Version, ProtocolVersion: agentproto.ProtocolVersion, State: rt.state,
		AgentID: rt.identity.AgentID, ServerID: rt.identity.ServerID, Capabilities: ops.Capabilities(),
		LastHeartbeatAt: rt.lastHeartbeat, LastPollAt: rt.lastPoll, LastErrorCode: rt.lastErrorCode,
		PendingAudit: rt.audit.PendingCount(), PendingUsage: rt.pendingUsage(), JournalEntries: rt.journal.Len(),
		StartedAt: rt.startedAt, UpdatedAt: rt.now(),
	}
	data, err := json.Marshal(status)
	if err != nil {
		return
	}
	if err := writeFileAtomic(rt.statusPath, data, 0o600); err != nil {
		rt.logger.Error("agent_status_write_failed")
	}
}

func (rt *Runtime) setState(state, code string) {
	changed := rt.state != state || rt.lastErrorCode != code
	rt.state = state
	rt.lastErrorCode = code
	if changed {
		rt.writeStatus()
	}
}

func (rt *Runtime) recordAudit(event LocalAuditEvent) {
	if rt.audit == nil {
		return
	}
	if event.TS.IsZero() {
		event.TS = rt.now()
	}
	if err := rt.audit.Append(event); err != nil {
		rt.logger.Error("agent_audit_write_failed")
	}
}

func cpErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		if apiErr.Code != "" {
			if auditCodePattern.MatchString(apiErr.Code) {
				return apiErr.Code
			}
			return "api_error"
		}
		if apiErr.Status >= 500 {
			return "server_error"
		}
		return "api_error"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "canceled"
	}
	return "unavailable"
}

func isTransientCPError(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		if apiErr.Code == "malformed_response" || apiErr.Status == 0 || apiErr.Status == 429 || apiErr.Status >= 500 {
			return true
		}
		return false
	}
	return true
}

func (rt *Runtime) sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (rt *Runtime) nextBackoff(current time.Duration) time.Duration {
	next := current * 2
	if next <= 0 || next > rt.backoffMax {
		return rt.backoffMax
	}
	return next
}

// Run starts the Agent loop and blocks until ctx is canceled. State corruption
// or invalid local configuration fails closed before any network/helper call.
func (rt *Runtime) Run(ctx context.Context) error {
	if err := prepareStateDir(rt.cfg.StateDir); err != nil {
		return err
	}
	journal, err := OpenJournal(rt.cfg.StateDir, func() time.Time { return rt.clock.Now().UTC() })
	if err != nil {
		return err
	}
	audit, err := OpenAuditBuffer(rt.cfg.StateDir, func() time.Time { return rt.clock.Now().UTC() })
	if err != nil {
		return err
	}
	cache, err := OpenStateCache(rt.cfg.StateDir, func() time.Time { return rt.clock.Now().UTC() })
	if err != nil {
		return err
	}
	identity, _, err := loadIdentity(rt.cfg.StateDir)
	if err != nil {
		return err
	}
	rt.journal = journal
	rt.audit = audit
	rt.cache = cache
	rt.identity = identity
	rt.startedAt = rt.now()
	accounting, accErr := newAccountingManager(rt)
	if accErr != nil {
		return accErr
	}
	rt.accounting = accounting
	if rt.cfg.IsRemote() && strings.TrimSpace(rt.cfg.AuthdControlSocket) != "" {
		rt.authdSync = newAuthdSyncer(rt, rt.cfg.AuthdControlSocket, time.Duration(rt.cfg.AuthdSyncIntervalSeconds)*time.Second)
		go rt.authdSync.run(ctx)
	}
	accCtx, accCancel := context.WithCancel(ctx)
	accDone := make(chan struct{})
	go func() {
		defer close(accDone)
		rt.accounting.run(accCtx)
	}()
	defer func() {
		accCancel()
		<-accDone
		rt.accounting.close()
		_ = rt.helper.Close()
		_ = rt.client.Close()
	}()

	rt.state = "running"
	rt.recordAudit(LocalAuditEvent{Event: "agent.started", Outcome: "success"})
	rt.writeStatus()
	rt.logger.Info("agent_started", "version", Version, "protocol", agentproto.ProtocolVersion,
		"mode", rt.cfg.EffectiveMode(), "state_dir", rt.cfg.StateDir, "server_socket", rt.cfg.ServerSocket,
		"helper_socket", rt.cfg.HelperSocket)

	backoff := rt.backoffBase
	forceHeartbeat := false
	for ctx.Err() == nil {
		now := rt.now()
		needHeartbeat := rt.lastHeartbeat == nil || forceHeartbeat || now.Sub(*rt.lastHeartbeat) >= rt.hbInterval
		if needHeartbeat {
			resp, hbErr := rt.heartbeat(ctx)
			if hbErr != nil {
				if ctx.Err() != nil {
					break
				}
				code := cpErrorCode(hbErr)
				rt.setState("degraded", code)
				rt.recordAudit(LocalAuditEvent{Event: "cp.heartbeat_failed", Outcome: "failure", Code: code})
				rt.logger.Error("agent_heartbeat_failed", "code", code)
				if !rt.sleep(ctx, backoff) {
					break
				}
				backoff = rt.nextBackoff(backoff)
				continue
			}
			if err := rt.applyHeartbeat(resp); err != nil {
				if ctx.Err() != nil {
					break
				}
				code := "invalid_heartbeat_response"
				rt.setState("degraded", code)
				rt.recordAudit(LocalAuditEvent{Event: "cp.invalid_heartbeat", Outcome: "failure", Code: code})
				rt.logger.Error("agent_heartbeat_invalid", "code", code)
				if !rt.sleep(ctx, backoff) {
					break
				}
				backoff = rt.nextBackoff(backoff)
				continue
			}
			backoff = rt.backoffBase
			forceHeartbeat = false
			rt.setState("running", "")
		}

		if err := rt.flushPending(ctx); err != nil {
			if ctx.Err() != nil {
				break
			}
			code := cpErrorCode(err)
			rt.setState("degraded", code)
			rt.recordAudit(LocalAuditEvent{Event: "cp.result_failed", Outcome: "failure", Code: code})
			rt.logger.Error("agent_result_flush_failed", "code", code)
			forceHeartbeat = true
			if !rt.sleep(ctx, backoff) {
				break
			}
			backoff = rt.nextBackoff(backoff)
			continue
		}

		start := time.Now()
		pollResp, pollErr := rt.poll(ctx)
		if pollErr != nil {
			if ctx.Err() != nil {
				break
			}
			code := cpErrorCode(pollErr)
			rt.setState("degraded", code)
			rt.recordAudit(LocalAuditEvent{Event: "cp.poll_failed", Outcome: "failure", Code: code})
			rt.logger.Error("agent_poll_failed", "code", code)
			// Proxies/load balancers may terminate long polls. Transient poll
			// failures enter short-poll mode until a poll succeeds; the next
			// successful poll restores the configured long-poll wait.
			if isTransientCPError(pollErr) && !rt.shortPoll {
				rt.shortPoll = true
				rt.recordAudit(LocalAuditEvent{Event: "cp.poll_short_fallback", Outcome: "success", Code: code})
				rt.logger.Info("agent_poll_short_fallback", "code", code)
			}
			forceHeartbeat = true
			if !rt.sleep(ctx, backoff) {
				break
			}
			backoff = rt.nextBackoff(backoff)
			continue
		}
		assignments, shapeErr := validatePollResponse(pollResp, rt.serverMaxItems)
		if shapeErr != nil {
			code := "malformed_response"
			rt.setState("degraded", code)
			rt.recordAudit(LocalAuditEvent{Event: "cp.malformed_response", Outcome: "failure", Code: code})
			rt.logger.Error("agent_poll_malformed", "code", code)
			forceHeartbeat = true
			if !rt.sleep(ctx, backoff) {
				break
			}
			backoff = rt.nextBackoff(backoff)
			continue
		}
		backoff = rt.backoffBase
		rt.shortPoll = false
		rt.setState("running", "")
		now = rt.now()
		rt.lastPoll = &now
		rt.writeStatus()
		if len(assignments) == 0 && time.Since(start) < 50*time.Millisecond {
			if !rt.sleep(ctx, 25*time.Millisecond) {
				break
			}
		}
		for _, assignment := range assignments {
			if ctx.Err() != nil {
				break
			}
			if err := rt.handleAssignment(ctx, assignment); err != nil {
				if ctx.Err() != nil {
					break
				}
				code := cpErrorCode(err)
				rt.setState("degraded", code)
				rt.recordAudit(LocalAuditEvent{Event: "cp.assignment_failed", TaskID: assignment.TaskID, Attempt: assignment.Attempt, Outcome: "failure", Code: code})
				rt.logger.Error("agent_assignment_failed", "task_id", assignment.TaskID, "attempt", assignment.Attempt, "code", code)
				forceHeartbeat = true
				if !rt.sleep(ctx, backoff) {
					break
				}
				backoff = rt.nextBackoff(backoff)
				break
			}
			backoff = rt.backoffBase
		}
	}
	rt.state = "stopped"
	rt.recordAudit(LocalAuditEvent{Event: "agent.stopped", Outcome: "success"})
	rt.writeStatus()
	rt.logger.Info("agent_stopped")
	return nil
}

func (rt *Runtime) heartbeat(ctx context.Context) (agentproto.HeartbeatResponse, error) {
	rt.sequence++
	req := agentproto.HeartbeatRequest{
		Sequence: rt.sequence, AgentVersion: Version, ProtocolVersion: agentproto.ProtocolVersion,
		Capabilities: ops.Capabilities(),
		Host:         &agentproto.HostInfo{OS: runtime.GOOS, Arch: runtime.GOARCH},
		Buffers:      &agentproto.BufferInfo{AuditPending: rt.audit.PendingCount(), UsagePendingEvents: rt.pendingUsage()},
	}
	return rt.client.Heartbeat(ctx, rt.identity.AgentID, req)
}

func (rt *Runtime) applyHeartbeat(resp agentproto.HeartbeatResponse) error {
	if !agentproto.ValidateProtocol(resp.ProtocolVersion) {
		return errors.New("agent: invalid protocol version")
	}
	for _, raw := range []string{resp.AgentID, resp.ServerID, resp.TenantID} {
		if _, err := domain.ParseID(raw); err != nil {
			return errors.New("agent: invalid identity in heartbeat")
		}
	}
	if rt.identity.AgentID != "" {
		if resp.AgentID != rt.identity.AgentID || resp.ServerID != rt.identity.ServerID || resp.TenantID != rt.identity.TenantID {
			return errors.New("agent: heartbeat identity mismatch")
		}
	} else {
		rt.identity = identityState{AgentID: resp.AgentID, ServerID: resp.ServerID, TenantID: resp.TenantID}
		if err := saveIdentity(rt.cfg.StateDir, rt.identity); err != nil {
			return err
		}
	}
	if resp.NextHeartbeatSeconds == 0 {
		rt.hbInterval = time.Duration(rt.cfg.HeartbeatIntervalSeconds) * time.Second
	} else if resp.NextHeartbeatSeconds < 5 || resp.NextHeartbeatSeconds > 300 {
		return errors.New("agent: invalid heartbeat interval")
	} else {
		rt.hbInterval = time.Duration(resp.NextHeartbeatSeconds) * time.Second
	}
	if resp.Config != nil {
		if resp.Config.PollTimeoutSeconds < 0 || resp.Config.PollTimeoutSeconds > agentproto.MaxPollWaitSeconds {
			return errors.New("agent: invalid poll timeout")
		}
		if resp.Config.MaxPollItems < 0 || resp.Config.MaxPollItems > 20 {
			return errors.New("agent: invalid max poll items")
		}
		wait := rt.cfg.PollWaitSeconds
		if resp.Config.PollTimeoutSeconds < wait {
			wait = resp.Config.PollTimeoutSeconds
		}
		if wait < 0 {
			wait = 0
		}
		rt.pollWait = time.Duration(wait) * time.Second
		if resp.Config.MaxPollItems > 0 {
			rt.serverMaxItems = resp.Config.MaxPollItems
		}
	}
	now := rt.now()
	rt.lastHeartbeat = &now
	rt.writeStatus()
	return nil
}

func (rt *Runtime) poll(ctx context.Context) (agentproto.PollResponse, error) {
	waitSeconds := int(rt.pollWait / time.Second)
	if rt.shortPoll {
		waitSeconds = 0
	}
	timeout := time.Duration(waitSeconds)*time.Second + time.Duration(rt.cfg.RequestTimeoutSeconds)*time.Second
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return rt.client.Poll(callCtx, rt.identity.AgentID, agentproto.PollRequest{WaitSeconds: waitSeconds, MaxItems: rt.serverMaxItems})
}

func validatePollResponse(resp agentproto.PollResponse, maxItems int) ([]agentproto.Assignment, error) {
	if maxItems <= 0 {
		maxItems = ops.DefaultMaxPollItems
	}
	if len(resp.Assignments) > maxItems {
		return nil, errors.New("agent: too many assignments")
	}
	out := make([]agentproto.Assignment, 0, len(resp.Assignments))
	for _, a := range resp.Assignments {
		if _, err := domain.ParseID(a.TaskID); err != nil {
			return nil, errors.New("agent: invalid assignment task id")
		}
		if a.Attempt < 1 || !safeTokenPattern.MatchString(a.AssignmentID) || !safeTokenPattern.MatchString(a.LeaseID) {
			return nil, errors.New("agent: invalid assignment lease fields")
		}
		if strings.TrimSpace(a.Type) == "" || len(a.Type) > 128 || len(a.TargetType) > 32 || len(a.TargetID) > 128 {
			return nil, errors.New("agent: invalid assignment task fields")
		}
		if len(a.Parameters) == 0 || len(a.Parameters) > 16384 || !json.Valid(a.Parameters) {
			return nil, errors.New("agent: invalid assignment parameters")
		}
		if len(a.Preconditions) > 2048 || (len(a.Preconditions) > 0 && !json.Valid(a.Preconditions)) {
			return nil, errors.New("agent: invalid assignment preconditions")
		}
		if a.ServerID != "" {
			if _, err := domain.ParseID(a.ServerID); err != nil {
				return nil, errors.New("agent: invalid assignment server id")
			}
		}
		if a.IssuedAt.IsZero() {
			return nil, errors.New("agent: invalid assignment issue time")
		}
		out = append(out, a)
	}
	return out, nil
}

func outcomeFromEntry(entry JournalEntry) executionOutcome {
	return executionOutcome{Result: entry.Result, ErrorClass: entry.ErrorClass, ErrorCode: entry.ErrorCode, ErrorMessage: entry.ErrorMessage}
}

func (rt *Runtime) outcomeAuditValue(outcome executionOutcome) string {
	if outcome.success() {
		return "success"
	}
	return "failure"
}

func (rt *Runtime) reportOutcome(ctx context.Context, a agentproto.Assignment, outcome executionOutcome) error {
	req := agentproto.ResultRequest{Attempt: a.Attempt, LeaseID: a.LeaseID, Success: outcome.success()}
	if len(outcome.Result) > 0 {
		req.Result = outcome.Result
	}
	if !outcome.success() {
		req.ErrorClass = outcome.ErrorClass
		req.ErrorCode = outcome.ErrorCode
		req.ErrorMessage = outcome.ErrorMessage
	}
	if _, err := rt.client.Result(ctx, rt.identity.AgentID, a.TaskID, req); err != nil {
		return err
	}
	if err := rt.journal.MarkTaskReported(a.TaskID); err != nil {
		rt.logger.Error("agent_journal_report_mark_failed", "task_id", a.TaskID, "attempt", a.Attempt)
	}
	return nil
}

func (rt *Runtime) flushPending(ctx context.Context) error {
	entries := rt.journal.PendingCompleted()
	if len(entries) == 0 {
		return nil
	}
	processed := 0
	for _, entry := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if processed >= 16 {
			break
		}
		processed++
		if entry.LeaseID == "" || entry.Attempt < 1 {
			continue
		}
		a := agentproto.Assignment{TaskID: entry.TaskID, Attempt: entry.Attempt, LeaseID: entry.LeaseID}
		outcome := outcomeFromEntry(entry)
		err := rt.reportOutcome(ctx, a, outcome)
		if err == nil {
			rt.recordAudit(LocalAuditEvent{Event: "assignment.result_flushed", TaskID: entry.TaskID, Attempt: entry.Attempt, Outcome: rt.outcomeAuditValue(outcome), Code: outcome.ErrorCode})
			continue
		}
		var apiErr *APIError
		if errors.As(err, &apiErr) && (apiErr.Code == agentproto.ProblemLeaseExpired || apiErr.Code == agentproto.ProblemLeaseMismatch || apiErr.Code == agentproto.ProblemTaskTerminal || apiErr.Code == agentproto.ProblemDuplicateResult) {
			// Leave the completed result journaled for the next delivery/lease.
			continue
		}
		if isTransientCPError(err) {
			return err
		}
		return err
	}
	return nil
}

func (rt *Runtime) validateAssignmentTask(a agentproto.Assignment) (string, *executionOutcome) {
	if a.ServerID != "" && a.ServerID != rt.identity.ServerID {
		out := failureOutcome(agentproto.ErrorClassValidation, "server_mismatch", "assignment server does not match local identity")
		return "", &out
	}
	if err := ops.ValidateTarget(a.TargetType, a.TargetID); err != nil {
		out := failureOutcome(agentproto.ErrorClassValidation, "invalid_target", "assignment target is invalid")
		return "", &out
	}
	if !ops.KnownTaskType(a.Type) {
		out := failureOutcome(agentproto.ErrorClassValidation, "unsupported_operation", "operation type is not allowed")
		return "", &out
	}
	canonical, err := ops.ValidateTaskParameters(a.Type, string(a.Parameters))
	if err != nil {
		out := failureOutcome(agentproto.ErrorClassValidation, "invalid_parameters", "task parameters are invalid")
		return "", &out
	}
	if _, err := ops.ValidatePreconditions(string(a.Preconditions)); err != nil {
		out := failureOutcome(agentproto.ErrorClassValidation, "invalid_preconditions", "task preconditions are invalid")
		return "", &out
	}
	pre, err := ops.ParsePreconditionsFull(string(a.Preconditions))
	if err != nil {
		out := failureOutcome(agentproto.ErrorClassValidation, "invalid_preconditions", "task preconditions are invalid")
		return "", &out
	}
	if !strings.HasPrefix(a.Type, "core.") && pre.ExpectedGeneration != nil && *pre.ExpectedGeneration != 0 {
		out := failureOutcome(agentproto.ErrorClassPrecondition, "stale_generation", "expected generation does not match local state")
		return "", &out
	}
	if a.Deadline != nil && !a.Deadline.After(rt.now()) {
		out := failureOutcome(agentproto.ErrorClassPrecondition, "deadline_exceeded", "operation deadline exceeded")
		return "", &out
	}
	return canonical, nil
}

func (rt *Runtime) ensureJournalValidated(a agentproto.Assignment, decision RecoveryDecision) error {
	if decision.Entry.TaskID == a.TaskID && decision.Entry.Attempt == a.Attempt && decision.Entry.Status == JournalValidated {
		return nil
	}
	return rt.journal.PutValidated(JournalEntry{
		TaskID: a.TaskID, Attempt: a.Attempt, AssignmentID: a.AssignmentID, LeaseID: a.LeaseID, Type: a.Type,
	})
}

func (rt *Runtime) completeFailure(ctx context.Context, a agentproto.Assignment, outcome executionOutcome) error {
	if err := rt.journal.PutValidated(JournalEntry{TaskID: a.TaskID, Attempt: a.Attempt, AssignmentID: a.AssignmentID, LeaseID: a.LeaseID, Type: a.Type}); err != nil {
		// If an exact validated entry already exists, continue from it.
		entry, ok := rt.journal.Lookup(a.TaskID, a.Attempt)
		if !ok || entry.Status != JournalValidated {
			return err
		}
	}
	if err := rt.journal.MarkCompleted(a.TaskID, a.Attempt, nil, outcome.ErrorClass, outcome.ErrorCode, outcome.ErrorMessage); err != nil {
		return err
	}
	rt.recordAudit(LocalAuditEvent{Event: "assignment.rejected", TaskID: a.TaskID, Attempt: a.Attempt, Outcome: "failure", Code: outcome.ErrorCode})
	rt.logger.Error("agent_assignment_rejected", "task_id", a.TaskID, "attempt", a.Attempt, "code", outcome.ErrorCode)
	return rt.reportOutcome(ctx, a, outcome)
}

func (rt *Runtime) handleAssignment(ctx context.Context, a agentproto.Assignment) error {
	decision := rt.journal.InspectRecovery(a.TaskID, a.Attempt)
	switch decision.Action {
	case RecoveryReplay:
		outcome := outcomeFromEntry(decision.Source)
		if decision.Source.Attempt != a.Attempt {
			if err := rt.journal.PutValidated(JournalEntry{TaskID: a.TaskID, Attempt: a.Attempt, AssignmentID: a.AssignmentID, LeaseID: a.LeaseID, Type: a.Type}); err != nil {
				return err
			}
			if err := rt.journal.MarkCompleted(a.TaskID, a.Attempt, outcome.Result, outcome.ErrorClass, outcome.ErrorCode, outcome.ErrorMessage); err != nil {
				return err
			}
		}
		rt.recordAudit(LocalAuditEvent{Event: "assignment.replayed", TaskID: a.TaskID, Attempt: a.Attempt, Outcome: rt.outcomeAuditValue(outcome), Code: outcome.ErrorCode})
		rt.logger.Info("agent_assignment_replayed", "task_id", a.TaskID, "attempt", a.Attempt)
		return rt.reportOutcome(ctx, a, outcome)
	case RecoveryFailClosed:
		outcome := failureOutcome(agentproto.ErrorClassPermanent, "journal_incomplete_execution", "execution interrupted; manual intervention required")
		if decision.Entry.TaskID == a.TaskID && decision.Entry.Attempt == a.Attempt {
			if err := rt.journal.MarkCompleted(a.TaskID, a.Attempt, nil, outcome.ErrorClass, outcome.ErrorCode, outcome.ErrorMessage); err != nil {
				return err
			}
		} else {
			if err := rt.journal.PutValidated(JournalEntry{TaskID: a.TaskID, Attempt: a.Attempt, AssignmentID: a.AssignmentID, LeaseID: a.LeaseID, Type: a.Type}); err != nil {
				return err
			}
			if err := rt.journal.MarkCompleted(a.TaskID, a.Attempt, nil, outcome.ErrorClass, outcome.ErrorCode, outcome.ErrorMessage); err != nil {
				return err
			}
		}
		rt.recordAudit(LocalAuditEvent{Event: "journal.recovery_failed", TaskID: a.TaskID, Attempt: a.Attempt, Outcome: "failure", Code: outcome.ErrorCode})
		rt.logger.Error("agent_journal_fail_closed", "task_id", a.TaskID, "attempt", a.Attempt, "code", outcome.ErrorCode)
		return rt.reportOutcome(ctx, a, outcome)
	case RecoveryExecute:
		canonical, failure := rt.validateAssignmentTask(a)
		if failure != nil {
			return rt.completeFailure(ctx, a, *failure)
		}
		if err := rt.ensureJournalValidated(a, decision); err != nil {
			return err
		}
		if _, err := rt.client.Ack(ctx, rt.identity.AgentID, a.TaskID, agentproto.AckRequest{Attempt: a.Attempt, LeaseID: a.LeaseID}); err != nil {
			return err
		}
		rt.recordAudit(LocalAuditEvent{Event: "assignment.acked", TaskID: a.TaskID, Attempt: a.Attempt, Outcome: "success"})
		if err := rt.journal.MarkExecuting(a.TaskID, a.Attempt); err != nil {
			return err
		}
		outcome := rt.executeAssignmentTask(ctx, a, canonical)
		if err := rt.journal.MarkCompleted(a.TaskID, a.Attempt, outcome.Result, outcome.ErrorClass, outcome.ErrorCode, outcome.ErrorMessage); err != nil {
			return err
		}
		if outcome.success() {
			rt.recordAudit(LocalAuditEvent{Event: "assignment.completed", TaskID: a.TaskID, Attempt: a.Attempt, Outcome: "success"})
			rt.logger.Info("agent_task_completed", "task_id", a.TaskID, "attempt", a.Attempt, "type", a.Type)
		} else {
			rt.recordAudit(LocalAuditEvent{Event: "assignment.failed", TaskID: a.TaskID, Attempt: a.Attempt, Outcome: "failure", Code: outcome.ErrorCode})
			rt.logger.Error("agent_task_failed", "task_id", a.TaskID, "attempt", a.Attempt, "type", a.Type, "error_class", outcome.ErrorClass, "code", outcome.ErrorCode)
		}
		if err := rt.reportOutcome(ctx, a, outcome); err != nil {
			return err
		}
		if outcome.success() && a.Type == ops.TaskNodeUpdateApply {
			// Result is durably reported before requesting service activation,
			// so the restarted Agent can recover its journal without duplicate
			// execution. The CP wave health gate verifies the new version.
			rt.activateUpdateAfterReport(a)
		}
		return nil
	default:
		return fmt.Errorf("agent: unknown recovery action")
	}
}

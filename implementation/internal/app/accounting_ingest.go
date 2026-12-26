package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/authd"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// IngestUsageBatch validates and applies one authenticated Agent usage upload.
// Each event is deduped/conflicted transactionally with rollups, checkpoint,
// gaps and quota state; gaps/online evidence are then applied idempotently.
func (s *Service) IngestUsageBatch(ctx context.Context, scope domain.TenantScope, identity domain.LocalAgent, req agentproto.UsageUploadRequest) (agentproto.UsageUploadResponse, error) {
	var resp agentproto.UsageUploadResponse
	if err := scope.Validate(); err != nil {
		return resp, err
	}
	if identity.TenantID != scope.TenantID {
		return resp, domain.NewError(domain.ProblemForbidden, "agent tenant mismatch")
	}
	agent, err := s.store.LocalAgents().GetAgent(ctx, scope, identity.AgentID)
	if err != nil {
		return resp, domain.NewError(domain.ProblemForbidden, "agent identity is not active")
	}
	if agent.ServerID != identity.ServerID {
		return resp, domain.NewError(domain.ProblemForbidden, "agent server mismatch")
	}
	if len(req.Events) > agentproto.MaxUsageEvents || len(req.Gaps) > agentproto.MaxUsageGaps || len(req.Online) > agentproto.MaxUsageOnline {
		return resp, domain.ValidationError("batch", "usage batch exceeds bounds")
	}
	now := s.now()
	// Pre-validate all events and ownership before mutating any state so a
	// forged batch cannot partially apply.
	instances := map[domain.ID]domain.HysteriaInstance{}
	for _, ev := range req.Events {
		if err := validateUsageEventStructural(ev); err != nil {
			return resp, err
		}
		instID, _ := domain.ParseID(ev.InstanceID)
		inst, ok := instances[instID]
		if !ok {
			inst, err = s.store.Instances().Get(ctx, scope, instID)
			if err != nil {
				if domain.IsCode(err, domain.ProblemNotFound) {
					return resp, domain.NewError(domain.ProblemForbidden, "event instance is not owned by tenant")
				}
				return resp, err
			}
			if inst.TenantID != scope.TenantID || inst.ServerID != agent.ServerID {
				return resp, domain.NewError(domain.ProblemForbidden, "event instance is not owned by agent")
			}
			instances[instID] = inst
		}
	}
	for _, g := range req.Gaps {
		if err := validateUsageGapStructural(g); err != nil {
			return resp, err
		}
		if g.InstanceID != "" {
			instID, _ := domain.ParseID(g.InstanceID)
			if _, ok := instances[instID]; !ok {
				inst, err := s.store.Instances().Get(ctx, scope, instID)
				if err != nil || inst.TenantID != scope.TenantID || inst.ServerID != agent.ServerID {
					return resp, domain.NewError(domain.ProblemForbidden, "gap instance is not owned by agent")
				}
				instances[instID] = inst
			}
		}
	}
	for _, obs := range req.Online {
		if err := validateOnlineObservationStructural(obs); err != nil {
			return resp, err
		}
		instID, _ := domain.ParseID(obs.InstanceID)
		if _, ok := instances[instID]; !ok {
			inst, err := s.store.Instances().Get(ctx, scope, instID)
			if err != nil || inst.TenantID != scope.TenantID || inst.ServerID != agent.ServerID {
				return resp, domain.NewError(domain.ProblemForbidden, "online observation instance is not owned by agent")
			}
			instances[instID] = inst
		}
	}

	changed := false
	resp.Results = make([]agentproto.UsageEventResult, 0, len(req.Events))
	for _, ev := range req.Events {
		ev := ev
		evChanged := false
		var result agentproto.UsageEventResult
		err := s.store.WithTx(ctx, func(tx store.Store) error {
			var err error
			result, evChanged, err = s.processUsageEventTx(ctx, tx, scope, agent, ev, now)
			return err
		})
		if err != nil {
			return resp, err
		}
		if evChanged {
			changed = true
		}
		resp.Results = append(resp.Results, result)
	}

	resp.AcceptedGapIDs = make([]string, 0, len(req.Gaps))
	for _, g := range req.Gaps {
		var accepted bool
		gChanged := false
		err := s.store.WithTx(ctx, func(tx store.Store) error {
			instID, _ := domain.ParseID(g.InstanceID)
			gapID, idErr := s.nextID()
			if idErr != nil {
				return idErr
			}
			var userPtr *domain.ID
			if g.UserID != "" {
				uid, _ := domain.ParseID(g.UserID)
				if _, uErr := tx.Users().Get(ctx, scope, uid); uErr == nil {
					userPtr = &uid
				}
			}
			var instPtr *domain.ID
			if g.InstanceID != "" {
				instPtr = &instID
			}
			obsAt := g.ObservedAt.UTC()
			if obsAt.IsZero() {
				obsAt = now
			}
			startAt, endAt := g.StartAt, g.EndAt
			gap := domain.AccountingGap{
				ID: gapID, TenantID: scope.TenantID, AgentID: agent.AgentID, UserID: userPtr, InstanceID: instPtr,
				Kind: g.Kind, Detail: g.Detail, StartAt: startAt, EndAt: endAt, Status: domain.GapOpen,
				GapKey: "agent:" + string(agent.AgentID) + ":gap:" + g.GapID, CreatedAt: now,
			}
			inserted, err := tx.Accounting().RecordGap(ctx, scope, gap)
			if err != nil {
				return err
			}
			if inserted {
				gChanged = true
				if err := s.auditGapTx(ctx, tx, scope, gap, "agent_gap"); err != nil {
					return err
				}
			}
			accepted = true
			_ = obsAt
			return nil
		})
		if err != nil {
			return resp, err
		}
		if gChanged {
			changed = true
		}
		if accepted {
			resp.AcceptedGapIDs = append(resp.AcceptedGapIDs, g.GapID)
		}
	}

	for _, obs := range req.Online {
		if err := s.applyOnlineObservation(ctx, scope, obs, now); err != nil {
			return resp, err
		}
	}
	cp, err := s.store.Accounting().GetCheckpoint(ctx, scope, agent.AgentID)
	if err != nil {
		return resp, err
	}
	resp.AcceptedThroughSequence = cp.HighestSequence
	resp.ServerTime = now
	if changed {
		s.triggerAuthdSync()
	}
	return resp, nil
}

func validateUsageEventStructural(ev agentproto.UsageEvent) error {
	if strings.TrimSpace(ev.EventID) == "" || len(ev.EventID) > 128 || strings.ContainsAny(ev.EventID, "\x00\r\n") {
		return domain.ValidationError("event_id", "invalid event id")
	}
	if ev.AgentSequence < 1 {
		return domain.ValidationError("agent_sequence", "must be >= 1")
	}
	if _, err := domain.ParseID(ev.InstanceID); err != nil {
		return domain.ValidationError("instance_id", "invalid instance id")
	}
	if _, err := domain.ParseID(ev.UserID); err != nil {
		return domain.ValidationError("user_id", "invalid user id")
	}
	if ev.TxBytes < 0 || ev.RxBytes < 0 {
		return domain.ValidationError("bytes", "must be non-negative")
	}
	if _, ok := domain.SafeAddBytes(ev.TxBytes, ev.RxBytes); !ok {
		return domain.ValidationError("bytes", "event byte total overflow")
	}
	if ev.WindowStart.IsZero() || ev.WindowEnd.IsZero() || ev.WindowEnd.Before(ev.WindowStart) {
		return domain.ValidationError("window", "invalid usage window")
	}
	if ev.Source == "" {
		ev.Source = "core.traffic"
	}
	if ev.Source != "core.traffic" {
		return domain.ValidationError("source", "unsupported usage source")
	}
	if len(ev.RestartID) > 128 {
		return domain.ValidationError("restart_id", "too long")
	}
	if err := domain.ValidateSHA256Hex("payload_hash", ev.PayloadHash); err != nil {
		return err
	}
	expected := domain.UsagePayloadHash(domain.TrafficUsageEvent{
		EventID: ev.EventID, AgentSequence: ev.AgentSequence, InstanceID: domain.ID(ev.InstanceID),
		UserID: domain.ID(ev.UserID), TxBytes: ev.TxBytes, RxBytes: ev.RxBytes, CounterReset: ev.CounterReset,
		Source: ev.Source, RestartID: ev.RestartID, WindowStart: ev.WindowStart, WindowEnd: ev.WindowEnd,
	})
	if expected != ev.PayloadHash {
		return domain.ValidationError("payload_hash", "payload hash mismatch")
	}
	return nil
}

func validateUsageGapStructural(g agentproto.UsageGap) error {
	if strings.TrimSpace(g.GapID) == "" || len(g.GapID) > 128 || strings.ContainsAny(g.GapID, "\x00\r\n") {
		return domain.ValidationError("gap_id", "invalid gap id")
	}
	if strings.TrimSpace(g.Kind) == "" || len(g.Kind) > 64 {
		return domain.ValidationError("kind", "invalid gap kind")
	}
	if len(g.Detail) > 1024 {
		return domain.ValidationError("detail", "too long")
	}
	if g.InstanceID != "" {
		if _, err := domain.ParseID(g.InstanceID); err != nil {
			return domain.ValidationError("instance_id", "invalid instance id")
		}
	}
	if g.UserID != "" {
		if _, err := domain.ParseID(g.UserID); err != nil {
			return domain.ValidationError("user_id", "invalid user id")
		}
	}
	if g.StartAt != nil && g.EndAt != nil && g.EndAt.Before(*g.StartAt) {
		return domain.ValidationError("gap_window", "end must not be before start")
	}
	return nil
}

func validateOnlineObservationStructural(obs agentproto.OnlineObservation) error {
	if _, err := domain.ParseID(obs.InstanceID); err != nil {
		return domain.ValidationError("instance_id", "invalid instance id")
	}
	if len(obs.Counts) > agentproto.MaxOnlineUsers {
		return domain.ValidationError("counts", "too many online users")
	}
	for rawID, count := range obs.Counts {
		if _, err := domain.ParseID(rawID); err != nil {
			return domain.ValidationError("counts", "invalid online user id")
		}
		if count < 0 || count > 1000000 {
			return domain.ValidationError("counts", "invalid online count")
		}
	}
	if obs.ObservedAt.IsZero() {
		return domain.ValidationError("observed_at", "must be set")
	}
	return nil
}

func (s *Service) auditGapTx(ctx context.Context, tx store.Store, scope domain.TenantScope, gap domain.AccountingGap, source string) error {
	actorID := string(gap.AgentID)
	_, err := s.auditTx(ctx, tx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: domain.ActorAgent, ActorID: &actorID,
		Action: "accounting.gap.recorded", ResourceType: "accounting_gap", ResourceID: stringPtr(string(gap.ID)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
			"kind": gap.Kind, "source": source, "instance_id": idValue(gap.InstanceID), "user_id": idValue(gap.UserID),
			"gap_key": gap.GapKey, "unknown_bytes_preserved": true,
		}),
	})
	return err
}

func (s *Service) processUsageEventTx(ctx context.Context, tx store.Store, scope domain.TenantScope, agent domain.LocalAgent, ev agentproto.UsageEvent, now time.Time) (agentproto.UsageEventResult, bool, error) {
	result := agentproto.UsageEventResult{EventID: ev.EventID}
	changed := false
	userID, _ := domain.ParseID(ev.UserID)
	instanceID, _ := domain.ParseID(ev.InstanceID)
	cp, err := tx.Accounting().GetCheckpoint(ctx, scope, agent.AgentID)
	if err != nil {
		return result, false, err
	}
	// Detect a missing sequence before applying; late out-of-order events do
	// not erase gap evidence.
	if ev.AgentSequence > cp.HighestSequence+1 {
		gapID, idErr := s.nextID()
		if idErr != nil {
			return result, false, idErr
		}
		startAt := cp.LastReceivedAt
		if startAt.IsZero() {
			startAt = now
		}
		gap := domain.AccountingGap{
			ID: gapID, TenantID: scope.TenantID, AgentID: agent.AgentID, InstanceID: &instanceID,
			Kind: "sequence_gap", Detail: fmt.Sprintf("expected sequence %d, received %d", cp.HighestSequence+1, ev.AgentSequence),
			StartAt: &startAt, EndAt: &now, Status: domain.GapOpen,
			GapKey: fmt.Sprintf("seq:%s:%d-%d", agent.AgentID, cp.HighestSequence+1, ev.AgentSequence-1), CreatedAt: now,
		}
		inserted, err := tx.Accounting().RecordGap(ctx, scope, gap)
		if err != nil {
			return result, false, err
		}
		if inserted {
			changed = true
			if err := s.auditGapTx(ctx, tx, scope, gap, "sequence"); err != nil {
				return result, false, err
			}
		}
	}
	user, userErr := tx.Users().Get(ctx, scope, userID)
	if userErr != nil {
		if !domain.IsCode(userErr, domain.ProblemNotFound) {
			return result, false, userErr
		}
		// Unknown auth ID: never invent a user or charge bytes. Persist an
		// instance-attributed gap and consume the sequence safely.
		gapID, idErr := s.nextID()
		if idErr != nil {
			return result, false, idErr
		}
		gap := domain.AccountingGap{
			ID: gapID, TenantID: scope.TenantID, AgentID: agent.AgentID, InstanceID: &instanceID,
			Kind: "unknown_user", Detail: "core auth id " + ev.UserID + " is not a tenant user",
			Status: domain.GapOpen, GapKey: "agent:" + string(agent.AgentID) + ":event:" + ev.EventID + ":unknown_user", CreatedAt: now,
		}
		inserted, err := tx.Accounting().RecordGap(ctx, scope, gap)
		if err != nil {
			return result, false, err
		}
		if inserted {
			changed = true
			if err := s.auditGapTx(ctx, tx, scope, gap, "unknown_user"); err != nil {
				return result, false, err
			}
		}
		if ev.AgentSequence > cp.HighestSequence {
			cp.HighestSequence = ev.AgentSequence
			cp.LastReceivedAt = now
		}
		cp.UpdatedAt = now
		if err := tx.Accounting().UpsertCheckpoint(ctx, scope, cp); err != nil {
			return result, false, err
		}
		result.Outcome = "rejected"
		result.Detail = "unknown_user"
		return result, changed, nil
	}
	if err := tx.Accounting().LockUser(ctx, scope, user.ID); err != nil {
		return result, false, err
	}
	event := domain.TrafficUsageEvent{
		TenantID: scope.TenantID, UserID: user.ID, InstanceID: instanceID, ServerID: agent.ServerID,
		AgentID: agent.AgentID, AgentSequence: ev.AgentSequence, EventID: ev.EventID,
		TxBytes: ev.TxBytes, RxBytes: ev.RxBytes, CounterReset: ev.CounterReset, PayloadHash: ev.PayloadHash,
		WindowStart: ev.WindowStart.UTC(), WindowEnd: ev.WindowEnd.UTC(), ReceivedAt: now,
		Source: "core.traffic", RestartID: ev.RestartID,
	}
	inserted, err := tx.Accounting().InsertUsageEvent(ctx, scope, event)
	if err != nil {
		return result, false, err
	}
	switch inserted.Outcome {
	case store.UsageApplied:
		result.Outcome = "applied"
		cp.HighestSequence = maxInt64(cp.HighestSequence, ev.AgentSequence)
		cp.LastReceivedAt = now
		cp.UpdatedAt = now
		if err := tx.Accounting().UpsertCheckpoint(ctx, scope, cp); err != nil {
			return result, false, err
		}
		becameDisabled, quotaChanged, err := s.applyQuotaAfterUsageTx(ctx, tx, scope, user, now)
		if err != nil {
			return result, false, err
		}
		if becameDisabled || quotaChanged {
			changed = true
		}
	case store.UsageDuplicate:
		result.Outcome = "duplicate"
		result.Detail = inserted.Detail
		if ev.AgentSequence > cp.HighestSequence {
			cp.HighestSequence = ev.AgentSequence
			cp.LastReceivedAt = now
		}
		cp.UpdatedAt = now
		if err := tx.Accounting().UpsertCheckpoint(ctx, scope, cp); err != nil {
			return result, false, err
		}
	case store.UsageConflict:
		result.Outcome = "conflict"
		result.Detail = inserted.Detail
		gapID, idErr := s.nextID()
		if idErr != nil {
			return result, false, idErr
		}
		gap := domain.AccountingGap{
			ID: gapID, TenantID: scope.TenantID, AgentID: agent.AgentID, InstanceID: &instanceID, UserID: &user.ID,
			Kind: "usage_conflict", Detail: inserted.Detail, Status: domain.GapOpen,
			GapKey: "conflict:" + string(agent.AgentID) + ":" + ev.EventID + ":" + fmt.Sprintf("%d", ev.AgentSequence), CreatedAt: now,
		}
		gapInserted, err := tx.Accounting().RecordGap(ctx, scope, gap)
		if err != nil {
			return result, false, err
		}
		actorID := string(agent.AgentID)
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: domain.ActorAgent, ActorID: &actorID,
			Action: "accounting.usage.conflict", ResourceType: "client_user", ResourceID: stringPtr(string(user.ID)),
			Outcome: domain.AuditFailure, Metadata: profileAuditMetadata(map[string]any{
				"event_id": ev.EventID, "agent_sequence": ev.AgentSequence, "detail": inserted.Detail,
			}),
		})
		if err != nil {
			return result, false, err
		}
		if gapInserted {
			changed = true
		}
	}
	return result, changed, nil
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// applyQuotaAfterUsageTx enforces disable action by moving an active user to
// quota_exceeded (manual re-enable only) and enqueueing internal kick tasks.
// block_auth never changes status/kicks; notify_only only audits.
func (s *Service) applyQuotaAfterUsageTx(ctx context.Context, tx store.Store, scope domain.TenantScope, user domain.ClientUser, now time.Time) (bool, bool, error) {
	eval, err := s.evaluateUserQuotasTx(ctx, tx, scope, user, 0, now)
	if err != nil {
		return false, false, err
	}
	changed := false
	becameDisabled := false
	disableExhausted := false
	var disableQuota domain.QuotaUsageState
	notifyExhausted := false
	var notifyQuota domain.QuotaUsageState
	for _, state := range eval.Decision.Exhausted {
		switch state.Quota.Action {
		case domain.QuotaActionDisable:
			if !disableExhausted || state.Quota.Action.Rank() > disableQuota.Quota.Action.Rank() {
				disableQuota = state
			}
			disableExhausted = true
		case domain.QuotaActionNotifyOnly:
			notifyExhausted = true
			notifyQuota = state
		}
	}
	if disableExhausted && user.Status == domain.UserActive {
		user.Status = domain.UserQuotaExceeded
		user.UpdatedAt = now
		if err := tx.Users().Update(ctx, scope, user); err != nil {
			return false, false, err
		}
		becameDisabled = true
		changed = true
		if _, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("accounting"),
			Action: "quota.exhausted", ResourceType: "client_user", ResourceID: stringPtr(string(user.ID)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
				"quota_id": string(disableQuota.Quota.ID), "period": string(disableQuota.Quota.Period),
				"action": string(domain.QuotaActionDisable), "used_bytes": disableQuota.UsedBytes,
				"reserved_bytes": disableQuota.ReservedBytes, "limit_bytes": disableQuota.Quota.LimitBytes,
				"manual_reenable_required": true, "kick": true,
			}),
		}); err != nil {
			return false, false, err
		}
		if _, err := s.enqueueKickTasksTx(ctx, tx, scope, nil, user.ID, "quota"); err != nil {
			return false, false, err
		}
	}
	if notifyExhausted {
		if _, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("accounting"),
			Action: "quota.notify_only", ResourceType: "client_user", ResourceID: stringPtr(string(user.ID)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
				"quota_id": string(notifyQuota.Quota.ID), "period": string(notifyQuota.Quota.Period),
				"action": string(domain.QuotaActionNotifyOnly), "used_bytes": notifyQuota.UsedBytes,
				"reserved_bytes": notifyQuota.ReservedBytes, "limit_bytes": notifyQuota.Quota.LimitBytes,
			}),
		}); err != nil {
			return false, false, err
		}
	}
	return becameDisabled, changed, nil
}

func (s *Service) applyOnlineObservation(ctx context.Context, scope domain.TenantScope, obs agentproto.OnlineObservation, now time.Time) error {
	instID, _ := domain.ParseID(obs.InstanceID)
	observedAt := obs.ObservedAt.UTC()
	if observedAt.After(now.Add(5 * time.Minute)) {
		return domain.ValidationError("observed_at", "too far in the future")
	}
	counts := map[domain.ID]int64{}
	for rawID, count := range obs.Counts {
		uid, _ := domain.ParseID(rawID)
		if _, err := s.store.Users().Get(ctx, scope, uid); err != nil {
			if domain.IsCode(err, domain.ProblemNotFound) {
				continue
			}
			return err
		}
		counts[uid] = count
	}
	return s.store.WithTx(ctx, func(tx store.Store) error {
		existing, err := tx.Accounting().ListOnlineSessions(ctx, scope, &instID)
		if err != nil {
			return err
		}
		latestObserved := time.Time{}
		for _, old := range existing {
			if old.ObservedAt.After(latestObserved) {
				latestObserved = old.ObservedAt
			}
		}
		if observedAt.Before(latestObserved) {
			// Out-of-order/offline replay of an older /online snapshot must not
			// overwrite newer authoritative state or release newer slots.
			return nil
		}
		seen := map[domain.ID]bool{}
		for uid, count := range counts {
			seen[uid] = true
			if err := tx.Accounting().UpsertOnlineSession(ctx, scope, domain.OnlineSession{
				TenantID: scope.TenantID, InstanceID: instID, UserID: uid, OnlineCount: count,
				ObservedAt: observedAt, UpdatedAt: now,
			}); err != nil {
				return err
			}
		}
		for _, old := range existing {
			if seen[old.UserID] || old.OnlineCount == 0 {
				continue
			}
			if err := tx.Accounting().UpsertOnlineSession(ctx, scope, domain.OnlineSession{
				TenantID: scope.TenantID, InstanceID: instID, UserID: old.UserID, OnlineCount: 0,
				ObservedAt: observedAt, UpdatedAt: now,
			}); err != nil {
				return err
			}
		}
		return s.reconcileInstanceConnectionReservationsTx(ctx, tx, scope, instID, counts, observedAt, now)
	})
}

// AccountingSweepResult summarizes one sweep pass.
type AccountingSweepResult struct {
	TenantsChecked       int `json:"tenants_checked"`
	UsersExpired         int `json:"users_expired"`
	QuotasDisabled       int `json:"quotas_disabled"`
	NotifyOnlyEvents     int `json:"notify_only_events"`
	ReservationsHeld     int `json:"reservations_held"`
	ReservationsRenewed  int `json:"reservations_renewed"`
	ReservationsReleased int `json:"reservations_released"`
}

func (s *Service) onlineEvidenceTx(ctx context.Context, tx store.Store, scope domain.TenantScope, userID domain.ID, instanceID *domain.ID, now time.Time) (int64, bool, *time.Time, error) {
	observedAt, err := tx.Accounting().LatestOnlineObservedAt(ctx, scope, userID, instanceID)
	if err != nil {
		return 0, false, nil, err
	}
	count, err := tx.Accounting().SumOnlineCount(ctx, scope, userID, instanceID)
	if err != nil {
		return 0, false, nil, err
	}
	fresh := observedAt != nil && now.Sub(*observedAt) >= -time.Second && now.Sub(*observedAt) <= s.cfg.AccountingOnlineFresh
	return count, fresh, observedAt, nil
}

func evidenceHash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:])
}

// SweepAccounting runs expiry and quota sweeps plus evidence-based reservation
// renewal/expiry/reconciliation for every tenant. It never auto-re-enables a
// quota-disabled user and never releases held quota without fresh evidence.
func (s *Service) SweepAccounting(ctx context.Context) (AccountingSweepResult, error) {
	var result AccountingSweepResult
	tenants, err := s.store.Tenants().List(ctx)
	if err != nil {
		return result, err
	}
	for _, tenant := range tenants {
		if tenant.Status != domain.TenantActive {
			continue
		}
		scope, err := domain.NewTenantScope(tenant.ID)
		if err != nil {
			return result, err
		}
		result.TenantsChecked++
		changed, err := s.sweepTenant(ctx, scope, &result)
		if err != nil {
			return result, err
		}
		if changed {
			s.triggerAuthdSync()
		}
	}
	return result, nil
}

func (s *Service) sweepTenant(ctx context.Context, scope domain.TenantScope, result *AccountingSweepResult) (bool, error) {
	now := s.now()
	changed := false
	// 1. Expire users and kick active streams for newly expired users.
	users, err := s.store.Users().List(ctx, scope, 1000)
	if err != nil {
		return false, err
	}
	for _, listed := range users {
		if listed.Status != domain.UserActive || listed.ExpiresAt == nil || now.Before(*listed.ExpiresAt) {
			continue
		}
		uChanged := false
		err := s.store.WithTx(ctx, func(tx store.Store) error {
			user, err := tx.Users().Get(ctx, scope, listed.ID)
			if err != nil {
				return err
			}
			if user.Status != domain.UserActive || user.ExpiresAt == nil || now.Before(*user.ExpiresAt) {
				return nil
			}
			if err := tx.Accounting().LockUser(ctx, scope, user.ID); err != nil {
				return err
			}
			user.Status = domain.UserExpired
			user.UpdatedAt = now
			if err := tx.Users().Update(ctx, scope, user); err != nil {
				return err
			}
			if _, err := s.auditTx(ctx, tx, domain.AuditAppend{
				TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("accounting"),
				Action: "user.expired", ResourceType: "client_user", ResourceID: stringPtr(string(user.ID)),
				Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"username": user.Username, "kick": true}),
			}); err != nil {
				return err
			}
			if _, err := s.enqueueKickTasksTx(ctx, tx, scope, nil, user.ID, "expired"); err != nil {
				return err
			}
			uChanged = true
			return nil
		})
		if err != nil {
			return false, err
		}
		if uChanged {
			result.UsersExpired++
			changed = true
		}
	}

	// 2. Expire/renew/reconcile reservations.
	expired, err := s.store.Accounting().ListExpiredReservations(ctx, scope, now, 500)
	if err != nil {
		return false, err
	}
	for _, listed := range expired {
		resChanged := false
		err := s.store.WithTx(ctx, func(tx store.Store) error {
			if err := tx.Accounting().LockUser(ctx, scope, listed.UserID); err != nil {
				return err
			}
			res, err := tx.Accounting().GetReservation(ctx, scope, listed.ID)
			if err != nil {
				return err
			}
			if res.Status != domain.ReservationActive || res.ExpiresAt.After(now) {
				return nil
			}
			count, fresh, observedAt, err := s.onlineEvidenceTx(ctx, tx, scope, res.UserID, res.InstanceID, now)
			if err != nil {
				return err
			}
			switch {
			case fresh && count > 0:
				res.ExpiresAt = now.Add(s.cfg.QuotaReservationTTL)
				res.RenewedAt = &now
				res.LastActivityAt = &now
				res.HoldReason = ""
				if err := tx.Accounting().UpdateReservation(ctx, scope, res); err != nil {
					return err
				}
				result.ReservationsRenewed++
				resChanged = true
				if _, err := s.auditTx(ctx, tx, domain.AuditAppend{
					TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("accounting"),
					Action: "quota.reservation.renewed", ResourceType: "quota_reservation", ResourceID: stringPtr(string(res.ID)),
					Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
						"user_id": string(res.UserID), "online_count": count, "expires_at": res.ExpiresAt.UTC().Format(time.RFC3339Nano),
					}),
				}); err != nil {
					return err
				}
			case fresh && count == 0:
				res.Status = domain.ReservationReleased
				res.ReleasedBytes = res.AmountBytes
				res.HeldBytes = 0
				res.ResolvedAt = &now
				res.Resolution = "online_zero_evidence"
				res.EvidenceSHA256 = evidenceHash("reservation-release", string(res.ID), "online_count=0", observedAt.UTC().Format(time.RFC3339Nano))
				if err := tx.Accounting().UpdateReservation(ctx, scope, res); err != nil {
					return err
				}
				result.ReservationsReleased++
				resChanged = true
				if _, err := s.auditTx(ctx, tx, domain.AuditAppend{
					TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("accounting"),
					Action: "quota.reservation.reconciled", ResourceType: "quota_reservation", ResourceID: stringPtr(string(res.ID)),
					Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
						"user_id": string(res.UserID), "resolution": res.Resolution, "evidence_sha256": res.EvidenceSHA256,
						"released_bytes": res.ReleasedBytes,
					}),
				}); err != nil {
					return err
				}
			default:
				res.Status = domain.ReservationHeld
				res.HeldBytes = res.AmountBytes
				res.HoldReason = "expired_uncertain"
				if err := tx.Accounting().UpdateReservation(ctx, scope, res); err != nil {
					return err
				}
				result.ReservationsHeld++
				resChanged = true
				if _, err := s.auditTx(ctx, tx, domain.AuditAppend{
					TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("accounting"),
					Action: "quota.reservation.held", ResourceType: "quota_reservation", ResourceID: stringPtr(string(res.ID)),
					Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
						"user_id": string(res.UserID), "reason": "expired_uncertain", "held_bytes": res.HeldBytes,
					}),
				}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return false, err
		}
		if resChanged {
			changed = true
		}
	}
	active, err := s.store.Accounting().ListReservations(ctx, scope, nil, []domain.QuotaReservationStatus{domain.ReservationActive}, 500)
	if err != nil {
		return false, err
	}
	for _, listed := range active {
		due := listed.CreatedAt.Add(s.cfg.QuotaReservationRenew)
		if listed.RenewedAt != nil {
			due = listed.RenewedAt.Add(s.cfg.QuotaReservationRenew)
		}
		if now.Before(due) || !listed.ExpiresAt.After(now) {
			continue
		}
		renewed := false
		err := s.store.WithTx(ctx, func(tx store.Store) error {
			if err := tx.Accounting().LockUser(ctx, scope, listed.UserID); err != nil {
				return err
			}
			res, err := tx.Accounting().GetReservation(ctx, scope, listed.ID)
			if err != nil {
				return err
			}
			if res.Status != domain.ReservationActive || !res.ExpiresAt.After(now) {
				return nil
			}
			activityAt := res.CreatedAt
			if res.RenewedAt != nil && res.RenewedAt.After(activityAt) {
				activityAt = *res.RenewedAt
			}
			confirmed := false
			count, fresh, _, err := s.onlineEvidenceTx(ctx, tx, scope, res.UserID, res.InstanceID, now)
			if err != nil {
				return err
			}
			if fresh && count > 0 {
				confirmed = true
			}
			if !confirmed {
				latestEvent, err := tx.Accounting().LatestUsageEventAt(ctx, scope, res.UserID)
				if err != nil {
					return err
				}
				if latestEvent != nil && latestEvent.After(activityAt) {
					confirmed = true
				}
			}
			if !confirmed {
				return nil
			}
			res.ExpiresAt = now.Add(s.cfg.QuotaReservationTTL)
			res.RenewedAt = &now
			res.LastActivityAt = &now
			if err := tx.Accounting().UpdateReservation(ctx, scope, res); err != nil {
				return err
			}
			renewed = true
			return nil
		})
		if err != nil {
			return false, err
		}
		if renewed {
			result.ReservationsRenewed++
			changed = true
		}
	}
	held, err := s.store.Accounting().ListReservations(ctx, scope, nil, []domain.QuotaReservationStatus{domain.ReservationHeld}, 500)
	if err != nil {
		return false, err
	}
	for _, listed := range held {
		reconciled := false
		err := s.store.WithTx(ctx, func(tx store.Store) error {
			if err := tx.Accounting().LockUser(ctx, scope, listed.UserID); err != nil {
				return err
			}
			res, err := tx.Accounting().GetReservation(ctx, scope, listed.ID)
			if err != nil {
				return err
			}
			if res.Status != domain.ReservationHeld {
				return nil
			}
			count, fresh, observedAt, err := s.onlineEvidenceTx(ctx, tx, scope, res.UserID, res.InstanceID, now)
			if err != nil {
				return err
			}
			if !fresh {
				return nil
			}
			if count > 0 {
				res.Status = domain.ReservationActive
				res.HeldBytes = 0
				res.HoldReason = ""
				res.ExpiresAt = now.Add(s.cfg.QuotaReservationTTL)
				res.RenewedAt = &now
				res.LastActivityAt = &now
				if err := tx.Accounting().UpdateReservation(ctx, scope, res); err != nil {
					return err
				}
				result.ReservationsRenewed++
				reconciled = true
				return nil
			}
			openGaps, err := tx.Accounting().OpenGapsAffecting(ctx, scope, res.UserID, idOrZero(res.InstanceID))
			if err != nil {
				return err
			}
			if len(openGaps) > 0 {
				return nil
			}
			res.Status = domain.ReservationReleased
			res.ReleasedBytes = res.AmountBytes
			res.HeldBytes = 0
			res.ResolvedAt = &now
			res.Resolution = "reconciled_online_zero"
			res.EvidenceSHA256 = evidenceHash("held-release", string(res.ID), "online_count=0", observedAt.UTC().Format(time.RFC3339Nano), "open_gaps=0")
			if err := tx.Accounting().UpdateReservation(ctx, scope, res); err != nil {
				return err
			}
			if _, err := s.auditTx(ctx, tx, domain.AuditAppend{
				TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("accounting"),
				Action: "quota.reservation.reconciled", ResourceType: "quota_reservation", ResourceID: stringPtr(string(res.ID)),
				Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
					"user_id": string(res.UserID), "resolution": res.Resolution, "evidence_sha256": res.EvidenceSHA256,
					"released_bytes": res.ReleasedBytes,
				}),
			}); err != nil {
				return err
			}
			result.ReservationsReleased++
			reconciled = true
			return nil
		})
		if err != nil {
			return false, err
		}
		if reconciled {
			changed = true
		}
	}

	// 3. Quota sweep for active users (disable transition only; no auto-enable).
	for _, listed := range users {
		if listed.Status != domain.UserActive {
			continue
		}
		uChanged := false
		err := s.store.WithTx(ctx, func(tx store.Store) error {
			user, err := tx.Users().Get(ctx, scope, listed.ID)
			if err != nil {
				return err
			}
			if user.Status != domain.UserActive {
				return nil
			}
			if err := tx.Accounting().LockUser(ctx, scope, user.ID); err != nil {
				return err
			}
			eval, err := s.evaluateUserQuotasTx(ctx, tx, scope, user, 0, now)
			if err != nil {
				return err
			}
			disableExhausted := false
			var disableState domain.QuotaUsageState
			notifyExhausted := false
			var notifyState domain.QuotaUsageState
			for _, state := range eval.Decision.Exhausted {
				switch state.Quota.Action {
				case domain.QuotaActionDisable:
					if !disableExhausted || state.Quota.Action.Rank() > disableState.Quota.Action.Rank() {
						disableState = state
					}
					disableExhausted = true
				case domain.QuotaActionNotifyOnly:
					notifyExhausted = true
					notifyState = state
				}
			}
			if disableExhausted {
				user.Status = domain.UserQuotaExceeded
				user.UpdatedAt = now
				if err := tx.Users().Update(ctx, scope, user); err != nil {
					return err
				}
				if _, err := s.auditTx(ctx, tx, domain.AuditAppend{
					TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("accounting"),
					Action: "quota.exhausted", ResourceType: "client_user", ResourceID: stringPtr(string(user.ID)),
					Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
						"quota_id": string(disableState.Quota.ID), "period": string(disableState.Quota.Period),
						"action": string(domain.QuotaActionDisable), "used_bytes": disableState.UsedBytes,
						"reserved_bytes": disableState.ReservedBytes, "limit_bytes": disableState.Quota.LimitBytes,
						"manual_reenable_required": true, "kick": true, "source": "sweep",
					}),
				}); err != nil {
					return err
				}
				if _, err := s.enqueueKickTasksTx(ctx, tx, scope, nil, user.ID, "quota"); err != nil {
					return err
				}
				result.QuotasDisabled++
				uChanged = true
			}
			if notifyExhausted {
				if _, err := s.auditTx(ctx, tx, domain.AuditAppend{
					TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("accounting"),
					Action: "quota.notify_only", ResourceType: "client_user", ResourceID: stringPtr(string(user.ID)),
					Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
						"quota_id": string(notifyState.Quota.ID), "period": string(notifyState.Quota.Period),
						"action": string(domain.QuotaActionNotifyOnly), "used_bytes": notifyState.UsedBytes,
						"reserved_bytes": notifyState.ReservedBytes, "limit_bytes": notifyState.Quota.LimitBytes, "source": "sweep",
					}),
				}); err != nil {
					return err
				}
				result.NotifyOnlyEvents++
			}
			return nil
		})
		if err != nil {
			return false, err
		}
		if uChanged {
			changed = true
		}
	}
	connChanged, err := s.sweepConnectionReservationsTenant(ctx, scope, now)
	if err != nil {
		return changed, err
	}
	if connChanged {
		changed = true
	}
	return changed, nil
}

func idOrZero(id *domain.ID) domain.ID {
	if id == nil {
		return ""
	}
	return *id
}

// ReconcileOfflineAccounting imports authd offline reservation/overrun/conflict
// records idempotently after reconnect. Local maximum remains authoritative
// until CP usage catches up; unknown bytes are never zeroed.
func (s *Service) ReconcileOfflineAccounting(ctx context.Context, report authd.OfflineAccountingReport) (authd.OfflineAccountingAck, error) {
	var ack authd.OfflineAccountingAck
	if len(report.Reservations) > 256 || len(report.Overruns) > 256 || len(report.Conflicts) > 256 {
		return ack, domain.ValidationError("report", "offline reconciliation report too large")
	}
	instID, err := domain.ParseID(strings.TrimSpace(report.InstanceID))
	if err != nil {
		return ack, domain.ValidationError("instance_id", "invalid instance id")
	}
	inst, err := s.findInstanceAny(ctx, instID)
	if err != nil {
		return ack, err
	}
	if report.TenantID != "" && report.TenantID != string(inst.TenantID) {
		return ack, domain.ValidationError("tenant_id", "tenant mismatch")
	}
	scope, err := domain.NewTenantScope(inst.TenantID)
	if err != nil {
		return ack, err
	}
	now := s.now()
	changed := false
	for _, r := range report.Reservations {
		userID, parseErr := domain.ParseID(strings.TrimSpace(r.UserID))
		if parseErr != nil {
			return ack, domain.ValidationError("user_id", "invalid offline reservation user")
		}
		if strings.TrimSpace(r.IdempotencyKey) == "" || len(r.IdempotencyKey) > 200 {
			return ack, domain.ValidationError("idempotency_key", "invalid offline reservation idempotency key")
		}
		if r.AmountBytes <= 0 || r.CreatedAt.IsZero() || r.ExpiresAt.IsZero() || !r.ExpiresAt.After(r.CreatedAt) {
			return ack, domain.ValidationError("reservation", "invalid offline reservation")
		}
		status := domain.QuotaReservationStatus(r.Status)
		if status != domain.ReservationActive && status != domain.ReservationHeld {
			// Released/committed offline holds no longer count.
			ack.AcceptedReservationIDs = append(ack.AcceptedReservationIDs, r.ID)
			continue
		}
		idemKey := "offline:" + string(instID) + ":" + r.IdempotencyKey
		if len(idemKey) > 200 {
			return ack, domain.ValidationError("idempotency_key", "offline reservation idempotency key too long")
		}
		imported := false
		err := s.store.WithTx(ctx, func(tx store.Store) error {
			if _, err := tx.Users().Get(ctx, scope, userID); err != nil {
				return err
			}
			if _, err := tx.Accounting().GetReservationByIdempotency(ctx, scope, idemKey); err == nil {
				return nil
			} else if !domain.IsCode(err, domain.ProblemNotFound) {
				return err
			}
			if err := tx.Accounting().LockUser(ctx, scope, userID); err != nil {
				return err
			}
			if _, err := tx.Accounting().GetReservationByIdempotency(ctx, scope, idemKey); err == nil {
				return nil
			} else if !domain.IsCode(err, domain.ProblemNotFound) {
				return err
			}
			id, idErr := s.nextID()
			if idErr != nil {
				return idErr
			}
			if status == domain.ReservationActive && !r.ExpiresAt.After(now) {
				status = domain.ReservationHeld
			}
			held := int64(0)
			if status == domain.ReservationHeld {
				held = r.AmountBytes
			}
			res := domain.QuotaReservation{
				ID: id, TenantID: scope.TenantID, UserID: userID, InstanceID: &instID,
				IdempotencyKey: idemKey, Source: domain.ReservationSourceOffline, Status: status,
				AmountBytes: r.AmountBytes, HeldBytes: held, CreatedAt: r.CreatedAt.UTC(), ExpiresAt: r.ExpiresAt.UTC(),
				RenewedAt: r.RenewedAt, HoldReason: r.HoldReason, Version: 1,
			}
			if status == domain.ReservationHeld && res.HoldReason == "" {
				res.HoldReason = "expired_uncertain"
			}
			if err := tx.Accounting().CreateReservation(ctx, scope, res); err != nil {
				if store.IsUniqueViolation(err) {
					return nil
				}
				return err
			}
			imported = true
			_, err := s.auditTx(ctx, tx, domain.AuditAppend{
				TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("authd"),
				Action: "quota.reservation.offline_imported", ResourceType: "quota_reservation", ResourceID: stringPtr(string(id)),
				Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
					"user_id": string(userID), "instance_id": string(instID), "status": string(status),
					"amount_bytes": r.AmountBytes, "source": "offline", "idempotency_key": idemKey,
				}),
			})
			return err
		})
		if err != nil {
			return ack, err
		}
		if imported {
			changed = true
		}
		ack.AcceptedReservationIDs = append(ack.AcceptedReservationIDs, r.ID)
	}
	for _, o := range report.Overruns {
		userID, parseErr := domain.ParseID(strings.TrimSpace(o.UserID))
		if parseErr != nil || strings.TrimSpace(o.ID) == "" || len(o.ID) > 128 || o.Bytes <= 0 || o.RecordedAt.IsZero() {
			return ack, domain.ValidationError("overrun", "invalid offline overrun record")
		}
		var instPtr, quotaPtr *domain.ID
		if o.InstanceID != "" {
			id, pErr := domain.ParseID(o.InstanceID)
			if pErr != nil {
				return ack, domain.ValidationError("instance_id", "invalid overrun instance")
			}
			instPtr = &id
		}
		if o.QuotaID != "" {
			id, pErr := domain.ParseID(o.QuotaID)
			if pErr != nil {
				return ack, domain.ValidationError("quota_id", "invalid overrun quota")
			}
			quotaPtr = &id
		}
		inserted, err := s.store.Accounting().InsertOfflineOverrun(ctx, scope, domain.OfflineOverrun{
			ID: o.ID, TenantID: scope.TenantID, UserID: userID, InstanceID: instPtr, QuotaID: quotaPtr,
			Bytes: o.Bytes, RecordedAt: o.RecordedAt.UTC(), ReceivedAt: now,
		})
		if err != nil {
			if domain.IsCode(err, domain.ProblemConstraintViolation) {
				return ack, domain.ValidationError("overrun", "offline overrun references unknown user/quota/instance")
			}
			return ack, err
		}
		if inserted {
			changed = true
			if _, err := s.AppendAudit(ctx, domain.AuditAppend{
				TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("authd"),
				Action: "quota.offline.overrun", ResourceType: "client_user", ResourceID: stringPtr(string(userID)),
				Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
					"overrun_id": o.ID, "bytes": o.Bytes, "instance_id": o.InstanceID, "quota_id": o.QuotaID,
					"recorded_at": o.RecordedAt.UTC().Format(time.RFC3339Nano),
				}),
			}); err != nil {
				return ack, err
			}
		}
		ack.AcceptedOverrunIDs = append(ack.AcceptedOverrunIDs, o.ID)
	}
	for _, c := range report.Conflicts {
		userID, parseErr := domain.ParseID(strings.TrimSpace(c.UserID))
		if parseErr != nil || strings.TrimSpace(c.ID) == "" || len(c.ID) > 128 || c.SnapshotBytes < 0 || c.LocalBytes < 0 || c.RecordedAt.IsZero() {
			return ack, domain.ValidationError("conflict", "invalid offline conflict record")
		}
		var instPtr, quotaPtr *domain.ID
		if c.InstanceID != "" {
			id, pErr := domain.ParseID(c.InstanceID)
			if pErr != nil {
				return ack, domain.ValidationError("instance_id", "invalid conflict instance")
			}
			instPtr = &id
		}
		if c.QuotaID != "" {
			id, pErr := domain.ParseID(c.QuotaID)
			if pErr != nil {
				return ack, domain.ValidationError("quota_id", "invalid conflict quota")
			}
			quotaPtr = &id
		}
		inserted, err := s.store.Accounting().InsertOfflineConflict(ctx, scope, domain.OfflineConflict{
			ID: c.ID, TenantID: scope.TenantID, UserID: userID, InstanceID: instPtr, QuotaID: quotaPtr,
			SnapshotBytes: c.SnapshotBytes, LocalBytes: c.LocalBytes, RecordedAt: c.RecordedAt.UTC(), ReceivedAt: now,
		})
		if err != nil {
			if domain.IsCode(err, domain.ProblemConstraintViolation) {
				return ack, domain.ValidationError("conflict", "offline conflict references unknown user/quota/instance")
			}
			return ack, err
		}
		if inserted {
			changed = true
			if _, err := s.AppendAudit(ctx, domain.AuditAppend{
				TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("authd"),
				Action: "quota.offline.conflict", ResourceType: "client_user", ResourceID: stringPtr(string(userID)),
				Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
					"conflict_id": c.ID, "snapshot_bytes": c.SnapshotBytes, "local_bytes": c.LocalBytes,
					"resolution": "local_max_wins", "instance_id": c.InstanceID, "quota_id": c.QuotaID,
				}),
			}); err != nil {
				return ack, err
			}
		}
		ack.AcceptedConflictIDs = append(ack.AcceptedConflictIDs, c.ID)
	}
	if changed {
		s.triggerAuthdSync()
	}
	return ack, nil
}

// ReconcileReservation manually resolves a held/active reservation with
// explicit evidence. Used by tests and future admin workflow; never deletes.
func (s *Service) ReconcileReservation(ctx context.Context, scope domain.TenantScope, id domain.ID, action, resolution, evidenceSHA256 string, now time.Time) (domain.QuotaReservation, error) {
	if err := scope.Validate(); err != nil {
		return domain.QuotaReservation{}, err
	}
	action = strings.ToLower(strings.TrimSpace(action))
	if action != "commit" && action != "release" {
		return domain.QuotaReservation{}, domain.ValidationError("action", "must be commit or release")
	}
	if strings.TrimSpace(resolution) == "" || len(resolution) > 512 {
		return domain.QuotaReservation{}, domain.ValidationError("resolution", "must be 1-512 characters")
	}
	if err := domain.ValidateSHA256Hex("evidence_sha256", evidenceSHA256); err != nil {
		return domain.QuotaReservation{}, err
	}
	err := s.store.WithTx(ctx, func(tx store.Store) error {
		res, err := tx.Accounting().GetReservation(ctx, scope, id)
		if err != nil {
			return err
		}
		if err := tx.Accounting().LockUser(ctx, scope, res.UserID); err != nil {
			return err
		}
		res, err = tx.Accounting().GetReservation(ctx, scope, id)
		if err != nil {
			return err
		}
		if !res.CountsAgainstQuota() {
			return domain.ConflictError("reservation is already resolved")
		}
		if action == "release" {
			res.Status = domain.ReservationReleased
			res.ReleasedBytes = res.AmountBytes
			res.HeldBytes = 0
		} else {
			res.Status = domain.ReservationCommitted
			res.CommittedBytes = res.AmountBytes
			res.HeldBytes = 0
		}
		res.ResolvedAt = &now
		res.Resolution = resolution
		res.EvidenceSHA256 = evidenceSHA256
		if err := tx.Accounting().UpdateReservation(ctx, scope, res); err != nil {
			return err
		}
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: domain.ActorSystem, ActorID: stringPtr("accounting"),
			Action: "quota.reservation.reconciled", ResourceType: "quota_reservation", ResourceID: stringPtr(string(res.ID)),
			Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
				"user_id": string(res.UserID), "action": action, "resolution": resolution,
				"evidence_sha256": evidenceSHA256, "reservations_never_deleted": true,
			}),
		})
		return err
	})
	if err != nil {
		return domain.QuotaReservation{}, err
	}
	s.triggerAuthdSync()
	return s.store.Accounting().GetReservation(ctx, scope, id)
}

// Compile-time guard: errors package used in future branch expansions.
var _ = errors.New
var _ = json.Marshal
var _ = sort.Slice

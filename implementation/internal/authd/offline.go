package authd

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
)

// ReservationPolicy is the approved TTL reservation configuration.
type ReservationPolicy struct {
	AmountBytes  int64         `json:"amount_bytes"`
	TTL          time.Duration `json:"-"`
	Renew        time.Duration `json:"-"`
	TTLSeconds   int           `json:"ttl_seconds"`
	RenewSeconds int           `json:"renew_seconds"`
}

func (p ReservationPolicy) normalized() ReservationPolicy {
	if p.TTL <= 0 && p.TTLSeconds > 0 {
		p.TTL = time.Duration(p.TTLSeconds) * time.Second
	}
	if p.Renew <= 0 && p.RenewSeconds > 0 {
		p.Renew = time.Duration(p.RenewSeconds) * time.Second
	}
	return p
}

func (p ReservationPolicy) valid() bool {
	p = p.normalized()
	return p.AmountBytes > 0 && p.TTL > 0 && p.Renew > 0 && p.Renew <= p.TTL
}

// OfflineLocalState is the Agent-local accounting view fetched over secure IPC.
type OfflineLocalState struct {
	Available bool                         `json:"available"`
	Overflow  bool                         `json:"overflow"`
	FetchedAt time.Time                    `json:"fetched_at"`
	Deltas    []agentproto.LocalUsageDelta `json:"deltas"`
}

// LocalReservation is one authd offline TTL reservation.
type LocalReservation struct {
	ID             string     `json:"id"`
	TenantID       string     `json:"tenant_id"`
	InstanceID     string     `json:"instance_id"`
	UserID         string     `json:"user_id"`
	IdempotencyKey string     `json:"idempotency_key"`
	Status         string     `json:"status"` // active|held
	AmountBytes    int64      `json:"amount_bytes"`
	CreatedAt      time.Time  `json:"created_at"`
	ExpiresAt      time.Time  `json:"expires_at"`
	RenewedAt      *time.Time `json:"renewed_at,omitempty"`
	HoldReason     string     `json:"hold_reason,omitempty"`
}

type offlineLedgerState struct {
	Version      int                              `json:"version"`
	Reservations map[string]LocalReservation      `json:"reservations"`
	Overruns     map[string]OfflineOverrunReport  `json:"overruns"`
	Conflicts    map[string]OfflineConflictReport `json:"conflicts"`
	LocalMax     map[string]int64                 `json:"local_max"`
}

func newOfflineLedgerState() offlineLedgerState {
	return offlineLedgerState{
		Version: 1, Reservations: map[string]LocalReservation{},
		Overruns: map[string]OfflineOverrunReport{}, Conflicts: map[string]OfflineConflictReport{},
		LocalMax: map[string]int64{},
	}
}

func (s offlineLedgerState) clone() offlineLedgerState {
	out := newOfflineLedgerState()
	out.Version = s.Version
	for k, v := range s.Reservations {
		out.Reservations[k] = v
	}
	for k, v := range s.Overruns {
		out.Overruns[k] = v
	}
	for k, v := range s.Conflicts {
		out.Conflicts[k] = v
	}
	for k, v := range s.LocalMax {
		out.LocalMax[k] = v
	}
	return out
}

// OfflineAccounting is the durable authd-local quota/reservation ledger. It is
// persisted atomically in the owner-only state directory and reconciled to CP
// after reconnect; it never replaces Agent WAL as the source of event truth.
type OfflineAccounting struct {
	mu     sync.Mutex
	path   string
	policy ReservationPolicy
	state  offlineLedgerState
}

// OpenOfflineAccounting loads or initializes the durable offline ledger.
func OpenOfflineAccounting(stateDir string, policy ReservationPolicy) (*OfflineAccounting, error) {
	if strings.TrimSpace(stateDir) == "" {
		return nil, errors.New("authd: offline accounting state dir required")
	}
	policy = policy.normalized()
	if !policy.valid() {
		return nil, errors.New("authd: invalid reservation policy")
	}
	oa := &OfflineAccounting{path: filepath.Join(stateDir, "offline-accounting.json"), policy: policy, state: newOfflineLedgerState()}
	data, err := os.ReadFile(oa.path)
	if errors.Is(err, os.ErrNotExist) {
		return oa, nil
	}
	if err != nil {
		return nil, errors.New("authd: offline accounting state unreadable")
	}
	var loaded offlineLedgerState
	if err := json.Unmarshal(data, &loaded); err != nil {
		return nil, errors.New("authd: offline accounting state corrupt")
	}
	if loaded.Reservations == nil {
		loaded.Reservations = map[string]LocalReservation{}
	}
	if loaded.Overruns == nil {
		loaded.Overruns = map[string]OfflineOverrunReport{}
	}
	if loaded.Conflicts == nil {
		loaded.Conflicts = map[string]OfflineConflictReport{}
	}
	if loaded.LocalMax == nil {
		loaded.LocalMax = map[string]int64{}
	}
	if loaded.Version < 1 {
		loaded.Version = 1
	}
	oa.state = loaded
	return oa, nil
}

func (o *OfflineAccounting) persistStateLocked(state offlineLedgerState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if len(data) > 4*1024*1024 {
		return errors.New("authd: offline accounting state too large")
	}
	return writeFileAtomic(o.path, data, 0o600)
}

func (o *OfflineAccounting) DecisionPolicy() ReservationPolicy {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.policy
}

// DecideOffline evaluates all signed quotas using snapshot baseline + local
// Agent deltas + active/held reservations. Local maximum wins stale CP
// baselines; overruns and conflicts are recorded for reconciliation; expiry
// alone moves an unconfirmed reservation to Held (never releases quota).
// The bool result is true only for an allowed decision.
func (o *OfflineAccounting) DecideOffline(payload SnapshotPayload, user SnapshotUser, local OfflineLocalState, policy ReservationPolicy, decisionID string, now time.Time) (Decision, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	policy = policy.normalized()
	if !policy.valid() {
		return Decision{Reason: ReasonInternalError}, false
	}
	if user.GapBlocked {
		return Decision{Reason: ReasonAccountingGap}, false
	}
	if !local.Available {
		return Decision{Reason: ReasonAgentAccountingUnavailable}, false
	}
	if local.Overflow {
		return Decision{Reason: ReasonAccountingGap}, false
	}
	next := o.state.clone()
	changed := false
	// Expire unconfirmed active local reservations into Held (never drop).
	for id, res := range next.Reservations {
		if res.Status == "active" && !res.ExpiresAt.After(now) {
			res.Status = "held"
			res.HoldReason = "expired_uncertain"
			next.Reservations[id] = res
			changed = true
		}
	}
	var localReserved int64
	for _, res := range next.Reservations {
		if res.TenantID != payload.TenantID || res.UserID != user.ID {
			continue
		}
		if res.Status != "active" && res.Status != "held" {
			continue
		}
		if sum, ok := domain.SafeAddBytes(localReserved, res.AmountBytes); ok {
			localReserved = sum
		} else {
			return Decision{Reason: ReasonAccountingGap}, false
		}
	}
	reservedTotal, ok := domain.SafeAddBytes(user.ReservedBytes, localReserved)
	if !ok {
		return Decision{Reason: ReasonAccountingGap}, false
	}
	usage := make(map[domain.ID]int64, len(user.Quotas))
	quotas := make([]domain.TrafficQuota, 0, len(user.Quotas))
	for _, sq := range user.Quotas {
		period := domain.QuotaPeriod(sq.Period)
		action := domain.QuotaAction(sq.Action)
		q := domain.TrafficQuota{
			ID: domain.ID(sq.ID), Period: period, LimitBytes: sq.LimitBytes, ResetAnchor: sq.ResetAnchor.UTC(),
			Action: action, Enabled: true,
		}
		windowStart, windowEnd, err := domain.QuotaWindowFor(period, sq.ResetAnchor.UTC(), now)
		if err != nil {
			return Decision{Reason: ReasonInternalError}, false
		}
		baseline := int64(0)
		windowKey := "total"
		if period == domain.QuotaTotal {
			baseline = sq.BaselineUsedBytes
		} else {
			windowKey = windowStart.UTC().Format(time.RFC3339)
			if sq.WindowStart.Equal(windowStart) && sq.WindowEnd.Equal(windowEnd) {
				baseline = sq.BaselineUsedBytes
			}
		}
		var localBytes int64
		for _, d := range local.Deltas {
			if d.UserID != user.ID {
				continue
			}
			if d.InstanceID != "" && d.InstanceID != payload.InstanceID {
				continue
			}
			if period != domain.QuotaTotal {
				if d.WindowStart.Before(windowStart) || !d.WindowStart.Before(windowEnd) {
					continue
				}
			}
			var sumOK bool
			if localBytes, sumOK = domain.SafeAddBytes(localBytes, d.TxBytes); !sumOK {
				return Decision{Reason: ReasonAccountingGap}, false
			}
			if localBytes, sumOK = domain.SafeAddBytes(localBytes, d.RxBytes); !sumOK {
				return Decision{Reason: ReasonAccountingGap}, false
			}
		}
		candidate, sumOK := domain.SafeAddBytes(baseline, localBytes)
		if !sumOK {
			return Decision{Reason: ReasonAccountingGap}, false
		}
		key := sq.ID + "|" + windowKey
		used := candidate
		if previous := next.LocalMax[key]; previous > used {
			used = previous
			conflictID := "offline-conflict:" + payload.InstanceID + ":" + user.ID + ":" + sq.ID + ":" + windowKey
			next.Conflicts[conflictID] = OfflineConflictReport{
				ID: conflictID, UserID: user.ID, InstanceID: payload.InstanceID, QuotaID: sq.ID,
				SnapshotBytes: baseline, LocalBytes: used, RecordedAt: now,
			}
			changed = true
		} else if used > next.LocalMax[key] {
			next.LocalMax[key] = used
			changed = true
		}
		usage[q.ID] = used
		quotas = append(quotas, q)
	}
	decision, err := domain.EvaluateQuotaSet(quotas, usage, reservedTotal, policy.AmountBytes, now)
	if err != nil {
		return Decision{Reason: ReasonInternalError}, false
	}
	// Record persistent overrun totals (never invent or zero bytes).
	for _, state := range decision.States {
		effective, sumOK := domain.EffectiveQuotaUsage(state.UsedBytes, state.ReservedBytes)
		if !sumOK {
			return Decision{Reason: ReasonAccountingGap}, false
		}
		if effective <= state.Quota.LimitBytes {
			continue
		}
		over := effective - state.Quota.LimitBytes
		windowKey := "total"
		if state.WindowStart != nil {
			windowKey = state.WindowStart.UTC().Format(time.RFC3339)
		}
		overrunID := "offline-overrun:" + payload.InstanceID + ":" + user.ID + ":" + string(state.Quota.ID) + ":" + windowKey
		if existing, ok := next.Overruns[overrunID]; !ok || over > existing.Bytes {
			next.Overruns[overrunID] = OfflineOverrunReport{
				ID: overrunID, UserID: user.ID, InstanceID: payload.InstanceID, QuotaID: string(state.Quota.ID),
				Bytes: over, RecordedAt: now,
			}
			changed = true
		}
	}
	if !decision.Allowed {
		if changed {
			if err := o.persistStateLocked(next); err != nil {
				return Decision{Reason: ReasonInternalError}, false
			}
			o.state = next
		}
		return Decision{Reason: ReasonQuotaExceeded, QuotaAction: string(decision.Action)}, false
	}
	// Idempotent decision/reservation key.
	idemKey := ""
	if strings.TrimSpace(decisionID) != "" {
		idemKey = "decision:" + strings.TrimSpace(decisionID)
	}
	if idemKey != "" {
		for _, res := range next.Reservations {
			if res.IdempotencyKey == idemKey && (res.Status == "active" || res.Status == "held") {
				if changed {
					if err := o.persistStateLocked(next); err != nil {
						return Decision{Reason: ReasonInternalError}, false
					}
					o.state = next
				}
				return Decision{ReservationID: res.ID, Reason: ReasonOK}, true
			}
		}
	}
	if idemKey == "" {
		idemKey = "decision:" + newEventID()
	}
	resID := "offline-" + newEventID()
	next.Reservations[resID] = LocalReservation{
		ID: resID, TenantID: payload.TenantID, InstanceID: payload.InstanceID, UserID: user.ID,
		IdempotencyKey: idemKey, Status: "active", AmountBytes: policy.AmountBytes,
		CreatedAt: now, ExpiresAt: now.Add(policy.TTL), RenewedAt: &now,
	}
	if err := o.persistStateLocked(next); err != nil {
		return Decision{Reason: ReasonInternalError}, false
	}
	o.state = next
	return Decision{ReservationID: resID, Reason: ReasonOK}, true
}

// RenewLocalReservations extends active local leases when Agent-local activity
// is confirmed since the last renewal; expired leases move to Held.
func (o *OfflineAccounting) RenewLocalReservations(local OfflineLocalState, now time.Time) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	next := o.state.clone()
	changed := false
	for id, res := range next.Reservations {
		if res.Status != "active" {
			continue
		}
		if !res.ExpiresAt.After(now) {
			res.Status = "held"
			res.HoldReason = "expired_uncertain"
			next.Reservations[id] = res
			changed = true
			continue
		}
		last := res.CreatedAt
		if res.RenewedAt != nil && res.RenewedAt.After(last) {
			last = *res.RenewedAt
		}
		if now.Before(last.Add(o.policy.Renew)) {
			continue
		}
		confirmed := false
		if local.Available && !local.Overflow {
			for _, d := range local.Deltas {
				if d.UserID != res.UserID {
					continue
				}
				if d.InstanceID != "" && d.InstanceID != res.InstanceID {
					continue
				}
				if d.LastEventAt.After(last) {
					confirmed = true
					break
				}
			}
		}
		if !confirmed {
			continue
		}
		res.ExpiresAt = now.Add(o.policy.TTL)
		res.RenewedAt = &now
		next.Reservations[id] = res
		changed = true
	}
	if !changed {
		return nil
	}
	if err := o.persistStateLocked(next); err != nil {
		return err
	}
	o.state = next
	return nil
}

// PendingReports groups pending offline records by instance for CP reconcile.
func (o *OfflineAccounting) PendingReports() map[string]OfflineAccountingReport {
	o.mu.Lock()
	defer o.mu.Unlock()
	reports := map[string]OfflineAccountingReport{}
	ensure := func(instanceID, tenantID string) *OfflineAccountingReport {
		r, ok := reports[instanceID]
		if !ok {
			r = OfflineAccountingReport{InstanceID: instanceID, TenantID: tenantID, GeneratedAt: time.Now().UTC()}
		}
		return &r
	}
	for _, res := range o.state.Reservations {
		if res.Status != "active" && res.Status != "held" {
			continue
		}
		r := ensure(res.InstanceID, res.TenantID)
		r.Reservations = append(r.Reservations, OfflineReservation{
			ID: res.ID, UserID: res.UserID, InstanceID: res.InstanceID, IdempotencyKey: res.IdempotencyKey,
			Status: res.Status, AmountBytes: res.AmountBytes, CreatedAt: res.CreatedAt, ExpiresAt: res.ExpiresAt,
			RenewedAt: res.RenewedAt, HoldReason: res.HoldReason,
		})
		reports[res.InstanceID] = *r
	}
	for _, over := range o.state.Overruns {
		r := ensure(over.InstanceID, "")
		r.Overruns = append(r.Overruns, over)
		reports[over.InstanceID] = *r
	}
	for _, conflict := range o.state.Conflicts {
		r := ensure(conflict.InstanceID, "")
		r.Conflicts = append(r.Conflicts, conflict)
		reports[conflict.InstanceID] = *r
	}
	return reports
}

// ApplyAck removes records accepted by CP and persists the ledger.
func (o *OfflineAccounting) ApplyAck(instanceID string, ack OfflineAccountingAck) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	next := o.state.clone()
	changed := false
	for _, id := range ack.AcceptedReservationIDs {
		if res, ok := next.Reservations[id]; ok && res.InstanceID == instanceID && res.Status != "released" && res.Status != "committed" {
			delete(next.Reservations, id)
			changed = true
		}
	}
	for _, id := range ack.AcceptedOverrunIDs {
		if over, ok := next.Overruns[id]; ok && over.InstanceID == instanceID {
			delete(next.Overruns, id)
			changed = true
		}
	}
	for _, id := range ack.AcceptedConflictIDs {
		if conflict, ok := next.Conflicts[id]; ok && conflict.InstanceID == instanceID {
			delete(next.Conflicts, id)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if err := o.persistStateLocked(next); err != nil {
		return err
	}
	o.state = next
	return nil
}

// HasPending reports whether any offline record awaits CP reconciliation.
func (o *OfflineAccounting) HasPending() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, res := range o.state.Reservations {
		if res.Status == "active" || res.Status == "held" {
			return true
		}
	}
	return len(o.state.Overruns) > 0 || len(o.state.Conflicts) > 0
}

// LocalReservationCount returns active/held reservation counts for tests.
func (o *OfflineAccounting) LocalReservationCount(status string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := 0
	for _, res := range o.state.Reservations {
		if status == "" || res.Status == status {
			n++
		}
	}
	return n
}

package app

import (
	"context"
	"sort"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/authd"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// reserveConnectionSlotTx enforces the subscription's max_concurrent_connections
// atomically inside the caller's transaction. The caller already holds the
// per-user write lock (LockUser), so two Interfaces authenticating the same
// subscription serialize on this check. Only a successful auth creates a slot;
// failed authentication never reaches this function.
func (s *Service) reserveConnectionSlotTx(ctx context.Context, tx store.Store, scope domain.TenantScope, sub domain.Subscription, userID, instanceID domain.ID, decisionID string, now time.Time) (reservationID string, created bool, allowed bool, active int64, limit int, err error) {
	limit = sub.MaxConcurrentConnections
	if limit <= 0 {
		return "", false, true, 0, 0, nil
	}
	// Subscription expiry releases its slots; enforcement then no longer
	// applies (credential/user lifecycle governs authentication itself).
	if sub.ExpiresAt != nil && !now.Before(*sub.ExpiresAt) {
		_, _ = tx.Accounting().ReleaseConnectionReservationsForSubscription(ctx, scope, sub.ID, domain.ConnectionReservationExpired, "subscription_expired", now)
		return "", false, true, 0, 0, nil
	}
	// Expire timed-out slots before counting.
	activeRows, err := tx.Accounting().ListConnectionReservations(ctx, scope, store.ConnectionReservationFilter{
		SubscriptionID: &sub.ID, Statuses: []string{domain.ConnectionReservationActive}, Limit: 5000,
	})
	if err != nil {
		return "", false, false, 0, limit, err
	}
	for i := range activeRows {
		r := activeRows[i]
		if r.ExpiresAt.After(now) {
			continue
		}
		r.Status = domain.ConnectionReservationExpired
		nowCopy := now
		r.ReleasedAt = &nowCopy
		r.ReleaseReason = "timeout"
		if err := tx.Accounting().UpdateConnectionReservation(ctx, scope, r); err != nil {
			return "", false, false, 0, limit, err
		}
	}
	trimmedDecision := strings.TrimSpace(decisionID)
	if len(trimmedDecision) > 128 || strings.ContainsAny(trimmedDecision, "\x00\r\n") {
		return "", false, false, 0, limit, domain.ValidationError("decision_id", "invalid decision id")
	}
	decisionKey := ""
	if trimmedDecision != "" {
		decisionKey = "auth:" + trimmedDecision
		existing, getErr := tx.Accounting().GetConnectionReservationByDecision(ctx, scope, decisionKey)
		if getErr == nil {
			if existing.Status == domain.ConnectionReservationActive && existing.ExpiresAt.After(now) &&
				existing.UserID == userID && existing.SubscriptionID == sub.ID && existing.InstanceID == instanceID {
				count, countErr := tx.Accounting().CountActiveConnectionReservations(ctx, scope, sub.ID, now)
				if countErr != nil {
					return "", false, false, 0, limit, countErr
				}
				return string(existing.ID), false, true, count, limit, nil
			}
			// The decision id was already used by a released/expired slot; a new
			// reservation gets a distinct idempotency key below.
			decisionKey = ""
		} else if !domain.IsCode(getErr, domain.ProblemNotFound) {
			return "", false, false, 0, limit, getErr
		}
	}
	active, err = tx.Accounting().CountActiveConnectionReservations(ctx, scope, sub.ID, now)
	if err != nil {
		return "", false, false, 0, limit, err
	}
	if active >= int64(limit) {
		return "", false, false, active, limit, nil
	}
	resID, err := s.nextID()
	if err != nil {
		return "", false, false, active, limit, err
	}
	if decisionKey == "" {
		if trimmedDecision != "" {
			decisionKey = "auth:" + trimmedDecision + ":" + string(resID)
		} else {
			decisionKey = "auth:" + string(resID)
		}
	}
	if len(decisionKey) > 192 {
		decisionKey = decisionKey[:192]
	}
	res := domain.ConnectionReservation{
		ID: resID, TenantID: scope.TenantID, SubscriptionID: sub.ID, UserID: userID,
		InstanceID: instanceID, DecisionID: decisionKey, Source: domain.ConnectionSourceAuth,
		Status: domain.ConnectionReservationActive, CreatedAt: now,
		ExpiresAt: now.Add(s.cfg.ConnectionReservationTTL), LastSeenAt: now,
	}
	if err := tx.Accounting().CreateConnectionReservation(ctx, scope, res); err != nil {
		if store.IsUniqueViolation(err) {
			existing, getErr := tx.Accounting().GetConnectionReservationByDecision(ctx, scope, decisionKey)
			if getErr == nil && existing.Status == domain.ConnectionReservationActive && existing.ExpiresAt.After(now) &&
				existing.UserID == userID && existing.SubscriptionID == sub.ID && existing.InstanceID == instanceID {
				return string(existing.ID), false, true, active, limit, nil
			}
		}
		return "", false, false, active, limit, err
	}
	return string(res.ID), true, true, active, limit, nil
}

// reconcileInstanceConnectionReservationsTx aligns connection slots for one
// Interface with the authoritative Core /online observation. Only slots created
// at or before the observation timestamp can be disproved by that observation;
// newer slots stay intact until a later snapshot includes them.
func (s *Service) reconcileInstanceConnectionReservationsTx(ctx context.Context, tx store.Store, scope domain.TenantScope, instanceID domain.ID, counts map[domain.ID]int64, observedAt, now time.Time) error {
	if observedAt.IsZero() {
		observedAt = now
	}
	active, err := tx.Accounting().ListConnectionReservations(ctx, scope, store.ConnectionReservationFilter{
		InstanceID: &instanceID, Statuses: []string{domain.ConnectionReservationActive}, Limit: 5000,
	})
	if err != nil {
		return err
	}
	byUser := map[domain.ID][]domain.ConnectionReservation{}
	for _, r := range active {
		byUser[r.UserID] = append(byUser[r.UserID], r)
	}
	userSet := map[domain.ID]bool{}
	for uid := range byUser {
		userSet[uid] = true
	}
	for uid, count := range counts {
		if count > 0 {
			userSet[uid] = true
		}
	}
	users := make([]domain.ID, 0, len(userSet))
	for uid := range userSet {
		users = append(users, uid)
	}
	sort.Slice(users, func(i, j int) bool { return users[i] < users[j] })

	renewSlot := func(r domain.ConnectionReservation) error {
		r.ExpiresAt = now.Add(s.cfg.ConnectionReservationTTL)
		r.LastSeenAt = now
		return tx.Accounting().UpdateConnectionReservation(ctx, scope, r)
	}
	releaseSlot := func(r domain.ConnectionReservation, status, reason string) error {
		r.Status = status
		released := now
		r.ReleasedAt = &released
		r.ReleaseReason = reason
		return tx.Accounting().UpdateConnectionReservation(ctx, scope, r)
	}
	for _, uid := range users {
		rows := byUser[uid]
		sort.SliceStable(rows, func(i, j int) bool {
			if !rows[i].CreatedAt.Equal(rows[j].CreatedAt) {
				return rows[i].CreatedAt.Before(rows[j].CreatedAt)
			}
			return rows[i].ID < rows[j].ID
		})
		online := counts[uid]
		if online < 0 {
			online = 0
		}
		kept := int64(0)
		for _, r := range rows {
			if !r.ExpiresAt.After(now) {
				if err := releaseSlot(r, domain.ConnectionReservationExpired, "timeout"); err != nil {
					return err
				}
				continue
			}
			if r.CreatedAt.After(observedAt) {
				// Not covered by this observation; keep the slot as-is.
				continue
			}
			if kept >= online {
				if err := releaseSlot(r, domain.ConnectionReservationReleased, "online_disconnect"); err != nil {
					return err
				}
				continue
			}
			if err := renewSlot(r); err != nil {
				return err
			}
			kept++
		}
		if online > kept {
			sub, subErr := tx.Subscriptions().GetActiveByUser(ctx, scope, uid)
			if subErr != nil {
				if domain.IsCode(subErr, domain.ProblemNotFound) {
					continue
				}
				return subErr
			}
			if sub.Status != domain.SubscriptionActive || sub.MaxConcurrentConnections <= 0 {
				continue
			}
			if sub.ExpiresAt != nil && !now.Before(*sub.ExpiresAt) {
				continue
			}
			deficit := online - kept
			maxSlots := int64(sub.MaxConcurrentConnections) - kept
			if maxSlots <= 0 {
				continue
			}
			if deficit > maxSlots {
				deficit = maxSlots
			}
			for i := int64(0); i < deficit; i++ {
				resID, idErr := s.nextID()
				if idErr != nil {
					return idErr
				}
				decisionID := "observed:" + string(instanceID) + ":" + string(uid) + ":" + string(resID)
				if len(decisionID) > 192 {
					decisionID = decisionID[:192]
				}
				res := domain.ConnectionReservation{
					ID: resID, TenantID: scope.TenantID, SubscriptionID: sub.ID, UserID: uid,
					InstanceID: instanceID, DecisionID: decisionID, Source: domain.ConnectionSourceObserved,
					Status: domain.ConnectionReservationActive, CreatedAt: now,
					ExpiresAt: now.Add(s.cfg.ConnectionReservationTTL), LastSeenAt: now,
				}
				if err := tx.Accounting().CreateConnectionReservation(ctx, scope, res); err != nil {
					if store.IsUniqueViolation(err) {
						continue
					}
					return err
				}
			}
		}
	}
	return nil
}

// sweepConnectionReservationsTenant expires timed-out slots, releases slots
// for revoked/expired subscriptions or inactive users, and reconciles against
// fresh stored /online evidence.
func (s *Service) sweepConnectionReservationsTenant(ctx context.Context, scope domain.TenantScope, now time.Time) (bool, error) {
	changed := false
	err := s.store.WithTx(ctx, func(tx store.Store) error {
		active, err := tx.Accounting().ListConnectionReservations(ctx, scope, store.ConnectionReservationFilter{
			Statuses: []string{domain.ConnectionReservationActive}, Limit: 5000,
		})
		if err != nil {
			return err
		}
		for _, r := range active {
			if !r.ExpiresAt.After(now) {
				r.Status = domain.ConnectionReservationExpired
				released := now
				r.ReleasedAt = &released
				r.ReleaseReason = "timeout"
				if err := tx.Accounting().UpdateConnectionReservation(ctx, scope, r); err != nil {
					return err
				}
				changed = true
				continue
			}
			sub, err := tx.Subscriptions().Get(ctx, scope, r.SubscriptionID)
			if err != nil {
				if domain.IsCode(err, domain.ProblemNotFound) {
					continue
				}
				return err
			}
			status, reason := "", ""
			switch {
			case sub.Status != domain.SubscriptionActive:
				status, reason = domain.ConnectionReservationRevoked, "subscription_revoked"
			case sub.ExpiresAt != nil && !now.Before(*sub.ExpiresAt):
				status, reason = domain.ConnectionReservationExpired, "subscription_expired"
			case sub.MaxConcurrentConnections <= 0:
				status, reason = domain.ConnectionReservationReleased, "limit_unlimited"
			default:
				user, userErr := tx.Users().Get(ctx, scope, r.UserID)
				if userErr == nil {
					if user.Status != domain.UserActive || (user.ExpiresAt != nil && !now.Before(*user.ExpiresAt)) {
						status, reason = domain.ConnectionReservationReleased, "user_inactive"
					}
				} else if !domain.IsCode(userErr, domain.ProblemNotFound) {
					return userErr
				}
			}
			if status != "" {
				r.Status = status
				released := now
				r.ReleasedAt = &released
				r.ReleaseReason = reason
				if err := tx.Accounting().UpdateConnectionReservation(ctx, scope, r); err != nil {
					return err
				}
				changed = true
			}
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	// Reconcile against fresh stored online evidence per instance. Note:
	// observations already reconcile on ingest; this catches slots left over
	// after restart/sweep timing without inventing evidence from stale data.
	instances, err := s.store.Instances().List(ctx, scope, 1000)
	if err != nil {
		return changed, err
	}
	for _, inst := range instances {
		if inst.Status == domain.InstanceDecommissioned {
			continue
		}
		sessions, err := s.store.Accounting().ListOnlineSessions(ctx, scope, &inst.ID)
		if err != nil {
			return changed, err
		}
		counts := map[domain.ID]int64{}
		latest := time.Time{}
		for _, sess := range sessions {
			if now.Sub(sess.ObservedAt) > s.cfg.AccountingOnlineFresh || sess.ObservedAt.After(now.Add(time.Second)) {
				continue
			}
			if sess.OnlineCount > 0 {
				counts[sess.UserID] = sess.OnlineCount
			}
			if sess.ObservedAt.After(latest) {
				latest = sess.ObservedAt
			}
		}
		if latest.IsZero() {
			continue
		}
		instID := inst.ID
		instChanged := false
		err = s.store.WithTx(ctx, func(tx store.Store) error {
			before, err := tx.Accounting().ListConnectionReservations(ctx, scope, store.ConnectionReservationFilter{
				InstanceID: &instID, Statuses: []string{domain.ConnectionReservationActive}, Limit: 5000,
			})
			if err != nil {
				return err
			}
			if err := s.reconcileInstanceConnectionReservationsTx(ctx, tx, scope, instID, counts, latest, now); err != nil {
				return err
			}
			after, err := tx.Accounting().ListConnectionReservations(ctx, scope, store.ConnectionReservationFilter{
				InstanceID: &instID, Statuses: []string{domain.ConnectionReservationActive}, Limit: 5000,
			})
			if err != nil {
				return err
			}
			if len(before) != len(after) {
				instChanged = true
			}
			if instChanged {
				return nil
			}
			// Detect renewal/status changes by comparing expiry of overlapping ids.
			afterByID := map[domain.ID]time.Time{}
			for _, r := range after {
				afterByID[r.ID] = r.ExpiresAt
			}
			for _, r := range before {
				if expiry, ok := afterByID[r.ID]; !ok || !expiry.Equal(r.ExpiresAt) {
					instChanged = true
					break
				}
			}
			return nil
		})
		if err != nil {
			return changed, err
		}
		if instChanged {
			changed = true
		}
	}
	return changed, nil
}

// SetSubscriptionLimitRelease is called when a subscription's limit is set to
// unlimited or the subscription is revoked.
func (s *Service) releaseSubscriptionConnectionsTx(ctx context.Context, tx store.Store, scope domain.TenantScope, subscriptionID domain.ID, status, reason string, now time.Time) error {
	_, err := tx.Accounting().ReleaseConnectionReservationsForSubscription(ctx, scope, subscriptionID, status, reason, now)
	return err
}

// ConnectionReservationView is the non-secret API projection of a connection
// reservation. Internal auth decision identifiers are intentionally omitted.
type ConnectionReservationView struct {
	ID             string     `json:"id"`
	SubscriptionID string     `json:"subscription_id"`
	UserID         string     `json:"user_id"`
	InstanceID     string     `json:"instance_id"`
	Source         string     `json:"source"`
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"created_at"`
	ExpiresAt      time.Time  `json:"expires_at"`
	LastSeenAt     time.Time  `json:"last_seen_at"`
	ReleasedAt     *time.Time `json:"released_at,omitempty"`
	ReleaseReason  string     `json:"release_reason,omitempty"`
}

// ConnectionDiagnosticsView is non-secret reservation accounting per
// subscription, used by UI/API diagnostics.
type ConnectionDiagnosticsView struct {
	SubscriptionID           string                      `json:"subscription_id"`
	MaxConcurrentConnections int                         `json:"max_concurrent_connections"`
	ActiveConnections        int64                       `json:"active_connections"`
	Reservations             []ConnectionReservationView `json:"reservations"`
}

// GetSubscriptionConnections returns active slot count and bounded recent
// reservations for one subscription (never credentials/tokens/IPs).
func (s *Service) GetSubscriptionConnections(ctx context.Context, principal *Principal, id domain.ID) (ConnectionDiagnosticsView, error) {
	var out ConnectionDiagnosticsView
	if err := s.Authorize(ctx, principal, "subscription:read"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	sub, err := s.store.Subscriptions().Get(ctx, scope, id)
	if err != nil {
		return out, err
	}
	now := s.now()
	out.SubscriptionID = string(sub.ID)
	out.MaxConcurrentConnections = sub.MaxConcurrentConnections
	active, err := s.store.Accounting().CountActiveConnectionReservations(ctx, scope, id, now)
	if err != nil {
		return out, err
	}
	out.ActiveConnections = active
	rows, err := s.store.Accounting().ListConnectionReservations(ctx, scope, store.ConnectionReservationFilter{
		SubscriptionID: &id, Limit: 200,
	})
	if err != nil {
		return out, err
	}
	out.Reservations = make([]ConnectionReservationView, 0, len(rows))
	for _, r := range rows {
		out.Reservations = append(out.Reservations, ConnectionReservationView{
			ID: string(r.ID), SubscriptionID: string(r.SubscriptionID), UserID: string(r.UserID),
			InstanceID: string(r.InstanceID), Source: r.Source, Status: r.Status,
			CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, LastSeenAt: r.LastSeenAt,
			ReleasedAt: r.ReleasedAt, ReleaseReason: r.ReleaseReason,
		})
	}
	return out, nil
}

// helper for tests/audit: map reason text to a closed API reason without
// exposing credentials.
func connectionLimitReason() string { return authd.ReasonConnectionLimitReached }

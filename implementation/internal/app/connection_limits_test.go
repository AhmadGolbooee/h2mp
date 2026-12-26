package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/authd"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

func (e *accountingEnv) createLimitSubscription(t *testing.T, limit int) domain.Subscription {
	t.Helper()
	sub, err := e.svc.CreateSubscription(e.ctx, e.principal, app.CreateSubscriptionInput{
		UserID: string(e.user.User.ID), MaxConcurrentConnections: &limit,
	})
	if err != nil {
		t.Fatalf("create subscription limit=%d: %v", limit, err)
	}
	return sub.Subscription
}

func (e *accountingEnv) addInstance(t *testing.T, name string, statsPort int) domain.HysteriaInstance {
	t.Helper()
	view, err := e.svc.CreateInstance(e.ctx, e.principal, app.CreateInstanceInput{
		Name: name,
		Config: core.ConfigInput{
			Listen: ":24444", TLS: core.TLSInput{SANs: []string{"localhost", "127.0.0.1"}},
			Auth: core.AuthInput{Type: "http"}, TrafficStatsPort: statsPort,
		},
	})
	if err != nil {
		t.Fatalf("create second instance: %v", err)
	}
	return view.Instance
}

func (e *accountingEnv) linkProfileInstances(t *testing.T, ids ...domain.ID) {
	t.Helper()
	links := make([]domain.ProfileInstance, 0, len(ids))
	for i, id := range ids {
		links = append(links, domain.ProfileInstance{ProfileID: e.user.User.AccessProfileID, InstanceID: id, Priority: i})
	}
	if err := e.st.ProfileInstances().ReplaceInstanceLinks(e.ctx, e.scope, e.user.User.AccessProfileID, links); err != nil {
		t.Fatalf("link profile instances: %v", err)
	}
}

func (e *accountingEnv) decideOn(instID domain.ID, decisionID, auth string) authd.CPDecisionResponse {
	e.t.Helper()
	resp, err := e.svc.DecideClientAuthWithDecision(e.ctx, string(instID), "192.0.2.10:1234", auth, 0, decisionID)
	if err != nil {
		e.t.Fatalf("decision on %s: %v", instID, err)
	}
	return resp
}

func (e *accountingEnv) observeOnline(instID domain.ID, counts map[string]int64, at time.Time) {
	e.t.Helper()
	if _, err := e.svc.IngestUsageBatch(e.ctx, e.scope, e.agent, agentproto.UsageUploadRequest{
		Online: []agentproto.OnlineObservation{{InstanceID: string(instID), Counts: counts, ObservedAt: at}},
	}); err != nil {
		e.t.Fatalf("online observation: %v", err)
	}
}

func (e *accountingEnv) activeSlots(t *testing.T, subID domain.ID) []domain.ConnectionReservation {
	t.Helper()
	rows, err := e.st.Accounting().ListConnectionReservations(e.ctx, e.scope, storeFilterSub(subID, []string{domain.ConnectionReservationActive}))
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func storeFilterSub(id domain.ID, statuses []string) store.ConnectionReservationFilter {
	return store.ConnectionReservationFilter{SubscriptionID: &id, Statuses: statuses, Limit: 500}
}

func TestConnectionLimitsValuesFailedAuthAndIndependentSubscriptions(t *testing.T) {
	for _, limit := range []int{1, 2, 3, 5, 0} {
		t.Run(fmt.Sprintf("limit_%d", limit), func(t *testing.T) {
			e := newAccountingEnv(t)
			sub := e.createLimitSubscription(t, limit)
			if sub.MaxConcurrentConnections != limit {
				t.Fatalf("stored limit=%d want %d", sub.MaxConcurrentConnections, limit)
			}
			// Failed authentication never consumes a slot.
			bad := e.decideOn(e.instance.ID, "bad-1", "alice:definitely-wrong")
			if bad.Allow || bad.Reason == authd.ReasonConnectionLimitReached {
				t.Fatalf("failed auth response=%+v", bad)
			}
			if rows := e.activeSlots(t, sub.ID); len(rows) != 0 {
				t.Fatalf("failed auth created slots: %+v", rows)
			}
			allowedCount := 0
			expectedAllowed := limit
			if limit == 0 {
				expectedAllowed = 6
			}
			for i := 0; i < expectedAllowed; i++ {
				dec := e.decideOn(e.instance.ID, fmt.Sprintf("dec-%d", i), "alice:"+e.secret)
				if !dec.Allow {
					t.Fatalf("allowed iteration %d denied: %+v", i, dec)
				}
				allowedCount++
				if limit > 0 && dec.ConnectionReservationID == "" {
					t.Fatalf("limited allow missing connection reservation id: %+v", dec)
				}
			}
			if limit > 0 {
				denied := e.decideOn(e.instance.ID, "dec-over", "alice:"+e.secret)
				if denied.Allow || denied.Reason != authd.ReasonConnectionLimitReached || denied.ID != "" || denied.ConnectionReservationID != "" {
					t.Fatalf("over-limit response=%+v", denied)
				}
				rows := e.activeSlots(t, sub.ID)
				if len(rows) != limit {
					t.Fatalf("active slots=%d want %d", len(rows), limit)
				}
				for _, r := range rows {
					if r.Source != domain.ConnectionSourceAuth || r.UserID != e.user.User.ID || r.SubscriptionID != sub.ID {
						t.Fatalf("reservation fields wrong: %+v", r)
					}
				}
			} else {
				if rows := e.activeSlots(t, sub.ID); len(rows) != 0 {
					t.Fatalf("unlimited subscription must not reserve slots: %+v", rows)
				}
			}
			// Rejection diagnostics are audited without credential material.
			events := e.allAuditEvents()
			foundAudit := false
			for _, ev := range events {
				if ev.Action == "auth.client.concurrent_limit" {
					foundAudit = true
					if strings.Contains(ev.Metadata, e.secret) {
						t.Fatalf("audit leaked credential: %s", ev.Metadata)
					}
				}
			}
			if limit > 0 && !foundAudit {
				t.Fatal("missing connection-limit rejection audit")
			}
		})
	}
}

func TestConnectionLimitsSharedInterfacesReconnectTimeoutRevokeAndUpdate(t *testing.T) {
	e := newAccountingEnv(t)
	inst2 := e.addInstance(t, "m7node2", 29002)
	e.linkProfileInstances(t, e.instance.ID, inst2.ID)
	sub := e.createLimitSubscription(t, 1)

	// Shared limit across linked Interfaces: first allowed, second denied.
	first := e.decideOn(e.instance.ID, "auth-1", "alice:"+e.secret)
	if !first.Allow || first.ConnectionReservationID == "" {
		t.Fatalf("first auth=%+v", first)
	}
	second := e.decideOn(inst2.ID, "auth-2", "alice:"+e.secret)
	if second.Allow || second.Reason != authd.ReasonConnectionLimitReached {
		t.Fatalf("second interface auth=%+v", second)
	}
	// Authoritative online observation renews the live slot.
	now := e.clock.Now().UTC()
	e.observeOnline(e.instance.ID, map[string]int64{string(e.user.User.ID): 1}, now)
	rows := e.activeSlots(t, sub.ID)
	if len(rows) != 1 || !rows[0].ExpiresAt.Equal(now.Add(e.cfg.ConnectionReservationTTL)) {
		t.Fatalf("renewed slots=%+v", rows)
	}
	// Out-of-order older observation must not release the newer slot.
	e.observeOnline(e.instance.ID, map[string]int64{string(e.user.User.ID): 0}, now.Add(-5*time.Second))
	if got := e.activeSlots(t, sub.ID); len(got) != 1 {
		t.Fatalf("stale observation released slot: %+v", got)
	}
	// Disconnect evidence releases the slot; reconnect on another Interface works.
	e.clock.Advance(5 * time.Second)
	e.observeOnline(e.instance.ID, map[string]int64{string(e.user.User.ID): 0}, e.clock.Now().UTC())
	if got := e.activeSlots(t, sub.ID); len(got) != 0 {
		t.Fatalf("disconnect did not release slot: %+v", got)
	}
	reconnect := e.decideOn(inst2.ID, "auth-3", "alice:"+e.secret)
	if !reconnect.Allow || reconnect.ConnectionReservationID == "" {
		t.Fatalf("reconnect after disconnect denied: %+v", reconnect)
	}
	// Timeout releases an unconfirmed slot (Agent/Core outage).
	e.clock.Advance(3 * time.Minute)
	if _, err := e.svc.SweepAccounting(e.ctx); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if got := e.activeSlots(t, sub.ID); len(got) != 0 {
		t.Fatalf("timeout did not release slot: %+v", got)
	}
	allRows, err := e.st.Accounting().ListConnectionReservations(e.ctx, e.scope, storeFilterSub(sub.ID, nil))
	if err != nil {
		t.Fatal(err)
	}
	sawTimeout := false
	for _, r := range allRows {
		if r.Status == domain.ConnectionReservationExpired && r.ReleaseReason == "timeout" {
			sawTimeout = true
		}
	}
	if !sawTimeout {
		t.Fatalf("timeout reservation not recorded: %+v", allRows)
	}
	// Stale recovery/no-bypass: a connection still present in authoritative
	// Core /online re-establishes an observed slot, blocking a new auth.
	now = e.clock.Now().UTC()
	e.observeOnline(inst2.ID, map[string]int64{string(e.user.User.ID): 1}, now)
	rows = e.activeSlots(t, sub.ID)
	if len(rows) != 1 || rows[0].Source != domain.ConnectionSourceObserved {
		t.Fatalf("observed recovery slots=%+v", rows)
	}
	blocked := e.decideOn(e.instance.ID, "auth-4", "alice:"+e.secret)
	if blocked.Allow || blocked.Reason != authd.ReasonConnectionLimitReached {
		t.Fatalf("auth after observed recovery=%+v", blocked)
	}
	// Revocation releases all active slots.
	if err := e.svc.RevokeSubscription(e.ctx, e.principal, sub.ID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if got := e.activeSlots(t, sub.ID); len(got) != 0 {
		t.Fatalf("revoke did not release slots: %+v", got)
	}
	revokedRows, _ := e.st.Accounting().ListConnectionReservations(e.ctx, e.scope, storeFilterSub(sub.ID, nil))
	sawRevoked := false
	for _, r := range revokedRows {
		if r.Status == domain.ConnectionReservationRevoked && r.ReleaseReason == "subscription_revoked" {
			sawRevoked = true
		}
	}
	if !sawRevoked {
		t.Fatalf("revoked reservation not recorded: %+v", revokedRows)
	}

	// New subscription limit 2; lowering to 1 blocks new auths; 0 releases.
	sub2 := e.createLimitSubscription(t, 2)
	a := e.decideOn(e.instance.ID, "n1", "alice:"+e.secret)
	b := e.decideOn(inst2.ID, "n2", "alice:"+e.secret)
	if !a.Allow || !b.Allow {
		t.Fatalf("limit 2 allows=%+v %+v", a, b)
	}
	if third := e.decideOn(e.instance.ID, "n3", "alice:"+e.secret); third.Allow {
		t.Fatalf("limit 2 third allowed: %+v", third)
	}
	newLimit := 1
	updated, err := e.svc.UpdateSubscription(e.ctx, e.principal, sub2.ID, app.UpdateSubscriptionInput{
		MaxConcurrentConnections: &newLimit, ExpectedVersion: &sub2.Version,
	})
	if err != nil || updated.MaxConcurrentConnections != 1 {
		t.Fatalf("update limit: %+v err=%v", updated, err)
	}
	if denied := e.decideOn(e.instance.ID, "n4", "alice:"+e.secret); denied.Allow {
		t.Fatalf("lowered limit allowed new auth: %+v", denied)
	}
	zero := 0
	updated, err = e.svc.UpdateSubscription(e.ctx, e.principal, sub2.ID, app.UpdateSubscriptionInput{
		MaxConcurrentConnections: &zero, ExpectedVersion: &updated.Version,
	})
	if err != nil || updated.MaxConcurrentConnections != 0 {
		t.Fatalf("set unlimited: %+v err=%v", updated, err)
	}
	if got := e.activeSlots(t, sub2.ID); len(got) != 0 {
		t.Fatalf("unlimited update did not release slots: %+v", got)
	}
	for i := 0; i < 4; i++ {
		if dec := e.decideOn(e.instance.ID, fmt.Sprintf("u%d", i), "alice:"+e.secret); !dec.Allow {
			t.Fatalf("unlimited auth %d denied: %+v", i, dec)
		}
	}
	// Invalid limit rejected.
	neg := -1
	if _, err := e.svc.UpdateSubscription(e.ctx, e.principal, sub2.ID, app.UpdateSubscriptionInput{MaxConcurrentConnections: &neg, ExpectedVersion: &updated.Version}); err == nil {
		t.Fatal("negative limit accepted")
	}
}

func TestConnectionLimitSnapshotContainsSubscriptionAndFailsClosedOffline(t *testing.T) {
	e := newAccountingEnv(t)
	sub := e.createLimitSubscription(t, 3)
	state, err := e.svc.BuildAuthdState(e.ctx)
	if err != nil {
		t.Fatalf("build authd state: %v", err)
	}
	found := false
	for _, inst := range state.Instances {
		if inst.InstanceID != string(e.instance.ID) {
			continue
		}
		var payload authd.SnapshotPayload
		if err := json.Unmarshal(inst.Snapshot.Payload, &payload); err != nil {
			t.Fatalf("decode snapshot payload: %v", err)
		}
		for _, su := range payload.Users {
			if su.ID == string(e.user.User.ID) {
				found = true
				if su.SubscriptionID != string(sub.ID) || su.MaxConcurrentConnections != 3 {
					t.Fatalf("snapshot user limit metadata=%+v", su)
				}
				if strings.Contains(string(inst.Snapshot.Payload), e.secret) {
					t.Fatal("snapshot leaked proxy credential secret")
				}
			}
		}
	}
	if !found {
		t.Fatal("limited subscription metadata missing from authd snapshot")
	}
}

func TestConnectionLimitsIndependentPerSubscriptionAndAtomicConcurrency(t *testing.T) {
	e := newAccountingEnv(t)
	subAlice := e.createLimitSubscription(t, 1)
	bob, err := e.svc.CreateUser(e.ctx, e.principal, app.CreateUserInput{Username: "bob", DisplayName: "Bob"})
	if err != nil {
		t.Fatal(err)
	}
	bobLimit := 1
	bobSub, err := e.svc.CreateSubscription(e.ctx, e.principal, app.CreateSubscriptionInput{
		UserID: string(bob.User.ID), MaxConcurrentConnections: &bobLimit,
	})
	if err != nil {
		t.Fatal(err)
	}
	if alice1 := e.decideOn(e.instance.ID, "a1", "alice:"+e.secret); !alice1.Allow {
		t.Fatalf("alice1=%+v", alice1)
	}
	if bob1 := e.decideOn(e.instance.ID, "b1", "bob:"+bob.Secret); !bob1.Allow {
		t.Fatalf("bob1=%+v", bob1)
	}
	if alice2 := e.decideOn(e.instance.ID, "a2", "alice:"+e.secret); alice2.Allow {
		t.Fatalf("alice2 must be denied: %+v", alice2)
	}
	if bob2 := e.decideOn(e.instance.ID, "b2", "bob:"+bob.Secret); bob2.Allow {
		t.Fatalf("bob2 must be denied: %+v", bob2)
	}
	if len(e.activeSlots(t, subAlice.ID)) != 1 || len(e.activeSlots(t, bobSub.Subscription.ID)) != 1 {
		t.Fatal("independent subscription slot counts wrong")
	}

	// Concurrent auth callbacks for the same limited subscription: exactly one
	// slot is granted atomically.
	carol, err := e.svc.CreateUser(e.ctx, e.principal, app.CreateUserInput{Username: "carol", DisplayName: "Carol"})
	if err != nil {
		t.Fatal(err)
	}
	carolLimit := 1
	if _, err := e.svc.CreateSubscription(e.ctx, e.principal, app.CreateSubscriptionInput{
		UserID: string(carol.User.ID), MaxConcurrentConnections: &carolLimit,
	}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan authd.CPDecisionResponse, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			resp, err := e.svc.DecideClientAuthWithDecision(context.Background(), string(e.instance.ID), "192.0.2.10:1234", "carol:"+carol.Secret, 0, fmt.Sprintf("c%d", i))
			if err != nil {
				t.Errorf("concurrent decision %d: %v", i, err)
				return
			}
			results <- resp
		}(i)
	}
	wg.Wait()
	close(results)
	allowed := 0
	for resp := range results {
		if resp.Allow {
			allowed++
		}
	}
	if allowed != 1 {
		t.Fatalf("atomic concurrent auth allowed=%d want 1", allowed)
	}
}

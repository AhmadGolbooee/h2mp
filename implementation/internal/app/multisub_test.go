package app_test

import (
	"testing"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

func TestMultipleIndependentSubscriptionsQuotaCloneAndDelete(t *testing.T) {
	e := newAccountingEnv(t)
	ctx := e.ctx
	scope := e.scope
	user, err := e.st.Users().Get(ctx, scope, domain.ID(e.user.User.ID))
	if err != nil {
		t.Fatal(err)
	}
	// Access-profile quota should be cloned into each new subscription.
	now := e.clock.Now().UTC()
	profileQuotaID := mustID(t)
	if err := e.st.Accounting().CreateQuota(ctx, scope, domain.TrafficQuota{
		ID: profileQuotaID, TenantID: scope.TenantID, SubjectType: domain.QuotaSubjectAccessProfile,
		SubjectID: user.AccessProfileID, Period: domain.QuotaMonthly, LimitBytes: 1000,
		ResetAnchor: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Action: domain.QuotaActionBlockAuth,
		Enabled: true, OriginKey: "explicit", CreatedAt: now, UpdatedAt: now, Version: 1,
	}); err != nil {
		t.Fatal(err)
	}

	first, err := e.svc.CreateSubscription(ctx, e.principal, app.CreateSubscriptionInput{UserID: string(e.user.User.ID), Label: "first"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := e.svc.CreateSubscription(ctx, e.principal, app.CreateSubscriptionInput{UserID: string(e.user.User.ID), Label: "second"})
	if err != nil {
		t.Fatalf("second independent active subscription must be allowed: %v", err)
	}
	if first.Subscription.ID == second.Subscription.ID || first.Token == second.Token {
		t.Fatal("subscriptions are not independent")
	}
	active, err := e.st.Subscriptions().ListActiveByUser(ctx, scope, user.ID)
	if err != nil || len(active) != 2 {
		t.Fatalf("active subscriptions=%d err=%v", len(active), err)
	}
	// Each subscription has its own active credential and cloned quota.
	for _, sub := range []domain.Subscription{first.Subscription, second.Subscription} {
		creds, err := e.st.Credentials().ListBySubscription(ctx, scope, sub.ID)
		if err != nil || len(creds) != 1 || creds[0].SubscriptionID == nil || *creds[0].SubscriptionID != sub.ID {
			t.Fatalf("subscription %s credentials=%+v err=%v", sub.ID, creds, err)
		}
		quotas, err := e.st.Accounting().ListEnabledQuotasForSubscription(ctx, scope, sub.ID)
		if err != nil || len(quotas) != 1 || quotas[0].OriginKey != "access_profile:"+string(profileQuotaID) || quotas[0].LimitBytes != 1000 {
			t.Fatalf("subscription %s quotas=%+v err=%v", sub.ID, quotas, err)
		}
	}

	// Hard delete first subscription; second subscription and user remain.
	deleted, err := e.svc.DeleteSubscription(ctx, e.principal, first.Subscription.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !deleted.Deleted || deleted.SubscriptionID != first.Subscription.ID || deleted.UserID != user.ID || len(deleted.EffectIDs) < 1 {
		t.Fatalf("delete result=%+v", deleted)
	}
	if _, err := e.st.Subscriptions().Get(ctx, scope, first.Subscription.ID); !domain.IsCode(err, domain.ProblemNotFound) {
		t.Fatalf("deleted subscription still exists: %v", err)
	}
	if _, err := e.st.Subscriptions().Get(ctx, scope, second.Subscription.ID); err != nil {
		t.Fatalf("sibling subscription was affected: %v", err)
	}
	if _, err := e.st.Users().Get(ctx, scope, user.ID); err != nil {
		t.Fatalf("user was affected by subscription delete: %v", err)
	}
	if creds, err := e.st.Credentials().ListBySubscription(ctx, scope, second.Subscription.ID); err != nil || len(creds) != 1 {
		t.Fatalf("sibling credential affected: %+v err=%v", creds, err)
	}
	if creds, err := e.st.Credentials().ListBySubscription(ctx, scope, first.Subscription.ID); err != nil || len(creds) != 0 {
		t.Fatalf("deleted subscription credentials remain: %+v err=%v", creds, err)
	}
	var outbox int
	if err := e.st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM external_effect_outbox WHERE tenant_id=? AND aggregate_id=?`, string(scope.TenantID), string(first.Subscription.ID)).Scan(&outbox); err != nil || outbox < 1 {
		t.Fatalf("delete outbox rows=%d err=%v", outbox, err)
	}
	// Verify filter accepts new statuses.
	expired := domain.SubscriptionExpired
	if _, err := e.st.Subscriptions().List(ctx, scope, store.SubscriptionFilter{Status: &expired, Limit: 10}); err != nil {
		t.Fatal(err)
	}
}

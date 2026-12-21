package storetest

import (
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

func testM9Contracts(t *testing.T, env *Env) {
	ctx := ctxT(t)
	st := env.Store
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	tenant := newTenant(t, ctx, st, "m9-tenant", "M9 Tenant", now)
	other := newTenant(t, ctx, st, "m9-other", "M9 Other", now)
	scope, err := domain.NewTenantScope(tenant.ID)
	reqNoErr(t, err, "scope")
	otherScope, err := domain.NewTenantScope(other.ID)
	reqNoErr(t, err, "other scope")
	refs := env.SeedReference(t, tenant.ID)
	admin := newAdmin(t, ctx, st, tenant.ID, "m9admin", now)

	// Preferences and saved views.
	pref := domain.AdminPreference{AdministratorID: admin.ID, TenantID: tenant.ID, Dashboard: `{"widgets":["users"]}`, RefreshSeconds: 30, UpdatedAt: now}
	reqNoErr(t, st.Preferences().UpsertAdminPreference(ctx, scope, pref), "upsert preference")
	gotPref, err := st.Preferences().GetAdminPreference(ctx, scope, admin.ID)
	reqNoErr(t, err, "get preference")
	reqEqual(t, gotPref.RefreshSeconds, 30, "preference refresh")
	_, err = st.Preferences().GetAdminPreference(ctx, otherScope, admin.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant preference")

	view := domain.SavedView{
		ID: newID(t), TenantID: tenant.ID, AdministratorID: admin.ID, Resource: "users", Name: "Active users",
		Filters: `{"status":"active"}`, Sort: "created_at_desc", Columns: `["id","username"]`, PageSize: 50,
		IsDefault: true, CreatedAt: now, UpdatedAt: now,
	}
	reqNoErr(t, st.Preferences().CreateSavedView(ctx, scope, view), "create saved view")
	dupView := view
	dupView.ID = newID(t)
	reqCode(t, st.Preferences().CreateSavedView(ctx, scope, dupView), domain.ProblemConflict, "duplicate saved view")
	views, err := st.Preferences().ListSavedViews(ctx, scope, admin.ID, "users")
	reqNoErr(t, err, "list saved views")
	reqEqual(t, len(views), 1, "saved view count")
	reqEqual(t, views[0].IsDefault, true, "saved view default")
	view.Name = "Active users v2"
	view.UpdatedAt = now.Add(time.Minute)
	reqNoErr(t, st.Preferences().UpdateSavedView(ctx, scope, view), "update saved view")
	reqNoErr(t, st.Preferences().ClearDefaultSavedViews(ctx, scope, admin.ID, "users", newID(t)), "clear defaults")
	gotView, err := st.Preferences().GetSavedView(ctx, scope, admin.ID, view.ID)
	reqNoErr(t, err, "get saved view")
	reqEqual(t, gotView.IsDefault, false, "default cleared")
	reqNoErr(t, st.Preferences().DeleteSavedView(ctx, scope, admin.ID, view.ID), "delete saved view")
	_, err = st.Preferences().GetSavedView(ctx, scope, admin.ID, view.ID)
	reqCode(t, err, domain.ProblemNotFound, "deleted saved view")

	// User groups and notes.
	group := domain.UserGroup{ID: newID(t), TenantID: tenant.ID, Name: "VIP", Description: "organizational only", CreatedAt: now, UpdatedAt: now, Version: 1}
	reqNoErr(t, st.UserAdmin().CreateUserGroup(ctx, scope, group), "create group")
	dupGroup := group
	dupGroup.ID = newID(t)
	reqCode(t, st.UserAdmin().CreateUserGroup(ctx, scope, dupGroup), domain.ProblemConflict, "duplicate group")
	_, err = st.UserAdmin().GetUserGroup(ctx, otherScope, group.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant group")
	reqNoErr(t, st.UserAdmin().ReplaceGroupMembers(ctx, scope, group.ID, []domain.ID{refs.UserID}, now), "replace members")
	members, err := st.UserAdmin().ListGroupMemberIDs(ctx, scope, group.ID)
	reqNoErr(t, err, "list members")
	reqEqual(t, len(members), 1, "member count")
	groupsForUser, err := st.UserAdmin().ListGroupsForUser(ctx, scope, refs.UserID)
	reqNoErr(t, err, "groups for user")
	reqEqual(t, len(groupsForUser), 1, "user group count")
	group.Description = "updated"
	group.UpdatedAt = now.Add(time.Minute)
	reqNoErr(t, st.UserAdmin().UpdateUserGroup(ctx, scope, group), "update group")
	stale := group
	stale.Description = "stale"
	reqCode(t, st.UserAdmin().UpdateUserGroup(ctx, scope, stale), domain.ProblemConflict, "stale group")
	groupFiltered, err := st.Users().Query(ctx, scope, store.UserFilter{GroupID: &group.ID, Limit: 10})
	reqNoErr(t, err, "users by group")
	reqEqual(t, len(groupFiltered), 1, "group filter count")

	note := domain.UserNote{ID: newID(t), TenantID: tenant.ID, UserID: refs.UserID, AuthorID: admin.ID, Body: "internal note", CreatedAt: now, UpdatedAt: now, Version: 1}
	reqNoErr(t, st.UserAdmin().CreateUserNote(ctx, scope, note), "create note")
	notes, err := st.UserAdmin().ListUserNotes(ctx, scope, refs.UserID, 10)
	reqNoErr(t, err, "list notes")
	reqEqual(t, len(notes), 1, "note count")
	note.Body = "updated note"
	note.UpdatedAt = now.Add(time.Minute)
	reqNoErr(t, st.UserAdmin().UpdateUserNote(ctx, scope, note), "update note")
	reqNoErr(t, st.UserAdmin().DeleteUserNote(ctx, scope, note.ID), "delete note")
	_, err = st.UserAdmin().GetUserNote(ctx, scope, note.ID)
	reqCode(t, err, domain.ProblemNotFound, "deleted note")

	// Subscription plans and delivery stats.
	plan := domain.SubscriptionPlan{
		ID: newID(t), TenantID: tenant.ID, Name: "Standard", Description: "plan", AccessProfileID: refs.ProfileID,
		Formats: []string{"uri", "clash"}, ExpiresInDays: ptr(30),
		Quotas:    []domain.PlanQuota{{Period: "monthly", LimitBytes: 1000, ResetAnchor: "2026-01-01T00:00:00Z", Action: "block_auth", Enabled: true}},
		CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	reqNoErr(t, st.Plans().CreateSubscriptionPlan(ctx, scope, plan), "create plan")
	gotPlan, err := st.Plans().GetSubscriptionPlan(ctx, scope, plan.ID)
	reqNoErr(t, err, "get plan")
	reqEqual(t, len(gotPlan.Formats), 2, "plan formats")
	reqEqual(t, len(gotPlan.Quotas), 1, "plan quotas")
	_, err = st.Plans().GetSubscriptionPlan(ctx, otherScope, plan.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant plan")
	plan.Name = "Standard v2"
	plan.UpdatedAt = now.Add(time.Minute)
	reqNoErr(t, st.Plans().UpdateSubscriptionPlan(ctx, scope, plan), "update plan")
	planStale := plan
	reqCode(t, st.Plans().UpdateSubscriptionPlan(ctx, scope, planStale), domain.ProblemConflict, "stale plan")

	subID := newID(t)
	sub := domain.Subscription{ID: subID, TenantID: tenant.ID, UserID: refs.UserID, AccessProfileID: refs.ProfileID, TokenPrefix: "a1b2c3d4", TokenHash: strings.Repeat("ab", 32), Status: domain.SubscriptionActive, Formats: `["uri"]`, CreatedAt: now, UpdatedAt: now, Version: 1}
	reqNoErr(t, st.Subscriptions().Create(ctx, scope, sub), "create subscription for stats")
	reqNoErr(t, st.Plans().IncrementDeliveryStat(ctx, scope, subID, now.Truncate(time.Hour), "uri", "success", now), "increment stat 1")
	reqNoErr(t, st.Plans().IncrementDeliveryStat(ctx, scope, subID, now.Truncate(time.Hour), "uri", "success", now.Add(time.Second)), "increment stat 2")
	stats, err := st.Plans().ListDeliveryStats(ctx, scope, store.DeliveryStatsFilter{SubscriptionID: &subID})
	reqNoErr(t, err, "list delivery stats")
	reqEqual(t, len(stats), 1, "stat row count")
	reqEqual(t, stats[0].Count, int64(2), "stat count")
	otherStats, err := st.Plans().ListDeliveryStats(ctx, otherScope, store.DeliveryStatsFilter{})
	reqNoErr(t, err, "other tenant stats")
	reqEqual(t, len(otherStats), 0, "tenant stat isolation")

	// Alert rules and alerts.
	rule := domain.AlertRule{
		ID: newID(t), TenantID: tenant.ID, Name: "High CPU", Category: domain.AlertCategoryResource, Metric: "cpu_percent",
		Comparator: "gt", Threshold: 85, WindowSeconds: 300, EvaluationIntervalSecs: 60, CooldownSeconds: 300,
		Severity: "warning", Enabled: true, Params: `{}`, CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	reqNoErr(t, st.Alerts().CreateAlertRule(ctx, scope, rule), "create alert rule")
	_, err = st.Alerts().GetAlertRule(ctx, otherScope, rule.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant rule")
	rule.Threshold = 90
	rule.UpdatedAt = now.Add(time.Minute)
	reqNoErr(t, st.Alerts().UpdateAlertRule(ctx, scope, rule), "update rule")
	reqCode(t, st.Alerts().UpdateAlertRule(ctx, scope, rule), domain.ProblemConflict, "stale rule")

	alert := domain.Alert{
		ID: newID(t), TenantID: tenant.ID, RuleID: string(rule.ID), ServerID: &refs.ServerID, Fingerprint: "rule:fp-1",
		Severity: "warning", Status: "firing", Summary: "CPU high", Details: `{"value":91}`, StartsAt: now, LastEvaluatedAt: now,
	}
	reqNoErr(t, st.Alerts().CreateAlert(ctx, scope, alert), "create alert")
	found, err := st.Alerts().FindOpenAlertByFingerprint(ctx, scope, alert.Fingerprint)
	reqNoErr(t, err, "find open alert")
	reqEqual(t, found.ID, alert.ID, "open alert id")
	unread, err := st.Alerts().CountUnreadAlerts(ctx, scope, admin.ID)
	reqNoErr(t, err, "unread count")
	reqEqual(t, unread, 1, "unread initial")
	reqNoErr(t, st.Alerts().UpsertAlertUserState(ctx, scope, domain.AlertUserState{TenantID: tenant.ID, AlertID: alert.ID, AdministratorID: admin.ID, ReadAt: &now}), "mark read")
	unread, err = st.Alerts().CountUnreadAlerts(ctx, scope, admin.ID)
	reqNoErr(t, err, "unread after read")
	reqEqual(t, unread, 0, "unread after read count")
	listed, err := st.Alerts().ListAlertsForAdmin(ctx, scope, admin.ID, store.AlertFilter{Limit: 10})
	reqNoErr(t, err, "list alerts for admin")
	reqEqual(t, len(listed), 1, "listed alert count")
	reqEqual(t, listed[0].Read, true, "listed alert read state")
	alert.Status = "resolved"
	resolvedAt := now.Add(2 * time.Minute)
	alert.ResolvedAt = &resolvedAt
	reqNoErr(t, st.Alerts().UpdateAlert(ctx, scope, alert), "resolve alert")
	deleted, err := st.Alerts().DeleteOldResolvedAlerts(ctx, scope, now.Add(time.Hour))
	reqNoErr(t, err, "delete old resolved alerts")
	reqEqual(t, deleted, int64(1), "deleted resolved count")

	// Operation templates.
	tmpl := domain.OperationTemplate{ID: newID(t), TenantID: tenant.ID, Name: "Restart edge", Description: "typed", OperationType: "instance.restart", Parameters: `{}`, RequiresConfirmation: true, CreatedAt: now, UpdatedAt: now, Version: 1}
	reqNoErr(t, st.Templates().CreateOperationTemplate(ctx, scope, tmpl), "create op template")
	tmpl.Description = "updated"
	tmpl.UpdatedAt = now.Add(time.Minute)
	reqNoErr(t, st.Templates().UpdateOperationTemplate(ctx, scope, tmpl), "update op template")
	reqCode(t, st.Templates().UpdateOperationTemplate(ctx, scope, tmpl), domain.ProblemConflict, "stale op template")
	reqNoErr(t, st.Templates().DeleteOperationTemplate(ctx, scope, tmpl.ID), "delete op template")

	// Metrics.
	metric := domain.MonitoringMetric{ID: newID(t), TenantID: &tenant.ID, ServerID: &refs.ServerID, MetricName: "cpu_percent", Labels: `{}`, TS: now, Value: 12.5, Granularity: "raw", CreatedAt: now}
	reqNoErr(t, st.Monitoring().InsertMetrics(ctx, scope, []domain.MonitoringMetric{metric}), "insert metric")
	metrics, err := st.Monitoring().QueryMetrics(ctx, scope, store.MetricFilter{ServerID: &refs.ServerID, MetricNames: []string{"cpu_percent"}, From: ptr(now.Add(-time.Minute)), To: ptr(now.Add(time.Minute))})
	reqNoErr(t, err, "query metrics")
	reqEqual(t, len(metrics), 1, "metric count")
	names, err := st.Monitoring().ListMetricNames(ctx, scope, &refs.ServerID)
	reqNoErr(t, err, "metric names")
	reqEqual(t, len(names), 1, "metric name count")
	latest, err := st.Monitoring().LatestMetricTime(ctx, scope, &refs.ServerID)
	reqNoErr(t, err, "latest metric")
	if latest == nil || !latest.Equal(now) {
		t.Fatalf("latest metric=%v", latest)
	}
	removed, err := st.Monitoring().DeleteMetricsBefore(ctx, scope, now.Add(time.Minute))
	reqNoErr(t, err, "delete metrics before")
	reqEqual(t, removed, int64(1), "removed metric count")

	// Backups and restore operations.
	backup := domain.Backup{
		ID: newID(t), TenantID: tenant.ID, Scope: "control_plane", Status: "completed", Storage: "local_cp", Location: "backup.enc",
		Encryption: "aes-256-gcm", KeyFingerprint: strings.Repeat("cd", 32), ManifestSHA256: strings.Repeat("ef", 32),
		SizeBytes: 1024, SchemaVersion: 8, PlatformVersion: "0.9.0-m9", CreatedAt: now,
	}
	reqNoErr(t, st.Backups().CreateBackup(ctx, scope, backup), "create backup")
	gotBackup, err := st.Backups().GetBackup(ctx, scope, backup.ID)
	reqNoErr(t, err, "get backup")
	reqEqual(t, gotBackup.Scope, "control_plane", "backup scope")
	_, err = st.Backups().GetBackup(ctx, otherScope, backup.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant backup")
	verifiedAt := now.Add(time.Minute)
	backup.Status = "verified"
	backup.VerifiedAt = &verifiedAt
	reqNoErr(t, st.Backups().UpdateBackup(ctx, scope, backup), "update backup")
	backups, err := st.Backups().ListBackups(ctx, scope, store.BackupFilter{Limit: 10})
	reqNoErr(t, err, "list backups")
	reqEqual(t, len(backups), 1, "backup count")
	restore := domain.RestoreOperation{ID: newID(t), TenantID: tenant.ID, BackupID: backup.ID, TargetServerID: refs.ServerID, Status: "planned", Plan: `{}`, Result: `{}`, StartedAt: &now}
	reqNoErr(t, st.Backups().CreateRestoreOperation(ctx, scope, restore), "create restore op")
	restore.Status = "succeeded"
	completed := now.Add(2 * time.Minute)
	restore.CompletedAt = &completed
	reqNoErr(t, st.Backups().UpdateRestoreOperation(ctx, scope, restore), "update restore op")
	gotRestore, err := st.Backups().GetRestoreOperation(ctx, scope, restore.ID)
	reqNoErr(t, err, "get restore op")
	reqEqual(t, gotRestore.Status, "succeeded", "restore status")
	restores, err := st.Backups().ListRestoreOperations(ctx, scope, store.RestoreFilter{Limit: 10})
	reqNoErr(t, err, "list restore ops")
	reqEqual(t, len(restores), 1, "restore count")

	// Scheduled jobs.
	nextRun := now
	job := domain.ScheduledJob{ID: newID(t), TenantID: &tenant.ID, Name: "hourly-alert", Kind: "alert_eval", ScheduleCron: "0 * * * *", Timezone: "UTC", Enabled: true, Payload: `{}`, NextRunAt: &nextRun, CreatedAt: now, UpdatedAt: now, Version: 1}
	reqNoErr(t, st.Jobs().CreateScheduledJob(ctx, scope, job), "create job")
	due, err := st.Jobs().ListDueScheduledJobs(ctx, now, 10)
	reqNoErr(t, err, "list due jobs")
	reqEqual(t, len(due), 1, "due job count")
	leased, err := st.Jobs().TryLeaseScheduledJob(ctx, job.ID, "worker-1", now, now.Add(time.Minute))
	reqNoErr(t, err, "lease job")
	reqEqual(t, leased, true, "job leased")
	leasedAgain, err := st.Jobs().TryLeaseScheduledJob(ctx, job.ID, "worker-2", now, now.Add(time.Minute))
	reqNoErr(t, err, "lease job again")
	reqEqual(t, leasedAgain, false, "job lease prevents duplicate")
	next := now.Add(time.Hour)
	reqNoErr(t, st.Jobs().CompleteScheduledJob(ctx, job.ID, "worker-1", now, &next, "succeeded"), "complete job")
	gotJob, err := st.Jobs().GetScheduledJob(ctx, scope, job.ID)
	reqNoErr(t, err, "get job")
	if gotJob.LastStatus == nil || *gotJob.LastStatus != "succeeded" || gotJob.LeaseOwner != nil {
		t.Fatalf("completed job=%+v", gotJob)
	}
	_, err = st.Jobs().GetScheduledJob(ctx, otherScope, job.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant job")

	// Search queries.
	users, err := st.Search().SearchUsers(ctx, scope, "user-", 10)
	reqNoErr(t, err, "search users")
	if len(users) == 0 {
		t.Fatal("expected seeded user in search")
	}
	searchUsersOther, err := st.Search().SearchUsers(ctx, otherScope, "user-", 10)
	reqNoErr(t, err, "search users other tenant")
	reqEqual(t, len(searchUsersOther), 0, "search tenant isolation")
	instances, err := st.Search().SearchInstances(ctx, scope, "inst", 10)
	reqNoErr(t, err, "search instances")
	_ = instances
	_, err = st.Search().SearchSubscriptions(ctx, scope, "a1b2", 10)
	reqNoErr(t, err, "search subscriptions")
	_, err = st.Search().SearchOperations(ctx, scope, "core", 10)
	reqNoErr(t, err, "search operations")
	_, err = st.Search().SearchAudit(ctx, scope, "m9", 10)
	reqNoErr(t, err, "search audit")
}

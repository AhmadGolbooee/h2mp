package app

import (
	"context"
	"time"

	"h2mp.local/h2mp/internal/config"
	"h2mp.local/h2mp/internal/domain"
)

// runRetention applies confirmed retention defaults to metrics, alerts,
// backups, audit/security events and usage rollups. Failures are returned and
// are never silently treated as success.
func (s *Service) runRetention(ctx context.Context, tenantID domain.ID, scope domain.TenantScope, now time.Time) error {
	tenant, err := s.store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return err
	}
	settings := s.tenantSystemSettings(tenant)
	if _, err := s.store.Monitoring().DeleteMetricsBefore(ctx, scope, now.AddDate(0, 0, -settings.MetricsRetentionDays)); err != nil {
		return err
	}
	if _, err := s.store.Alerts().DeleteOldResolvedAlerts(ctx, scope, now.AddDate(-1, 0, 0)); err != nil {
		return err
	}
	if err := s.cleanupExpiredBackups(ctx, scope, now); err != nil {
		return err
	}
	policy := config.DefaultRetention()
	generalAuditCutoff := now.AddDate(0, 0, -policy.AuditDays)
	securityAuditCutoff := now.AddDate(0, 0, -policy.SecurityEventDays)
	tenantPruned, err := s.store.Retention().PruneAuditBefore(ctx, &scope, generalAuditCutoff, securityAuditCutoff, now)
	if err != nil {
		return err
	}
	installationPruned, err := s.store.Retention().PruneAuditBefore(ctx, nil, generalAuditCutoff, securityAuditCutoff, now)
	if err != nil {
		return err
	}
	rawCutoff := now.AddDate(0, 0, -policy.RawUsageDays)
	hourlyCutoff := now.AddDate(0, 0, -policy.HourlyUsageDays)
	rollupCutoff := now.AddDate(0, 0, -policy.UsageRollupDays)
	rawPruned, hourlyPruned, rollupsPruned, err := s.store.Retention().PruneUsageBefore(ctx, scope, rawCutoff, hourlyCutoff, rollupCutoff, now)
	if err != nil {
		return err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &tenantID, ActorType: domain.ActorSystem, ActorID: nil,
		Action: "retention.pruned", ResourceType: "retention", ResourceID: nil,
		Outcome: domain.AuditSuccess,
		Metadata: metadataJSON(map[string]any{
			"audit_tenant_pruned": tenantPruned, "audit_installation_pruned": installationPruned,
			"raw_usage_pruned": rawPruned, "hourly_usage_pruned": hourlyPruned, "usage_rollups_pruned": rollupsPruned,
			"general_audit_days": policy.AuditDays, "security_audit_days": policy.SecurityEventDays,
			"raw_usage_days": policy.RawUsageDays, "hourly_usage_days": policy.HourlyUsageDays, "usage_rollup_days": policy.UsageRollupDays,
		}),
	})
	return nil
}

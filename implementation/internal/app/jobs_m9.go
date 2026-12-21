package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/schedule"
	"h2mp.local/h2mp/internal/store"
)

type OperationTemplateInput struct {
	Name                 string
	Description          string
	OperationType        string
	Parameters           json.RawMessage
	RequiresConfirmation *bool
	ExpectedVersion      *domain.Version
}

func (s *Service) CreateOperationTemplate(ctx context.Context, principal *Principal, input OperationTemplateInput) (domain.OperationTemplate, error) {
	if err := s.Authorize(ctx, principal, "operations:write"); err != nil {
		return domain.OperationTemplate{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.OperationTemplate{}, err
	}
	id, err := s.nextID()
	if err != nil {
		return domain.OperationTemplate{}, err
	}
	now := s.now()
	requires := true
	if input.RequiresConfirmation != nil {
		requires = *input.RequiresConfirmation
	}
	params := "{}"
	if len(input.Parameters) > 0 && json.Valid(input.Parameters) {
		params = string(input.Parameters)
	}
	tmpl := domain.OperationTemplate{
		ID: id, TenantID: principal.TenantID, Name: strings.TrimSpace(input.Name), Description: strings.TrimSpace(input.Description),
		OperationType: strings.TrimSpace(input.OperationType), Parameters: params, RequiresConfirmation: requires,
		CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	if err := tmpl.Validate(); err != nil {
		return domain.OperationTemplate{}, err
	}
	if err := s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Templates().CreateOperationTemplate(ctx, scope, tmpl); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "operation_template.created", ResourceType: "operation_template", ResourceID: stringPtr(string(tmpl.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"name": tmpl.Name, "operation_type": tmpl.OperationType}),
		})
		return err
	}); err != nil {
		return domain.OperationTemplate{}, err
	}
	return tmpl, nil
}

func (s *Service) ListOperationTemplates(ctx context.Context, principal *Principal, limit int) ([]domain.OperationTemplate, error) {
	if err := s.Authorize(ctx, principal, "operations:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	items, err := s.store.Templates().ListOperationTemplates(ctx, scope, limit)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []domain.OperationTemplate{}
	}
	return items, nil
}

func (s *Service) GetOperationTemplate(ctx context.Context, principal *Principal, id domain.ID) (domain.OperationTemplate, error) {
	if err := s.Authorize(ctx, principal, "operations:read"); err != nil {
		return domain.OperationTemplate{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.OperationTemplate{}, err
	}
	return s.store.Templates().GetOperationTemplate(ctx, scope, id)
}

func (s *Service) UpdateOperationTemplate(ctx context.Context, principal *Principal, id domain.ID, input OperationTemplateInput) (domain.OperationTemplate, error) {
	if err := s.Authorize(ctx, principal, "operations:write"); err != nil {
		return domain.OperationTemplate{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.OperationTemplate{}, err
	}
	var out domain.OperationTemplate
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		tmpl, err := tx.Templates().GetOperationTemplate(ctx, scope, id)
		if err != nil {
			return err
		}
		if input.ExpectedVersion != nil && tmpl.Version != *input.ExpectedVersion {
			return domain.NewError(domain.ProblemPreconditionFailed, "operation template version conflict")
		}
		if input.Name != "" {
			tmpl.Name = strings.TrimSpace(input.Name)
		}
		if input.Description != "" {
			tmpl.Description = strings.TrimSpace(input.Description)
		}
		if input.OperationType != "" {
			tmpl.OperationType = strings.TrimSpace(input.OperationType)
		}
		if len(input.Parameters) > 0 && json.Valid(input.Parameters) {
			tmpl.Parameters = string(input.Parameters)
		}
		if input.RequiresConfirmation != nil {
			tmpl.RequiresConfirmation = *input.RequiresConfirmation
		}
		tmpl.UpdatedAt = s.now()
		if err := tmpl.Validate(); err != nil {
			return err
		}
		if err := tx.Templates().UpdateOperationTemplate(ctx, scope, tmpl); err != nil {
			return err
		}
		tmpl.Version++
		out = tmpl
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "operation_template.updated", ResourceType: "operation_template", ResourceID: stringPtr(string(tmpl.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"name": tmpl.Name, "version": tmpl.Version}),
		})
		return err
	})
	return out, err
}

func (s *Service) DeleteOperationTemplate(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "operations:write"); err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	return s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Templates().DeleteOperationTemplate(ctx, scope, id); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "operation_template.deleted", ResourceType: "operation_template", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
}

// --- instance bulk operations ---

type BulkInstanceInput struct {
	Action      string
	InstanceIDs []string
}

type BulkInstanceItemResult struct {
	ID          string `json:"id"`
	OK          bool   `json:"ok"`
	Error       string `json:"error,omitempty"`
	Code        string `json:"code,omitempty"`
	Status      string `json:"status,omitempty"`
	OperationID string `json:"operation_id,omitempty"`
}

type BulkInstanceResult struct {
	Action string                   `json:"action"`
	DryRun bool                     `json:"dry_run"`
	Total  int                      `json:"total"`
	Items  []BulkInstanceItemResult `json:"items"`
}

func parseBulkInstanceIDs(raw []string) ([]domain.ID, error) {
	if len(raw) == 0 || len(raw) > 100 {
		return nil, domain.ValidationError("instance_ids", "must contain 1-100 instance ids")
	}
	out := make([]domain.ID, 0, len(raw))
	seen := map[domain.ID]bool{}
	for _, value := range raw {
		id, err := domain.ParseID(strings.TrimSpace(value))
		if err != nil {
			return nil, domain.ValidationError("instance_ids", "invalid instance id")
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

func (s *Service) bulkInstancePreview(ctx context.Context, principal *Principal, input BulkInstanceInput) (BulkInstanceResult, []domain.ID, error) {
	result := BulkInstanceResult{Action: strings.TrimSpace(input.Action), Items: []BulkInstanceItemResult{}}
	if err := s.Authorize(ctx, principal, "instance:operate"); err != nil {
		return result, nil, err
	}
	switch result.Action {
	case "start", "stop", "restart":
	default:
		return result, nil, domain.ValidationError("action", "supported actions are start, stop, restart")
	}
	ids, err := parseBulkInstanceIDs(input.InstanceIDs)
	if err != nil {
		return result, nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return result, nil, err
	}
	result.Total = len(ids)
	for _, id := range ids {
		item := BulkInstanceItemResult{ID: string(id), OK: true}
		inst, err := s.store.Instances().Get(ctx, scope, id)
		if err != nil {
			item.OK = false
			item.Code = string(domain.CodeOf(err))
			item.Error = "instance not found"
		} else {
			item.Status = string(inst.Status)
			if inst.Status == domain.InstanceDecommissioned {
				item.OK = false
				item.Code = "conflict"
				item.Error = "instance is decommissioned"
			}
		}
		result.Items = append(result.Items, item)
	}
	return result, ids, nil
}

func (s *Service) PreviewBulkInstances(ctx context.Context, principal *Principal, input BulkInstanceInput) (BulkInstanceResult, error) {
	result, _, err := s.bulkInstancePreview(ctx, principal, input)
	result.DryRun = true
	return result, err
}

func (s *Service) ExecuteBulkInstances(ctx context.Context, principal *Principal, input BulkInstanceInput) (BulkInstanceResult, error) {
	result, ids, err := s.bulkInstancePreview(ctx, principal, input)
	if err != nil {
		return result, err
	}
	for i, id := range ids {
		if !result.Items[i].OK {
			continue
		}
		key := fmt.Sprintf("bulk-%s-%s-%d", result.Action, id, s.now().UnixNano())
		task, actionErr := s.InstanceAction(ctx, principal, id, result.Action, &key)
		if actionErr != nil {
			result.Items[i].OK = false
			result.Items[i].Code = string(domain.CodeOf(actionErr))
			result.Items[i].Error = userSafeError(actionErr)
		} else {
			result.Items[i].OperationID = string(task.ID)
		}
	}
	return result, nil
}

// --- scheduled jobs ---

type ScheduledJobInput struct {
	Name            string
	Kind            string
	ScheduleCron    string
	Timezone        string
	Enabled         *bool
	Payload         json.RawMessage
	ExpectedVersion *domain.Version
}

func validateScheduledJobInput(input ScheduledJobInput, now time.Time) (domain.ScheduledJob, string, error) {
	return domain.ScheduledJob{}, "", nil
}

func (s *Service) CreateScheduledJob(ctx context.Context, principal *Principal, input ScheduledJobInput) (domain.ScheduledJob, error) {
	if err := s.Authorize(ctx, principal, "job:write"); err != nil {
		return domain.ScheduledJob{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.ScheduledJob{}, err
	}
	kind := strings.ToLower(strings.TrimSpace(input.Kind))
	if !domain.ValidScheduledJobKind(kind) {
		return domain.ScheduledJob{}, domain.ValidationError("kind", "unsupported scheduled job kind")
	}
	if kind == "update_check" || kind == "cert_renew" {
		return domain.ScheduledJob{}, domain.ValidationError("kind", "job kind is not enabled in M9")
	}
	expr := strings.TrimSpace(input.ScheduleCron)
	if _, err := schedule.Parse(expr); err != nil {
		return domain.ScheduledJob{}, domain.ValidationError("schedule_cron", "%v", err)
	}
	tz := strings.TrimSpace(input.Timezone)
	if tz == "" {
		tz = "UTC"
	}
	loc, err := schedule.ValidateTimezone(tz)
	if err != nil {
		return domain.ScheduledJob{}, domain.ValidationError("timezone", "%v", err)
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\x00\r\n") {
		return domain.ScheduledJob{}, domain.ValidationError("name", "must be non-empty up to 100 characters")
	}
	payload := "{}"
	if len(input.Payload) > 0 {
		if len(input.Payload) > 8192 || !json.Valid(input.Payload) {
			return domain.ScheduledJob{}, domain.ValidationError("payload", "must be valid JSON up to 8 KiB")
		}
		payload = string(input.Payload)
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	id, err := s.nextID()
	if err != nil {
		return domain.ScheduledJob{}, err
	}
	now := s.now()
	next, err := schedule.Next(expr, loc, now)
	if err != nil {
		return domain.ScheduledJob{}, domain.ValidationError("schedule_cron", "%v", err)
	}
	tenantID := principal.TenantID
	job := domain.ScheduledJob{
		ID: id, TenantID: &tenantID, Name: name, Kind: kind, ScheduleCron: expr, Timezone: tz, Enabled: enabled,
		Payload: payload, NextRunAt: &next, CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	if err := s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Jobs().CreateScheduledJob(ctx, scope, job); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "scheduled_job.created", ResourceType: "scheduled_job", ResourceID: stringPtr(string(job.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"name": job.Name, "kind": job.Kind, "schedule_cron": job.ScheduleCron, "timezone": job.Timezone, "enabled": job.Enabled}),
		})
		return err
	}); err != nil {
		return domain.ScheduledJob{}, err
	}
	return job, nil
}

func (s *Service) ListScheduledJobs(ctx context.Context, principal *Principal, limit int) ([]domain.ScheduledJob, error) {
	if err := s.Authorize(ctx, principal, "job:read"); err != nil {
		return nil, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return nil, err
	}
	items, err := s.store.Jobs().ListScheduledJobs(ctx, scope, limit)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []domain.ScheduledJob{}
	}
	return items, nil
}

func (s *Service) GetScheduledJob(ctx context.Context, principal *Principal, id domain.ID) (domain.ScheduledJob, error) {
	if err := s.Authorize(ctx, principal, "job:read"); err != nil {
		return domain.ScheduledJob{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.ScheduledJob{}, err
	}
	return s.store.Jobs().GetScheduledJob(ctx, scope, id)
}

func (s *Service) UpdateScheduledJob(ctx context.Context, principal *Principal, id domain.ID, input ScheduledJobInput) (domain.ScheduledJob, error) {
	if err := s.Authorize(ctx, principal, "job:write"); err != nil {
		return domain.ScheduledJob{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.ScheduledJob{}, err
	}
	var out domain.ScheduledJob
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		job, err := tx.Jobs().GetScheduledJob(ctx, scope, id)
		if err != nil {
			return err
		}
		if input.ExpectedVersion != nil && job.Version != *input.ExpectedVersion {
			return domain.NewError(domain.ProblemPreconditionFailed, "scheduled job version conflict")
		}
		if input.Name != "" {
			job.Name = strings.TrimSpace(input.Name)
		}
		if input.Kind != "" {
			kind := strings.ToLower(strings.TrimSpace(input.Kind))
			if !domain.ValidScheduledJobKind(kind) {
				return domain.ValidationError("kind", "unsupported scheduled job kind")
			}
			job.Kind = kind
		}
		if input.ScheduleCron != "" {
			job.ScheduleCron = strings.TrimSpace(input.ScheduleCron)
		}
		if input.Timezone != "" {
			job.Timezone = strings.TrimSpace(input.Timezone)
		}
		if len(input.Payload) > 0 {
			if len(input.Payload) > 8192 || !json.Valid(input.Payload) {
				return domain.ValidationError("payload", "must be valid JSON up to 8 KiB")
			}
			job.Payload = string(input.Payload)
		}
		if input.Enabled != nil {
			job.Enabled = *input.Enabled
		}
		if _, err := schedule.Parse(job.ScheduleCron); err != nil {
			return domain.ValidationError("schedule_cron", "%v", err)
		}
		loc, err := schedule.ValidateTimezone(job.Timezone)
		if err != nil {
			return domain.ValidationError("timezone", "%v", err)
		}
		now := s.now()
		next, err := schedule.Next(job.ScheduleCron, loc, now)
		if err != nil {
			return domain.ValidationError("schedule_cron", "%v", err)
		}
		job.NextRunAt = &next
		job.UpdatedAt = now
		if err := tx.Jobs().UpdateScheduledJob(ctx, scope, job); err != nil {
			return err
		}
		job.Version++
		out = job
		_, err = s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "scheduled_job.updated", ResourceType: "scheduled_job", ResourceID: stringPtr(string(job.ID)),
			Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"name": job.Name, "enabled": job.Enabled, "next_run_at": next.UTC().Format(time.RFC3339), "version": job.Version}),
		})
		return err
	})
	return out, err
}

func (s *Service) DeleteScheduledJob(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "job:write"); err != nil {
		return err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return err
	}
	return s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Jobs().DeleteScheduledJob(ctx, scope, id); err != nil {
			return err
		}
		_, err := s.auditTx(ctx, tx, domain.AuditAppend{
			TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
			Action: "scheduled_job.deleted", ResourceType: "scheduled_job", ResourceID: stringPtr(string(id)),
			Outcome: domain.AuditSuccess, Metadata: `{}`,
		})
		return err
	})
}

func (s *Service) executeScheduledJob(ctx context.Context, job domain.ScheduledJob) error {
	if job.TenantID == nil {
		return domain.ValidationError("tenant_id", "tenant scheduled job required")
	}
	tenantID := *job.TenantID
	scope, err := domain.NewTenantScope(tenantID)
	if err != nil {
		return err
	}
	switch job.Kind {
	case "alert_eval":
		_, err = s.EvaluateAlertsForTenant(ctx, tenantID)
	case "quota_sweep", "expiry_sweep":
		_, err = s.SweepAccounting(ctx)
	case "health_check":
		_, err = s.collectLocalMetrics(ctx, scope)
	case "backup":
		err = s.runScheduledBackup(ctx, tenantID)
	case "retention":
		tenant, terr := s.store.Tenants().Get(ctx, tenantID)
		if terr != nil {
			return terr
		}
		settings := s.tenantSystemSettings(tenant)
		now := s.now()
		_, err = s.store.Monitoring().DeleteMetricsBefore(ctx, scope, now.AddDate(0, 0, -settings.MetricsRetentionDays))
		if err == nil {
			_, err = s.store.Alerts().DeleteOldResolvedAlerts(ctx, scope, now.AddDate(-1, 0, 0))
		}
		if err == nil {
			err = s.cleanupExpiredBackups(ctx, scope, now)
		}
	default:
		return domain.ValidationError("kind", "unsupported scheduled job kind")
	}
	return err
}

func (s *Service) RunScheduledJobNow(ctx context.Context, principal *Principal, id domain.ID, dryRun bool) (domain.ScheduledJob, error) {
	if err := s.Authorize(ctx, principal, "job:write"); err != nil {
		return domain.ScheduledJob{}, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return domain.ScheduledJob{}, err
	}
	job, err := s.store.Jobs().GetScheduledJob(ctx, scope, id)
	if err != nil {
		return domain.ScheduledJob{}, err
	}
	if dryRun {
		loc, err := schedule.ValidateTimezone(job.Timezone)
		if err != nil {
			return domain.ScheduledJob{}, err
		}
		next, err := schedule.Next(job.ScheduleCron, loc, s.now())
		if err != nil {
			return domain.ScheduledJob{}, err
		}
		job.NextRunAt = &next
		return job, nil
	}
	now := s.now()
	owner := "manual:" + string(id)
	leased, err := s.store.Jobs().TryLeaseScheduledJob(ctx, id, owner, now, now.Add(5*time.Minute))
	if err != nil {
		return domain.ScheduledJob{}, err
	}
	if !leased {
		return domain.ScheduledJob{}, domain.ConflictError("scheduled job is currently leased")
	}
	runErr := s.executeScheduledJob(ctx, job)
	status := "succeeded"
	if runErr != nil {
		status = "failed"
	}
	loc, _ := schedule.ValidateTimezone(job.Timezone)
	next, _ := schedule.Next(job.ScheduleCron, loc, now)
	if err := s.store.Jobs().CompleteScheduledJob(ctx, id, owner, now, &next, status); err != nil {
		return domain.ScheduledJob{}, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "scheduled_job.run", ResourceType: "scheduled_job", ResourceID: stringPtr(string(id)),
		Outcome: domain.AuditSuccess, Metadata: metadataJSON(map[string]any{"kind": job.Kind, "status": status}),
	})
	updated, err := s.store.Jobs().GetScheduledJob(ctx, scope, id)
	if runErr != nil {
		return updated, domain.NewError(domain.ProblemInternalError, "scheduled job execution failed")
	}
	return updated, err
}

// RunDueScheduledJobs leases and executes due jobs; bounded per call.
func (s *Service) RunDueScheduledJobs(ctx context.Context, workerID string) (int, error) {
	if workerID == "" {
		workerID = "worker"
	}
	now := s.now()
	jobs, err := s.store.Jobs().ListDueScheduledJobs(ctx, now, 20)
	if err != nil {
		return 0, err
	}
	executed := 0
	for _, job := range jobs {
		leased, err := s.store.Jobs().TryLeaseScheduledJob(ctx, job.ID, workerID, now, now.Add(2*time.Minute))
		if err != nil || !leased {
			continue
		}
		runErr := s.executeScheduledJob(ctx, job)
		status := "succeeded"
		if runErr != nil {
			status = "failed"
		}
		loc, _ := schedule.ValidateTimezone(job.Timezone)
		next, _ := schedule.Next(job.ScheduleCron, loc, now)
		_ = s.store.Jobs().CompleteScheduledJob(ctx, job.ID, workerID, now, &next, status)
		executed++
	}
	return executed, nil
}

// EnsureDefaultScheduledJobs seeds safe maintenance jobs for a tenant.
func (s *Service) EnsureDefaultScheduledJobs(ctx context.Context, tenantID domain.ID) error {
	scope, err := domain.NewTenantScope(tenantID)
	if err != nil {
		return err
	}
	tenant, err := s.store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return err
	}
	settings := s.tenantSystemSettings(tenant)
	now := s.now()
	defaults := []struct {
		name, kind, cron, tz string
	}{
		{"alert-evaluation", "alert_eval", "*/5 * * * *", "UTC"},
		{"quota-sweep", "quota_sweep", "*/5 * * * *", "UTC"},
		{"expiry-sweep", "expiry_sweep", "*/5 * * * *", "UTC"},
		{"health-check", "health_check", "*/2 * * * *", "UTC"},
		{"retention", "retention", "0 3 * * *", "UTC"},
	}
	if settings.BackupScheduleCron != "" {
		defaults = append(defaults, struct{ name, kind, cron, tz string }{"scheduled-backup", "backup", settings.BackupScheduleCron, "UTC"})
	}
	for _, def := range defaults {
		if _, err := s.store.Jobs().GetScheduledJobByName(ctx, scope, def.name); err == nil {
			continue
		}
		id, err := s.nextID()
		if err != nil {
			return err
		}
		loc, err := schedule.ValidateTimezone(def.tz)
		if err != nil {
			return err
		}
		next, err := schedule.Next(def.cron, loc, now)
		if err != nil {
			return err
		}
		job := domain.ScheduledJob{
			ID: id, TenantID: &tenantID, Name: def.name, Kind: def.kind, ScheduleCron: def.cron, Timezone: def.tz,
			Enabled: true, Payload: "{}", NextRunAt: &next, CreatedAt: now, UpdatedAt: now, Version: 1,
		}
		if err := s.store.Jobs().CreateScheduledJob(ctx, scope, job); err != nil && !domain.IsCode(err, domain.ProblemConflict) {
			return err
		}
	}
	return nil
}

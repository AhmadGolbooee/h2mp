package domain

import (
	"encoding/json"
	"strings"
	"time"
)

// AdminPreference stores per-administrator dashboard layout and refresh
// preferences. It never contains secrets.
type AdminPreference struct {
	AdministratorID ID        `json:"administrator_id"`
	TenantID        ID        `json:"tenant_id"`
	Dashboard       string    `json:"dashboard"`
	RefreshSeconds  int       `json:"refresh_seconds"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (p AdminPreference) Validate() error {
	if err := p.AdministratorID.Validate("administrator_id"); err != nil {
		return err
	}
	if err := p.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if len(p.Dashboard) > 65536 || !json.Valid([]byte(p.Dashboard)) {
		return ValidationError("dashboard", "must be valid JSON up to 64 KiB")
	}
	if p.RefreshSeconds < 5 || p.RefreshSeconds > 600 {
		return ValidationError("refresh_seconds", "must be between 5 and 600")
	}
	if p.UpdatedAt.IsZero() {
		return ValidationError("updated_at", "must be set")
	}
	return nil
}

// SavedView resource allowlist.
var savedViewResources = map[string]bool{
	"users": true, "subscriptions": true, "instances": true, "operations": true,
	"audit": true, "alerts": true, "backups": true, "metrics": true, "traffic": true,
}

func ValidSavedViewResource(resource string) bool { return savedViewResources[resource] }

type SavedView struct {
	ID              ID        `json:"id"`
	TenantID        ID        `json:"tenant_id"`
	AdministratorID ID        `json:"administrator_id"`
	Resource        string    `json:"resource"`
	Name            string    `json:"name"`
	Filters         string    `json:"filters"`
	Sort            string    `json:"sort"`
	Columns         string    `json:"columns"`
	PageSize        int       `json:"page_size"`
	IsDefault       bool      `json:"is_default"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (v SavedView) Validate() error {
	if err := v.ID.Validate("id"); err != nil {
		return err
	}
	if err := v.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := v.AdministratorID.Validate("administrator_id"); err != nil {
		return err
	}
	if !ValidSavedViewResource(v.Resource) {
		return ValidationError("resource", "unsupported saved view resource")
	}
	name := strings.TrimSpace(v.Name)
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\x00\r\n") {
		return ValidationError("name", "must be non-empty up to 100 characters")
	}
	if len(v.Filters) > 16384 || !json.Valid([]byte(v.Filters)) {
		return ValidationError("filters", "must be valid JSON up to 16 KiB")
	}
	if len(v.Columns) > 16384 || !json.Valid([]byte(v.Columns)) {
		return ValidationError("columns", "must be valid JSON up to 16 KiB")
	}
	if len(v.Sort) > 128 || strings.ContainsAny(v.Sort, "\x00\r\n") {
		return ValidationError("sort", "invalid sort value")
	}
	if v.PageSize < 1 || v.PageSize > 200 {
		return ValidationError("page_size", "must be between 1 and 200")
	}
	if v.CreatedAt.IsZero() || v.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	return nil
}

type UserGroup struct {
	ID          ID        `json:"id"`
	TenantID    ID        `json:"tenant_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Version     Version   `json:"version"`
}

func (g UserGroup) Validate() error {
	if err := g.ID.Validate("id"); err != nil {
		return err
	}
	if err := g.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	name := strings.TrimSpace(g.Name)
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\x00\r\n") {
		return ValidationError("name", "must be non-empty up to 100 characters")
	}
	if len(g.Description) > 500 || strings.ContainsAny(g.Description, "\x00\r\n") {
		return ValidationError("description", "must be up to 500 characters without control characters")
	}
	if g.CreatedAt.IsZero() || g.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	if g.Version == 0 {
		return ValidationError("version", "must be >= 1")
	}
	return nil
}

type UserNote struct {
	ID        ID        `json:"id"`
	TenantID  ID        `json:"tenant_id"`
	UserID    ID        `json:"user_id"`
	AuthorID  ID        `json:"author_id"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Version   Version   `json:"version"`
}

func (n UserNote) Validate() error {
	if err := n.ID.Validate("id"); err != nil {
		return err
	}
	if err := n.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if err := n.UserID.Validate("user_id"); err != nil {
		return err
	}
	if err := n.AuthorID.Validate("author_id"); err != nil {
		return err
	}
	body := strings.TrimSpace(n.Body)
	if body == "" || len(body) > 4000 {
		return ValidationError("body", "must be non-empty up to 4000 characters")
	}
	if strings.ContainsRune(n.Body, 0) {
		return ValidationError("body", "contains invalid characters")
	}
	if n.CreatedAt.IsZero() || n.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	if n.Version == 0 {
		return ValidationError("version", "must be >= 1")
	}
	return nil
}

// PlanQuota describes a quota template applied by a subscription plan.
type PlanQuota struct {
	Period      string `json:"period"`
	LimitBytes  int64  `json:"limit_bytes"`
	ResetAnchor string `json:"reset_anchor"`
	Action      string `json:"action"`
	Enabled     bool   `json:"enabled"`
}

type SubscriptionPlan struct {
	ID              ID          `json:"id"`
	TenantID        ID          `json:"tenant_id"`
	Name            string      `json:"name"`
	Description     string      `json:"description"`
	AccessProfileID ID          `json:"access_profile_id"`
	Formats         []string    `json:"formats"`
	ExpiresInDays   *int        `json:"expires_in_days,omitempty"`
	Quotas          []PlanQuota `json:"quotas"`
	CreatedAt       time.Time   `json:"created_at"`
	UpdatedAt       time.Time   `json:"updated_at"`
	Version         Version     `json:"version"`
}

func (p SubscriptionPlan) Validate() error {
	if err := p.ID.Validate("id"); err != nil {
		return err
	}
	if err := p.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	name := strings.TrimSpace(p.Name)
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\x00\r\n") {
		return ValidationError("name", "must be non-empty up to 100 characters")
	}
	if len(p.Description) > 500 || strings.ContainsAny(p.Description, "\x00\r\n") {
		return ValidationError("description", "invalid description")
	}
	if err := p.AccessProfileID.Validate("access_profile_id"); err != nil {
		return err
	}
	if _, err := SubscriptionFormatsJSON(p.Formats, false); err != nil {
		return err
	}
	if p.ExpiresInDays != nil && (*p.ExpiresInDays < 1 || *p.ExpiresInDays > 36500) {
		return ValidationError("expires_in_days", "must be between 1 and 36500")
	}
	if len(p.Quotas) > 32 {
		return ValidationError("quotas", "too many quota templates")
	}
	for i, q := range p.Quotas {
		if !validPlanPeriod(q.Period) {
			return ValidationError("quotas", "invalid period at index %d", i)
		}
		if q.LimitBytes < 0 {
			return ValidationError("quotas", "limit_bytes must be non-negative at index %d", i)
		}
		if _, err := ParseResetAnchor(q.ResetAnchor); err != nil {
			return ValidationError("quotas", "invalid reset_anchor at index %d", i)
		}
		if q.Action != string(QuotaActionDisable) && q.Action != string(QuotaActionBlockAuth) && q.Action != string(QuotaActionNotifyOnly) {
			return ValidationError("quotas", "invalid action at index %d", i)
		}
	}
	if p.CreatedAt.IsZero() || p.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	if p.Version == 0 {
		return ValidationError("version", "must be >= 1")
	}
	return nil
}

func validPlanPeriod(p string) bool {
	switch p {
	case string(QuotaDaily), string(QuotaWeekly), string(QuotaMonthly), string(QuotaTotal):
		return true
	}
	return false
}

type SubscriptionDeliveryStat struct {
	TenantID       ID        `json:"tenant_id"`
	SubscriptionID ID        `json:"subscription_id"`
	BucketStart    time.Time `json:"bucket_start"`
	Format         string    `json:"format"`
	Outcome        string    `json:"outcome"`
	Count          int64     `json:"count"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func ValidDeliveryFormat(format string) bool {
	switch format {
	case SubscriptionFormatURI, SubscriptionFormatClash, SubscriptionFormatSingBox, SubscriptionFormatJSON,
		SubscriptionFormatXray, SubscriptionFormatSingBoxFull, SubscriptionFormatMihomo, "qr":
		return true
	}
	return false
}

// AlertRule categories and comparators.
const (
	AlertCategoryResource   = "resource"
	AlertCategoryTraffic    = "traffic"
	AlertCategoryQuota      = "quota"
	AlertCategoryExpiry     = "expiry"
	AlertCategoryHealth     = "health"
	AlertCategoryAccounting = "accounting"
	AlertCategoryOperations = "operations"
	AlertCategorySecurity   = "security"
	// AlertCategoryCertificateExpiry drives certificate-expiry watch rules
	// (installer campaign G-5); findings use ListRenewalDue with the rule
	// threshold as a day-count horizon.
	AlertCategoryCertificateExpiry = "certificate_expiry"
)

var alertCategories = map[string]bool{
	AlertCategoryResource: true, AlertCategoryTraffic: true, AlertCategoryQuota: true,
	AlertCategoryExpiry: true, AlertCategoryHealth: true, AlertCategoryAccounting: true,
	AlertCategoryOperations: true, AlertCategorySecurity: true,
	AlertCategoryCertificateExpiry: true,
}

var alertComparators = map[string]bool{"gt": true, "gte": true, "lt": true, "lte": true, "eq": true, "neq": true}

type AlertRule struct {
	ID                     ID        `json:"id"`
	TenantID               ID        `json:"tenant_id"`
	Name                   string    `json:"name"`
	Category               string    `json:"category"`
	Metric                 string    `json:"metric"`
	Comparator             string    `json:"comparator"`
	Threshold              float64   `json:"threshold"`
	WindowSeconds          int       `json:"window_seconds"`
	EvaluationIntervalSecs int       `json:"evaluation_interval_seconds"`
	CooldownSeconds        int       `json:"cooldown_seconds"`
	Severity               string    `json:"severity"`
	Enabled                bool      `json:"enabled"`
	Params                 string    `json:"params"`
	CreatedAt              time.Time `json:"created_at"`
	UpdatedAt              time.Time `json:"updated_at"`
	Version                Version   `json:"version"`
}

func ValidAlertCategory(category string) bool { return alertCategories[category] }

func (r AlertRule) Validate() error {
	if err := r.ID.Validate("id"); err != nil {
		return err
	}
	if err := r.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	name := strings.TrimSpace(r.Name)
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\x00\r\n") {
		return ValidationError("name", "must be non-empty up to 100 characters")
	}
	if !ValidAlertCategory(r.Category) {
		return ValidationError("category", "unsupported alert category")
	}
	if len(r.Metric) > 128 || strings.ContainsAny(r.Metric, "\x00\r\n") {
		return ValidationError("metric", "invalid metric")
	}
	if !alertComparators[r.Comparator] {
		return ValidationError("comparator", "must be gt, gte, lt, lte, eq or neq")
	}
	if r.WindowSeconds < 1 || r.WindowSeconds > 604800 {
		return ValidationError("window_seconds", "must be between 1 and 604800")
	}
	if r.EvaluationIntervalSecs < 5 || r.EvaluationIntervalSecs > 86400 {
		return ValidationError("evaluation_interval_seconds", "must be between 5 and 86400")
	}
	if r.CooldownSeconds < 0 || r.CooldownSeconds > 604800 {
		return ValidationError("cooldown_seconds", "must be between 0 and 604800")
	}
	if r.Severity != "info" && r.Severity != "warning" && r.Severity != "critical" {
		return ValidationError("severity", "must be info, warning or critical")
	}
	if len(r.Params) > 16384 || !json.Valid([]byte(r.Params)) {
		return ValidationError("params", "must be valid JSON up to 16 KiB")
	}
	if r.CreatedAt.IsZero() || r.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	if r.Version == 0 {
		return ValidationError("version", "must be >= 1")
	}
	return nil
}

// Alert represents a durable alert lifecycle record (existing alerts table).
type Alert struct {
	ID              ID         `json:"id"`
	TenantID        ID         `json:"tenant_id"`
	RuleID          string     `json:"rule_id"`
	ServerID        *ID        `json:"server_id,omitempty"`
	InstanceID      *ID        `json:"instance_id,omitempty"`
	Fingerprint     string     `json:"fingerprint"`
	Severity        string     `json:"severity"`
	Status          string     `json:"status"`
	Summary         string     `json:"summary"`
	Details         string     `json:"details"`
	StartsAt        time.Time  `json:"starts_at"`
	LastEvaluatedAt time.Time  `json:"last_evaluated_at"`
	AcknowledgedBy  *string    `json:"acknowledged_by,omitempty"`
	AcknowledgedAt  *time.Time `json:"acknowledged_at,omitempty"`
	SilencedUntil   *time.Time `json:"silenced_until,omitempty"`
	ResolvedAt      *time.Time `json:"resolved_at,omitempty"`
}

func ValidAlertSeverity(s string) bool { return s == "info" || s == "warning" || s == "critical" }

func ValidAlertStatus(s string) bool {
	return s == "firing" || s == "acknowledged" || s == "resolved" || s == "silenced"
}

func (a Alert) Validate() error {
	if err := a.ID.Validate("id"); err != nil {
		return err
	}
	if err := a.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	if strings.TrimSpace(a.RuleID) == "" || len(a.RuleID) > 128 || strings.ContainsAny(a.RuleID, "\x00\r\n") {
		return ValidationError("rule_id", "invalid rule id")
	}
	if strings.TrimSpace(a.Fingerprint) == "" || len(a.Fingerprint) > 128 || strings.ContainsAny(a.Fingerprint, "\x00\r\n") {
		return ValidationError("fingerprint", "invalid fingerprint")
	}
	if !ValidAlertSeverity(a.Severity) {
		return ValidationError("severity", "must be info, warning or critical")
	}
	if !ValidAlertStatus(a.Status) {
		return ValidationError("status", "invalid alert status")
	}
	if strings.TrimSpace(a.Summary) == "" || len(a.Summary) > 500 || strings.ContainsAny(a.Summary, "\x00\r\n") {
		return ValidationError("summary", "invalid summary")
	}
	if len(a.Details) > 16384 || !json.Valid([]byte(a.Details)) {
		return ValidationError("details", "must be valid JSON up to 16 KiB")
	}
	if a.StartsAt.IsZero() || a.LastEvaluatedAt.IsZero() {
		return ValidationError("timestamps", "starts_at and last_evaluated_at must be set")
	}
	return nil
}

// AlertWithState adds per-administrator notification state.
type AlertWithState struct {
	Alert
	Read      bool `json:"read"`
	Dismissed bool `json:"dismissed"`
}

type AlertUserState struct {
	TenantID        ID         `json:"tenant_id"`
	AlertID         ID         `json:"alert_id"`
	AdministratorID ID         `json:"administrator_id"`
	ReadAt          *time.Time `json:"read_at,omitempty"`
	DismissedAt     *time.Time `json:"dismissed_at,omitempty"`
}

// OperationTemplate allowlisted typed operation templates.
var operationTemplateTypes = map[string]bool{
	"instance.start": true, "instance.stop": true, "instance.restart": true, "instance.status": true,
	"user.enable": true, "user.disable": true, "user.kick": true, "user.reset_usage": true,
	"subscription.rotate": true, "subscription.revoke": true,
	"backup.create": true, "backup.verify": true, "backup.delete": true,
}

func ValidOperationTemplateType(t string) bool { return operationTemplateTypes[t] }

type OperationTemplate struct {
	ID                   ID        `json:"id"`
	TenantID             ID        `json:"tenant_id"`
	Name                 string    `json:"name"`
	Description          string    `json:"description"`
	OperationType        string    `json:"operation_type"`
	Parameters           string    `json:"parameters"`
	RequiresConfirmation bool      `json:"requires_confirmation"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
	Version              Version   `json:"version"`
}

func (t OperationTemplate) Validate() error {
	if err := t.ID.Validate("id"); err != nil {
		return err
	}
	if err := t.TenantID.Validate("tenant_id"); err != nil {
		return err
	}
	name := strings.TrimSpace(t.Name)
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\x00\r\n") {
		return ValidationError("name", "must be non-empty up to 100 characters")
	}
	if len(t.Description) > 500 || strings.ContainsAny(t.Description, "\x00\r\n") {
		return ValidationError("description", "invalid description")
	}
	if !ValidOperationTemplateType(t.OperationType) {
		return ValidationError("operation_type", "unsupported operation type")
	}
	if len(t.Parameters) > 8192 || !json.Valid([]byte(t.Parameters)) {
		return ValidationError("parameters", "must be valid JSON up to 8 KiB")
	}
	if t.CreatedAt.IsZero() || t.UpdatedAt.IsZero() {
		return ValidationError("timestamps", "created_at and updated_at must be set")
	}
	if t.Version == 0 {
		return ValidationError("version", "must be >= 1")
	}
	return nil
}

// Backup/Restore types (existing skeleton tables).
type Backup struct {
	ID              ID         `json:"id"`
	TenantID        ID         `json:"tenant_id"`
	Scope           string     `json:"scope"`
	ServerID        *ID        `json:"server_id,omitempty"`
	InstanceID      *ID        `json:"instance_id,omitempty"`
	Status          string     `json:"status"`
	Storage         string     `json:"storage"`
	Location        string     `json:"location"`
	Encryption      string     `json:"encryption"`
	KeyFingerprint  string     `json:"key_fingerprint"`
	ManifestSHA256  string     `json:"manifest_sha256"`
	SizeBytes       int64      `json:"size_bytes"`
	SchemaVersion   int        `json:"schema_version"`
	PlatformVersion string     `json:"platform_version"`
	CreatedBy       *string    `json:"created_by,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	VerifiedAt      *time.Time `json:"verified_at,omitempty"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	FailureReason   *string    `json:"failure_reason,omitempty"`
}

func ValidBackupScope(s string) bool { return s == "control_plane" || s == "server" || s == "instance" }
func ValidBackupStatus(s string) bool {
	switch s {
	case "creating", "completed", "verified", "failed", "deleting", "deleted":
		return true
	}
	return false
}

type RestoreOperation struct {
	ID                 ID         `json:"id"`
	TenantID           ID         `json:"tenant_id"`
	BackupID           ID         `json:"backup_id"`
	TargetServerID     ID         `json:"target_server_id"`
	Status             string     `json:"status"`
	OperationTaskID    *ID        `json:"operation_task_id,omitempty"`
	PreRestoreBackupID *ID        `json:"pre_restore_backup_id,omitempty"`
	Plan               string     `json:"plan"`
	Result             string     `json:"result"`
	PerformedBy        *string    `json:"performed_by,omitempty"`
	StartedAt          *time.Time `json:"started_at,omitempty"`
	CompletedAt        *time.Time `json:"completed_at,omitempty"`
}

// MonitoringMetric is a single time-series sample.
type MonitoringMetric struct {
	ID          ID        `json:"id"`
	TenantID    *ID       `json:"tenant_id,omitempty"`
	ServerID    *ID       `json:"server_id,omitempty"`
	InstanceID  *ID       `json:"instance_id,omitempty"`
	MetricName  string    `json:"metric_name"`
	Labels      string    `json:"labels"`
	TS          time.Time `json:"ts"`
	Value       float64   `json:"value"`
	Granularity string    `json:"granularity"`
	CreatedAt   time.Time `json:"created_at"`
}

func (m MonitoringMetric) Validate() error {
	if err := m.ID.Validate("id"); err != nil {
		return err
	}
	name := strings.TrimSpace(m.MetricName)
	if name == "" || len(name) > 128 || strings.ContainsAny(name, "\x00\r\n") {
		return ValidationError("metric_name", "invalid metric name")
	}
	if len(m.Labels) > 4096 || !json.Valid([]byte(m.Labels)) {
		return ValidationError("labels", "must be valid JSON up to 4 KiB")
	}
	if m.TS.IsZero() || m.CreatedAt.IsZero() {
		return ValidationError("timestamps", "ts and created_at must be set")
	}
	if m.Granularity != "raw" && m.Granularity != "1m" && m.Granularity != "1h" {
		return ValidationError("granularity", "must be raw, 1m or 1h")
	}
	return nil
}

// ScheduledJob uses the existing scheduled_jobs table.
var scheduledJobKinds = map[string]bool{
	"expiry_sweep": true, "quota_sweep": true, "backup": true, "health_check": true,
	"retention": true, "alert_eval": true, "cert_renew": true,
}

func ValidScheduledJobKind(kind string) bool { return scheduledJobKinds[kind] }

type ScheduledJob struct {
	ID             ID         `json:"id"`
	TenantID       *ID        `json:"tenant_id,omitempty"`
	Name           string     `json:"name"`
	Kind           string     `json:"kind"`
	ScheduleCron   string     `json:"schedule_cron"`
	Timezone       string     `json:"timezone"`
	Enabled        bool       `json:"enabled"`
	Payload        string     `json:"payload"`
	NextRunAt      *time.Time `json:"next_run_at,omitempty"`
	LastRunAt      *time.Time `json:"last_run_at,omitempty"`
	LastStatus     *string    `json:"last_status,omitempty"`
	LeaseOwner     *string    `json:"lease_owner,omitempty"`
	LeaseExpiresAt *time.Time `json:"lease_expires_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	Version        Version    `json:"version"`
}

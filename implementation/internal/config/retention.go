package config

// RetentionPolicy documents the default retention windows (G-B19) in days.
// Purge/retention jobs are not part of M2 and are deferred to M11.
type RetentionPolicy struct {
	AuditDays          int `json:"audit_days"`
	SecurityEventDays  int `json:"security_event_days"`
	OperationalLogDays int `json:"operational_log_days"`
	RawUsageDays       int `json:"raw_usage_days"`
	HourlyUsageDays    int `json:"hourly_usage_days"`
	UsageRollupDays    int `json:"usage_rollup_days"`
}

// DefaultRetention returns the documented M2 baseline retention defaults:
// audit >= 365 days, security/admin events 2 years, raw usage 30 days,
// hourly rollups 90 days and daily/monthly rollups 13 months.
func DefaultRetention() RetentionPolicy {
	return RetentionPolicy{
		AuditDays:          365,
		SecurityEventDays:  730,
		OperationalLogDays: 30,
		RawUsageDays:       30,
		HourlyUsageDays:    90,
		UsageRollupDays:    395,
	}
}

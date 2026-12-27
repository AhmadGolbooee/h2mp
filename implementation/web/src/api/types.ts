export interface Administrator {
  id: string
  tenant_id: string
  username: string
  display_name: string
  email?: string | null
  status: string
  totp_enabled: boolean
  must_change_password?: boolean
  last_login_at?: string | null
  created_at?: string
}

export interface MeResponse {
  administrator: Administrator
  tenant: { id: string; slug: string; name: string; status: string }
  roles: Array<{ id: string; name: string }>
  permissions: string[]
  must_change_password: boolean
  totp_enabled: boolean
}

export interface PermissionInfo { code: string; description?: string; category?: string }
export interface RoleInfo { id: string; name: string; description?: string; permissions?: string[]; builtin?: boolean; version?: number }
export interface ListResponse<T> { items: T[]; next_cursor?: string }

export interface DashboardPreference { administrator_id: string; dashboard: Record<string, any>; refresh_seconds: number; updated_at?: string }
export interface SavedView {
  id: string; resource: string; name: string; filters: Record<string, any>; sort: string; columns: string[]; page_size: number; is_default: boolean; created_at: string; updated_at: string
}
export interface DashboardSummary {
  total_users: number; active_users: number; disabled_users: number
  active_subscriptions: number; expiring_subscriptions: number
  total_instances: number; running_instances: number; failed_instances: number
  open_gaps: number; active_alerts: number; critical_alerts: number
  total_bytes: number; tx_bytes: number; rx_bytes: number
  upload_bytes_per_second: number; download_bytes_per_second: number
  quota_exceeded_users: number; failed_operations: number
}
export interface TrafficPoint { bucket_start: string; tx_bytes: number; rx_bytes: number; total_bytes: number; average_bytes_per_second: number }
export interface DashboardView {
  range: string; from: string; to: string; generated_at: string
  summary: DashboardSummary
  comparison: { previous_total_bytes: number; delta_percent: number; previous_failed_operations: number }
  instance_health: Record<string, number>
  server_status?: string
  traffic_series: TrafficPoint[]
  recent_operations: OperationTask[]
  failed_operations_list: OperationTask[]
  recent_audit: AuditEvent[]
  resource_metrics: Record<string, number>
  metrics_unsupported: string[]
  metrics_stale: boolean
  last_collected_at?: string
  alerts: Alert[]
}

export interface ClientUser {
  id: string; username: string; display_name: string; status: string; expires_at?: string | null
  access_profile_id: string; auth_policy_id?: string | null; notes?: string; tags?: string[]
  last_auth_at?: string | null; created_at: string; updated_at: string; version: number; deleted_at?: string | null
}
export interface UserView extends ClientUser { credential?: CredentialInfo | null }
export interface CredentialInfo { id: string; kind: string; status: string; version: number; rotated_at?: string; expires_at?: string | null }
export interface UserGroup { id: string; name: string; description: string; created_at: string; updated_at: string; version: number }
export interface UserNote { id: string; user_id: string; author_id: string; body: string; created_at: string; updated_at: string; version: number }
export interface UserDetail {
  user: UserView; groups: UserGroup[]; notes: UserNote[]
  subscription?: Subscription | null; quotas: QuotaView[]; usage?: UserUsage | null
  instance_ids: string[]; recent_operations: OperationTask[]; recent_audit: AuditEvent[]; online_sessions: OnlineSession[]
}
export interface AccessProfile {
  id: string; name: string; description: string; client_template: Record<string, any>; subscription_formats: string[]; instance_ids: string[]; is_default: boolean; version: number; created_at: string; updated_at: string
}
export interface AuthPolicy { id: string; name: string; mode: string; fail_closed: boolean; priority: number; offline_snapshot_ttl_seconds: number; version: number }
export interface QuotaView { id: string; subject_type: string; subject_id: string; period: string; limit_bytes: number; reset_anchor: string; action: string; enabled: boolean }
export interface QuotaForecast {
  quota_id: string; period: string; limit_bytes: number; used_bytes: number; reserved_bytes: number; remaining_bytes: number; action: string
  average_bytes_per_day: number; estimated_days_remaining?: number; estimated_exhaustion_at?: string; exhausted: boolean; is_estimate: boolean; assumptions: string
}
export interface UserUsage { user_id: string; quotas: Array<Record<string, any>>; usage?: Record<string, number>; resets?: Array<Record<string, any>> }
export interface OnlineSession { instance_id: string; user_id: string; online_count: number; observed_at: string; updated_at?: string }
export interface Instance {
  id: string; server_id: string; name: string; core_version_id: string; status: string; auth_mode: string; unit_name: string
  enabled: boolean; active_config_id?: string | null; observed_config_sha256?: string | null; created_at: string; updated_at: string; version: number
}
export interface InstanceView { instance: Instance; config?: ConfigMeta | null }
export interface ConfigMeta {
  id: string
  generation: number
  status: string
  config_sha256: string
  certificate?: { subject?: string; sans?: string[]; fingerprint_sha256?: string }
  input?: Record<string, any>
  created_at: string
  applied_at?: string | null
  superseded_by?: string | null
}
export interface InstanceList { items: InstanceView[]; next_cursor?: string }
export interface ServerInfo { server_id: string; tenant_id: string; name: string; kind: string; status: string; agent_id?: string; instance_ids: string[] }
export interface ServerHealth { server_id: string; status: string; agent?: Record<string, any>; instance_count: number; running_count: number }
export interface NodeLiveUser {
  user_id: string; username: string; instances: string[]; online_connections: number
  upload_bytes_per_second: number; download_bytes_per_second: number
  tx_bytes_window: number; rx_bytes_window: number
}
export interface NodeLive {
  server_id: string; server_name: string; sampled_at: string; window_seconds: number
  connected_users: number; connected_connections: number
  total_upload_bytes_per_second: number; total_download_bytes_per_second: number
  online_observed_at?: string | null; online_data_stale: boolean; users: NodeLiveUser[]
}
export interface SystemHealth { status: string; version: string; bootstrapped: boolean; schema_version?: number; database: string; local_server?: ServerInfo }
export interface SystemSettings {
  monitoring_enabled: boolean; metrics_retention_days: number; alert_eval_interval_seconds: number
  backup_retention_days: number; backup_schedule_cron: string; dashboard_refresh_seconds: number
}
export interface SystemInfo { version?: string; installation?: Record<string, any>; retention?: Record<string, any>; [key: string]: any }
export interface ConfigTemplate { id: string; name: string; description: string; category: string; config: Record<string, any> }

export interface Subscription {
  id: string; user_id: string; access_profile_id: string; token_prefix: string; status: string; formats: string[]
  expires_at?: string | null; last_fetched_at?: string | null; fetch_count: number; rotated_at?: string | null
  max_concurrent_connections: number
  created_at: string; updated_at: string; version: number
  url_path?: string; url_paths?: Record<string, string>
}
export interface ConnectionReservation {
  id: string; subscription_id: string; user_id: string; instance_id: string; decision_id: string; source: string; status: string
  created_at: string; expires_at: string; last_seen_at: string; released_at?: string | null; release_reason?: string
}
export interface SubscriptionConnections {
  subscription_id: string; max_concurrent_connections: number; active_connections: number; reservations: ConnectionReservation[]
}
export interface SubscriptionSecret { subscription: Subscription; token?: string; url_path?: string; url_paths?: Record<string, string>; secret_shown?: boolean }
export interface SubscriptionQuotaUsage {
  period: string; action: string; limit_bytes: number; used_bytes: number; reserved_bytes: number
  remaining_bytes: number; exhausted: boolean; window_start?: string | null; window_end?: string | null
}
export interface SubscriptionUsage {
  upload_bytes: number; download_bytes: number; used_bytes: number; total_bytes?: number
  remaining_bytes?: number | null; has_quota: boolean; quota_period?: string; quota_action?: string
  quotas: SubscriptionQuotaUsage[]; expires_at?: string | null; window_start?: string | null; window_end?: string | null
}
export interface VariantWarning { code: string; message: string }
export interface VariantReason { code: string; message: string }
export interface VariantCounts { variants: number; excluded: number; experimental: number; formats?: number }
export interface VariantExclusion { core: string; format: string; key: string; kind: string; reason: VariantReason }
export interface VariantEffective {
  core: string; format: string; congestion: string; bbr_profile?: string
  brutal?: { up_mbps: number; down_mbps: number }
  hopping: { enabled: boolean; port_set?: string; port_range?: string; port_ranges?: string[]; mode?: string; interval_seconds?: number; min_interval_seconds?: number; max_interval_seconds?: number }
  obfs: { type: string; password_configured: boolean; experimental?: boolean; min_packet_size?: number; max_packet_size?: number }
  tls: { verification: string; pin_configured: boolean; pin_kind: string; insecure: boolean; alpn: string[]; sni?: string }
  ech: { enabled: boolean; source: string; config_list_configured: boolean }
}
export interface VariantDescriptor {
  id: string; tag: string; name: string; core: string; format: string; instance_id: string; instance_name: string
  variant_key: string; kind: string; effective: VariantEffective
  compatibility: { status: string; experimental: boolean; limitations: string[] }
  warnings: VariantWarning[]
}
export interface CoreVariantDiagnostics {
  core: string; format: string; variants: VariantDescriptor[]; excluded: VariantExclusion[]
  warnings: VariantWarning[]; limitations: string[]; counts: VariantCounts
}
export interface FormatDiagnostic {
  format: string; label: string; exact_representation: boolean; deprecated: boolean; inert_for_hysteria2?: boolean
  warnings: VariantWarning[]
}
export interface SubscriptionDiagnostics {
  subscription_id: string; formats: string[]
  diagnostics: { cores: CoreVariantDiagnostics[]; formats: FormatDiagnostic[]; notes: string[]; counts?: VariantCounts }
}
export interface SubscriptionPlan {
  id: string; name: string; description: string; access_profile_id: string; formats: string[]; expires_in_days?: number | null
  quotas: Array<{ period: string; limit_bytes: number; reset_anchor: string; action: string; enabled: boolean }>; created_at: string; updated_at: string; version: number
}
export interface SubscriptionAnalytics {
  from: string; to: string; total_deliveries: number; success: number; denied: number; by_format: Record<string, number>
  series: Array<{ bucket_start: string; success: number; denied: number }>; active: number; revoked: number; expired_active: number
  expiring_7d: number; expiring_30d: number; rotations: number; revocations: number
}

export interface OperationTask {
  id: string; type: string; target_type: string; target_id: string; status: string; attempt: number; max_attempts: number
  parameters?: Record<string, any>; result?: Record<string, any>; error_code?: string | null; error_message?: string | null
  created_at: string; started_at?: string | null; completed_at?: string | null; deadline?: string | null
}
export interface OperationTemplate { id: string; name: string; description: string; operation_type: string; parameters: Record<string, any>; requires_confirmation: boolean; version: number }
export interface ScheduledJob {
  id: string; name: string; kind: string; schedule_cron: string; timezone: string; enabled: boolean; payload: Record<string, any>
  next_run_at?: string | null; last_run_at?: string | null; last_status?: string | null; lease_owner?: string | null; lease_expires_at?: string | null; version: number
}

export interface AuditEvent {
  id: string; ts: string; actor_type: string; actor_id?: string | null; action: string; resource_type: string; resource_id?: string | null
  outcome: string; ip?: string | null; request_id?: string | null; metadata?: Record<string, any>; chain_seq?: number
}
export interface APIKey { id: string; name: string; prefix: string; scopes: string[]; expires_at?: string | null; last_used_at?: string | null; revoked_at?: string | null; created_at: string }

export interface Alert {
  id: string; rule_id: string; server_id?: string | null; instance_id?: string | null; fingerprint: string; severity: string; status: string
  summary: string; details: Record<string, any>; starts_at: string; last_evaluated_at: string
  acknowledged_by?: string | null; acknowledged_at?: string | null; silenced_until?: string | null; resolved_at?: string | null
  read?: boolean; dismissed?: boolean
}
export interface AlertRule {
  id: string; name: string; category: string; metric: string; comparator: string; threshold: number; window_seconds: number
  evaluation_interval_seconds: number; cooldown_seconds: number; severity: string; enabled: boolean; params: Record<string, any>; version: number
}

export interface TrafficAnalyticsView {
  from: string; to: string; granularity: string; total_tx_bytes: number; total_rx_bytes: number; total_bytes: number
  upload_bytes: number; download_bytes: number; peak_bytes_per_second: number; average_bytes_per_second: number
  current_upload_bytes_per_second: number; current_download_bytes_per_second: number
  series: TrafficPoint[]
  top_users: Array<{ id: string; name: string; total_bytes: number; tx_bytes: number; rx_bytes: number; share: number }>
  top_instances: Array<{ id: string; name: string; total_bytes: number; tx_bytes: number; rx_bytes: number; share: number }>
  server_comparison: Array<{ id: string; name: string; total_bytes: number; tx_bytes: number; rx_bytes: number; share: number }>
  heatmap: Array<{ weekday: number; hour: number; total_bytes: number }>
  forecast: { method: string; assumptions: string; observed_days: number; average_bytes_per_day: number; projected_monthly_bytes: number; is_estimate: boolean }
  anomalies: Array<{ type: string; bucket: string; value_bytes: number; baseline_bytes: number; ratio: number; severity: string; evidence: string }>
}

export interface AccountingGap {
  id: string; kind: string; detail: string; user_id?: string | null; instance_id?: string | null; status: string
  start_at?: string | null; end_at?: string | null; created_at: string; resolved_at?: string | null; resolution?: string; evidence_sha256?: string
}
export interface ReconciliationView {
  open_gaps: number; reconciled_gaps: number; gaps: AccountingGap[]
  conflicts: Array<Record<string, any>>; checkpoints: Array<Record<string, any>>; note: string
}

export interface MonitoringSnapshot { ts: string; metrics: Record<string, number>; unsupported: string[]; duration_ms?: number; server_id?: string; stale: boolean }
export interface LiveUserInstance {
  instance_id: string; instance_name: string; sessions: number
  upload_bytes_per_second: number; download_bytes_per_second: number
  tx_bytes_window: number; rx_bytes_window: number
}
export interface LiveUser {
  user_id: string; username: string; connected: boolean; sessions: number
  upload_bytes_per_second: number; download_bytes_per_second: number
  tx_bytes_window: number; rx_bytes_window: number; instances: LiveUserInstance[]
}
export interface LiveTrafficPoint { bucket_start: string; tx_bytes: number; rx_bytes: number; total_bytes: number }
export interface InterfaceLive {
  instance_id: string; instance_name: string; server_id: string; server_name: string; status: string
  sampled_at: string; window_seconds: number; online_observed_at?: string | null; online_data_stale: boolean
  connected_users: number; active_sessions: number
  total_upload_bytes_per_second: number; total_download_bytes_per_second: number
  tx_bytes_window: number; rx_bytes_window: number; users: LiveUser[]; history: LiveTrafficPoint[]
}
export interface GlobalLive {
  sampled_at: string; window_seconds: number; online_data_stale: boolean; stale_interfaces: number
  connected_users: number; active_sessions: number
  total_upload_bytes_per_second: number; total_download_bytes_per_second: number
  tx_bytes_window: number; rx_bytes_window: number
  users: LiveUser[]; interfaces: InterfaceLive[]; history: LiveTrafficPoint[]
}
export interface DomainMapping {
  tenant_id: string; apex_domain: string; panel_label: string; panel_hostname: string
  dns_provider_id?: string | null; panel_certificate_id?: string | null; apex_certificate_id?: string | null
  dns_addresses: string[]; verified_at?: string | null; created_at: string; updated_at: string; version: number
}
export interface DomainConfigurationView {
  configured: boolean; mapping?: DomainMapping | null; panel_url?: string; apex_domain?: string; panel_hostname?: string; panel_only?: boolean
}
export interface DomainDNSRecord { hostname: string; type: string; content: string; proxied: boolean; created: boolean; existing: boolean; purpose?: string; verified?: boolean }
export interface DomainInstanceMigration { instance_id: string; instance_name: string; generation: number; previous_generation?: number; applied: boolean; operation_id?: string; apply_error?: string }
export interface DomainSetupResult {
  mapping: DomainMapping; panel_certificate: CertificateView; apex_certificate: CertificateView
  dns_records: DomainDNSRecord[]; instance_migrations: DomainInstanceMigration[]
}
export interface DomainInstanceCheck { instance_id: string; instance_name: string; generation?: number; has_apex_san: boolean; certificate_ok: boolean; status: string; detail?: string }
export interface DomainVerificationView {
  configured: boolean; apex_domain?: string; panel_hostname?: string; panel_url?: string; subscription_url_base?: string; panel_only?: boolean
  apex_dns_ok: boolean; panel_dns_ok: boolean; apex_addresses: string[]; panel_addresses: string[]; dns_errors: string[]
  panel_certificate: CertificateView; apex_certificate: CertificateView; certificate_errors: string[]
  instances: DomainInstanceCheck[]; valid: boolean
}
export interface MetricSeries { metric_name: string; points: Array<{ metric_name: string; ts: string; value: number; granularity: string }> }
export interface MetricsQueryView { from: string; to: string; step_seconds: number; series: MetricSeries[]; stale: boolean; last_collected_at?: string }

export interface Backup {
  id: string; scope: string; status: string; storage: string; location: string; encryption: string; key_fingerprint: string
  manifest_sha256: string; size_bytes: number; schema_version: number; platform_version: string; created_by?: string | null
  created_at: string; verified_at?: string | null; expires_at?: string | null; failure_reason?: string | null
}
export interface RestoreOperation {
  id: string; backup_id: string; status: string; plan: Record<string, any>; result: Record<string, any>
  performed_by?: string | null; started_at?: string | null; completed_at?: string | null
}
export interface RestorePreview {
  backup_id: string; scope: string; schema_version: number; current_schema_version: number; compatible: boolean
  requires_recovery_key: boolean; key_verified: boolean; archive_hash_ok: boolean; size_bytes: number; impact: string; expires_at?: string
}
export interface RestoreResult { restore_id: string; backup_id: string; status: string; schema_version: number; integrity_ok: boolean; workspace_file?: string; live_cutover: boolean; note: string; completed_at: string }

export interface SearchResult { query: string; items: Array<{ type: string; id: string; title: string; subtitle?: string; status?: string; resource_at?: string }> }
export interface LogEntry { time: string; level: string; message: string; fields?: Record<string, any> }
export interface SecurityDashboard {
  admin_active: number; admin_total: number; api_keys_active: number
  recent_failed_logins: AuditEvent[]; recent_sensitive_actions: AuditEvent[]
  open_security_alerts: number; audit_chain_valid: boolean; audit_chain_error?: string; system_settings: SystemSettings
}

export interface CertificateView {
  id: string; tenant_id: string; name: string; kind: string; origin: string
  domain_id?: string | null; server_id?: string | null; instance_id?: string | null
  subject: string; sans: string[]; fingerprint_sha256: string; serial: string; issuer: string
  not_before: string; not_after: string; cert_pem: string; status: string; challenge: string
  acme_account_ref?: string | null; auto_renew: boolean; deployed_generation?: number | null
  last_renew_error?: string; last_verified_at?: string | null; renewal_status: string
  renewal_attempts: number; renewal_next_at?: string | null; key_algorithm?: string
  created_at: string; updated_at: string
  verification_status: string; remaining_days: number; valid: boolean; key_match: boolean
  assigned_instance_name?: string; verification_error?: string
}
export interface ACMEAccountView {
  id: string; name: string; directory_url: string; contact_email: string; status: string
  last_used_at?: string | null; created_at: string; updated_at: string
}
export interface CertificateAssignmentPreview {
  certificate_id: string; instance_id: string; instance_name: string; current_generation: number
  current_fingerprint?: string; new_fingerprint: string; changes_certificate: boolean
  compatible: boolean; requires_restart: boolean; impact: string; errors: string[]
}
export interface ACMEIssueResult { certificate: CertificateView; operation?: OperationAccepted }
export interface FirewallRule {
  id: string; tenant_id: string; server_id: string; instance_id?: string | null
  rule_set_generation: number; rule_group: string; description: string; priority: number
  family: string; protocol: string; port_start: number; port_end: number; action: string
  source_cidrs: string[]; redirect_to_port?: number | null; owner_tag: string; enabled: boolean
  applied_hash?: string; created_at: string; updated_at: string
}
export interface FirewallState {
  server_id: string; tenant_id: string; table_present: boolean; actual_sha256: string
  desired_sha256?: string; observed_at?: string | null; source: string; last_error?: string
}
export interface FirewallPlanView {
  server_id: string; desired_sha256: string; desired_chains: number; desired_rules: number
  compiled_script?: string; drift: boolean; actual_known: boolean; applied_sha256?: string
  observed: FirewallState; warnings: string[]; rules: FirewallRule[]; operation_hint: string
}
export interface FirewallRequiredPort {
  server_id: string; server_name?: string; server_kind?: string; role: string; protocol: string
  port: number; port_end?: number; instance_id?: string; instance_name?: string; purpose: string
  managed_rule_id?: string; rule_group?: string; action: string; redirect_to_port?: number
  local_rule_status: string; local_listener_status: string; provider_firewall_status: string
  overall_status: string; detail?: string
}
export interface FirewallPortReport {
  server_id: string; server_name?: string; server_kind?: string; generated_at: string
  provider_firewall_supported: boolean; provider_firewall_detail: string
  ports: FirewallRequiredPort[]; conflicts: string[]; desired_sha256: string
  actual_sha256?: string; actual_known: boolean; table_present: boolean
  applied_sha256?: string; drift: boolean; warnings: string[]
}
export interface FirewallReconcileResult {
  report: FirewallPortReport; task?: { id?: string; operation_id?: string; status: string }; conflicts: string[]
}
export interface PortAllocation {
  id: string; tenant_id: string; server_id: string; instance_id?: string | null
  protocol: string; port_start: number; port_end: number; purpose: string; status: string
  created_at: string; released_at?: string | null; last_checked_at?: string | null; check_status: string
  instance_name?: string; config_status?: string; firewall_status?: string; conflict_status?: string; config_source?: string
}
export interface HoppingProfile {
  id: string; tenant_id: string; server_id: string; instance_id: string; name: string
  protocol: string; port_set: string; port_start: number; port_end: number; interval_mode: string
  interval_seconds?: number | null; min_interval_seconds?: number | null; max_interval_seconds?: number | null
  enabled: boolean; status: string; version: number; last_error?: string; applied_at?: string | null
  last_snapshot_id?: string; created_at: string; updated_at: string; deleted_at?: string | null
}
export interface HoppingPreview {
  profile_id: string; instance_id: string; instance_name: string; base_port: number
  port_set: string; port_range: string; redirect_ports: string; interval: string; allocation: string; firewall_action: string
  compatible: boolean; warnings: string[]; client_behavior: string; uri_interval_note: string
}

export interface OperationAccepted { operation_id: string; status: string; links?: Record<string, string> }

export interface UpdateArtifact {
  id: string; version: string; commit: string; channel: string; os: string; arch: string
  sha256: string; size_bytes: number; manifest_sha256: string; public_key_hex: string
  status: string; created_at: string
}
export interface UpdatePlanTarget {
  server_id: string; wave: number; status: string; task_id?: string
  error_code?: string; observed_version?: string; result?: string
}
export interface UpdatePlan {
  id: string; artifact_id: string; version: string; status: string; current_wave: number
  wave_policy: string; health_gate_seconds: number; abort_reason?: string
  targets: UpdatePlanTarget[]; created_at: string; updated_at: string
}
export interface NotificationChannel {
  id: string; tenant_id: string; name: string; type: string; config: string
  enabled: boolean; event_types: string; min_severity: string
  last_success_at?: string | null; last_failure_at?: string | null
  created_at: string; updated_at: string
}
export interface NotificationDelivery {
  id: string; tenant_id: string; channel_id: string; alert_id?: string | null
  dedupe_key: string; status: string; attempts: number; next_attempt_at: string
  last_error: string; payload: string; response_status?: number | null
  created_at: string; updated_at: string; delivered_at?: string | null
}

-- Migration 0018: multi-subscription schema foundation (PostgreSQL).
-- h2mp:statement
CREATE TABLE data_migrations (
  name TEXT PRIMARY KEY, version INTEGER NOT NULL CHECK (version >= 1),
  status TEXT NOT NULL CHECK (status IN ('pending','running','completed','failed')),
  checksum TEXT NOT NULL CHECK (length(checksum)=64), started_at TIMESTAMPTZ, completed_at TIMESTAMPTZ,
  error_code TEXT NOT NULL DEFAULT '', error_detail TEXT NOT NULL DEFAULT '', updated_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE OR REPLACE FUNCTION h2mp_data_migration_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN IF OLD.status='completed' THEN RAISE EXCEPTION 'completed data migration is immutable'; END IF; RETURN NEW; END; $$;
-- h2mp:statement
CREATE TRIGGER data_migrations_completed_immutable BEFORE UPDATE ON data_migrations FOR EACH ROW EXECUTE FUNCTION h2mp_data_migration_immutable();
-- h2mp:statement
CREATE TABLE subscriptions_new (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), user_id TEXT NOT NULL REFERENCES users(id),
  access_profile_id TEXT NOT NULL REFERENCES access_profiles(id), label TEXT NOT NULL DEFAULT '',
  token_prefix TEXT NOT NULL, token_hash TEXT NOT NULL UNIQUE, token_ciphertext BYTEA NOT NULL DEFAULT '\x'::bytea,
  status TEXT NOT NULL CHECK (status IN ('active','expired','quota_exceeded','revoked')),
  formats JSONB NOT NULL DEFAULT '[]'::jsonb, expires_at TIMESTAMPTZ, last_fetched_at TIMESTAMPTZ,
  fetch_count BIGINT NOT NULL DEFAULT 0 CHECK (fetch_count >= 0), rotated_at TIMESTAMPTZ,
  max_concurrent_connections INTEGER NOT NULL DEFAULT 0 CHECK (max_concurrent_connections >= 0),
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1)
);
-- h2mp:statement
INSERT INTO subscriptions_new (id,tenant_id,user_id,access_profile_id,label,token_prefix,token_hash,token_ciphertext,status,formats,expires_at,last_fetched_at,fetch_count,rotated_at,max_concurrent_connections,created_at,updated_at,version)
SELECT id,tenant_id,user_id,access_profile_id,'',token_prefix,token_hash,token_ciphertext,status,formats,expires_at,last_fetched_at,fetch_count,rotated_at,max_concurrent_connections,created_at,updated_at,version FROM subscriptions;
-- h2mp:statement
DROP TABLE subscriptions;
-- h2mp:statement
ALTER TABLE subscriptions_new RENAME TO subscriptions;
-- h2mp:statement
CREATE INDEX idx_subscriptions_user_status ON subscriptions(tenant_id,user_id,status);
-- h2mp:statement
CREATE INDEX idx_subscriptions_user_created ON subscriptions(tenant_id,user_id,created_at);
-- h2mp:statement
CREATE INDEX idx_subscriptions_tenant_status ON subscriptions(tenant_id,status);
-- h2mp:statement
ALTER TABLE user_credentials ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE CASCADE;
-- h2mp:statement
DROP INDEX uq_user_credentials_active;
-- h2mp:statement
CREATE UNIQUE INDEX uq_user_credentials_active_legacy ON user_credentials(tenant_id,user_id,kind) WHERE status='active' AND subscription_id IS NULL;
-- h2mp:statement
CREATE UNIQUE INDEX uq_user_credentials_active_subscription ON user_credentials(tenant_id,subscription_id,kind) WHERE status='active' AND subscription_id IS NOT NULL;
-- h2mp:statement
CREATE INDEX idx_user_credentials_subscription ON user_credentials(tenant_id,subscription_id);
-- h2mp:statement
CREATE TABLE traffic_quotas_new (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  subject_type TEXT NOT NULL CHECK (subject_type IN ('user','access_profile','subscription')), subject_id TEXT NOT NULL,
  period TEXT NOT NULL CHECK (period IN ('daily','weekly','monthly','total')),
  limit_bytes BIGINT NOT NULL CHECK (limit_bytes >= 0), reset_anchor TEXT NOT NULL,
  action TEXT NOT NULL CHECK (action IN ('disable','block_auth','notify_only')),
  enabled BOOLEAN NOT NULL DEFAULT TRUE, origin_key TEXT NOT NULL DEFAULT 'explicit' CHECK (char_length(origin_key) BETWEEN 1 AND 128),
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL,
  version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1)
);
-- h2mp:statement
INSERT INTO traffic_quotas_new (id,tenant_id,subject_type,subject_id,period,limit_bytes,reset_anchor,action,enabled,origin_key,created_at,updated_at,version) SELECT id,tenant_id,subject_type,subject_id,period,limit_bytes,reset_anchor,action,enabled,'explicit',created_at,updated_at,version FROM traffic_quotas;
-- h2mp:statement
DROP TABLE traffic_quotas;
-- h2mp:statement
ALTER TABLE traffic_quotas_new RENAME TO traffic_quotas;
-- h2mp:statement
CREATE UNIQUE INDEX uq_traffic_quotas_active ON traffic_quotas(tenant_id,subject_type,subject_id,period,origin_key) WHERE enabled=TRUE;
-- h2mp:statement
CREATE INDEX idx_traffic_quotas_subject ON traffic_quotas(tenant_id,subject_type,subject_id);
-- h2mp:statement
ALTER TABLE traffic_usage_events ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
-- h2mp:statement
CREATE INDEX idx_usage_events_tenant_sub_window ON traffic_usage_events(tenant_id,subscription_id,window_start);
-- h2mp:statement
ALTER TABLE quota_reservations ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
-- h2mp:statement
CREATE INDEX idx_quota_reservations_sub_status ON quota_reservations(tenant_id,subscription_id,status);
-- h2mp:statement
ALTER TABLE usage_resets ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
-- h2mp:statement
CREATE INDEX idx_usage_resets_sub_reset ON usage_resets(tenant_id,subscription_id,reset_at);
-- h2mp:statement
ALTER TABLE offline_overruns ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
-- h2mp:statement
CREATE INDEX idx_offline_overruns_sub ON offline_overruns(tenant_id,subscription_id,recorded_at);
-- h2mp:statement
ALTER TABLE offline_conflicts ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
-- h2mp:statement
CREATE INDEX idx_offline_conflicts_sub ON offline_conflicts(tenant_id,subscription_id,recorded_at);
-- h2mp:statement
ALTER TABLE accounting_gaps ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
-- h2mp:statement
CREATE INDEX idx_accounting_gaps_sub_status ON accounting_gaps(tenant_id,subscription_id,status);
-- h2mp:statement
CREATE TABLE traffic_usage_buckets_new (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), user_id TEXT NOT NULL REFERENCES users(id),
  instance_id TEXT NOT NULL REFERENCES hysteria_instances(id), subscription_key TEXT NOT NULL DEFAULT '',
  bucket_start TIMESTAMPTZ NOT NULL, granularity TEXT NOT NULL CHECK (granularity IN ('hour','day','month')),
  tx_bytes BIGINT NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0), rx_bytes BIGINT NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
  updated_at TIMESTAMPTZ NOT NULL, PRIMARY KEY (tenant_id,user_id,instance_id,subscription_key,bucket_start,granularity)
);
-- h2mp:statement
INSERT INTO traffic_usage_buckets_new SELECT tenant_id,user_id,instance_id,'',bucket_start,granularity,tx_bytes,rx_bytes,updated_at FROM traffic_usage_buckets;
-- h2mp:statement
DROP TABLE traffic_usage_buckets;
-- h2mp:statement
ALTER TABLE traffic_usage_buckets_new RENAME TO traffic_usage_buckets;
-- h2mp:statement
CREATE INDEX idx_usage_buckets_tenant_bucket ON traffic_usage_buckets(tenant_id,bucket_start);
-- h2mp:statement
CREATE INDEX idx_usage_buckets_sub ON traffic_usage_buckets(tenant_id,subscription_key,bucket_start);
-- h2mp:statement
CREATE TABLE online_sessions_new (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), instance_id TEXT NOT NULL REFERENCES hysteria_instances(id),
  auth_id TEXT NOT NULL, user_id TEXT NOT NULL REFERENCES users(id), subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL,
  online_count BIGINT NOT NULL DEFAULT 0 CHECK (online_count >= 0), observed_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (tenant_id,instance_id,auth_id)
);
-- h2mp:statement
INSERT INTO online_sessions_new SELECT tenant_id,instance_id,user_id,user_id,NULL,online_count,observed_at,updated_at FROM online_sessions;
-- h2mp:statement
DROP TABLE online_sessions;
-- h2mp:statement
ALTER TABLE online_sessions_new RENAME TO online_sessions;
-- h2mp:statement
CREATE INDEX idx_online_sessions_tenant_user ON online_sessions(tenant_id,user_id);
-- h2mp:statement
CREATE INDEX idx_online_sessions_sub ON online_sessions(tenant_id,subscription_id);
-- h2mp:statement
CREATE TABLE usage_retention_baselines_new (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), user_id TEXT NOT NULL REFERENCES users(id),
  subscription_key TEXT NOT NULL DEFAULT '', pruned_before TIMESTAMPTZ NOT NULL,
  tx_bytes BIGINT NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0), rx_bytes BIGINT NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
  updated_at TIMESTAMPTZ NOT NULL, PRIMARY KEY (tenant_id,user_id,subscription_key)
);
-- h2mp:statement
INSERT INTO usage_retention_baselines_new SELECT tenant_id,user_id,'',pruned_before,tx_bytes,rx_bytes,updated_at FROM usage_retention_baselines;
-- h2mp:statement
DROP TABLE usage_retention_baselines;
-- h2mp:statement
ALTER TABLE usage_retention_baselines_new RENAME TO usage_retention_baselines;
-- h2mp:statement
ALTER TABLE server_agents ADD COLUMN protocol_capabilities JSONB NOT NULL DEFAULT '[]'::jsonb;
-- h2mp:statement
ALTER TABLE server_agents ADD COLUMN authd_revision TEXT NOT NULL DEFAULT '';
-- h2mp:statement
ALTER TABLE server_agents ADD COLUMN authd_capabilities JSONB NOT NULL DEFAULT '[]'::jsonb;

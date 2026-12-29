# 01 — Migration, Schema and Database Remediation (MIG / DB)

> **Phase 0.7 authority note (normative):** Superseded/amended by `docs/soosisvpn/phase-0.7-final-design-remediation/05-database-and-migration-final-contract.md` where conflicting: `traffic_quotas.origin_key` and quota migration/new-sub initialization (`NEW-01`), `reseller_withdrawals.version` (`FIN-03`), `bot_activation_state.status='disabled'`, hard-delete matrix/idempotency (`MIG-04`), retention fields no longer drive deletion (`13-retention-policy-correction.md`). Phase 0.7 prevails. No implementation/tests/runtime evidence exists.

**Status:** Normative design correction (amended by Phase 0.7); not implemented/tested/runtime verified. Supersedes conflicting Phase 0.3 `01`/`06` and Phase 0.4 findings MIG-01..09, DB-01..09.

## 1. Migration runner and FK-safe procedure

### 1.1 Required runner extension (SQLite)

Existing `migrations/runner.go` applies one migration in one transaction, while SQLite connections always set `foreign_keys(1)` (`store/sqlite/sqlite.go:100-104`). Add a migration header directive read only by the SQLite runner before `BeginTx` on the dedicated migration connection:

```sql
-- h2mp:foreign_keys=off
```

Exact behavior for a SQLite migration containing that header:

1. Runner obtains a dedicated `*sql.Conn` (not pooled queries), executes `PRAGMA foreign_keys=OFF` **outside** any transaction, then `BEGIN IMMEDIATE` (`_txlock=immediate`).
2. Execute all statements in order; on any error rollback, restore `PRAGMA foreign_keys=ON` on the connection, return `ProblemMigrationFailed`.
3. Before commit, execute `PRAGMA foreign_key_check`; if it returns any row, rollback and fail.
4. Commit; execute `PRAGMA foreign_keys=ON`; close connection. The migration ledger insert is inside the same transaction as the statements.
5. Header is forbidden unless migration explicitly needs parent-table rebuild; PostgreSQL files ignore the comment. Add runner unit tests for FK-off/rollback/foreign_key_check/connection reuse.

### 1.2 Migration files (paired names/versions)

- `0018_multisub_schema`: SQLite header `-- h2mp:foreign_keys=off`; changed existing tables + `data_migrations` + `server_agents` protocol columns + `accounting_gaps`/`usage_retention_baselines` subscription scope.
- `0019_commerce_schema`: all commerce/financial/outbox/notification/confirmation/token/support tables and indexes.
- `0020_retention_triggers_grants`: ledger/refund/reversal triggers, retention indexes, PostgreSQL functions/triggers and runtime-role revoke statements (roles.sql also updated/re-run).
- Data backfill is a separate idempotent application phase `0001_multisub_backfill_v17` recorded in `data_migrations`; exact algorithm in §4. DDL never silently deletes/dedups legacy data.

## 2. SQLite exact DDL

### 2.1 `0018_multisub_schema` (SQLite; FK-off header)

```sql
-- h2mp:foreign_keys=off
CREATE TABLE data_migrations (
  name TEXT PRIMARY KEY,
  version INTEGER NOT NULL CHECK (version >= 1),
  status TEXT NOT NULL CHECK (status IN ('pending','running','completed','failed')),
  checksum TEXT NOT NULL CHECK (length(checksum)=64),
  started_at TEXT, completed_at TEXT,
  error_code TEXT NOT NULL DEFAULT '', error_detail TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL
);
CREATE TRIGGER data_migrations_completed_immutable BEFORE UPDATE ON data_migrations
WHEN OLD.status='completed' BEGIN SELECT RAISE(ABORT,'completed data migration is immutable'); END;

CREATE TABLE subscriptions_new (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  user_id TEXT NOT NULL REFERENCES users(id), access_profile_id TEXT NOT NULL REFERENCES access_profiles(id),
  label TEXT NOT NULL DEFAULT '', token_prefix TEXT NOT NULL, token_hash TEXT NOT NULL UNIQUE,
  token_ciphertext BLOB NOT NULL DEFAULT X'',
  status TEXT NOT NULL CHECK (status IN ('active','expired','quota_exceeded','revoked')),
  formats TEXT NOT NULL DEFAULT '[]', expires_at TEXT, last_fetched_at TEXT,
  fetch_count INTEGER NOT NULL DEFAULT 0 CHECK (fetch_count >= 0), rotated_at TEXT,
  max_concurrent_connections INTEGER NOT NULL DEFAULT 0 CHECK (max_concurrent_connections >= 0),
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1)
);
INSERT INTO subscriptions_new (id,tenant_id,user_id,access_profile_id,label,token_prefix,token_hash,token_ciphertext,status,formats,expires_at,last_fetched_at,fetch_count,rotated_at,max_concurrent_connections,created_at,updated_at,version)
SELECT id,tenant_id,user_id,access_profile_id,'',token_prefix,token_hash,COALESCE(token_ciphertext,X''),status,formats,expires_at,last_fetched_at,fetch_count,rotated_at,max_concurrent_connections,created_at,updated_at,version FROM subscriptions;
DROP TABLE subscriptions;
ALTER TABLE subscriptions_new RENAME TO subscriptions;
CREATE INDEX idx_subscriptions_user_status ON subscriptions(tenant_id,user_id,status);
CREATE INDEX idx_subscriptions_user_created ON subscriptions(tenant_id,user_id,created_at);
CREATE INDEX idx_subscriptions_tenant_status ON subscriptions(tenant_id,status);

ALTER TABLE user_credentials ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE CASCADE;
DROP INDEX uq_user_credentials_active;
CREATE UNIQUE INDEX uq_user_credentials_active_legacy ON user_credentials(tenant_id,user_id,kind) WHERE status='active' AND subscription_id IS NULL;
CREATE UNIQUE INDEX uq_user_credentials_active_subscription ON user_credentials(tenant_id,subscription_id,kind) WHERE status='active' AND subscription_id IS NOT NULL;
CREATE INDEX idx_user_credentials_subscription ON user_credentials(tenant_id,subscription_id);

CREATE TABLE traffic_quotas_new (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  subject_type TEXT NOT NULL CHECK (subject_type IN ('user','access_profile','subscription')),
  subject_id TEXT NOT NULL,
  period TEXT NOT NULL CHECK (period IN ('daily','weekly','monthly','total')),
  limit_bytes INTEGER NOT NULL CHECK (limit_bytes >= 0), reset_anchor TEXT NOT NULL,
  action TEXT NOT NULL CHECK (action IN ('disable','block_auth','notify_only')),
  enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0,1)),
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1)
);
INSERT INTO traffic_quotas_new SELECT id,tenant_id,subject_type,subject_id,period,limit_bytes,reset_anchor,action,enabled,created_at,updated_at,version FROM traffic_quotas;
DROP TABLE traffic_quotas;
ALTER TABLE traffic_quotas_new RENAME TO traffic_quotas;
CREATE UNIQUE INDEX uq_traffic_quotas_active ON traffic_quotas(tenant_id,subject_type,subject_id,period) WHERE enabled=1;
CREATE INDEX idx_traffic_quotas_subject ON traffic_quotas(tenant_id,subject_type,subject_id);

ALTER TABLE traffic_usage_events ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
CREATE INDEX idx_usage_events_tenant_sub_window ON traffic_usage_events(tenant_id,subscription_id,window_start);
ALTER TABLE quota_reservations ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
CREATE INDEX idx_quota_reservations_sub_status ON quota_reservations(tenant_id,subscription_id,status);
ALTER TABLE usage_resets ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
CREATE INDEX idx_usage_resets_sub_reset ON usage_resets(tenant_id,subscription_id,reset_at);
ALTER TABLE offline_overruns ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
CREATE INDEX idx_offline_overruns_sub ON offline_overruns(tenant_id,subscription_id,recorded_at);
ALTER TABLE offline_conflicts ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
CREATE INDEX idx_offline_conflicts_sub ON offline_conflicts(tenant_id,subscription_id,recorded_at);
ALTER TABLE accounting_gaps ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
CREATE INDEX idx_accounting_gaps_sub_status ON accounting_gaps(tenant_id,subscription_id,status);

CREATE TABLE traffic_usage_buckets_new (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), user_id TEXT NOT NULL REFERENCES users(id),
  instance_id TEXT NOT NULL REFERENCES hysteria_instances(id),
  subscription_key TEXT NOT NULL DEFAULT '', bucket_start TEXT NOT NULL,
  granularity TEXT NOT NULL CHECK (granularity IN ('hour','day','month')),
  tx_bytes INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0), rx_bytes INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
  updated_at TEXT NOT NULL,
  PRIMARY KEY (tenant_id,user_id,instance_id,subscription_key,bucket_start,granularity)
);
INSERT INTO traffic_usage_buckets_new (tenant_id,user_id,instance_id,subscription_key,bucket_start,granularity,tx_bytes,rx_bytes,updated_at)
SELECT tenant_id,user_id,instance_id,'',bucket_start,granularity,tx_bytes,rx_bytes,updated_at FROM traffic_usage_buckets;
DROP TABLE traffic_usage_buckets;
ALTER TABLE traffic_usage_buckets_new RENAME TO traffic_usage_buckets;
CREATE INDEX idx_usage_buckets_tenant_bucket ON traffic_usage_buckets(tenant_id,bucket_start);
CREATE INDEX idx_usage_buckets_sub ON traffic_usage_buckets(tenant_id,subscription_key,bucket_start);

CREATE TABLE online_sessions_new (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), instance_id TEXT NOT NULL REFERENCES hysteria_instances(id),
  auth_id TEXT NOT NULL, user_id TEXT NOT NULL REFERENCES users(id),
  subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL,
  online_count INTEGER NOT NULL DEFAULT 0 CHECK (online_count >= 0),
  observed_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  PRIMARY KEY (tenant_id,instance_id,auth_id)
);
INSERT INTO online_sessions_new (tenant_id,instance_id,auth_id,user_id,subscription_id,online_count,observed_at,updated_at)
SELECT tenant_id,instance_id,user_id,user_id,NULL,online_count,observed_at,updated_at FROM online_sessions;
DROP TABLE online_sessions;
ALTER TABLE online_sessions_new RENAME TO online_sessions;
CREATE INDEX idx_online_sessions_tenant_user ON online_sessions(tenant_id,user_id);
CREATE INDEX idx_online_sessions_sub ON online_sessions(tenant_id,subscription_id);

CREATE TABLE usage_retention_baselines_new (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), user_id TEXT NOT NULL REFERENCES users(id),
  subscription_key TEXT NOT NULL DEFAULT '', pruned_before TEXT NOT NULL,
  tx_bytes INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0), rx_bytes INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
  updated_at TEXT NOT NULL, PRIMARY KEY (tenant_id,user_id,subscription_key)
);
INSERT INTO usage_retention_baselines_new SELECT tenant_id,user_id,'',pruned_before,tx_bytes,rx_bytes,updated_at FROM usage_retention_baselines;
DROP TABLE usage_retention_baselines;
ALTER TABLE usage_retention_baselines_new RENAME TO usage_retention_baselines;

ALTER TABLE server_agents ADD COLUMN protocol_capabilities TEXT NOT NULL DEFAULT '[]';
ALTER TABLE server_agents ADD COLUMN authd_revision TEXT NOT NULL DEFAULT '';
ALTER TABLE server_agents ADD COLUMN authd_capabilities TEXT NOT NULL DEFAULT '[]';
```

### 2.2 `0019_commerce_schema` (SQLite)

```sql
CREATE TABLE telegram_customers (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  telegram_user_id TEXT NOT NULL CHECK (telegram_user_id NOT GLOB '*[^0-9]*' AND length(telegram_user_id) BETWEEN 1 AND 20),
  telegram_username TEXT NOT NULL DEFAULT '', first_name TEXT NOT NULL DEFAULT '', last_name TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL CHECK (status IN ('active','blocked')), blocked_at TEXT,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE (tenant_id,telegram_user_id)
);
CREATE INDEX idx_telegram_customers_status ON telegram_customers(tenant_id,status);
CREATE TABLE telegram_admins (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), telegram_user_id TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0,1)), note TEXT NOT NULL DEFAULT '',
  created_by_admin_id TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  UNIQUE (tenant_id,telegram_user_id)
);
CREATE TABLE processed_telegram_updates (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), update_id TEXT NOT NULL, status TEXT NOT NULL,
  created_at TEXT NOT NULL, retention_expires_at TEXT NOT NULL, PRIMARY KEY (tenant_id,update_id)
);
CREATE INDEX idx_processed_updates_expires ON processed_telegram_updates(retention_expires_at);
CREATE TABLE commerce_settings (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), key TEXT NOT NULL, value TEXT NOT NULL DEFAULT '{}',
  updated_by TEXT, updated_at TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
  PRIMARY KEY (tenant_id,key)
);
CREATE TABLE bot_text_templates (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), key TEXT NOT NULL, body TEXT NOT NULL,
  updated_by TEXT, updated_at TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
  PRIMARY KEY (tenant_id,key)
);
CREATE TABLE bot_token_versions (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  version INTEGER NOT NULL CHECK (version >= 1),
  token_fingerprint TEXT NOT NULL, token_ciphertext BLOB NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('pending_validation','validated_pending_activation','active','previous_valid','superseded','failed','revoked')),
  telegram_bot_id TEXT, telegram_username TEXT, validated_at TEXT, activation_started_at TEXT,
  activated_at TEXT, retired_at TEXT, failure_code TEXT NOT NULL DEFAULT '', created_by_administrator_id TEXT,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  UNIQUE (tenant_id,version), UNIQUE (tenant_id,token_fingerprint)
);
CREATE UNIQUE INDEX uq_bot_token_active ON bot_token_versions(tenant_id) WHERE status='active';
CREATE UNIQUE INDEX uq_bot_token_previous ON bot_token_versions(tenant_id) WHERE status='previous_valid';
CREATE TABLE bot_activation_state (
  tenant_id TEXT PRIMARY KEY REFERENCES tenants(id),
  desired_token_version_id TEXT REFERENCES bot_token_versions(id),
  active_token_version_id TEXT REFERENCES bot_token_versions(id),
  previous_token_version_id TEXT REFERENCES bot_token_versions(id),
  status TEXT NOT NULL CHECK (status IN ('idle','pending_activation','activating','active','rolling_back','failed')),
  activation_deadline TEXT, last_bot_report_at TEXT, failure_code TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1)
);
CREATE TABLE sensitive_operation_requests (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  action TEXT NOT NULL CHECK (action IN ('payment_decision','wallet_topup_decision','wallet_adjustment','refund_decision','withdrawal_request','withdrawal_decision','overpayment_resolution','subscription_financial_mutation','subscription_delete','admin_action')),
  resource_type TEXT NOT NULL, resource_id TEXT NOT NULL, resource_version INTEGER,
  parameters TEXT NOT NULL DEFAULT '{}', encrypted_secrets BLOB, request_hash TEXT NOT NULL CHECK (length(request_hash)=64),
  requested_by_admin_telegram_id TEXT, requested_by_telegram_id TEXT,
  status TEXT NOT NULL CHECK (status IN ('pending_confirmation','challenge_issued','completed','rejected','expired','failed','cancelled')),
  confirmation_token_hash TEXT, challenge_issued_at TEXT, challenge_expires_at TEXT, token_consumed_at TEXT,
  confirmed_by_administrator_id TEXT,
  confirmation_channel TEXT NOT NULL DEFAULT 'web_panel' CHECK (confirmation_channel IN ('web_panel','independent')),
  result_code TEXT NOT NULL DEFAULT '', result_ref TEXT,
  idempotency_key TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1), UNIQUE (tenant_id,idempotency_key)
);
CREATE INDEX idx_sensitive_ops_status_expires ON sensitive_operation_requests(tenant_id,status,challenge_expires_at);
CREATE INDEX idx_sensitive_ops_resource ON sensitive_operation_requests(tenant_id,resource_type,resource_id);

CREATE TABLE commerce_products (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL CHECK (kind IN ('paid','gift','volume_addon','time_addon')),
  access_profile_id TEXT REFERENCES access_profiles(id),
  duration_days INTEGER CHECK (duration_days IS NULL OR duration_days > 0),
  volume_limit_bytes INTEGER CHECK (volume_limit_bytes IS NULL OR volume_limit_bytes >= 0),
  max_concurrent_connections INTEGER NOT NULL DEFAULT 0 CHECK (max_concurrent_connections >= 0),
  price_irr INTEGER NOT NULL DEFAULT 0 CHECK (price_irr >= 0),
  active INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0,1)), deleted_at TEXT,
  total_capacity INTEGER CHECK (total_capacity IS NULL OR total_capacity > 0),
  sold_count INTEGER NOT NULL DEFAULT 0 CHECK (sold_count >= 0), display_order INTEGER NOT NULL DEFAULT 0,
  settings TEXT NOT NULL DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
  CHECK (total_capacity IS NULL OR sold_count <= total_capacity), CHECK (kind <> 'gift' OR price_irr = 0)
);
CREATE UNIQUE INDEX uq_products_active_name ON commerce_products(tenant_id,name) WHERE deleted_at IS NULL;
CREATE INDEX idx_products_catalog ON commerce_products(tenant_id,active,kind,display_order);
CREATE TABLE gift_claims (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  customer_id TEXT NOT NULL REFERENCES telegram_customers(id), product_id TEXT NOT NULL REFERENCES commerce_products(id),
  h2mp_user_id TEXT NOT NULL REFERENCES users(id), h2mp_subscription_id TEXT,
  claimed_at TEXT NOT NULL, status TEXT NOT NULL CHECK (status IN ('active','expired','deleted')),
  product_snapshot TEXT NOT NULL DEFAULT '{}', deleted_at TEXT, UNIQUE (tenant_id,customer_id,product_id)
);
CREATE INDEX idx_gift_claims_customer ON gift_claims(tenant_id,customer_id,claimed_at);
CREATE INDEX idx_gift_claims_status ON gift_claims(tenant_id,status);
CREATE TABLE orders (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  purpose TEXT NOT NULL CHECK (purpose IN ('new_subscription','renewal','new_independent_subscription','volume_addon','time_addon')),
  product_id TEXT REFERENCES commerce_products(id), product_snapshot TEXT NOT NULL DEFAULT '{}',
  target_h2mp_subscription_id TEXT, target_h2mp_user_id TEXT REFERENCES users(id),
  subtotal_irr INTEGER NOT NULL CHECK (subtotal_irr >= 0), discount_irr INTEGER NOT NULL DEFAULT 0 CHECK (discount_irr >= 0),
  amount_irr INTEGER NOT NULL CHECK (amount_irr >= 0),
  status TEXT NOT NULL CHECK (status IN ('pending_payment','partially_paid','paid','cancelled','failed','refund_requested','refunded')),
  payment_method TEXT CHECK (payment_method IS NULL OR payment_method IN ('card_to_card','wallet','gateway')),
  paid_amount_irr INTEGER NOT NULL DEFAULT 0 CHECK (paid_amount_irr >= 0), client_request_id TEXT NOT NULL,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL, paid_at TEXT, cancelled_at TEXT, refunded_at TEXT,
  version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
  CHECK (amount_irr = subtotal_irr - discount_irr), CHECK (paid_amount_irr <= amount_irr),
  CHECK (status <> 'paid' OR paid_amount_irr = amount_irr), CHECK (status <> 'refunded' OR refunded_at IS NOT NULL),
  UNIQUE (tenant_id,customer_id,client_request_id)
);
CREATE INDEX idx_orders_customer_created ON orders(tenant_id,customer_id,created_at);
CREATE INDEX idx_orders_status ON orders(tenant_id,status);
CREATE TABLE order_settlements (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), order_id TEXT NOT NULL UNIQUE REFERENCES orders(id),
  qualified_amount_irr INTEGER NOT NULL CHECK (qualified_amount_irr >= 0),
  loyalty_amount_irr INTEGER NOT NULL DEFAULT 0 CHECK (loyalty_amount_irr >= 0),
  referral_amount_irr INTEGER NOT NULL DEFAULT 0 CHECK (referral_amount_irr >= 0),
  commission_amount_irr INTEGER NOT NULL DEFAULT 0 CHECK (commission_amount_irr >= 0),
  attribution_snapshot TEXT NOT NULL DEFAULT '{}', settled_at TEXT NOT NULL, created_at TEXT NOT NULL
);
CREATE TABLE order_fulfillments (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), order_id TEXT NOT NULL UNIQUE REFERENCES orders(id),
  action TEXT NOT NULL CHECK (action IN ('create_subscription','renew_subscription','create_independent_subscription','add_volume','add_time')),
  h2mp_user_id TEXT NOT NULL REFERENCES users(id), h2mp_subscription_id TEXT,
  h2mp_subscription_snapshot TEXT NOT NULL DEFAULT '{}',
  status TEXT NOT NULL CHECK (status IN ('effect_pending','retrying','enforced','failed_retryable','dead_letter','manual_review','compensated','cancelled')),
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL, completed_at TEXT
);
CREATE TABLE payments (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  customer_id TEXT NOT NULL REFERENCES telegram_customers(id), order_id TEXT REFERENCES orders(id),
  purpose TEXT NOT NULL CHECK (purpose IN ('order_payment','wallet_topup')),
  method TEXT NOT NULL CHECK (method IN ('card_to_card','wallet','gateway')),
  status TEXT NOT NULL CHECK (status IN ('pending','awaiting_review','approved','rejected','failed','cancelled','refunded')),
  amount_irr INTEGER NOT NULL CHECK (amount_irr > 0), currency TEXT NOT NULL DEFAULT 'IRR',
  idempotency_key TEXT NOT NULL, gateway_provider TEXT, gateway_payment_id TEXT, gateway_payload TEXT,
  approved_at TEXT, rejected_at TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
  CHECK ((purpose='order_payment' AND order_id IS NOT NULL) OR (purpose='wallet_topup' AND order_id IS NULL)),
  UNIQUE (tenant_id,idempotency_key)
);
CREATE INDEX idx_payments_order ON payments(tenant_id,order_id);
CREATE INDEX idx_payments_customer_created ON payments(tenant_id,customer_id,created_at);
CREATE INDEX idx_payments_status ON payments(tenant_id,status);
CREATE TABLE wallet_topups (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  payment_id TEXT NOT NULL UNIQUE REFERENCES payments(id),
  amount_irr INTEGER NOT NULL CHECK (amount_irr > 0), created_at TEXT NOT NULL, reviewed_at TEXT
);
CREATE INDEX idx_wallet_topups_customer ON wallet_topups(tenant_id,customer_id,created_at);
CREATE TABLE payment_receipts (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), payment_id TEXT NOT NULL REFERENCES payments(id),
  submitter_customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  admin_chat_id TEXT NOT NULL, admin_message_id TEXT, source_chat_id TEXT, source_message_id TEXT,
  receipt_caption_token TEXT, telegram_file_id TEXT,
  status TEXT NOT NULL CHECK (status IN ('pending','available','unavailable','superseded')),
  reviewed_by_telegram_admin_id TEXT, reviewed_at TEXT, rejection_reason TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE INDEX idx_receipts_payment ON payment_receipts(tenant_id,payment_id,created_at);
CREATE INDEX idx_receipts_status ON payment_receipts(tenant_id,status,created_at);
CREATE TABLE payment_decisions (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), payment_id TEXT NOT NULL UNIQUE REFERENCES payments(id),
  receipt_id TEXT REFERENCES payment_receipts(id), decision TEXT NOT NULL CHECK (decision IN ('approved','rejected')),
  decided_by_telegram_admin_id TEXT NOT NULL, decided_at TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '',
  idempotency_key TEXT NOT NULL, confirmation_id TEXT REFERENCES sensitive_operation_requests(id), created_at TEXT NOT NULL,
  UNIQUE (tenant_id,idempotency_key)
);
CREATE TABLE overpayment_cases (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), order_id TEXT NOT NULL REFERENCES orders(id),
  customer_id TEXT NOT NULL REFERENCES telegram_customers(id), payment_id TEXT REFERENCES payments(id),
  excess_amount_irr INTEGER NOT NULL CHECK (excess_amount_irr > 0),
  status TEXT NOT NULL CHECK (status IN ('pending_review','resolved','rejected')),
  resolution TEXT NOT NULL DEFAULT '' CHECK (resolution IN ('','no_credit_writeoff','manual_wallet_adjustment','external_refund')),
  resolved_by_admin_telegram_id TEXT, resolved_at TEXT, idempotency_key TEXT NOT NULL,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE (tenant_id,idempotency_key)
);
CREATE INDEX idx_overpayment_status ON overpayment_cases(tenant_id,status);
CREATE TABLE wallets (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  owner_type TEXT NOT NULL CHECK (owner_type IN ('customer','reseller')), owner_id TEXT NOT NULL CHECK (length(owner_id)>0),
  currency TEXT NOT NULL DEFAULT 'IRR', balance_irr INTEGER NOT NULL DEFAULT 0,
  version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1), created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  UNIQUE (tenant_id,owner_type,owner_id)
);
CREATE INDEX idx_wallets_owner ON wallets(tenant_id,owner_type);
CREATE TABLE attribution_links (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  owner_type TEXT NOT NULL CHECK (owner_type IN ('customer','reseller')), owner_id TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE, active INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0,1)),
  created_at TEXT NOT NULL, disabled_at TEXT
);
CREATE UNIQUE INDEX uq_attribution_active_owner ON attribution_links(tenant_id,owner_type,owner_id) WHERE active=1;
CREATE TABLE customer_attributions (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  attribution_type TEXT NOT NULL CHECK (attribution_type IN ('referral','reseller')),
  referrer_customer_id TEXT REFERENCES telegram_customers(id), reseller_id TEXT,
  link_id TEXT REFERENCES attribution_links(id), attributed_at TEXT NOT NULL, PRIMARY KEY (tenant_id,customer_id),
  CHECK ((attribution_type='referral' AND referrer_customer_id IS NOT NULL AND reseller_id IS NULL) OR (attribution_type='reseller' AND reseller_id IS NOT NULL AND referrer_customer_id IS NULL))
);
CREATE TABLE reseller_applications (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  status TEXT NOT NULL CHECK (status IN ('pending','approved','rejected')), reason TEXT NOT NULL DEFAULT '',
  reviewed_by_telegram_admin_id TEXT, reviewed_at TEXT, created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX uq_reseller_application_active ON reseller_applications(tenant_id,customer_id) WHERE status IN ('pending','approved');
CREATE TABLE resellers (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL UNIQUE REFERENCES telegram_customers(id),
  status TEXT NOT NULL CHECK (status IN ('active','suspended')), approved_at TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE reseller_withdrawals (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), reseller_id TEXT NOT NULL REFERENCES resellers(id),
  wallet_id TEXT NOT NULL REFERENCES wallets(id), amount_irr INTEGER NOT NULL CHECK (amount_irr > 0),
  status TEXT NOT NULL CHECK (status IN ('processing','paid','rejected')),
  first_name TEXT NOT NULL, last_name TEXT NOT NULL, card_number_ciphertext BLOB NOT NULL, card_last4 TEXT,
  sensitive_operation_id TEXT UNIQUE REFERENCES sensitive_operation_requests(id),
  idempotency_key TEXT NOT NULL, requested_at TEXT NOT NULL, reviewed_at TEXT, paid_at TEXT,
  reviewed_by_admin_telegram_id TEXT, reason TEXT NOT NULL DEFAULT '', UNIQUE (tenant_id,idempotency_key)
);
CREATE INDEX idx_withdrawals_status ON reseller_withdrawals(tenant_id,status,created_at);
CREATE TABLE refunds (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), order_id TEXT NOT NULL REFERENCES orders(id),
  payment_id TEXT REFERENCES payments(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  amount_irr INTEGER NOT NULL CHECK (amount_irr > 0),
  status TEXT NOT NULL CHECK (status IN ('requested','approved','rejected','completed')),
  reason TEXT NOT NULL DEFAULT '', requested_at TEXT NOT NULL, reviewed_at TEXT, completed_at TEXT,
  processed_by_admin_telegram_id TEXT, sensitive_operation_id TEXT REFERENCES sensitive_operation_requests(id),
  idempotency_key TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
  UNIQUE (tenant_id,idempotency_key)
);
CREATE UNIQUE INDEX uq_refunds_active_order ON refunds(tenant_id,order_id) WHERE status IN ('requested','approved','completed');
CREATE INDEX idx_refunds_status ON refunds(tenant_id,status,created_at);
CREATE TABLE wallet_ledger_entries (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), wallet_id TEXT NOT NULL REFERENCES wallets(id),
  entry_type TEXT NOT NULL CHECK (entry_type IN ('topup','order_payment','loyalty_reward','referral_reward','reseller_commission','manual_adjustment','refund_reversal','reward_reversal','commission_reversal','withdrawal_reserve','withdrawal_release','withdrawal_paid','debt_settlement')),
  amount_irr INTEGER NOT NULL, balance_after_irr INTEGER NOT NULL,
  reference_type TEXT, reference_id TEXT, order_id TEXT REFERENCES orders(id), payment_id TEXT REFERENCES payments(id),
  settlement_id TEXT REFERENCES order_settlements(id), refund_id TEXT REFERENCES refunds(id),
  withdrawal_id TEXT REFERENCES reseller_withdrawals(id), reversal_of_entry_id TEXT REFERENCES wallet_ledger_entries(id),
  idempotency_key TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '',
  actor_type TEXT NOT NULL CHECK (actor_type IN ('admin','api_key','agent','system','cli','public_subscription')),
  actor_id TEXT, metadata TEXT NOT NULL DEFAULT '{}', created_at TEXT NOT NULL,
  CHECK ((entry_type='withdrawal_paid' AND amount_irr=0) OR (entry_type<>'withdrawal_paid' AND amount_irr<>0)),
  UNIQUE (tenant_id,idempotency_key)
);
CREATE INDEX idx_ledger_wallet_created ON wallet_ledger_entries(tenant_id,wallet_id,created_at);
CREATE INDEX idx_ledger_reference ON wallet_ledger_entries(tenant_id,reference_type,reference_id);
CREATE INDEX idx_ledger_reversal ON wallet_ledger_entries(tenant_id,reversal_of_entry_id);
CREATE UNIQUE INDEX uq_ledger_settlement_reward ON wallet_ledger_entries(tenant_id,settlement_id,entry_type,wallet_id) WHERE settlement_id IS NOT NULL AND entry_type IN ('loyalty_reward','referral_reward','reseller_commission');
CREATE UNIQUE INDEX uq_ledger_refund_reversal ON wallet_ledger_entries(tenant_id,refund_id,reversal_of_entry_id) WHERE refund_id IS NOT NULL AND reversal_of_entry_id IS NOT NULL;
CREATE TABLE support_conversations (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  status TEXT NOT NULL CHECK (status IN ('open','closed')), created_at TEXT NOT NULL, last_activity_at TEXT NOT NULL,
  closed_at TEXT, retention_expires_at TEXT NOT NULL
);
CREATE INDEX idx_support_conv_customer ON support_conversations(tenant_id,customer_id,status);
CREATE INDEX idx_support_conv_retention ON support_conversations(retention_expires_at);
CREATE TABLE support_messages (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  conversation_id TEXT NOT NULL REFERENCES support_conversations(id) ON DELETE CASCADE,
  direction TEXT NOT NULL CHECK (direction IN ('customer_to_admin','admin_to_customer')),
  message_type TEXT NOT NULL CHECK (message_type IN ('text','photo','file')), text_body TEXT,
  telegram_file_id TEXT, admin_telegram_id TEXT, telegram_message_id TEXT,
  created_at TEXT NOT NULL, retention_expires_at TEXT NOT NULL
);
CREATE UNIQUE INDEX uq_support_message_tg ON support_messages(tenant_id,conversation_id,direction,telegram_message_id) WHERE telegram_message_id IS NOT NULL;
CREATE INDEX idx_support_msg_conv ON support_messages(tenant_id,conversation_id,created_at);
CREATE INDEX idx_support_msg_retention ON support_messages(retention_expires_at);
CREATE TABLE commerce_notifications (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  kind TEXT NOT NULL, dedupe_key TEXT NOT NULL, payload TEXT NOT NULL DEFAULT '{}',
  status TEXT NOT NULL CHECK (status IN ('pending','sent','failed','dead_letter')),
  attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0), next_attempt_at TEXT NOT NULL,
  last_error TEXT NOT NULL DEFAULT '', telegram_message_id TEXT,
  lease_owner TEXT, lease_token TEXT, lease_expires_at TEXT, lease_attempt INTEGER,
  resolved_at TEXT, payload_scrubbed_at TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, sent_at TEXT,
  UNIQUE (tenant_id,customer_id,dedupe_key)
);
CREATE INDEX idx_notifications_due ON commerce_notifications(status,next_attempt_at);
CREATE INDEX idx_notifications_customer ON commerce_notifications(tenant_id,customer_id,created_at);
CREATE INDEX idx_notifications_resolved ON commerce_notifications(status,sent_at);
CREATE TABLE commerce_notification_attempts (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  notification_id TEXT NOT NULL REFERENCES commerce_notifications(id) ON DELETE CASCADE,
  attempt INTEGER NOT NULL CHECK (attempt >= 1), lease_token TEXT NOT NULL UNIQUE, worker_id TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('leased','sent','failed','dead_letter','expired')),
  telegram_message_id TEXT, error_code TEXT NOT NULL DEFAULT '', started_at TEXT NOT NULL, finished_at TEXT,
  UNIQUE (notification_id,attempt)
);
CREATE INDEX idx_notification_attempts_finished ON commerce_notification_attempts(notification_id,finished_at);
CREATE TABLE external_effect_outbox (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  effect_type TEXT NOT NULL CHECK (effect_type IN ('authd_sync','agent_kick','subscription_enforce','subscription_disable','other_allowlisted')),
  aggregate_type TEXT NOT NULL, aggregate_id TEXT NOT NULL, dedupe_key TEXT NOT NULL,
  payload_version INTEGER NOT NULL DEFAULT 1, payload TEXT NOT NULL DEFAULT '{}',
  status TEXT NOT NULL CHECK (status IN ('pending','leased','dispatched','succeeded','failed','dead_letter','cancelled','compensated')),
  attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0), max_attempts INTEGER NOT NULL DEFAULT 8 CHECK (max_attempts >= 1),
  generation INTEGER NOT NULL DEFAULT 1 CHECK (generation >= 1), next_attempt_at TEXT NOT NULL,
  lease_owner TEXT, lease_token TEXT, lease_expires_at TEXT, operation_task_id TEXT REFERENCES operation_tasks(id),
  dispatched_at TEXT, last_error_code TEXT NOT NULL DEFAULT '', last_error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL, completed_at TEXT, UNIQUE (tenant_id,dedupe_key)
);
CREATE INDEX idx_effect_outbox_due ON external_effect_outbox(status,next_attempt_at);
CREATE INDEX idx_effect_outbox_aggregate ON external_effect_outbox(tenant_id,aggregate_type,aggregate_id);
CREATE INDEX idx_effect_outbox_task ON external_effect_outbox(operation_task_id);
CREATE INDEX idx_effect_outbox_completed ON external_effect_outbox(status,completed_at);
CREATE TABLE external_effect_attempts (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  effect_id TEXT NOT NULL REFERENCES external_effect_outbox(id) ON DELETE CASCADE,
  generation INTEGER NOT NULL CHECK (generation >= 1), attempt INTEGER NOT NULL CHECK (attempt >= 1),
  worker_id TEXT NOT NULL, lease_token TEXT NOT NULL UNIQUE,
  status TEXT NOT NULL CHECK (status IN ('leased','succeeded','failed','dead_letter','expired')),
  error_code TEXT NOT NULL DEFAULT '', error_detail TEXT NOT NULL DEFAULT '', evidence TEXT NOT NULL DEFAULT '{}',
  started_at TEXT NOT NULL, finished_at TEXT, UNIQUE (effect_id,generation,attempt)
);
CREATE INDEX idx_effect_attempts_finished ON external_effect_attempts(effect_id,finished_at);
CREATE INDEX idx_effect_attempts_effect ON external_effect_attempts(tenant_id,effect_id,generation,attempt);
CREATE TABLE commerce_idempotency (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), actor_kind TEXT NOT NULL, actor_id TEXT NOT NULL,
  route_scope TEXT NOT NULL, idempotency_key TEXT NOT NULL, request_hash TEXT NOT NULL CHECK (length(request_hash)=64),
  status TEXT NOT NULL CHECK (status IN ('pending','completed')), resource_type TEXT, resource_id TEXT,
  response_status INTEGER, response_body TEXT, created_at TEXT NOT NULL, expires_at TEXT NOT NULL, completed_at TEXT,
  UNIQUE (tenant_id,actor_kind,actor_id,route_scope,idempotency_key)
);
CREATE INDEX idx_commerce_idempotency_expires ON commerce_idempotency(expires_at);
```

### 2.3 Triggers (SQLite; `0020`)

```sql
CREATE TRIGGER wallet_ledger_no_update BEFORE UPDATE ON wallet_ledger_entries BEGIN SELECT RAISE(ABORT,'wallet_ledger_entries is append-only'); END;
CREATE TRIGGER wallet_ledger_no_delete BEFORE DELETE ON wallet_ledger_entries BEGIN SELECT RAISE(ABORT,'wallet_ledger_entries is append-only'); END;
CREATE TRIGGER refunds_validate_amount_ins BEFORE INSERT ON refunds
WHEN NEW.amount_irr <> (SELECT amount_irr FROM orders WHERE id=NEW.order_id)
BEGIN SELECT RAISE(ABORT,'refund amount must equal full order amount'); END;
CREATE TRIGGER refunds_validate_amount_upd BEFORE UPDATE OF amount_irr,order_id ON refunds
WHEN NEW.amount_irr <> (SELECT amount_irr FROM orders WHERE id=NEW.order_id)
BEGIN SELECT RAISE(ABORT,'refund amount must equal full order amount'); END;
CREATE TRIGGER ledger_reversal_cap BEFORE INSERT ON wallet_ledger_entries
WHEN NEW.reversal_of_entry_id IS NOT NULL AND
  (SELECT COALESCE(SUM(ABS(amount_irr)),0) FROM wallet_ledger_entries WHERE reversal_of_entry_id=NEW.reversal_of_entry_id) + ABS(NEW.amount_irr) >
  (SELECT ABS(amount_irr) FROM wallet_ledger_entries WHERE id=NEW.reversal_of_entry_id)
BEGIN SELECT RAISE(ABORT,'reversal exceeds original ledger amount'); END;
```

## 3. PostgreSQL exact DDL

### 3.1 `0018_multisub_schema` (PostgreSQL)

```sql
CREATE TABLE data_migrations (
  name TEXT PRIMARY KEY, version INTEGER NOT NULL CHECK (version >= 1),
  status TEXT NOT NULL CHECK (status IN ('pending','running','completed','failed')),
  checksum TEXT NOT NULL CHECK (length(checksum)=64), started_at TIMESTAMPTZ, completed_at TIMESTAMPTZ,
  error_code TEXT NOT NULL DEFAULT '', error_detail TEXT NOT NULL DEFAULT '', updated_at TIMESTAMPTZ NOT NULL
);
CREATE OR REPLACE FUNCTION h2mp_data_migration_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN IF OLD.status='completed' THEN RAISE EXCEPTION 'completed data migration is immutable'; END IF; RETURN NEW; END; $$;
CREATE TRIGGER data_migrations_completed_immutable BEFORE UPDATE ON data_migrations FOR EACH ROW EXECUTE FUNCTION h2mp_data_migration_immutable();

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
INSERT INTO subscriptions_new (id,tenant_id,user_id,access_profile_id,label,token_prefix,token_hash,token_ciphertext,status,formats,expires_at,last_fetched_at,fetch_count,rotated_at,max_concurrent_connections,created_at,updated_at,version)
SELECT id,tenant_id,user_id,access_profile_id,'',token_prefix,token_hash,token_ciphertext,status,formats,expires_at,last_fetched_at,fetch_count,rotated_at,max_concurrent_connections,created_at,updated_at,version FROM subscriptions;
DROP TABLE subscriptions;
ALTER TABLE subscriptions_new RENAME TO subscriptions;
CREATE INDEX idx_subscriptions_user_status ON subscriptions(tenant_id,user_id,status);
CREATE INDEX idx_subscriptions_user_created ON subscriptions(tenant_id,user_id,created_at);
CREATE INDEX idx_subscriptions_tenant_status ON subscriptions(tenant_id,status);

ALTER TABLE user_credentials ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE CASCADE;
DROP INDEX uq_user_credentials_active;
CREATE UNIQUE INDEX uq_user_credentials_active_legacy ON user_credentials(tenant_id,user_id,kind) WHERE status='active' AND subscription_id IS NULL;
CREATE UNIQUE INDEX uq_user_credentials_active_subscription ON user_credentials(tenant_id,subscription_id,kind) WHERE status='active' AND subscription_id IS NOT NULL;
CREATE INDEX idx_user_credentials_subscription ON user_credentials(tenant_id,subscription_id);

CREATE TABLE traffic_quotas_new (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  subject_type TEXT NOT NULL CHECK (subject_type IN ('user','access_profile','subscription')), subject_id TEXT NOT NULL,
  period TEXT NOT NULL CHECK (period IN ('daily','weekly','monthly','total')),
  limit_bytes BIGINT NOT NULL CHECK (limit_bytes >= 0), reset_anchor TEXT NOT NULL,
  action TEXT NOT NULL CHECK (action IN ('disable','block_auth','notify_only')),
  enabled BOOLEAN NOT NULL DEFAULT TRUE, created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL,
  version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1)
);
INSERT INTO traffic_quotas_new SELECT id,tenant_id,subject_type,subject_id,period,limit_bytes,reset_anchor,action,enabled,created_at,updated_at,version FROM traffic_quotas;
DROP TABLE traffic_quotas;
ALTER TABLE traffic_quotas_new RENAME TO traffic_quotas;
CREATE UNIQUE INDEX uq_traffic_quotas_active ON traffic_quotas(tenant_id,subject_type,subject_id,period) WHERE enabled=TRUE;
CREATE INDEX idx_traffic_quotas_subject ON traffic_quotas(tenant_id,subject_type,subject_id);

ALTER TABLE traffic_usage_events ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
CREATE INDEX idx_usage_events_tenant_sub_window ON traffic_usage_events(tenant_id,subscription_id,window_start);
ALTER TABLE quota_reservations ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
CREATE INDEX idx_quota_reservations_sub_status ON quota_reservations(tenant_id,subscription_id,status);
ALTER TABLE usage_resets ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
CREATE INDEX idx_usage_resets_sub_reset ON usage_resets(tenant_id,subscription_id,reset_at);
ALTER TABLE offline_overruns ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
CREATE INDEX idx_offline_overruns_sub ON offline_overruns(tenant_id,subscription_id,recorded_at);
ALTER TABLE offline_conflicts ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
CREATE INDEX idx_offline_conflicts_sub ON offline_conflicts(tenant_id,subscription_id,recorded_at);
ALTER TABLE accounting_gaps ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
CREATE INDEX idx_accounting_gaps_sub_status ON accounting_gaps(tenant_id,subscription_id,status);

CREATE TABLE traffic_usage_buckets_new (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), user_id TEXT NOT NULL REFERENCES users(id),
  instance_id TEXT NOT NULL REFERENCES hysteria_instances(id), subscription_key TEXT NOT NULL DEFAULT '',
  bucket_start TIMESTAMPTZ NOT NULL, granularity TEXT NOT NULL CHECK (granularity IN ('hour','day','month')),
  tx_bytes BIGINT NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0), rx_bytes BIGINT NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
  updated_at TIMESTAMPTZ NOT NULL, PRIMARY KEY (tenant_id,user_id,instance_id,subscription_key,bucket_start,granularity)
);
INSERT INTO traffic_usage_buckets_new SELECT tenant_id,user_id,instance_id,'',bucket_start,granularity,tx_bytes,rx_bytes,updated_at FROM traffic_usage_buckets;
DROP TABLE traffic_usage_buckets;
ALTER TABLE traffic_usage_buckets_new RENAME TO traffic_usage_buckets;
CREATE INDEX idx_usage_buckets_tenant_bucket ON traffic_usage_buckets(tenant_id,bucket_start);
CREATE INDEX idx_usage_buckets_sub ON traffic_usage_buckets(tenant_id,subscription_key,bucket_start);

CREATE TABLE online_sessions_new (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), instance_id TEXT NOT NULL REFERENCES hysteria_instances(id),
  auth_id TEXT NOT NULL, user_id TEXT NOT NULL REFERENCES users(id), subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL,
  online_count BIGINT NOT NULL DEFAULT 0 CHECK (online_count >= 0), observed_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (tenant_id,instance_id,auth_id)
);
INSERT INTO online_sessions_new SELECT tenant_id,instance_id,user_id,user_id,NULL,online_count,observed_at,updated_at FROM online_sessions;
DROP TABLE online_sessions;
ALTER TABLE online_sessions_new RENAME TO online_sessions;
CREATE INDEX idx_online_sessions_tenant_user ON online_sessions(tenant_id,user_id);
CREATE INDEX idx_online_sessions_sub ON online_sessions(tenant_id,subscription_id);

CREATE TABLE usage_retention_baselines_new (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), user_id TEXT NOT NULL REFERENCES users(id),
  subscription_key TEXT NOT NULL DEFAULT '', pruned_before TIMESTAMPTZ NOT NULL,
  tx_bytes BIGINT NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0), rx_bytes BIGINT NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
  updated_at TIMESTAMPTZ NOT NULL, PRIMARY KEY (tenant_id,user_id,subscription_key)
);
INSERT INTO usage_retention_baselines_new SELECT tenant_id,user_id,'',pruned_before,tx_bytes,rx_bytes,updated_at FROM usage_retention_baselines;
DROP TABLE usage_retention_baselines;
ALTER TABLE usage_retention_baselines_new RENAME TO usage_retention_baselines;

ALTER TABLE server_agents ADD COLUMN protocol_capabilities JSONB NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE server_agents ADD COLUMN authd_revision TEXT NOT NULL DEFAULT '';
ALTER TABLE server_agents ADD COLUMN authd_capabilities JSONB NOT NULL DEFAULT '[]'::jsonb;
```

### 3.2 `0019_commerce_schema` (PostgreSQL)

```sql
CREATE TABLE telegram_customers (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  telegram_user_id TEXT NOT NULL CHECK (telegram_user_id ~ '^[0-9]{1,20}$'),
  telegram_username TEXT NOT NULL DEFAULT '', first_name TEXT NOT NULL DEFAULT '', last_name TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL CHECK (status IN ('active','blocked')), blocked_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, UNIQUE (tenant_id,telegram_user_id)
);
CREATE INDEX idx_telegram_customers_status ON telegram_customers(tenant_id,status);
CREATE TABLE telegram_admins (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), telegram_user_id TEXT NOT NULL,
  enabled BOOLEAN NOT NULL DEFAULT TRUE, note TEXT NOT NULL DEFAULT '', created_by_admin_id TEXT,
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, UNIQUE (tenant_id,telegram_user_id)
);
CREATE TABLE processed_telegram_updates (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), update_id TEXT NOT NULL, status TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL, retention_expires_at TIMESTAMPTZ NOT NULL, PRIMARY KEY (tenant_id,update_id)
);
CREATE INDEX idx_processed_updates_expires ON processed_telegram_updates(retention_expires_at);
CREATE TABLE commerce_settings (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), key TEXT NOT NULL, value JSONB NOT NULL DEFAULT '{}'::jsonb,
  updated_by TEXT, updated_at TIMESTAMPTZ NOT NULL, version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1), PRIMARY KEY (tenant_id,key)
);
CREATE TABLE bot_text_templates (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), key TEXT NOT NULL, body TEXT NOT NULL,
  updated_by TEXT, updated_at TIMESTAMPTZ NOT NULL, version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1), PRIMARY KEY (tenant_id,key)
);
CREATE TABLE bot_token_versions (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), version INTEGER NOT NULL CHECK (version >= 1),
  token_fingerprint TEXT NOT NULL, token_ciphertext BYTEA NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('pending_validation','validated_pending_activation','active','previous_valid','superseded','failed','revoked')),
  telegram_bot_id TEXT, telegram_username TEXT, validated_at TIMESTAMPTZ, activation_started_at TIMESTAMPTZ,
  activated_at TIMESTAMPTZ, retired_at TIMESTAMPTZ, failure_code TEXT NOT NULL DEFAULT '', created_by_administrator_id TEXT,
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, UNIQUE (tenant_id,version), UNIQUE (tenant_id,token_fingerprint)
);
CREATE UNIQUE INDEX uq_bot_token_active ON bot_token_versions(tenant_id) WHERE status='active';
CREATE UNIQUE INDEX uq_bot_token_previous ON bot_token_versions(tenant_id) WHERE status='previous_valid';
CREATE TABLE bot_activation_state (
  tenant_id TEXT PRIMARY KEY REFERENCES tenants(id),
  desired_token_version_id TEXT REFERENCES bot_token_versions(id), active_token_version_id TEXT REFERENCES bot_token_versions(id),
  previous_token_version_id TEXT REFERENCES bot_token_versions(id),
  status TEXT NOT NULL CHECK (status IN ('idle','pending_activation','activating','active','rolling_back','failed')),
  activation_deadline TIMESTAMPTZ, last_bot_report_at TIMESTAMPTZ, failure_code TEXT NOT NULL DEFAULT '',
  updated_at TIMESTAMPTZ NOT NULL, version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1)
);
CREATE TABLE sensitive_operation_requests (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  action TEXT NOT NULL CHECK (action IN ('payment_decision','wallet_topup_decision','wallet_adjustment','refund_decision','withdrawal_request','withdrawal_decision','overpayment_resolution','subscription_financial_mutation','subscription_delete','admin_action')),
  resource_type TEXT NOT NULL, resource_id TEXT NOT NULL, resource_version BIGINT,
  parameters JSONB NOT NULL DEFAULT '{}'::jsonb, encrypted_secrets BYTEA,
  request_hash TEXT NOT NULL CHECK (length(request_hash)=64), requested_by_admin_telegram_id TEXT, requested_by_telegram_id TEXT,
  status TEXT NOT NULL CHECK (status IN ('pending_confirmation','challenge_issued','completed','rejected','expired','failed','cancelled')),
  confirmation_token_hash TEXT, challenge_issued_at TIMESTAMPTZ, challenge_expires_at TIMESTAMPTZ, token_consumed_at TIMESTAMPTZ,
  confirmed_by_administrator_id TEXT, confirmation_channel TEXT NOT NULL DEFAULT 'web_panel' CHECK (confirmation_channel IN ('web_panel','independent')),
  result_code TEXT NOT NULL DEFAULT '', result_ref TEXT, idempotency_key TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
  UNIQUE (tenant_id,idempotency_key)
);
CREATE INDEX idx_sensitive_ops_status_expires ON sensitive_operation_requests(tenant_id,status,challenge_expires_at);
CREATE INDEX idx_sensitive_ops_resource ON sensitive_operation_requests(tenant_id,resource_type,resource_id);
CREATE TABLE commerce_products (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL CHECK (kind IN ('paid','gift','volume_addon','time_addon')), access_profile_id TEXT REFERENCES access_profiles(id),
  duration_days INTEGER CHECK (duration_days IS NULL OR duration_days > 0),
  volume_limit_bytes BIGINT CHECK (volume_limit_bytes IS NULL OR volume_limit_bytes >= 0),
  max_concurrent_connections INTEGER NOT NULL DEFAULT 0 CHECK (max_concurrent_connections >= 0),
  price_irr BIGINT NOT NULL DEFAULT 0 CHECK (price_irr >= 0), active BOOLEAN NOT NULL DEFAULT TRUE, deleted_at TIMESTAMPTZ,
  total_capacity INTEGER CHECK (total_capacity IS NULL OR total_capacity > 0),
  sold_count INTEGER NOT NULL DEFAULT 0 CHECK (sold_count >= 0), display_order INTEGER NOT NULL DEFAULT 0,
  settings JSONB NOT NULL DEFAULT '{}'::jsonb, created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL,
  version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
  CHECK (total_capacity IS NULL OR sold_count <= total_capacity), CHECK (kind <> 'gift' OR price_irr = 0)
);
CREATE UNIQUE INDEX uq_products_active_name ON commerce_products(tenant_id,name) WHERE deleted_at IS NULL;
CREATE INDEX idx_products_catalog ON commerce_products(tenant_id,active,kind,display_order);
CREATE TABLE gift_claims (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  product_id TEXT NOT NULL REFERENCES commerce_products(id), h2mp_user_id TEXT NOT NULL REFERENCES users(id),
  h2mp_subscription_id TEXT, claimed_at TIMESTAMPTZ NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('active','expired','deleted')), product_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
  deleted_at TIMESTAMPTZ, UNIQUE (tenant_id,customer_id,product_id)
);
CREATE INDEX idx_gift_claims_customer ON gift_claims(tenant_id,customer_id,claimed_at);
CREATE INDEX idx_gift_claims_status ON gift_claims(tenant_id,status);
CREATE TABLE orders (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  purpose TEXT NOT NULL CHECK (purpose IN ('new_subscription','renewal','new_independent_subscription','volume_addon','time_addon')),
  product_id TEXT REFERENCES commerce_products(id), product_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
  target_h2mp_subscription_id TEXT, target_h2mp_user_id TEXT REFERENCES users(id),
  subtotal_irr BIGINT NOT NULL CHECK (subtotal_irr >= 0), discount_irr BIGINT NOT NULL DEFAULT 0 CHECK (discount_irr >= 0),
  amount_irr BIGINT NOT NULL CHECK (amount_irr >= 0),
  status TEXT NOT NULL CHECK (status IN ('pending_payment','partially_paid','paid','cancelled','failed','refund_requested','refunded')),
  payment_method TEXT CHECK (payment_method IS NULL OR payment_method IN ('card_to_card','wallet','gateway')),
  paid_amount_irr BIGINT NOT NULL DEFAULT 0 CHECK (paid_amount_irr >= 0), client_request_id TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, paid_at TIMESTAMPTZ, cancelled_at TIMESTAMPTZ, refunded_at TIMESTAMPTZ,
  version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
  CHECK (amount_irr = subtotal_irr - discount_irr), CHECK (paid_amount_irr <= amount_irr),
  CHECK (status <> 'paid' OR paid_amount_irr = amount_irr), CHECK (status <> 'refunded' OR refunded_at IS NOT NULL),
  UNIQUE (tenant_id,customer_id,client_request_id)
);
CREATE INDEX idx_orders_customer_created ON orders(tenant_id,customer_id,created_at);
CREATE INDEX idx_orders_status ON orders(tenant_id,status);
CREATE TABLE order_settlements (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), order_id TEXT NOT NULL UNIQUE REFERENCES orders(id),
  qualified_amount_irr BIGINT NOT NULL CHECK (qualified_amount_irr >= 0), loyalty_amount_irr BIGINT NOT NULL DEFAULT 0 CHECK (loyalty_amount_irr >= 0),
  referral_amount_irr BIGINT NOT NULL DEFAULT 0 CHECK (referral_amount_irr >= 0), commission_amount_irr BIGINT NOT NULL DEFAULT 0 CHECK (commission_amount_irr >= 0),
  attribution_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb, settled_at TIMESTAMPTZ NOT NULL, created_at TIMESTAMPTZ NOT NULL
);
CREATE TABLE order_fulfillments (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), order_id TEXT NOT NULL UNIQUE REFERENCES orders(id),
  action TEXT NOT NULL CHECK (action IN ('create_subscription','renew_subscription','create_independent_subscription','add_volume','add_time')),
  h2mp_user_id TEXT NOT NULL REFERENCES users(id), h2mp_subscription_id TEXT,
  h2mp_subscription_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
  status TEXT NOT NULL CHECK (status IN ('effect_pending','retrying','enforced','failed_retryable','dead_letter','manual_review','compensated','cancelled')),
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, completed_at TIMESTAMPTZ
);
CREATE TABLE payments (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  order_id TEXT REFERENCES orders(id), purpose TEXT NOT NULL CHECK (purpose IN ('order_payment','wallet_topup')),
  method TEXT NOT NULL CHECK (method IN ('card_to_card','wallet','gateway')),
  status TEXT NOT NULL CHECK (status IN ('pending','awaiting_review','approved','rejected','failed','cancelled','refunded')),
  amount_irr BIGINT NOT NULL CHECK (amount_irr > 0), currency TEXT NOT NULL DEFAULT 'IRR', idempotency_key TEXT NOT NULL,
  gateway_provider TEXT, gateway_payment_id TEXT, gateway_payload JSONB, approved_at TIMESTAMPTZ, rejected_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
  CHECK ((purpose='order_payment' AND order_id IS NOT NULL) OR (purpose='wallet_topup' AND order_id IS NULL)),
  UNIQUE (tenant_id,idempotency_key)
);
CREATE INDEX idx_payments_order ON payments(tenant_id,order_id);
CREATE INDEX idx_payments_customer_created ON payments(tenant_id,customer_id,created_at);
CREATE INDEX idx_payments_status ON payments(tenant_id,status);
CREATE TABLE wallet_topups (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  payment_id TEXT NOT NULL UNIQUE REFERENCES payments(id), amount_irr BIGINT NOT NULL CHECK (amount_irr > 0),
  created_at TIMESTAMPTZ NOT NULL, reviewed_at TIMESTAMPTZ
);
CREATE INDEX idx_wallet_topups_customer ON wallet_topups(tenant_id,customer_id,created_at);
CREATE TABLE payment_receipts (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), payment_id TEXT NOT NULL REFERENCES payments(id),
  submitter_customer_id TEXT NOT NULL REFERENCES telegram_customers(id), admin_chat_id TEXT NOT NULL, admin_message_id TEXT,
  source_chat_id TEXT, source_message_id TEXT, receipt_caption_token TEXT, telegram_file_id TEXT,
  status TEXT NOT NULL CHECK (status IN ('pending','available','unavailable','superseded')),
  reviewed_by_telegram_admin_id TEXT, reviewed_at TIMESTAMPTZ, rejection_reason TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '', created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_receipts_payment ON payment_receipts(tenant_id,payment_id,created_at);
CREATE INDEX idx_receipts_status ON payment_receipts(tenant_id,status,created_at);
CREATE TABLE payment_decisions (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), payment_id TEXT NOT NULL UNIQUE REFERENCES payments(id),
  receipt_id TEXT REFERENCES payment_receipts(id), decision TEXT NOT NULL CHECK (decision IN ('approved','rejected')),
  decided_by_telegram_admin_id TEXT NOT NULL, decided_at TIMESTAMPTZ NOT NULL, reason TEXT NOT NULL DEFAULT '',
  idempotency_key TEXT NOT NULL, confirmation_id TEXT REFERENCES sensitive_operation_requests(id), created_at TIMESTAMPTZ NOT NULL,
  UNIQUE (tenant_id,idempotency_key)
);
CREATE TABLE overpayment_cases (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), order_id TEXT NOT NULL REFERENCES orders(id),
  customer_id TEXT NOT NULL REFERENCES telegram_customers(id), payment_id TEXT REFERENCES payments(id),
  excess_amount_irr BIGINT NOT NULL CHECK (excess_amount_irr > 0),
  status TEXT NOT NULL CHECK (status IN ('pending_review','resolved','rejected')),
  resolution TEXT NOT NULL DEFAULT '' CHECK (resolution IN ('','no_credit_writeoff','manual_wallet_adjustment','external_refund')),
  resolved_by_admin_telegram_id TEXT, resolved_at TIMESTAMPTZ, idempotency_key TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, UNIQUE (tenant_id,idempotency_key)
);
CREATE INDEX idx_overpayment_status ON overpayment_cases(tenant_id,status);
CREATE TABLE wallets (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  owner_type TEXT NOT NULL CHECK (owner_type IN ('customer','reseller')), owner_id TEXT NOT NULL CHECK (length(owner_id)>0),
  currency TEXT NOT NULL DEFAULT 'IRR', balance_irr BIGINT NOT NULL DEFAULT 0, version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, UNIQUE (tenant_id,owner_type,owner_id)
);
CREATE INDEX idx_wallets_owner ON wallets(tenant_id,owner_type);
CREATE TABLE attribution_links (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  owner_type TEXT NOT NULL CHECK (owner_type IN ('customer','reseller')), owner_id TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE, active BOOLEAN NOT NULL DEFAULT TRUE, created_at TIMESTAMPTZ NOT NULL, disabled_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX uq_attribution_active_owner ON attribution_links(tenant_id,owner_type,owner_id) WHERE active=TRUE;
CREATE TABLE customer_attributions (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  attribution_type TEXT NOT NULL CHECK (attribution_type IN ('referral','reseller')),
  referrer_customer_id TEXT REFERENCES telegram_customers(id), reseller_id TEXT, link_id TEXT REFERENCES attribution_links(id),
  attributed_at TIMESTAMPTZ NOT NULL, PRIMARY KEY (tenant_id,customer_id),
  CHECK ((attribution_type='referral' AND referrer_customer_id IS NOT NULL AND reseller_id IS NULL) OR (attribution_type='reseller' AND reseller_id IS NOT NULL AND referrer_customer_id IS NULL))
);
CREATE TABLE reseller_applications (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  status TEXT NOT NULL CHECK (status IN ('pending','approved','rejected')), reason TEXT NOT NULL DEFAULT '',
  reviewed_by_telegram_admin_id TEXT, reviewed_at TIMESTAMPTZ, created_at TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX uq_reseller_application_active ON reseller_applications(tenant_id,customer_id) WHERE status IN ('pending','approved');
CREATE TABLE resellers (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL UNIQUE REFERENCES telegram_customers(id),
  status TEXT NOT NULL CHECK (status IN ('active','suspended')), approved_at TIMESTAMPTZ NOT NULL,
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL
);
CREATE TABLE reseller_withdrawals (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), reseller_id TEXT NOT NULL REFERENCES resellers(id),
  wallet_id TEXT NOT NULL REFERENCES wallets(id), amount_irr BIGINT NOT NULL CHECK (amount_irr > 0),
  status TEXT NOT NULL CHECK (status IN ('processing','paid','rejected')),
  first_name TEXT NOT NULL, last_name TEXT NOT NULL, card_number_ciphertext BYTEA NOT NULL, card_last4 TEXT,
  sensitive_operation_id TEXT UNIQUE REFERENCES sensitive_operation_requests(id), idempotency_key TEXT NOT NULL,
  requested_at TIMESTAMPTZ NOT NULL, reviewed_at TIMESTAMPTZ, paid_at TIMESTAMPTZ,
  reviewed_by_admin_telegram_id TEXT, reason TEXT NOT NULL DEFAULT '', UNIQUE (tenant_id,idempotency_key)
);
CREATE INDEX idx_withdrawals_status ON reseller_withdrawals(tenant_id,status,created_at);
CREATE TABLE refunds (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), order_id TEXT NOT NULL REFERENCES orders(id),
  payment_id TEXT REFERENCES payments(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  amount_irr BIGINT NOT NULL CHECK (amount_irr > 0),
  status TEXT NOT NULL CHECK (status IN ('requested','approved','rejected','completed')),
  reason TEXT NOT NULL DEFAULT '', requested_at TIMESTAMPTZ NOT NULL, reviewed_at TIMESTAMPTZ, completed_at TIMESTAMPTZ,
  processed_by_admin_telegram_id TEXT, sensitive_operation_id TEXT REFERENCES sensitive_operation_requests(id),
  idempotency_key TEXT NOT NULL, version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
  UNIQUE (tenant_id,idempotency_key)
);
CREATE UNIQUE INDEX uq_refunds_active_order ON refunds(tenant_id,order_id) WHERE status IN ('requested','approved','completed');
CREATE INDEX idx_refunds_status ON refunds(tenant_id,status,created_at);
CREATE TABLE wallet_ledger_entries (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), wallet_id TEXT NOT NULL REFERENCES wallets(id),
  entry_type TEXT NOT NULL CHECK (entry_type IN ('topup','order_payment','loyalty_reward','referral_reward','reseller_commission','manual_adjustment','refund_reversal','reward_reversal','commission_reversal','withdrawal_reserve','withdrawal_release','withdrawal_paid','debt_settlement')),
  amount_irr BIGINT NOT NULL, balance_after_irr BIGINT NOT NULL, reference_type TEXT, reference_id TEXT,
  order_id TEXT REFERENCES orders(id), payment_id TEXT REFERENCES payments(id), settlement_id TEXT REFERENCES order_settlements(id),
  refund_id TEXT REFERENCES refunds(id), withdrawal_id TEXT REFERENCES reseller_withdrawals(id),
  reversal_of_entry_id TEXT REFERENCES wallet_ledger_entries(id), idempotency_key TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '',
  actor_type TEXT NOT NULL CHECK (actor_type IN ('admin','api_key','agent','system','cli','public_subscription')),
  actor_id TEXT, metadata JSONB NOT NULL DEFAULT '{}'::jsonb, created_at TIMESTAMPTZ NOT NULL,
  CHECK ((entry_type='withdrawal_paid' AND amount_irr=0) OR (entry_type<>'withdrawal_paid' AND amount_irr<>0)),
  UNIQUE (tenant_id,idempotency_key)
);
CREATE INDEX idx_ledger_wallet_created ON wallet_ledger_entries(tenant_id,wallet_id,created_at);
CREATE INDEX idx_ledger_reference ON wallet_ledger_entries(tenant_id,reference_type,reference_id);
CREATE INDEX idx_ledger_reversal ON wallet_ledger_entries(tenant_id,reversal_of_entry_id);
CREATE UNIQUE INDEX uq_ledger_settlement_reward ON wallet_ledger_entries(tenant_id,settlement_id,entry_type,wallet_id) WHERE settlement_id IS NOT NULL AND entry_type IN ('loyalty_reward','referral_reward','reseller_commission');
CREATE UNIQUE INDEX uq_ledger_refund_reversal ON wallet_ledger_entries(tenant_id,refund_id,reversal_of_entry_id) WHERE refund_id IS NOT NULL AND reversal_of_entry_id IS NOT NULL;
CREATE TABLE support_conversations (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  status TEXT NOT NULL CHECK (status IN ('open','closed')), created_at TIMESTAMPTZ NOT NULL, last_activity_at TIMESTAMPTZ NOT NULL,
  closed_at TIMESTAMPTZ, retention_expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_support_conv_customer ON support_conversations(tenant_id,customer_id,status);
CREATE INDEX idx_support_conv_retention ON support_conversations(retention_expires_at);
CREATE TABLE support_messages (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  conversation_id TEXT NOT NULL REFERENCES support_conversations(id) ON DELETE CASCADE,
  direction TEXT NOT NULL CHECK (direction IN ('customer_to_admin','admin_to_customer')),
  message_type TEXT NOT NULL CHECK (message_type IN ('text','photo','file')), text_body TEXT, telegram_file_id TEXT,
  admin_telegram_id TEXT, telegram_message_id TEXT, created_at TIMESTAMPTZ NOT NULL, retention_expires_at TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX uq_support_message_tg ON support_messages(tenant_id,conversation_id,direction,telegram_message_id) WHERE telegram_message_id IS NOT NULL;
CREATE INDEX idx_support_msg_conv ON support_messages(tenant_id,conversation_id,created_at);
CREATE INDEX idx_support_msg_retention ON support_messages(retention_expires_at);
CREATE TABLE commerce_notifications (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  kind TEXT NOT NULL, dedupe_key TEXT NOT NULL, payload JSONB NOT NULL DEFAULT '{}'::jsonb,
  status TEXT NOT NULL CHECK (status IN ('pending','sent','failed','dead_letter')),
  attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0), next_attempt_at TIMESTAMPTZ NOT NULL,
  last_error TEXT NOT NULL DEFAULT '', telegram_message_id TEXT, lease_owner TEXT, lease_token TEXT,
  lease_expires_at TIMESTAMPTZ, lease_attempt INTEGER, resolved_at TIMESTAMPTZ, payload_scrubbed_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, sent_at TIMESTAMPTZ,
  UNIQUE (tenant_id,customer_id,dedupe_key)
);
CREATE INDEX idx_notifications_due ON commerce_notifications(status,next_attempt_at);
CREATE INDEX idx_notifications_customer ON commerce_notifications(tenant_id,customer_id,created_at);
CREATE INDEX idx_notifications_resolved ON commerce_notifications(status,sent_at);
CREATE TABLE commerce_notification_attempts (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  notification_id TEXT NOT NULL REFERENCES commerce_notifications(id) ON DELETE CASCADE,
  attempt INTEGER NOT NULL CHECK (attempt >= 1), lease_token TEXT NOT NULL UNIQUE, worker_id TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('leased','sent','failed','dead_letter','expired')),
  telegram_message_id TEXT, error_code TEXT NOT NULL DEFAULT '', started_at TIMESTAMPTZ NOT NULL, finished_at TIMESTAMPTZ,
  UNIQUE (notification_id,attempt)
);
CREATE INDEX idx_notification_attempts_finished ON commerce_notification_attempts(notification_id,finished_at);
CREATE TABLE external_effect_outbox (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  effect_type TEXT NOT NULL CHECK (effect_type IN ('authd_sync','agent_kick','subscription_enforce','subscription_disable','other_allowlisted')),
  aggregate_type TEXT NOT NULL, aggregate_id TEXT NOT NULL, dedupe_key TEXT NOT NULL,
  payload_version INTEGER NOT NULL DEFAULT 1, payload JSONB NOT NULL DEFAULT '{}'::jsonb,
  status TEXT NOT NULL CHECK (status IN ('pending','leased','dispatched','succeeded','failed','dead_letter','cancelled','compensated')),
  attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0), max_attempts INTEGER NOT NULL DEFAULT 8 CHECK (max_attempts >= 1),
  generation INTEGER NOT NULL DEFAULT 1 CHECK (generation >= 1), next_attempt_at TIMESTAMPTZ NOT NULL,
  lease_owner TEXT, lease_token TEXT, lease_expires_at TIMESTAMPTZ, operation_task_id TEXT REFERENCES operation_tasks(id),
  dispatched_at TIMESTAMPTZ, last_error_code TEXT NOT NULL DEFAULT '', last_error TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, completed_at TIMESTAMPTZ, UNIQUE (tenant_id,dedupe_key)
);
CREATE INDEX idx_effect_outbox_due ON external_effect_outbox(status,next_attempt_at);
CREATE INDEX idx_effect_outbox_aggregate ON external_effect_outbox(tenant_id,aggregate_type,aggregate_id);
CREATE INDEX idx_effect_outbox_task ON external_effect_outbox(operation_task_id);
CREATE INDEX idx_effect_outbox_completed ON external_effect_outbox(status,completed_at);
CREATE TABLE external_effect_attempts (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  effect_id TEXT NOT NULL REFERENCES external_effect_outbox(id) ON DELETE CASCADE,
  generation INTEGER NOT NULL CHECK (generation >= 1), attempt INTEGER NOT NULL CHECK (attempt >= 1),
  worker_id TEXT NOT NULL, lease_token TEXT NOT NULL UNIQUE,
  status TEXT NOT NULL CHECK (status IN ('leased','succeeded','failed','dead_letter','expired')),
  error_code TEXT NOT NULL DEFAULT '', error_detail TEXT NOT NULL DEFAULT '', evidence JSONB NOT NULL DEFAULT '{}'::jsonb,
  started_at TIMESTAMPTZ NOT NULL, finished_at TIMESTAMPTZ, UNIQUE (effect_id,generation,attempt)
);
CREATE INDEX idx_effect_attempts_finished ON external_effect_attempts(effect_id,finished_at);
CREATE INDEX idx_effect_attempts_effect ON external_effect_attempts(tenant_id,effect_id,generation,attempt);
CREATE TABLE commerce_idempotency (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), actor_kind TEXT NOT NULL, actor_id TEXT NOT NULL,
  route_scope TEXT NOT NULL, idempotency_key TEXT NOT NULL, request_hash TEXT NOT NULL CHECK (length(request_hash)=64),
  status TEXT NOT NULL CHECK (status IN ('pending','completed')), resource_type TEXT, resource_id TEXT,
  response_status INTEGER, response_body JSONB, created_at TIMESTAMPTZ NOT NULL, expires_at TIMESTAMPTZ NOT NULL,
  completed_at TIMESTAMPTZ, UNIQUE (tenant_id,actor_kind,actor_id,route_scope,idempotency_key)
);
CREATE INDEX idx_commerce_idempotency_expires ON commerce_idempotency(expires_at);
```

### 3.3 PostgreSQL triggers/functions (`0020`)

```sql
CREATE OR REPLACE FUNCTION h2mp_wallet_ledger_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'wallet_ledger_entries is append-only'; END; $$;
CREATE TRIGGER wallet_ledger_no_update BEFORE UPDATE OR DELETE ON wallet_ledger_entries FOR EACH ROW EXECUTE FUNCTION h2mp_wallet_ledger_immutable();
CREATE OR REPLACE FUNCTION h2mp_refund_amount_valid() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN IF NEW.amount_irr <> (SELECT amount_irr FROM orders WHERE id=NEW.order_id) THEN RAISE EXCEPTION 'refund amount must equal full order amount'; END IF; RETURN NEW; END; $$;
CREATE TRIGGER refunds_validate_amount_ins BEFORE INSERT ON refunds FOR EACH ROW EXECUTE FUNCTION h2mp_refund_amount_valid();
CREATE TRIGGER refunds_validate_amount_upd BEFORE UPDATE OF amount_irr,order_id ON refunds FOR EACH ROW EXECUTE FUNCTION h2mp_refund_amount_valid();
CREATE OR REPLACE FUNCTION h2mp_ledger_reversal_cap() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE prior BIGINT; orig BIGINT;
BEGIN
  IF NEW.reversal_of_entry_id IS NOT NULL THEN
    SELECT COALESCE(SUM(ABS(amount_irr)),0) INTO prior FROM wallet_ledger_entries WHERE reversal_of_entry_id=NEW.reversal_of_entry_id;
    SELECT ABS(amount_irr) INTO orig FROM wallet_ledger_entries WHERE id=NEW.reversal_of_entry_id;
    IF prior + ABS(NEW.amount_irr) > orig THEN RAISE EXCEPTION 'reversal exceeds original ledger amount'; END IF;
  END IF;
  RETURN NEW;
END; $$;
CREATE TRIGGER ledger_reversal_cap BEFORE INSERT ON wallet_ledger_entries FOR EACH ROW EXECUTE FUNCTION h2mp_ledger_reversal_cap();
```

## 4. Deterministic idempotent backfill (`0001_multisub_backfill_v17`)

Preflight aborts before DDL on any blocking anomaly from Phase 0.3 doc 01 §3.1 plus `accounting_gaps`/`usage_retention_baselines` integrity; backup verified. Backfill runs per tenant in bounded user batches, each user in one DB transaction; records `data_migrations` status; on crash server startup fails closed `migration_incomplete` and reruns.

For each user with exactly one active subscription `S` (preflight enforces; unique index removed in DDL but backfill checks original state snapshot/where statuses):

1. `subscriptions`: preserve all values; map legacy `users.status/expires_at` per Phase 0.3 doc 01 §5.5 unchanged.
2. Credentials: `UPDATE user_credentials SET subscription_id=S.id WHERE tenant_id=? AND user_id=? AND status='active' AND subscription_id IS NULL`; preserve all hash/ciphertext; legacy rows untouched.
3. Quotas:
   - User-subject enabled rows: `UPDATE traffic_quotas SET subject_type='subscription', subject_id=S.id, updated_at=now WHERE tenant_id=? AND subject_type='user' AND subject_id=userID AND enabled=1` (idempotent: once subject_type changed, predicate false).
   - Profile quotas: for each enabled access_profile quota Q of user's profile, `SELECT id FROM traffic_quotas WHERE tenant_id=? AND subject_type='subscription' AND subject_id=S.id AND period=Q.period AND enabled=1`; if absent insert new UUIDv7 row copying period/limit/anchor/action/enabled/version=1/created/updated=now; if present verify fields equal Q (if mismatch fail migration). Per-user transaction/unique index guarantees restart idempotency; no duplicate clone.
4. Usage/resets/reservations/online/offline/gaps/baselines:
   - `traffic_usage_events SET subscription_id=S.id WHERE tenant_id=? AND user_id=? AND subscription_id IS NULL`.
   - `traffic_usage_buckets SET subscription_key=S.id WHERE tenant_id=? AND user_id=? AND subscription_key=''`.
   - `quota_reservations SET subscription_id=S.id WHERE tenant_id=? AND user_id=? AND subscription_id IS NULL`.
   - `usage_resets SET subscription_id=S.id WHERE ... IS NULL`.
   - `online_sessions SET auth_id=S.id, subscription_id=S.id WHERE tenant_id=? AND user_id=? AND auth_id=userID` (row key change safe; pre-migration one row per instance/user).
   - `offline_overruns`/`offline_conflicts SET subscription_id=S.id WHERE ... IS NULL`.
   - `accounting_gaps SET subscription_id=S.id WHERE tenant_id=? AND user_id=? AND subscription_id IS NULL` (preserve pre-migration denial; instance-level gaps with user_id NULL remain instance-wide).
   - `usage_retention_baselines SET subscription_key=S.id WHERE tenant_id=? AND user_id=? AND subscription_key=''`.
5. Users with no active subscription: leave `subscription_id NULL`/`subscription_key=''`; legacy user-bound credential/quotas/usage remain; no subscription auto-created. Active subscription with zero credentials: warning; no credential created. Disabled/deleted users: preserve account denial; subscriptions preserved; no reactivation.
6. Post-checks (fail migration if any): no user >1 active subscription; active credentials of active-sub users bound to S; no duplicate active credential per subscription/kind; quota equivalence per window; event/bucket totals preserved and attributed; online/reservation/gap/baseline checks; `foreign_key_check` (SQLite), FK validation (PG); audit chain; backup restore drill.

Rollback: forward-only; no in-place downgrade. Stop bot/services; restore pre-upgrade encrypted backup (SQLite offline restore / PostgreSQL logical/PITR per scripts) and old binaries/units; verify schema v17/integrity; clear/re-sync external Agent/authd local state per Phase 0.5 doc 02; post-restore retention/reconciliation per doc 06.

## 5. Hard subscription deletion contract (MIG-04)

**API (H2MP web/API, not bot direct):**
`POST /api/v1/subscriptions/{id}/delete`
- Auth: H2MP admin session or API key with new RBAC permission `subscription:delete` (seed in built-in admin/owner roles; equal initial admin permissions remain). Step-up required for session (existing `StepUp`); CSRF/Origin for session.
- Request JSON: `{"reason":"string 1..200","confirm":"DELETE <subscription-id>"}`; optional `If-Match` subscription version; `Idempotency-Key` optional (or use existing middleware; exact business idempotency via `subscription_delete_operations`? Define operation idempotency key `delete:<subscription_id>:<version>` stored in audit/outbox dedupe; repeated delete after success returns 404 unless idempotency record completed in `commerce_idempotency` route scope; define direct API requires confirm exact string and returns 200 first time, 404 subsequent).
- Response 200: `{"deleted":true,"subscription_id":"...","user_id":"...","auth_id":"...","effect_ids":["..."],"audit_id":"..."}`.
- Errors: 400 validation/confirm mismatch, 401/403 auth/permission/step-up, 404 not found, 409 state/conflict (e.g. subscription already deleted, active operation? define allowed statuses all except none; deletion allowed for active/expired/quota_exceeded/revoked; conflict if commerce order fulfillment pending? For gift exhaustion/admin purge allowed; if active paid order pending maybe conflict require reconciliation; define reject if `order_fulfillments` non-terminal referencing subscription; else allowed).
- Keep existing `DELETE /api/v1/subscriptions/{id}` = revoke unchanged for backward compatibility; bot `delete-gift-request` creates `sensitive_operation_requests(action='subscription_delete', resource_type='subscription', resource_id=id, parameters={reason}, resource_version=sub.version)`; web confirmation calls internal `DeleteSubscriptionTx`.

**Internal service `DeleteSubscriptionTx(ctx, tx, scope, subscriptionID, actor, reason, businessEventID)`:**
1. Lock subscription row (`SELECT ... FOR UPDATE` / SQLite tx); verify tenant/ownership; capture user_id/access_profile/token metadata/version; set `auth_id=sub.id`.
2. If any `order_fulfillments` for this subscription (snapshot `h2mp_subscription_id`) status in `effect_pending|retrying|failed_retryable|manual_review` -> conflict unless deletion is part of gift exhaustion/approved compensation; define allow gift/admin with reason; otherwise conflict.
3. Transactionally:
   - `DELETE FROM connection_reservations WHERE tenant_id=? AND subscription_id=?` (all states; ephemeral slots).
   - `DELETE FROM subscription_delivery_stats WHERE tenant_id=? AND subscription_id=?` (ephemeral stats).
   - `DELETE FROM user_credentials WHERE tenant_id=? AND subscription_id=?` (or FK cascade; explicit for deterministic order).
   - `UPDATE traffic_usage_events SET subscription_id=NULL WHERE tenant_id=? AND subscription_id=?` (preserve historical events/user_id; or keep subscription_id? ON DELETE SET NULL; explicit).
   - `UPDATE quota_reservations/usage_resets/offline_overruns/offline_conflicts/accounting_gaps/online_sessions SET subscription_id=NULL WHERE tenant_id=? AND subscription_id=?`; `online_sessions` rows with auth_id=subID deleted? Online evidence for deleted identity should be removed: delete `online_sessions WHERE tenant_id=? AND auth_id=?` (ephemeral); connection reservations deleted.
   - `traffic_usage_buckets`/`usage_retention_baselines` retain `subscription_key=subID` historical accounting (no FK); usage events retained with user_id; `gift_claims` retains `h2mp_subscription_id=subID` snapshot/status (no FK); `orders`/`order_fulfillments`/`order_settlements` snapshots retain ID; `commerce` claims preserved.
   - `DELETE FROM subscriptions WHERE tenant_id=? AND id=?`.
   - Insert `external_effect_outbox` rows in same tx: `subscription_disable` dedupe `sub_disable:<tenant>:<subID>:delete:<businessEventID>` payload `{subscription_id,user_id,auth_id,reason:"deleted"}`; `agent_kick` per active instance? Producer creates one `agent_kick` effect per active instance with dedupe `kick:<tenant>:<instanceID>:<authID>:delete:<businessEventID>` payload `{instance_id,instance_name,auth_ids:[subID]}`; `authd_sync` dedupe `authd_sync:<tenant>:<server-or-local>:delete:<businessEventID>` payload `{reason:"subscription_deleted",subscription_id,user_id,auth_id}`. No external call in tx.
   - Audit event: `action="subscription.deleted"`, resource_type `subscription`, resource_id, metadata `{user_id,access_profile_id,reason,deleted_subscription_snapshot:{id,status,expires_at,max_concurrent_connections,token_prefix},claim_preserved:true,effect_ids}`; actor from principal/confirmation; no secrets/token.
4. Commit; return IDs. Idempotent retry via businessEventID/dedupe keys; external worker handles effects/reconciliation.
5. `users` row untouched; `gift_claims` untouched; sibling subscriptions untouched. Tests: populated child tables, FK order, SQLite/PG, concurrent auth/usage/delete, outbox failure, rollback on injected error (no partial DB state).

## 6. SQL/repository update contract and parity

The implementation must update every existing SQL path; exact required changes:

| File/symbol | Required change |
|---|---|
| `store/sqlite/usage.go:InsertEvent`, `store/postgres/usage.go:InsertEvent` | Insert `traffic_usage_events.subscription_id` (nullable) and buckets with `subscription_key` (resolved subscription ID or `''`); conflict target `(tenant_id,user_id,instance_id,subscription_key,bucket_start,granularity)`. |
| `store/sqlite/accounting.go:InsertUsageEvent`, `store/postgres/accounting.go:InsertUsageEvent` | Same event `subscription_id` + bucket key/conflict target. |
| `store/sqlite/retention.go:PruneUsageBefore`, `store/postgres/retention.go:PruneUsageBefore` | Select/group/insert `COALESCE(subscription_id,'')` as `subscription_key`; conflict target new PK; preserve per-subscription rollups; delete old buckets as before; never merge different subscription keys. |
| `store/sqlite/accounting.go`/`store/postgres/accounting.go` usage/quota queries | `UsageBytes`/quota evaluation must accept identity subject (`subscription_id` or legacy `subscription_key=''`/`subscription_id IS NULL`); no user-wide sum for subscription identity; `ListEnabledQuotasForIdentity` selects only subscription quotas for subscription identities, user/profile quotas only for legacy identity; `evaluateUserQuotasTx` becomes identity-aware. |
| `accounting_gaps` queries/`OpenGapsAffecting` | Scope by `subscription_id` or legacy user_id/instance-level; instance-level `user_id IS NULL` blocks all; exact query in Phase 0.5 doc 02 §6. |
| `online_sessions` queries/upsert | Key `(tenant_id,instance_id,auth_id)`; set `user_id`/`subscription_id`; no `subscription_key`; zero/remove absent auth IDs per instance; out-of-order observed_at guard retained. |
| `accounting_gaps`/`usage_retention_baselines` | Include `subscription_id`/`subscription_key` in all insert/update/select; migration backfill per §4. |
| `usage_retention_baselines` | Rebuilt schema `(tenant_id,user_id,subscription_key)`; if unused code, keep parity/migrate and tests; any future pruning uses key. |
| `migrations_test.go` | Expect 20 migrations/names/checksums; add v17→20 upgrade and SQLite FK-safe tests. |

Parity requirements: identical logical constraints/indexes/triggers on both dialects; PostgreSQL app role revokes `UPDATE, DELETE, TRUNCATE` on `wallet_ledger_entries` (and audit) after migration; `roles.sql` exact extension:

```sql
REVOKE UPDATE, DELETE, TRUNCATE ON TABLE wallet_ledger_entries FROM :"app_role";
GRANT SELECT, INSERT ON TABLE wallet_ledger_entries TO :"app_role";
```

run after migrations; test runtime role attempts UPDATE/DELETE/TRUNCATE and trigger enforcement; SQLite `foreign_key_check` after 0018 and all migration tests.

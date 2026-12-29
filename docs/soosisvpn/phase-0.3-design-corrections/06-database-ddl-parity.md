# 06 — Normative SQLite/PostgreSQL DDL, Constraints and Parity Requirements

> **Phase 0.7 correction:** All DDL/parity text is superseded by Phase 0.5 doc 01 as amended by `../phase-0.7-final-design-remediation/05-database-and-migration-final-contract.md` (quota `origin_key`, withdrawal `version`, activation `disabled`, retention columns not driving deletion). No seven-day retention/deletion is normative (`13-retention-policy-correction.md`, `OD-14`).

> **Phase 0.5 authority note (amended by Phase 0.7):** Entire DDL/constraints/indices/triggers/parity specification is superseded by `docs/soosisvpn/phase-0.5-design-remediation/01-migration-and-database-remediation.md`, which contains complete paired SQLite and PostgreSQL DDL, FK-safe runner procedure, hard-delete contract, SQL/repository update list, refund/reversal/withdrawal/lease constraints and PostgreSQL roles/triggers. Phase 0.5 prevails on every DDL conflict.

**Status:** Specified design correction. Not implemented, not tested, not runtime verified.

This resolves Phase 0.2 critical blocker 6. It is a normative schema specification, not a migration file; no SQL file was created or applied. Exact DDL below must be emitted as paired embedded migrations in `internal/store/migrations/{sqlite,postgres}/` when implementation is authorized. Historical Phase 0.1 conceptual schema is superseded where this document is more precise.

## 1. Dialect rules and migration ordering

- Follow existing conventions (`docs/persistence.md:8-20`): UUIDv7 IDs as `TEXT` in both dialects; SQLite timestamps fixed-width UTC `TEXT`, PostgreSQL `TIMESTAMPTZ`; SQLite JSON `TEXT` validated by service/CHECK, PostgreSQL `JSONB`; SQLite booleans `INTEGER 0/1 CHECK`, PostgreSQL `BOOLEAN`; ciphertext SQLite `BLOB`, PostgreSQL `BYTEA`; SQLite money/bytes `INTEGER`, PostgreSQL `BIGINT`; tenant-scoped queries.
- Embedded migrations forward-only, contiguous after `0017`, same version/name both dialects, checksummed; update `migrations_test.go` expectations. Proposed ordering:
  1. `0018_multisub_schema` — subscription/credential/quota/usage/online schema expansions/rebuilds + `data_migrations`.
  2. `0019_commerce_schema` — all commerce/financial/outbox/confirmation/token/support/retention tables and ledger triggers.
  3. `0020_retention_and_audit_grants` — retention indexes/triggers/grants as needed (can be folded if preferred; version/name parity mandatory).
- Data backfill (doc 01) is a separate idempotent application phase after schema DDL, recorded in `data_migrations`, before H2MP serves multi-sub/authd v2. No data is silently deleted/deduped by DDL.
- SQLite table rebuilds use existing pattern (`0006`, `0013`, `0017`): create new table, copy rows, drop old, rename, recreate indexes/triggers. Because `PRAGMA foreign_keys=1` is per connection and cannot be toggled inside a transaction, rebuild order must respect child FKs (drop/rebuild parents in order or use existing tested pattern; verify `PRAGMA foreign_key_check` after each migration). PostgreSQL uses explicit constraint drop/add in transaction.
- All new tables have tenant-scoped indexes/FKs; existing service-layer tenant checks remain (not all FKs are composite; `docs/persistence.md:69`).

## 2. Changed H2MP tables (normative DDL)

### 2.1 `data_migrations`

SQLite:
```sql
CREATE TABLE data_migrations (
  name TEXT PRIMARY KEY,
  version INTEGER NOT NULL CHECK (version >= 1),
  status TEXT NOT NULL CHECK (status IN ('pending','running','completed','failed')),
  checksum TEXT NOT NULL CHECK (length(checksum) = 64),
  started_at TEXT,
  completed_at TEXT,
  error_code TEXT NOT NULL DEFAULT '',
  error_detail TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL
);
```
PostgreSQL: same columns with `INTEGER`, `TIMESTAMPTZ`, `TEXT`; checksum length check; same PK. Only one row per backfill name; completion/checksum immutable after `completed` (trigger or service check).

### 2.2 `subscriptions` rebuild

SQLite:
```sql
CREATE TABLE subscriptions_new (
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL REFERENCES tenants(id),
  user_id TEXT NOT NULL REFERENCES users(id),
  access_profile_id TEXT NOT NULL REFERENCES access_profiles(id),
  label TEXT NOT NULL DEFAULT '',
  token_prefix TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  token_ciphertext BLOB NOT NULL DEFAULT X'',
  status TEXT NOT NULL CHECK (status IN ('active','expired','quota_exceeded','revoked')),
  formats TEXT NOT NULL DEFAULT '[]',
  expires_at TEXT,
  last_fetched_at TEXT,
  fetch_count INTEGER NOT NULL DEFAULT 0 CHECK (fetch_count >= 0),
  rotated_at TEXT,
  max_concurrent_connections INTEGER NOT NULL DEFAULT 0 CHECK (max_concurrent_connections >= 0),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1)
);
-- copy all existing columns; drop old table; rename; indexes:
CREATE INDEX idx_subscriptions_user_status ON subscriptions(tenant_id, user_id, status);
CREATE INDEX idx_subscriptions_user_created ON subscriptions(tenant_id, user_id, created_at);
CREATE INDEX idx_subscriptions_tenant_status ON subscriptions(tenant_id, status);
```
PostgreSQL: identical logical columns/constraints/indexes using existing dialect types (`fetch_count BIGINT`, `max_concurrent_connections INTEGER`, `TIMESTAMPTZ` timestamps, `BYTEA` ciphertext, `TEXT` IDs/enums). **Do not create `uq_subscriptions_active_user`.** Existing rows preserve all values; label default `''`; no default subscription created.

### 2.3 `user_credentials`

SQLite `ALTER TABLE user_credentials ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE CASCADE;` (nullable default NULL). Drop `uq_user_credentials_active`; create:
```sql
CREATE UNIQUE INDEX uq_user_credentials_active_legacy
  ON user_credentials(tenant_id, user_id, kind)
  WHERE status = 'active' AND subscription_id IS NULL;
CREATE UNIQUE INDEX uq_user_credentials_active_subscription
  ON user_credentials(tenant_id, subscription_id, kind)
  WHERE status = 'active' AND subscription_id IS NOT NULL;
CREATE INDEX idx_user_credentials_subscription ON user_credentials(tenant_id, subscription_id);
```
Retain the existing `UNIQUE(tenant_id, lookup_hash)` constraint unchanged. PostgreSQL applies the same `ALTER TABLE`, drops the existing partial unique index on `(tenant_id, user_id, kind) WHERE status='active'` (the old `uq_user_credentials_active` index), and creates the same two partial unique indexes and lookup index as SQLite; the parity test asserts the old index is absent and new index definitions match. Backfill mapping in doc 01 sets `subscription_id` for active credentials of the single active subscription.

### 2.4 `traffic_quotas` rebuild

SQLite:
```sql
CREATE TABLE traffic_quotas_new (
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL REFERENCES tenants(id),
  subject_type TEXT NOT NULL CHECK (subject_type IN ('user','access_profile','subscription')),
  subject_id TEXT NOT NULL,
  period TEXT NOT NULL CHECK (period IN ('daily','weekly','monthly','total')),
  limit_bytes INTEGER NOT NULL CHECK (limit_bytes >= 0),
  reset_anchor TEXT NOT NULL,
  action TEXT NOT NULL CHECK (action IN ('disable','block_auth','notify_only')),
  enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0,1)),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1)
);
-- copy rows; drop/rename; recreate:
CREATE UNIQUE INDEX uq_traffic_quotas_active
  ON traffic_quotas(tenant_id, subject_type, subject_id, period) WHERE enabled = 1;
CREATE INDEX idx_traffic_quotas_subject ON traffic_quotas(tenant_id, subject_type, subject_id);
```
PostgreSQL: identical logical columns/constraints/indexes using `BIGINT limit_bytes`, `TIMESTAMPTZ`, `BOOLEAN enabled NOT NULL DEFAULT TRUE`, and the same `subject_type` CHECK including `'subscription'`; partial unique index and query index are identical in columns/predicate. Backfill per doc 01.

### 2.5 Usage/online/reservation tables

SQLite:
```sql
ALTER TABLE traffic_usage_events ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
CREATE INDEX idx_usage_events_tenant_sub_window
  ON traffic_usage_events(tenant_id, subscription_id, window_start);

CREATE TABLE traffic_usage_buckets_new (
  tenant_id TEXT NOT NULL REFERENCES tenants(id),
  user_id TEXT NOT NULL REFERENCES users(id),
  instance_id TEXT NOT NULL REFERENCES hysteria_instances(id),
  subscription_key TEXT NOT NULL DEFAULT '',
  bucket_start TEXT NOT NULL,
  granularity TEXT NOT NULL CHECK (granularity IN ('hour','day','month')),
  tx_bytes INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
  rx_bytes INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
  updated_at TEXT NOT NULL,
  PRIMARY KEY (tenant_id, user_id, instance_id, subscription_key, bucket_start, granularity)
);
-- copy existing rows with subscription_key=''; backfill doc 01 sets subscription_key=sub.id for active-sub users.
CREATE INDEX idx_usage_buckets_tenant_bucket ON traffic_usage_buckets(tenant_id, bucket_start);
CREATE INDEX idx_usage_buckets_sub ON traffic_usage_buckets(tenant_id, subscription_key, bucket_start);

ALTER TABLE quota_reservations ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
CREATE INDEX idx_quota_reservations_sub_status ON quota_reservations(tenant_id, subscription_id, status);

ALTER TABLE usage_resets ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
CREATE INDEX idx_usage_resets_sub_reset ON usage_resets(tenant_id, subscription_id, reset_at);

ALTER TABLE offline_overruns ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;
ALTER TABLE offline_conflicts ADD COLUMN subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL;

CREATE TABLE online_sessions_new (
  tenant_id TEXT NOT NULL REFERENCES tenants(id),
  instance_id TEXT NOT NULL REFERENCES hysteria_instances(id),
  auth_id TEXT NOT NULL,
  user_id TEXT NOT NULL REFERENCES users(id),
  subscription_id TEXT REFERENCES subscriptions(id) ON DELETE SET NULL,
  online_count INTEGER NOT NULL DEFAULT 0 CHECK (online_count >= 0),
  observed_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (tenant_id, instance_id, auth_id)
);
-- copy existing rows: auth_id=user_id, subscription_id=NULL; backfill doc 01 maps active-sub users auth_id=sub.id.
CREATE INDEX idx_online_sessions_tenant_user ON online_sessions(tenant_id, user_id);
CREATE INDEX idx_online_sessions_sub ON online_sessions(tenant_id, subscription_id);
```
PostgreSQL: identical logical columns/constraints/indexes using `BIGINT` bytes/counts and `TIMESTAMPTZ`; FKs `ON DELETE SET NULL`; PK as above (no nullable PK columns); `subscription_key TEXT NOT NULL DEFAULT ''` in buckets. `connection_reservations`/`subscription_delivery_stats` keep existing DDL; the subscription hard-delete transaction explicitly deletes child rows in `connection_reservations` and `subscription_delivery_stats` before deleting the subscription, and existing FKs are verified by tests. `subscriptions` hard delete cascades `user_credentials` via FK. Historical accounting is preserved: `traffic_usage_buckets.subscription_key` is plain text (not a FK) retained as history; `traffic_usage_events.subscription_id`, `quota_reservations.subscription_id`, `online_sessions.subscription_id` and usage-reset/offline FKs are `ON DELETE SET NULL` while their user/instance attribution remains. Commerce `h2mp_subscription_id` references are nullable logical references with `ON DELETE SET NULL` where a FK exists; gift claims/order snapshots preserve subscription/product snapshots and status (doc 01/02).

## 3. New commerce/financial/operational tables (SQLite exact; PostgreSQL dialect mapping)

PostgreSQL mapping for every table below: `TEXT`→`TEXT` (IDs/timestamps handled), `INTEGER` bytes/amounts→`BIGINT` for money/bytes/counters as appropriate, `REAL` none, JSON `TEXT`→`JSONB`, boolean `INTEGER CHECK IN (0,1)`→`BOOLEAN`, `BLOB`→`BYTEA`, `TIMESTAMPTZ` for timestamps, `ON DELETE` same, partial indexes same. `CHECK` expressions use `json_valid` only SQLite; PG uses `jsonb` type. All timestamps UTC; defaults `strftime`/service-generated timestamps; IDs generated by H2MP UUIDv7 generator (not DB default).

### 3.1 Customer/admin/settings/tokens/confirmations

```sql
CREATE TABLE telegram_customers (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  telegram_user_id TEXT NOT NULL CHECK (telegram_user_id GLOB '[0-9]*' AND length(telegram_user_id) BETWEEN 1 AND 20),
  telegram_username TEXT NOT NULL DEFAULT '', first_name TEXT NOT NULL DEFAULT '', last_name TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL CHECK (status IN ('active','blocked')), blocked_at TEXT,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  UNIQUE (tenant_id, telegram_user_id)
);
CREATE INDEX idx_telegram_customers_status ON telegram_customers(tenant_id,status);

CREATE TABLE telegram_admins (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  telegram_user_id TEXT NOT NULL, enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0,1)),
  note TEXT NOT NULL DEFAULT '', created_by_admin_id TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  UNIQUE (tenant_id, telegram_user_id)
);
CREATE INDEX idx_telegram_admins_enabled ON telegram_admins(tenant_id, enabled);

CREATE TABLE processed_telegram_updates (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), update_id TEXT NOT NULL, status TEXT NOT NULL,
  created_at TEXT NOT NULL, retention_expires_at TEXT NOT NULL,
  PRIMARY KEY (tenant_id, update_id)
);
CREATE INDEX idx_processed_updates_expires ON processed_telegram_updates(retention_expires_at);

CREATE TABLE commerce_settings (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), key TEXT NOT NULL, value TEXT NOT NULL DEFAULT '{}',
  updated_by TEXT, updated_at TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
  PRIMARY KEY (tenant_id, key)
);
CREATE TABLE bot_text_templates (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), key TEXT NOT NULL, body TEXT NOT NULL,
  updated_by TEXT, updated_at TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
  PRIMARY KEY (tenant_id, key)
);

CREATE TABLE bot_token_versions (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), version INTEGER NOT NULL CHECK (version >= 1),
  token_fingerprint TEXT NOT NULL, token_ciphertext BLOB NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('pending_validation','validated_pending_activation','active','previous_valid','superseded','failed','revoked')),
  telegram_bot_id TEXT, telegram_username TEXT,
  validated_at TEXT, activation_started_at TEXT, activated_at TEXT, retired_at TEXT,
  failure_code TEXT NOT NULL DEFAULT '', created_by_administrator_id TEXT,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  UNIQUE (tenant_id, version), UNIQUE (tenant_id, token_fingerprint)
);
CREATE UNIQUE INDEX uq_bot_token_active ON bot_token_versions(tenant_id) WHERE status='active';
CREATE UNIQUE INDEX uq_bot_token_previous ON bot_token_versions(tenant_id) WHERE status='previous_valid';

CREATE TABLE bot_activation_state (
  tenant_id TEXT PRIMARY KEY REFERENCES tenants(id),
  desired_token_version_id TEXT REFERENCES bot_token_versions(id),
  active_token_version_id TEXT REFERENCES bot_token_versions(id),
  previous_token_version_id TEXT REFERENCES bot_token_versions(id),
  status TEXT NOT NULL CHECK (status IN ('idle','validating','pending_activation','activating','active','rolling_back','failed')),
  activation_deadline TEXT, last_bot_report_at TEXT, failure_code TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1)
);

CREATE TABLE sensitive_operation_requests (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  action TEXT NOT NULL CHECK (action IN ('payment_decision','wallet_topup_decision','wallet_adjustment','refund_decision','withdrawal_decision','overpayment_resolution','subscription_financial_mutation','subscription_delete')),
  resource_type TEXT NOT NULL, resource_id TEXT NOT NULL, resource_version INTEGER,
  parameters TEXT NOT NULL DEFAULT '{}', request_hash TEXT NOT NULL,
  requested_by_admin_telegram_id TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('pending_confirmation','confirmed','rejected','expired','executing','completed','failed','cancelled')),
  confirmation_token_hash TEXT NOT NULL, token_expires_at TEXT NOT NULL, token_consumed_at TEXT,
  confirmed_by_administrator_id TEXT, confirmation_channel TEXT NOT NULL DEFAULT 'web_panel' CHECK (confirmation_channel IN ('web_panel','independent')),
  result_code TEXT NOT NULL DEFAULT '', result_ref TEXT,
  idempotency_key TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
  UNIQUE (tenant_id, idempotency_key)
);
CREATE INDEX idx_sensitive_ops_status_expires ON sensitive_operation_requests(tenant_id,status,token_expires_at);
CREATE INDEX idx_sensitive_ops_resource ON sensitive_operation_requests(tenant_id,resource_type,resource_id);
```

### 3.2 Products/orders/payments/receipts/settlement

```sql
CREATE TABLE commerce_products (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL CHECK (kind IN ('paid','gift','volume_addon','time_addon')),
  access_profile_id TEXT REFERENCES access_profiles(id),
  duration_days INTEGER CHECK (duration_days IS NULL OR duration_days > 0),
  volume_limit_bytes INTEGER CHECK (volume_limit_bytes IS NULL OR volume_limit_bytes >= 0),
  max_concurrent_connections INTEGER NOT NULL DEFAULT 0 CHECK (max_concurrent_connections >= 0),
  price_irr INTEGER NOT NULL DEFAULT 0 CHECK (price_irr >= 0),
  active INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0,1)),
  deleted_at TEXT, total_capacity INTEGER CHECK (total_capacity IS NULL OR total_capacity > 0),
  sold_count INTEGER NOT NULL DEFAULT 0 CHECK (sold_count >= 0),
  display_order INTEGER NOT NULL DEFAULT 0, settings TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
  CHECK (total_capacity IS NULL OR sold_count <= total_capacity),
  CHECK (kind <> 'gift' OR price_irr = 0)
);
CREATE UNIQUE INDEX uq_products_active_name ON commerce_products(tenant_id,name) WHERE deleted_at IS NULL;
CREATE INDEX idx_products_catalog ON commerce_products(tenant_id,active,kind,display_order);

CREATE TABLE gift_claims (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  product_id TEXT NOT NULL REFERENCES commerce_products(id),
  h2mp_user_id TEXT NOT NULL REFERENCES users(id),
  h2mp_subscription_id TEXT,
  claimed_at TEXT NOT NULL, status TEXT NOT NULL CHECK (status IN ('active','expired','deleted')),
  product_snapshot TEXT NOT NULL DEFAULT '{}', deleted_at TEXT,
  UNIQUE (tenant_id, customer_id, product_id)
);
CREATE INDEX idx_gift_claims_customer ON gift_claims(tenant_id,customer_id,claimed_at);
CREATE INDEX idx_gift_claims_status ON gift_claims(tenant_id,status);

CREATE TABLE orders (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  purpose TEXT NOT NULL CHECK (purpose IN ('new_subscription','renewal','new_independent_subscription','volume_addon','time_addon')),
  product_id TEXT REFERENCES commerce_products(id), product_snapshot TEXT NOT NULL DEFAULT '{}',
  target_h2mp_subscription_id TEXT, target_h2mp_user_id TEXT REFERENCES users(id),
  subtotal_irr INTEGER NOT NULL CHECK (subtotal_irr >= 0),
  discount_irr INTEGER NOT NULL DEFAULT 0 CHECK (discount_irr >= 0),
  amount_irr INTEGER NOT NULL CHECK (amount_irr >= 0),
  status TEXT NOT NULL CHECK (status IN ('pending_payment','partially_paid','paid','cancelled','failed','refund_requested','refunded')),
  payment_method TEXT CHECK (payment_method IS NULL OR payment_method IN ('card_to_card','wallet','gateway')),
  paid_amount_irr INTEGER NOT NULL DEFAULT 0 CHECK (paid_amount_irr >= 0),
  client_request_id TEXT NOT NULL,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL, paid_at TEXT, cancelled_at TEXT, refunded_at TEXT,
  version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
  CHECK (amount_irr = subtotal_irr - discount_irr),
  UNIQUE (tenant_id, customer_id, client_request_id)
);
CREATE INDEX idx_orders_customer_created ON orders(tenant_id,customer_id,created_at);
CREATE INDEX idx_orders_status ON orders(tenant_id,status);

CREATE TABLE order_settlements (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  order_id TEXT NOT NULL UNIQUE REFERENCES orders(id),
  qualified_amount_irr INTEGER NOT NULL CHECK (qualified_amount_irr >= 0),
  loyalty_amount_irr INTEGER NOT NULL DEFAULT 0 CHECK (loyalty_amount_irr >= 0),
  referral_amount_irr INTEGER NOT NULL DEFAULT 0 CHECK (referral_amount_irr >= 0),
  commission_amount_irr INTEGER NOT NULL DEFAULT 0 CHECK (commission_amount_irr >= 0),
  attribution_snapshot TEXT NOT NULL DEFAULT '{}', settled_at TEXT NOT NULL, created_at TEXT NOT NULL
);

CREATE TABLE order_fulfillments (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  order_id TEXT NOT NULL UNIQUE REFERENCES orders(id),
  action TEXT NOT NULL CHECK (action IN ('create_subscription','renew_subscription','create_independent_subscription','add_volume','add_time')),
  h2mp_user_id TEXT NOT NULL REFERENCES users(id), h2mp_subscription_id TEXT,
  h2mp_subscription_snapshot TEXT NOT NULL DEFAULT '{}',
  status TEXT NOT NULL CHECK (status IN ('effect_pending','effect_retrying','externally_pending','enforced','failed_retryable','dead_letter','manual_review','compensated','cancelled')),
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
  UNIQUE (tenant_id, idempotency_key)
);
CREATE INDEX idx_payments_order ON payments(tenant_id,order_id);
CREATE INDEX idx_payments_customer_created ON payments(tenant_id,customer_id,created_at);
CREATE INDEX idx_payments_status ON payments(tenant_id,status);

CREATE TABLE wallet_topups (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  payment_id TEXT NOT NULL UNIQUE REFERENCES payments(id),
  amount_irr INTEGER NOT NULL CHECK (amount_irr > 0),
  status TEXT NOT NULL CHECK (status IN ('pending','awaiting_review','approved','rejected','cancelled')),
  created_at TEXT NOT NULL, reviewed_at TEXT
);
CREATE INDEX idx_wallet_topups_status ON wallet_topups(tenant_id,status,created_at);

CREATE TABLE payment_receipts (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  payment_id TEXT NOT NULL REFERENCES payments(id),
  submitter_customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  admin_chat_id TEXT NOT NULL, admin_message_id TEXT, source_chat_id TEXT, source_message_id TEXT,
  receipt_caption_token TEXT, telegram_file_id TEXT, status TEXT NOT NULL CHECK (status IN ('pending','available','unavailable','superseded')),
  reviewed_by_telegram_admin_id TEXT, reviewed_at TEXT, rejection_reason TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE INDEX idx_receipts_payment ON payment_receipts(tenant_id,payment_id,created_at);
CREATE INDEX idx_receipts_status ON payment_receipts(tenant_id,status,created_at);

CREATE TABLE payment_decisions (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  payment_id TEXT NOT NULL UNIQUE REFERENCES payments(id), receipt_id TEXT REFERENCES payment_receipts(id),
  decision TEXT NOT NULL CHECK (decision IN ('approved','rejected')),
  decided_by_telegram_admin_id TEXT NOT NULL, decided_at TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '',
  idempotency_key TEXT NOT NULL, confirmation_id TEXT REFERENCES sensitive_operation_requests(id), created_at TEXT NOT NULL,
  UNIQUE (tenant_id, idempotency_key)
);

CREATE TABLE overpayment_cases (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  order_id TEXT NOT NULL REFERENCES orders(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  payment_id TEXT REFERENCES payments(id), excess_amount_irr INTEGER NOT NULL CHECK (excess_amount_irr > 0),
  status TEXT NOT NULL CHECK (status IN ('pending_review','resolved','rejected')), resolution TEXT,
  resolved_by_admin_telegram_id TEXT, resolved_at TEXT, idempotency_key TEXT NOT NULL,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  UNIQUE (tenant_id, idempotency_key)
);
CREATE INDEX idx_overpayment_status ON overpayment_cases(tenant_id,status);
```

### 3.3 Wallets/ledger/attribution/resellers/withdrawals/refunds/support/notifications/effects

```sql
CREATE TABLE wallets (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  owner_type TEXT NOT NULL CHECK (owner_type IN ('customer','reseller')), owner_id TEXT NOT NULL,
  currency TEXT NOT NULL DEFAULT 'IRR', balance_irr INTEGER NOT NULL DEFAULT 0,
  version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1), created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  UNIQUE (tenant_id, owner_type, owner_id)
);
CREATE INDEX idx_wallets_owner ON wallets(tenant_id,owner_type);

CREATE TABLE wallet_ledger_entries (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  wallet_id TEXT NOT NULL REFERENCES wallets(id),
  entry_type TEXT NOT NULL CHECK (entry_type IN ('topup','order_payment','loyalty_reward','referral_reward','reseller_commission','manual_adjustment','refund_reversal','reward_reversal','commission_reversal','withdrawal_reserve','withdrawal_release','withdrawal_paid','debt_settlement')),
  amount_irr INTEGER NOT NULL CHECK (amount_irr <> 0), balance_after_irr INTEGER NOT NULL,
  reference_type TEXT, reference_id TEXT, order_id TEXT REFERENCES orders(id), payment_id TEXT REFERENCES payments(id),
  settlement_id TEXT REFERENCES order_settlements(id), refund_id TEXT REFERENCES refunds(id), withdrawal_id TEXT REFERENCES reseller_withdrawals(id),
  reversal_of_entry_id TEXT REFERENCES wallet_ledger_entries(id), idempotency_key TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '', actor_type TEXT NOT NULL, actor_id TEXT, metadata TEXT NOT NULL DEFAULT '{}', created_at TEXT NOT NULL,
  UNIQUE (tenant_id, idempotency_key)
);
CREATE INDEX idx_ledger_wallet_created ON wallet_ledger_entries(tenant_id,wallet_id,created_at);
CREATE INDEX idx_ledger_reference ON wallet_ledger_entries(tenant_id,reference_type,reference_id);
CREATE INDEX idx_ledger_reversal ON wallet_ledger_entries(tenant_id,reversal_of_entry_id);
CREATE UNIQUE INDEX uq_ledger_settlement_reward
  ON wallet_ledger_entries(tenant_id,settlement_id,entry_type,wallet_id)
  WHERE settlement_id IS NOT NULL AND entry_type IN ('loyalty_reward','referral_reward','reseller_commission');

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
  link_id TEXT REFERENCES attribution_links(id), attributed_at TEXT NOT NULL,
  PRIMARY KEY (tenant_id, customer_id),
  CHECK ((attribution_type='referral' AND referrer_customer_id IS NOT NULL AND reseller_id IS NULL)
      OR (attribution_type='reseller' AND reseller_id IS NOT NULL AND referrer_customer_id IS NULL))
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
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  reseller_id TEXT NOT NULL REFERENCES resellers(id), wallet_id TEXT NOT NULL REFERENCES wallets(id),
  amount_irr INTEGER NOT NULL CHECK (amount_irr > 0),
  status TEXT NOT NULL CHECK (status IN ('pending_review','processing','paid','rejected')),
  first_name TEXT NOT NULL, last_name TEXT NOT NULL, card_number_ciphertext BLOB NOT NULL, card_last4 TEXT,
  idempotency_key TEXT NOT NULL, requested_at TEXT NOT NULL, reviewed_at TEXT, paid_at TEXT,
  reviewed_by_admin_telegram_id TEXT, reason TEXT NOT NULL DEFAULT '',
  UNIQUE (tenant_id, idempotency_key)
);
CREATE INDEX idx_withdrawals_status ON reseller_withdrawals(tenant_id,status,created_at);

CREATE TABLE refunds (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), order_id TEXT NOT NULL REFERENCES orders(id),
  payment_id TEXT REFERENCES payments(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  amount_irr INTEGER NOT NULL CHECK (amount_irr > 0),
  status TEXT NOT NULL CHECK (status IN ('requested','approved','rejected','completed')),
  reason TEXT NOT NULL DEFAULT '', requested_at TEXT NOT NULL, reviewed_at TEXT, completed_at TEXT,
  processed_by_admin_telegram_id TEXT, idempotency_key TEXT NOT NULL,
  UNIQUE (tenant_id, idempotency_key)
);
CREATE INDEX idx_refunds_status ON refunds(tenant_id,status,created_at);

CREATE TABLE support_conversations (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  status TEXT NOT NULL CHECK (status IN ('open','closed')), created_at TEXT NOT NULL, last_activity_at TEXT NOT NULL,
  closed_at TEXT, retention_expires_at TEXT NOT NULL
);
CREATE INDEX idx_support_conv_customer ON support_conversations(tenant_id,customer_id,status);
CREATE INDEX idx_support_conv_retention ON support_conversations(retention_expires_at);

CREATE TABLE support_messages (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), conversation_id TEXT NOT NULL REFERENCES support_conversations(id) ON DELETE CASCADE,
  direction TEXT NOT NULL CHECK (direction IN ('customer_to_admin','admin_to_customer')),
  message_type TEXT NOT NULL CHECK (message_type IN ('text','photo','file')), text_body TEXT,
  telegram_file_id TEXT, admin_telegram_id TEXT, telegram_message_id TEXT,
  created_at TEXT NOT NULL, retention_expires_at TEXT NOT NULL
);
CREATE INDEX idx_support_msg_conv ON support_messages(tenant_id,conversation_id,created_at);
CREATE INDEX idx_support_msg_retention ON support_messages(retention_expires_at);

CREATE TABLE commerce_notifications (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  kind TEXT NOT NULL, dedupe_key TEXT NOT NULL, payload TEXT NOT NULL DEFAULT '{}',
  status TEXT NOT NULL CHECK (status IN ('pending','sent','failed','dead_letter')), attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  next_attempt_at TEXT NOT NULL, last_error TEXT NOT NULL DEFAULT '', telegram_message_id TEXT,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL, sent_at TEXT,
  UNIQUE (tenant_id,customer_id,dedupe_key)
);
CREATE INDEX idx_notifications_due ON commerce_notifications(status,next_attempt_at);
CREATE INDEX idx_notifications_customer ON commerce_notifications(tenant_id,customer_id,created_at);

CREATE TABLE external_effect_outbox (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  effect_type TEXT NOT NULL CHECK (effect_type IN ('authd_sync','agent_kick','subscription_enforce','subscription_disable','other_allowlisted')),
  aggregate_type TEXT NOT NULL, aggregate_id TEXT NOT NULL, dedupe_key TEXT NOT NULL,
  payload_version INTEGER NOT NULL DEFAULT 1, payload TEXT NOT NULL DEFAULT '{}',
  status TEXT NOT NULL CHECK (status IN ('pending','leased','dispatched','succeeded','failed','dead_letter','cancelled','compensated')),
  attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0), max_attempts INTEGER NOT NULL DEFAULT 8 CHECK (max_attempts >= 1),
  next_attempt_at TEXT NOT NULL, lease_owner TEXT, lease_expires_at TEXT,
  operation_task_id TEXT, last_error_code TEXT NOT NULL DEFAULT '', last_error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL, completed_at TEXT,
  UNIQUE (tenant_id, dedupe_key)
);
CREATE INDEX idx_effect_outbox_due ON external_effect_outbox(status,next_attempt_at);
CREATE INDEX idx_effect_outbox_aggregate ON external_effect_outbox(tenant_id,aggregate_type,aggregate_id);

CREATE TABLE external_effect_attempts (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), effect_id TEXT NOT NULL REFERENCES external_effect_outbox(id) ON DELETE CASCADE,
  attempt INTEGER NOT NULL CHECK (attempt >= 1), worker_id TEXT NOT NULL, status TEXT NOT NULL,
  error_code TEXT NOT NULL DEFAULT '', error_detail TEXT NOT NULL DEFAULT '', evidence TEXT NOT NULL DEFAULT '{}',
  started_at TEXT NOT NULL, finished_at TEXT, UNIQUE (effect_id, attempt)
);
CREATE INDEX idx_effect_attempts_effect ON external_effect_attempts(tenant_id,effect_id,attempt);

CREATE TABLE commerce_idempotency (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), actor_kind TEXT NOT NULL, actor_id TEXT NOT NULL,
  route_scope TEXT NOT NULL, idempotency_key TEXT NOT NULL, request_hash TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('pending','completed')), resource_type TEXT, resource_id TEXT,
  response_status INTEGER, response_body TEXT, created_at TEXT NOT NULL, expires_at TEXT NOT NULL, completed_at TEXT,
  UNIQUE (tenant_id,actor_kind,actor_id,route_scope,idempotency_key)
);
```

PostgreSQL conversions apply as §1 (JSONB/BOOLEAN/BIGINT/BYTEA/TIMESTAMPTZ; `ON DELETE CASCADE` support; partial indexes same). For support retention, `retention_expires_at` is set at insert (`created_at+7 days`); conversation `last_activity_at` updated on each message and `retention_expires_at` set to max(last_activity_at, closed_at/created_at)+7 days per doc 07; sweep closes/deletes expired open conversations.

## 4. Append-only ledger protections

SQLite:
```sql
CREATE TRIGGER wallet_ledger_no_update BEFORE UPDATE ON wallet_ledger_entries
BEGIN SELECT RAISE(ABORT, 'wallet_ledger_entries is append-only'); END;
CREATE TRIGGER wallet_ledger_no_delete BEFORE DELETE ON wallet_ledger_entries
BEGIN SELECT RAISE(ABORT, 'wallet_ledger_entries is append-only'); END;
```
PostgreSQL:
```sql
CREATE OR REPLACE FUNCTION h2mp_reject_wallet_ledger_mutation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'wallet_ledger_entries is append-only'; END; $$;
CREATE TRIGGER wallet_ledger_no_update BEFORE UPDATE OR DELETE ON wallet_ledger_entries
FOR EACH ROW EXECUTE FUNCTION h2mp_reject_wallet_ledger_mutation();
```
Extend `internal/store/postgres/roles.sql` (implementation) to revoke `UPDATE, DELETE, TRUNCATE` on `wallet_ledger_entries` (and retain audit_events revoke) from app role; grant SELECT/INSERT; default privileges ensure new tables get DML but explicit revoke must run after migration (re-run roles.sql/document). Test with real PG runtime role. `external_effect_attempts` operational retention purge allowed (not financial ledger).

## 5. Locking, retries and transaction semantics

- SQLite: `WithTx` `_txlock=immediate`, WAL, busy_timeout 15s; all financial writes serialize; if `SQLITE_BUSY` after timeout return retryable `unavailable`/`timeout`; no partial commit; no external calls in tx.
- PostgreSQL:
  - Use READ COMMITTED as existing; for financial mutation acquire `SELECT pg_advisory_xact_lock(hashtextextended('h2mp:commerce:'||tenant_id||':'||customer_id,0))` (advisory collisions only over-serialize, never under-lock), then lock rows in deterministic order: order/payments → user → subscriptions → wallets sorted by wallet ID → outbox/effects; use `SELECT ... FOR UPDATE` for wallet/order/subscription/operation rows. Retry on SQLSTATE `40001`/`40P01`/deadlock/serialization up to 3 attempts with 25/50/100ms + jitter; no retry after external call; map exhausted to retryable error.
  - Authd/Agent/kick/outbox worker uses `FOR UPDATE SKIP LOCKED` claim; lease expiry reclaim; bounded attempts.
  - Existing `LockUser` pattern remains for user rows; no reliance on read committed alone.
- All DB operations use parameterized SQL; no user string concatenation; UUID/ID validation domain-level.

## 6. Migration/backup/parity acceptance requirements

- Paired migration files with parity test updated; fresh install, v17→latest with fixtures, checksum tamper/newer schema, failed migration rollback, idempotent backfill restart.
- SQLite `VACUUM INTO` backup/restore and PostgreSQL encrypted logical backup/restore/PITR verification include new tables/triggers/grants; retention scrub/purge per doc 07; no duplicate financial replay.
- PostgreSQL app role test: DML on commerce/finance, no UPDATE/DELETE/TRUNCATE ledger/audit, default grants; trigger enforcement; backup restore role.
- SQLite foreign_key_check after rebuild; PRAGMA/WAL tests; lock contention tests; PostgreSQL concurrent lock/deadlock/retry tests; shared contract tests for all new repositories.
- No DDL or migration file is created in Phase 0.3; these are specifications only.

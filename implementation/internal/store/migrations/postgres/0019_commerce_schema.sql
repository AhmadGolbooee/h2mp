-- Migration 0019: commerce, financial, bot, notification and outbox schema (PostgreSQL).
-- h2mp:statement
CREATE TABLE telegram_customers (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  telegram_user_id TEXT NOT NULL CHECK (telegram_user_id ~ '^[0-9]{1,20}$'),
  telegram_username TEXT NOT NULL DEFAULT '', first_name TEXT NOT NULL DEFAULT '', last_name TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL CHECK (status IN ('active','blocked')), blocked_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, UNIQUE (tenant_id,telegram_user_id)
);
-- h2mp:statement
CREATE INDEX idx_telegram_customers_status ON telegram_customers(tenant_id,status);
-- h2mp:statement
CREATE TABLE telegram_admins (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), telegram_user_id TEXT NOT NULL,
  enabled BOOLEAN NOT NULL DEFAULT TRUE, note TEXT NOT NULL DEFAULT '', created_by_admin_id TEXT,
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, UNIQUE (tenant_id,telegram_user_id)
);
-- h2mp:statement
CREATE TABLE processed_telegram_updates (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), update_id TEXT NOT NULL, status TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL, retention_expires_at TIMESTAMPTZ, PRIMARY KEY (tenant_id,update_id)
);
-- h2mp:statement
CREATE INDEX idx_processed_updates_expires ON processed_telegram_updates(retention_expires_at);
-- h2mp:statement
CREATE TABLE commerce_settings (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), key TEXT NOT NULL, value JSONB NOT NULL DEFAULT '{}'::jsonb,
  updated_by TEXT, updated_at TIMESTAMPTZ NOT NULL, version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1), PRIMARY KEY (tenant_id,key)
);
-- h2mp:statement
CREATE TABLE bot_text_templates (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), key TEXT NOT NULL, body TEXT NOT NULL,
  updated_by TEXT, updated_at TIMESTAMPTZ NOT NULL, version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1), PRIMARY KEY (tenant_id,key)
);
-- h2mp:statement
CREATE TABLE bot_token_versions (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), version INTEGER NOT NULL CHECK (version >= 1),
  token_fingerprint TEXT NOT NULL, token_ciphertext BYTEA NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('pending_validation','validated_pending_activation','activating','active','previous_valid','superseded','failed','revoked')),
  telegram_bot_id TEXT, telegram_username TEXT, validated_at TIMESTAMPTZ, activation_started_at TIMESTAMPTZ,
  activated_at TIMESTAMPTZ, retired_at TIMESTAMPTZ, failure_code TEXT NOT NULL DEFAULT '', created_by_administrator_id TEXT,
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, UNIQUE (tenant_id,version), UNIQUE (tenant_id,token_fingerprint)
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_bot_token_active ON bot_token_versions(tenant_id) WHERE status='active';
-- h2mp:statement
CREATE UNIQUE INDEX uq_bot_token_previous ON bot_token_versions(tenant_id) WHERE status='previous_valid';
-- h2mp:statement
CREATE TABLE bot_activation_state (
  tenant_id TEXT PRIMARY KEY REFERENCES tenants(id),
  desired_token_version_id TEXT REFERENCES bot_token_versions(id), active_token_version_id TEXT REFERENCES bot_token_versions(id),
  previous_token_version_id TEXT REFERENCES bot_token_versions(id),
  status TEXT NOT NULL CHECK (status IN ('disabled','idle','pending_activation','activating','active','rolling_back','failed')),
  activation_deadline TIMESTAMPTZ, last_bot_report_at TIMESTAMPTZ, failure_code TEXT NOT NULL DEFAULT '',
  last_bot_report_state TEXT CHECK (last_bot_report_state IS NULL OR last_bot_report_state IN ('healthy','draining','idle','unhealthy')),
  last_bot_token_version_id TEXT REFERENCES bot_token_versions(id),
  updated_at TIMESTAMPTZ NOT NULL, version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1)
);
-- h2mp:statement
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
-- h2mp:statement
CREATE INDEX idx_sensitive_ops_status_expires ON sensitive_operation_requests(tenant_id,status,challenge_expires_at);
-- h2mp:statement
CREATE INDEX idx_sensitive_ops_resource ON sensitive_operation_requests(tenant_id,resource_type,resource_id);
-- h2mp:statement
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
-- h2mp:statement
CREATE UNIQUE INDEX uq_products_active_name ON commerce_products(tenant_id,name) WHERE deleted_at IS NULL;
-- h2mp:statement
CREATE INDEX idx_products_catalog ON commerce_products(tenant_id,active,kind,display_order);
-- h2mp:statement
CREATE TABLE gift_claims (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  product_id TEXT NOT NULL REFERENCES commerce_products(id), h2mp_user_id TEXT NOT NULL REFERENCES users(id),
  h2mp_subscription_id TEXT, claimed_at TIMESTAMPTZ NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('active','expired','deleted')), product_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
  deleted_at TIMESTAMPTZ, UNIQUE (tenant_id,customer_id,product_id)
);
-- h2mp:statement
CREATE INDEX idx_gift_claims_customer ON gift_claims(tenant_id,customer_id,claimed_at);
-- h2mp:statement
CREATE INDEX idx_gift_claims_status ON gift_claims(tenant_id,status);
-- h2mp:statement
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
-- h2mp:statement
CREATE INDEX idx_orders_customer_created ON orders(tenant_id,customer_id,created_at);
-- h2mp:statement
CREATE INDEX idx_orders_status ON orders(tenant_id,status);
-- h2mp:statement
CREATE TABLE order_settlements (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), order_id TEXT NOT NULL UNIQUE REFERENCES orders(id),
  qualified_amount_irr BIGINT NOT NULL CHECK (qualified_amount_irr >= 0), loyalty_amount_irr BIGINT NOT NULL DEFAULT 0 CHECK (loyalty_amount_irr >= 0),
  referral_amount_irr BIGINT NOT NULL DEFAULT 0 CHECK (referral_amount_irr >= 0), commission_amount_irr BIGINT NOT NULL DEFAULT 0 CHECK (commission_amount_irr >= 0),
  attribution_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb, settled_at TIMESTAMPTZ NOT NULL, created_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE TABLE order_fulfillments (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), order_id TEXT NOT NULL UNIQUE REFERENCES orders(id),
  action TEXT NOT NULL CHECK (action IN ('create_subscription','renew_subscription','create_independent_subscription','add_volume','add_time')),
  h2mp_user_id TEXT NOT NULL REFERENCES users(id), h2mp_subscription_id TEXT,
  h2mp_subscription_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
  status TEXT NOT NULL CHECK (status IN ('effect_pending','retrying','enforced','failed_retryable','dead_letter','manual_review','compensated','cancelled')),
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, completed_at TIMESTAMPTZ
);
-- h2mp:statement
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
-- h2mp:statement
CREATE INDEX idx_payments_order ON payments(tenant_id,order_id);
-- h2mp:statement
CREATE INDEX idx_payments_customer_created ON payments(tenant_id,customer_id,created_at);
-- h2mp:statement
CREATE INDEX idx_payments_status ON payments(tenant_id,status);
-- h2mp:statement
CREATE TABLE wallet_topups (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  payment_id TEXT NOT NULL UNIQUE REFERENCES payments(id), amount_irr BIGINT NOT NULL CHECK (amount_irr > 0),
  created_at TIMESTAMPTZ NOT NULL, reviewed_at TIMESTAMPTZ
);
-- h2mp:statement
CREATE INDEX idx_wallet_topups_customer ON wallet_topups(tenant_id,customer_id,created_at);
-- h2mp:statement
CREATE TABLE payment_receipts (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), payment_id TEXT NOT NULL REFERENCES payments(id),
  submitter_customer_id TEXT NOT NULL REFERENCES telegram_customers(id), admin_chat_id TEXT NOT NULL, admin_message_id TEXT,
  source_chat_id TEXT, source_message_id TEXT, receipt_caption_token TEXT, telegram_file_id TEXT,
  status TEXT NOT NULL CHECK (status IN ('pending','available','unavailable','superseded')),
  reviewed_by_telegram_admin_id TEXT, reviewed_at TIMESTAMPTZ, rejection_reason TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '', created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE INDEX idx_receipts_payment ON payment_receipts(tenant_id,payment_id,created_at);
-- h2mp:statement
CREATE INDEX idx_receipts_status ON payment_receipts(tenant_id,status,created_at);
-- h2mp:statement
CREATE TABLE payment_decisions (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), payment_id TEXT NOT NULL UNIQUE REFERENCES payments(id),
  receipt_id TEXT REFERENCES payment_receipts(id), decision TEXT NOT NULL CHECK (decision IN ('approved','rejected')),
  decided_by_telegram_admin_id TEXT NOT NULL, decided_at TIMESTAMPTZ NOT NULL, reason TEXT NOT NULL DEFAULT '',
  idempotency_key TEXT NOT NULL, confirmation_id TEXT REFERENCES sensitive_operation_requests(id), created_at TIMESTAMPTZ NOT NULL,
  UNIQUE (tenant_id,idempotency_key)
);
-- h2mp:statement
CREATE TABLE overpayment_cases (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), order_id TEXT NOT NULL REFERENCES orders(id),
  customer_id TEXT NOT NULL REFERENCES telegram_customers(id), payment_id TEXT REFERENCES payments(id),
  excess_amount_irr BIGINT NOT NULL CHECK (excess_amount_irr > 0),
  status TEXT NOT NULL CHECK (status IN ('pending_review','resolved','rejected')),
  resolution TEXT NOT NULL DEFAULT '' CHECK (resolution IN ('','no_credit_writeoff','manual_wallet_adjustment','external_refund')),
  resolved_by_admin_telegram_id TEXT, resolved_at TIMESTAMPTZ, idempotency_key TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, UNIQUE (tenant_id,idempotency_key)
);
-- h2mp:statement
CREATE INDEX idx_overpayment_status ON overpayment_cases(tenant_id,status);
-- h2mp:statement
CREATE TABLE wallets (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  owner_type TEXT NOT NULL CHECK (owner_type IN ('customer','reseller')), owner_id TEXT NOT NULL CHECK (length(owner_id)>0),
  currency TEXT NOT NULL DEFAULT 'IRR', balance_irr BIGINT NOT NULL DEFAULT 0, version BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL, UNIQUE (tenant_id,owner_type,owner_id)
);
-- h2mp:statement
CREATE INDEX idx_wallets_owner ON wallets(tenant_id,owner_type);
-- h2mp:statement
CREATE TABLE attribution_links (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  owner_type TEXT NOT NULL CHECK (owner_type IN ('customer','reseller')), owner_id TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE, active BOOLEAN NOT NULL DEFAULT TRUE, created_at TIMESTAMPTZ NOT NULL, disabled_at TIMESTAMPTZ
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_attribution_active_owner ON attribution_links(tenant_id,owner_type,owner_id) WHERE active=TRUE;
-- h2mp:statement
CREATE TABLE customer_attributions (
  tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  attribution_type TEXT NOT NULL CHECK (attribution_type IN ('referral','reseller')),
  referrer_customer_id TEXT REFERENCES telegram_customers(id), reseller_id TEXT, link_id TEXT REFERENCES attribution_links(id),
  attributed_at TIMESTAMPTZ NOT NULL, PRIMARY KEY (tenant_id,customer_id),
  CHECK ((attribution_type='referral' AND referrer_customer_id IS NOT NULL AND reseller_id IS NULL) OR (attribution_type='reseller' AND reseller_id IS NOT NULL AND referrer_customer_id IS NULL))
);
-- h2mp:statement
CREATE TABLE reseller_applications (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  status TEXT NOT NULL CHECK (status IN ('pending','approved','rejected')), reason TEXT NOT NULL DEFAULT '',
  reviewed_by_telegram_admin_id TEXT, reviewed_at TIMESTAMPTZ, created_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_reseller_application_active ON reseller_applications(tenant_id,customer_id) WHERE status IN ('pending','approved');
-- h2mp:statement
CREATE TABLE resellers (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL UNIQUE REFERENCES telegram_customers(id),
  status TEXT NOT NULL CHECK (status IN ('active','suspended')), approved_at TIMESTAMPTZ NOT NULL,
  created_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL
);
-- h2mp:statement
CREATE TABLE reseller_withdrawals (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), reseller_id TEXT NOT NULL REFERENCES resellers(id),
  wallet_id TEXT NOT NULL REFERENCES wallets(id), amount_irr BIGINT NOT NULL CHECK (amount_irr > 0),
  status TEXT NOT NULL CHECK (status IN ('processing','paid','rejected')),
  first_name TEXT NOT NULL, last_name TEXT NOT NULL, card_number_ciphertext BYTEA NOT NULL, card_last4 TEXT,
  sensitive_operation_id TEXT UNIQUE REFERENCES sensitive_operation_requests(id), idempotency_key TEXT NOT NULL,
  requested_at TIMESTAMPTZ NOT NULL, reviewed_at TIMESTAMPTZ, paid_at TIMESTAMPTZ,
  reviewed_by_admin_telegram_id TEXT, reason TEXT NOT NULL DEFAULT '', version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1), UNIQUE (tenant_id,idempotency_key)
);
-- h2mp:statement
CREATE INDEX idx_withdrawals_status ON reseller_withdrawals(tenant_id,status,requested_at);
-- h2mp:statement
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
-- h2mp:statement
CREATE UNIQUE INDEX uq_refunds_active_order ON refunds(tenant_id,order_id) WHERE status IN ('requested','approved','completed');
-- h2mp:statement
CREATE INDEX idx_refunds_status ON refunds(tenant_id,status,requested_at);
-- h2mp:statement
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
-- h2mp:statement
CREATE INDEX idx_ledger_wallet_created ON wallet_ledger_entries(tenant_id,wallet_id,created_at);
-- h2mp:statement
CREATE INDEX idx_ledger_reference ON wallet_ledger_entries(tenant_id,reference_type,reference_id);
-- h2mp:statement
CREATE INDEX idx_ledger_reversal ON wallet_ledger_entries(tenant_id,reversal_of_entry_id);
-- h2mp:statement
CREATE UNIQUE INDEX uq_ledger_settlement_reward ON wallet_ledger_entries(tenant_id,settlement_id,entry_type,wallet_id) WHERE settlement_id IS NOT NULL AND entry_type IN ('loyalty_reward','referral_reward','reseller_commission');
-- h2mp:statement
CREATE UNIQUE INDEX uq_ledger_refund_reversal ON wallet_ledger_entries(tenant_id,refund_id,reversal_of_entry_id) WHERE refund_id IS NOT NULL AND reversal_of_entry_id IS NOT NULL;
-- h2mp:statement
CREATE TABLE support_conversations (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), customer_id TEXT NOT NULL REFERENCES telegram_customers(id),
  status TEXT NOT NULL CHECK (status IN ('open','closed')), created_at TIMESTAMPTZ NOT NULL, last_activity_at TIMESTAMPTZ NOT NULL,
  closed_at TIMESTAMPTZ, retention_expires_at TIMESTAMPTZ
);
-- h2mp:statement
CREATE INDEX idx_support_conv_customer ON support_conversations(tenant_id,customer_id,status);
-- h2mp:statement
CREATE INDEX idx_support_conv_retention ON support_conversations(retention_expires_at);
-- h2mp:statement
CREATE TABLE support_messages (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  conversation_id TEXT NOT NULL REFERENCES support_conversations(id) ON DELETE CASCADE,
  direction TEXT NOT NULL CHECK (direction IN ('customer_to_admin','admin_to_customer')),
  message_type TEXT NOT NULL CHECK (message_type IN ('text','photo','file')), text_body TEXT, telegram_file_id TEXT,
  admin_telegram_id TEXT, telegram_message_id TEXT, created_at TIMESTAMPTZ NOT NULL, retention_expires_at TIMESTAMPTZ
);
-- h2mp:statement
CREATE UNIQUE INDEX uq_support_message_tg ON support_messages(tenant_id,conversation_id,direction,telegram_message_id) WHERE telegram_message_id IS NOT NULL;
-- h2mp:statement
CREATE INDEX idx_support_msg_conv ON support_messages(tenant_id,conversation_id,created_at);
-- h2mp:statement
CREATE INDEX idx_support_msg_retention ON support_messages(retention_expires_at);
-- h2mp:statement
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
-- h2mp:statement
CREATE INDEX idx_notifications_due ON commerce_notifications(status,next_attempt_at);
-- h2mp:statement
CREATE INDEX idx_notifications_customer ON commerce_notifications(tenant_id,customer_id,created_at);
-- h2mp:statement
CREATE INDEX idx_notifications_resolved ON commerce_notifications(status,sent_at);
-- h2mp:statement
CREATE TABLE commerce_notification_attempts (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  notification_id TEXT NOT NULL REFERENCES commerce_notifications(id) ON DELETE CASCADE,
  attempt INTEGER NOT NULL CHECK (attempt >= 1), lease_token TEXT NOT NULL UNIQUE, worker_id TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('leased','sent','failed','dead_letter','expired')),
  telegram_message_id TEXT, error_code TEXT NOT NULL DEFAULT '', started_at TIMESTAMPTZ NOT NULL, finished_at TIMESTAMPTZ,
  UNIQUE (notification_id,attempt)
);
-- h2mp:statement
CREATE INDEX idx_notification_attempts_finished ON commerce_notification_attempts(notification_id,finished_at);
-- h2mp:statement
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
-- h2mp:statement
CREATE INDEX idx_effect_outbox_due ON external_effect_outbox(status,next_attempt_at);
-- h2mp:statement
CREATE INDEX idx_effect_outbox_aggregate ON external_effect_outbox(tenant_id,aggregate_type,aggregate_id);
-- h2mp:statement
CREATE INDEX idx_effect_outbox_task ON external_effect_outbox(operation_task_id);
-- h2mp:statement
CREATE INDEX idx_effect_outbox_completed ON external_effect_outbox(status,completed_at);
-- h2mp:statement
CREATE TABLE external_effect_attempts (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id),
  effect_id TEXT NOT NULL REFERENCES external_effect_outbox(id) ON DELETE CASCADE,
  generation INTEGER NOT NULL CHECK (generation >= 1), attempt INTEGER NOT NULL CHECK (attempt >= 1),
  worker_id TEXT NOT NULL, lease_token TEXT NOT NULL UNIQUE,
  status TEXT NOT NULL CHECK (status IN ('leased','succeeded','failed','dead_letter','expired')),
  error_code TEXT NOT NULL DEFAULT '', error_detail TEXT NOT NULL DEFAULT '', evidence JSONB NOT NULL DEFAULT '{}'::jsonb,
  started_at TIMESTAMPTZ NOT NULL, finished_at TIMESTAMPTZ, UNIQUE (effect_id,generation,attempt)
);
-- h2mp:statement
CREATE INDEX idx_effect_attempts_finished ON external_effect_attempts(effect_id,finished_at);
-- h2mp:statement
CREATE INDEX idx_effect_attempts_effect ON external_effect_attempts(tenant_id,effect_id,generation,attempt);
-- h2mp:statement
CREATE TABLE commerce_idempotency (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL REFERENCES tenants(id), actor_kind TEXT NOT NULL, actor_id TEXT NOT NULL,
  route_scope TEXT NOT NULL, idempotency_key TEXT NOT NULL, request_hash TEXT NOT NULL CHECK (length(request_hash)=64),
  status TEXT NOT NULL CHECK (status IN ('pending','completed')), resource_type TEXT, resource_id TEXT,
  response_status INTEGER, response_body JSONB, created_at TIMESTAMPTZ NOT NULL, expires_at TIMESTAMPTZ NOT NULL,
  completed_at TIMESTAMPTZ, UNIQUE (tenant_id,actor_kind,actor_id,route_scope,idempotency_key)
);
-- h2mp:statement
CREATE INDEX idx_commerce_idempotency_expires ON commerce_idempotency(expires_at);

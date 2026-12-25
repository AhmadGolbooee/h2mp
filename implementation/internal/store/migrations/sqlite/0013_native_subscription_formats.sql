-- Migration 0013: complete native subscription formats (xray, singbox-full,
-- mihomo). Expands delivery analytics format checks and enables native formats
-- for existing non-empty profile, plan, and subscription format lists while
-- preserving all legacy formats. SQLite dialect. Forward-only; migrations
-- 0001-0012 unchanged.
-- h2mp:statement
CREATE TABLE subscription_delivery_stats_new (
    tenant_id TEXT NOT NULL REFERENCES tenants(id),
    subscription_id TEXT NOT NULL REFERENCES subscriptions(id),
    bucket_start TEXT NOT NULL,
    format TEXT NOT NULL CHECK (format IN ('uri', 'clash', 'singbox', 'json', 'xray', 'singbox-full', 'mihomo', 'qr')),
    outcome TEXT NOT NULL CHECK (outcome IN ('success', 'denied')),
    count INTEGER NOT NULL DEFAULT 0 CHECK (count >= 0),
    updated_at TEXT NOT NULL,
    PRIMARY KEY (tenant_id, subscription_id, bucket_start, format, outcome)
);
-- h2mp:statement
INSERT INTO subscription_delivery_stats_new (tenant_id, subscription_id, bucket_start, format, outcome, count, updated_at)
SELECT tenant_id, subscription_id, bucket_start, format, outcome, count, updated_at FROM subscription_delivery_stats;
-- h2mp:statement
DROP TABLE subscription_delivery_stats;
-- h2mp:statement
ALTER TABLE subscription_delivery_stats_new RENAME TO subscription_delivery_stats;
-- h2mp:statement
CREATE INDEX idx_subscription_delivery_stats_tenant_bucket ON subscription_delivery_stats(tenant_id, bucket_start);
-- h2mp:statement
UPDATE access_profiles
SET subscription_formats = json_insert(subscription_formats, '$[#]', 'xray')
WHERE json_valid(subscription_formats)
  AND json_type(subscription_formats) = 'array'
  AND json_array_length(subscription_formats) > 0
  AND NOT EXISTS (SELECT 1 FROM json_each(access_profiles.subscription_formats) AS je WHERE je.value = 'xray');
-- h2mp:statement
UPDATE access_profiles
SET subscription_formats = json_insert(subscription_formats, '$[#]', 'singbox-full')
WHERE json_valid(subscription_formats)
  AND json_type(subscription_formats) = 'array'
  AND json_array_length(subscription_formats) > 0
  AND NOT EXISTS (SELECT 1 FROM json_each(access_profiles.subscription_formats) AS je WHERE je.value = 'singbox-full');
-- h2mp:statement
UPDATE access_profiles
SET subscription_formats = json_insert(subscription_formats, '$[#]', 'mihomo')
WHERE json_valid(subscription_formats)
  AND json_type(subscription_formats) = 'array'
  AND json_array_length(subscription_formats) > 0
  AND NOT EXISTS (SELECT 1 FROM json_each(access_profiles.subscription_formats) AS je WHERE je.value = 'mihomo');
-- h2mp:statement
UPDATE subscription_plans
SET formats = json_insert(formats, '$[#]', 'xray')
WHERE json_valid(formats)
  AND json_type(formats) = 'array'
  AND json_array_length(formats) > 0
  AND NOT EXISTS (SELECT 1 FROM json_each(subscription_plans.formats) AS je WHERE je.value = 'xray');
-- h2mp:statement
UPDATE subscription_plans
SET formats = json_insert(formats, '$[#]', 'singbox-full')
WHERE json_valid(formats)
  AND json_type(formats) = 'array'
  AND json_array_length(formats) > 0
  AND NOT EXISTS (SELECT 1 FROM json_each(subscription_plans.formats) AS je WHERE je.value = 'singbox-full');
-- h2mp:statement
UPDATE subscription_plans
SET formats = json_insert(formats, '$[#]', 'mihomo')
WHERE json_valid(formats)
  AND json_type(formats) = 'array'
  AND json_array_length(formats) > 0
  AND NOT EXISTS (SELECT 1 FROM json_each(subscription_plans.formats) AS je WHERE je.value = 'mihomo');
-- h2mp:statement
UPDATE subscriptions
SET formats = json_insert(formats, '$[#]', 'xray')
WHERE json_valid(formats)
  AND json_type(formats) = 'array'
  AND json_array_length(formats) > 0
  AND NOT EXISTS (SELECT 1 FROM json_each(subscriptions.formats) AS je WHERE je.value = 'xray');
-- h2mp:statement
UPDATE subscriptions
SET formats = json_insert(formats, '$[#]', 'singbox-full')
WHERE json_valid(formats)
  AND json_type(formats) = 'array'
  AND json_array_length(formats) > 0
  AND NOT EXISTS (SELECT 1 FROM json_each(subscriptions.formats) AS je WHERE je.value = 'singbox-full');
-- h2mp:statement
UPDATE subscriptions
SET formats = json_insert(formats, '$[#]', 'mihomo')
WHERE json_valid(formats)
  AND json_type(formats) = 'array'
  AND json_array_length(formats) > 0
  AND NOT EXISTS (SELECT 1 FROM json_each(subscriptions.formats) AS je WHERE je.value = 'mihomo');

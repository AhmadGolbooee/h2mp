-- Migration 0013: complete native subscription formats (xray, singbox-full,
-- mihomo). Expands delivery analytics format checks and enables native formats
-- for existing non-empty profile, plan, and subscription format lists while
-- preserving all legacy formats. PostgreSQL dialect. Forward-only; migrations
-- 0001-0012 unchanged.
-- h2mp:statement
ALTER TABLE subscription_delivery_stats DROP CONSTRAINT IF EXISTS subscription_delivery_stats_format_check;
-- h2mp:statement
ALTER TABLE subscription_delivery_stats ADD CONSTRAINT subscription_delivery_stats_format_check CHECK (format IN ('uri', 'clash', 'singbox', 'json', 'xray', 'singbox-full', 'mihomo', 'qr'));
-- h2mp:statement
UPDATE access_profiles
SET subscription_formats = subscription_formats || '["xray"]'::jsonb
WHERE jsonb_typeof(subscription_formats) = 'array'
  AND jsonb_array_length(subscription_formats) > 0
  AND NOT (subscription_formats @> '["xray"]'::jsonb);
-- h2mp:statement
UPDATE access_profiles
SET subscription_formats = subscription_formats || '["singbox-full"]'::jsonb
WHERE jsonb_typeof(subscription_formats) = 'array'
  AND jsonb_array_length(subscription_formats) > 0
  AND NOT (subscription_formats @> '["singbox-full"]'::jsonb);
-- h2mp:statement
UPDATE access_profiles
SET subscription_formats = subscription_formats || '["mihomo"]'::jsonb
WHERE jsonb_typeof(subscription_formats) = 'array'
  AND jsonb_array_length(subscription_formats) > 0
  AND NOT (subscription_formats @> '["mihomo"]'::jsonb);
-- h2mp:statement
UPDATE subscription_plans
SET formats = formats || '["xray"]'::jsonb
WHERE jsonb_typeof(formats) = 'array'
  AND jsonb_array_length(formats) > 0
  AND NOT (formats @> '["xray"]'::jsonb);
-- h2mp:statement
UPDATE subscription_plans
SET formats = formats || '["singbox-full"]'::jsonb
WHERE jsonb_typeof(formats) = 'array'
  AND jsonb_array_length(formats) > 0
  AND NOT (formats @> '["singbox-full"]'::jsonb);
-- h2mp:statement
UPDATE subscription_plans
SET formats = formats || '["mihomo"]'::jsonb
WHERE jsonb_typeof(formats) = 'array'
  AND jsonb_array_length(formats) > 0
  AND NOT (formats @> '["mihomo"]'::jsonb);
-- h2mp:statement
UPDATE subscriptions
SET formats = formats || '["xray"]'::jsonb
WHERE jsonb_typeof(formats) = 'array'
  AND jsonb_array_length(formats) > 0
  AND NOT (formats @> '["xray"]'::jsonb);
-- h2mp:statement
UPDATE subscriptions
SET formats = formats || '["singbox-full"]'::jsonb
WHERE jsonb_typeof(formats) = 'array'
  AND jsonb_array_length(formats) > 0
  AND NOT (formats @> '["singbox-full"]'::jsonb);
-- h2mp:statement
UPDATE subscriptions
SET formats = formats || '["mihomo"]'::jsonb
WHERE jsonb_typeof(formats) = 'array'
  AND jsonb_array_length(formats) > 0
  AND NOT (formats @> '["mihomo"]'::jsonb);

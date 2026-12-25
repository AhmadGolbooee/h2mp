# M8 API Additions (Subscriptions, Config Lifecycle, Servers, Health, Pagination, OpenAPI)

All M8 endpoints are additive under `/api/v1` and the public `/sub/v1` prefix. They reuse the existing M2 middleware: session cookie + CSRF/Origin for unsafe methods, scoped Bearer API keys, service-layer `Authorize(principal, permission)`, tenant scope from the principal only (cross-tenant IDs return 404), RFC 9457 problems, idempotency replay, and audit. No `/api/v2` exists.

## 1. Subscriptions (admin)

Permissions: `subscription:read` (GET/list/render) and `subscription:write` (create/patch/rotate/revoke). Both permissions already exist in the M2 catalogue (Owner/Admin/Operator have both; Viewer read).

| Method | Path | Behaviour |
|---|---|---|
| `GET` | `/api/v1/subscriptions` | Signed cursor list. Allowlisted query params: `user_id`, `status=active|revoked`, `limit` (default 50, max 200), `cursor`, `sort=created_at_desc|-created_at|created_at|created_at_asc`. Response `{items, next_cursor?}`; each item includes persistent `url_path`/`url_paths` for authenticated administrators (decrypted from the encrypted token ciphertext; `token_hash`/ciphertext never returned). Unknown params -> 422 `invalid_query`; tampered/expired cursor -> 422 `invalid_cursor`. |
| `POST` | `/api/v1/subscriptions` | Body `{user_id, formats?, expires_at?}`. Creates the single active subscription for a client user (409 if an active subscription exists). Formats default to the profile `subscription_formats` when non-empty and valid, otherwise all seven default formats `["uri","clash","singbox","json","xray","singbox-full","mihomo"]`. Optional `expires_at` must be in the future. Returns 201 `{subscription, token, url_path, url_paths, secret_shown:true}` where `url_paths` is keyed by enabled format (including native `xray`, `singbox-full`, `mihomo`); the token is also envelope-encrypted at rest with record-bound AAD so subsequent authenticated `GET`/list calls return persistent `url_path`/`url_paths`; the `token_hash`/ciphertext are never returned and plaintext is never stored. Audited as `subscription.created` with prefix/formats/expiry only. Idempotency-enabled (one-time response is not cached/replayed). |
| `GET` | `/api/v1/subscriptions/{id}` | Metadata plus persistent `url_path`/`url_paths` when encrypted token ciphertext is present (legacy rows without ciphertext become displayable after one rotation); `token_hash`/ciphertext never returned. |
| `PATCH` | `/api/v1/subscriptions/{id}` | Requires `If-Match: "<version>"` (412 if missing/stale). Body `{formats?, expires_at?, clear_expires_at?}`. Extends/clears independent expiry and/or replaces enabled formats. Version increments. |
| `DELETE` | `/api/v1/subscriptions/{id}` | Revokes the subscription idempotently (204). Revoked records are retained; a new subscription may then be created for the user. |
| `POST` | `/api/v1/subscriptions/{id}/rotate` | Optional `If-Match: "<version>"`; optional body `{expires_at?, clear_expires_at?}`. Atomically replaces token prefix/hash, invalidates the old link immediately, resets fetch metadata, preserves expiry unless supplied. Returns 201 with the new token, `url_path`, and `url_paths`; the new token ciphertext is stored encrypted so links remain available later. Refuses revoked subscriptions (409). |
| `GET` | `/api/v1/subscriptions/{id}/render?format=uri|clash|singbox|json|xray|singbox-full|mihomo` | Authenticated preview/download using the same eligibility/renderer as public delivery. Response headers: `ETag`, `Cache-Control: no-store`, `Referrer-Policy: no-referrer`, fixed format content type, fixed `Content-Disposition` filename (`.txt`/`.yaml`/`.json`). `If-None-Match` -> 304. Unknown format/not-enabled/ineligible -> 404. Native formats return complete Xray JSON, sing-box JSON, or Mihomo YAML configs. |

Token format: `h2mp_sub_<8-hex-prefix>_<43-char base64url secret>` (32 bytes CSPRNG). `token_prefix`, a keyed HMAC (`token_hash`) for public lookup/verification, and an envelope-encrypted full token ciphertext (master key + record-bound AAD) for authenticated Web Panel link display are persisted; plaintext is never stored. Tokens are distinct from admin API keys (`h2mp_...`) and proxy credentials.

## 2. Public subscription delivery

No admin credentials/cookies are used. Rate limiting is keyed by SHA-256(token)+resolved client IP (trusted-proxy resolution reused; default 60 requests/60 s, configurable via `api.Config.PublicSubscriptionRateLimit/Window`).

| Method | Path | Behaviour |
|---|---|---|
| `GET` | `/sub/v1/{token}` | Default format: first enabled format preferring `uri`. |
| `GET` | `/sub/v1/{token}/{format}` | `format` must be enabled and in the closed allowlist `uri|clash|singbox|json|xray|singbox-full|mihomo`. Native paths `/sub/v1/{token}/xray`, `/sub/v1/{token}/singbox-full`, `/sub/v1/{token}/mihomo` deliver complete client configs. |
| `GET` | `/sub/v1/{token}/qr?format=png|svg&size=64..2048` | Local pure-Go QR of the URI body (`image/png` default or `image/svg+xml`). No external service. |

Eligibility (all evaluated read-only inside one transaction; no reservations created, no status mutation except subscription fetch metadata):

- token format/pattern valid and hash matches a stored subscription with `status=active`;
- independent `expires_at` not reached;
- client user exists, status `active`, not deleted, user `expires_at` not reached;
- access profile exists; explicit `profile_instances` links exist and at least one linked instance is enabled, not decommissioned, and has an active/latest valid config with a resolvable listen host;
- no open accounting gap affecting the user/tenant or any linked instance (`OpenGapsAffecting` with user + instance, including tenant-level gaps);
- existing M7 quota evaluator (`evaluateUserQuotasTx` with requested reservation 0): blocking exhausted/zero quotas (`disable`/`block_auth`) deny; `notify_only` never blocks; held/active reservations count;
- a recoverable active proxy credential exists (generated encrypted credential; human-password Argon2id `userpass` credentials are not recoverable and cannot be rendered).

Every public failure returns the same generic 404 problem (`subscription not available`) with `instance` redacted to `/sub/v1/[redacted]`, preventing token/state oracles. Success headers: format content type (`text/plain; charset=utf-8`, `text/yaml; charset=utf-8`, `application/json; charset=utf-8`), `ETag` (quoted SHA-256 of body), `Cache-Control: no-store`, `Referrer-Policy: no-referrer`, `X-Content-Type-Options: nosniff`; `If-None-Match` returns 304. Raw tokens are redacted from request logs and problem instances and never appear in audit metadata.

## 3. Access profile instance links

`AccessProfile` responses now include `instance_ids` (ordered by priority). `POST/PATCH /api/v1/access-profiles` accept optional ordered `instance_ids`; duplicates/invalid IDs are rejected, unknown/cross-tenant instance IDs return validation errors, and the replacement is transactional. Profiles without linked instances cannot render subscriptions (no implicit all-instance fallback).

`client_template` is validated against the allowlist (`name`, `server`, `sni`, `alpn`, `pin_sha256`, `bandwidth_up_mbps`, `bandwidth_down_mbps`); `insecure`, `skip-cert-verify`, secret-like keys, unknown keys, invalid hosts/pins, one-sided or out-of-range bandwidth hints are rejected with 422. Bandwidth hints are explicit admin-provided Mbps values used only for the optional Brutal native variant. The M6 template `{"alpn":["h3"]}` remains valid.

## 4. Config lifecycle and instance decommission

- `POST /api/v1/instances/{id}/config/validate?against=active|latest|<generation>`: dry-run validation. With `against`, response adds `base_generation` and redacted `diff` entries `{path, from, to}` computed over redacted config documents (secrets never exposed). Unknown query params rejected.
- `GET /api/v1/instances/{id}/config/revisions`: alias of `/config` returning redacted revision metadata history.
- `POST /api/v1/instances/{id}/config/rollback` body `{generation}` (idempotency-enabled, permission `instance:operate` + `instance:config:write`): decrypts the historical revision, creates a new validated revision (new generation) and enqueues its apply operation (202 `{operation_id,status,links}`). Audited as `instance.config.rollback`.
- `DELETE /api/v1/instances/{id}` (permission `instance:delete`): safe synchronous decommission only for stopped/failed instances: sets `status=decommissioned`, `enabled=false`, releases adapter port allocation, triggers authd sync, audits `instance.decommissioned`. Running/provisioning/degraded instances return 409 requiring stop first. Idempotent for already-decommissioned instances. Full unit removal/orchestration is deferred to M11/M12. No instance metadata PATCH is added because no mutable metadata exists in the domain.

## 5. Local server read-only and system health

- `GET /api/v1/servers` (`server:read`): local server identity from the Mode A local Agent record, with non-decommissioned instance IDs.
- `GET /api/v1/servers/{id}`: local server only; other IDs 404.
- `GET /api/v1/servers/{id}/health`: local server/agent status and instance/running counts.
- `GET /api/v1/servers/{id}/agent`: local Agent metadata/capabilities (no secrets).
- `GET /api/v1/system/health` (authenticated any principal): status (`ok|degraded`), version, bootstrapped, schema version, database status, local server summary. No secrets.

Remote enrollment/mTLS/multi-server remain M12; no routes are added for them.

## 6. Pagination, filtering, sorting

Shared contract for `GET /users`, `GET /instances`, `GET /operations`, `GET /subscriptions` (new lists; existing limit-only callers remain compatible):

- signed cursor via the existing `app.CursorCodec` bound to endpoint + sort + principal + tenant; default limit 50, max 200;
- stable ordering `created_at DESC, id DESC` (default) or ascending via `sort=created_at|created_at_asc`;
- allowlisted filters: users `status`, `access_profile_id`; instances `status`, `server_id`, `enabled`; operations `status`, `type`, `target_id`; subscriptions `user_id`, `status`;
- unknown query parameters -> 422 `invalid_query`; invalid values -> 422 `validation_failed`; tampered/expired/wrong-tenant cursor -> 422 `invalid_cursor`.

Audit list retains its existing signed cursor and filters.

## 7. OpenAPI 3.1

`GET /api/v1/openapi.json` is generated from the registered route table (single source of truth) with version `1.0.0-m8`, tags, operationIds, summaries, path parameters, allowlisted query parameters, request bodies (known M8 request schemas `$ref`'d), security requirements per auth kind, public `security: []`, problem responses, and M8 component schemas (`Subscription`, `SubscriptionSecretEnvelope`, `CreateSubscriptionRequest`, `UpdateSubscriptionRequest`, `RotateSubscriptionRequest`, `RollbackInstanceConfigRequest`, `AccessProfileRequest`). Secret fields (token/hash/credentials) are not published in metadata schemas. `TestOpenAPISkeletonMatchesRegisteredRoutes` enforces exact route/method/operationId parity and no undocumented drift.

## 8. Error/status summary

- 400/422: malformed/unknown fields, validation failures, invalid query/cursor.
- 401: missing/invalid session or API key (public endpoints use generic 404).
- 403: RBAC denial, CSRF/Origin failure.
- 404: cross-tenant or missing resource; public subscription unavailable/format unavailable.
- 409: duplicate active subscription, revoked rotate, unsafe decommission, renderer conflicts (admin render).
- 412: missing/stale `If-Match` on subscription PATCH/rotate.
- 429: public subscription token+IP rate limit.
- 201/202/204: created, accepted operation, no-content revoke/delete.

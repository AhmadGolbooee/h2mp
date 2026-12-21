# Subscriptions and Client Configuration Rendering (M8)

## 1. Scope and format allowlist

M8 supports the closed format allowlist:

| Format id | Output | Content type | Target clients |
|---|---|---|---|
| `uri` | Newline-separated official `hysteria2://` URI(s) | `text/plain; charset=utf-8` | Official pinned Hysteria Core v2.14.1 client (`clientConfig.URI()`/`parseURI()` semantics: `hysteria2://userinfo@host:port/?sni=...&pinSHA256=...`), generic URI importers |
| `clash` | Clash/Mihomo YAML `proxies:` list with `type: hysteria2` | `text/yaml; charset=utf-8` | Clash.Meta / Mihomo Hysteria2 proxy schema (`name`, `type`, `server`, `port`, `password`, `sni`, `skip-cert-verify: false`, `alpn`) — best-effort for third-party clients that follow Mihomo's schema |
| `singbox` | sing-box JSON `outbounds` array with `type: hysteria2` | `application/json; charset=utf-8` | sing-box Hysteria2 outbound schema (`type`, `tag`, `server`, `server_port`, `password`, `tls.enabled/server_name/insecure:false/alpn`) — best-effort for sing-box versions using this outbound schema; no sing-box code is linked |
| `json` | Normalized machine-readable document (`version`, `subscription_id`, `username`, `profile`, `servers[]` with `uri` and TLS metadata) | `application/json; charset=utf-8` | H2MP admin/automation and future web UI (M9) |

No other protocol/core fields (obfs, ECH, port hopping, masquerade, Realm, speedtest) are emitted in M8; those belong to M10/P2 work. Unknown format ids are rejected at profile/subscription validation and public fetch (generic 404).

## 2. TLS policy (G-B03)

- Default managed profiles use trusted CA verification with `insecure:false`. The renderer **never** emits `insecure:1`, `insecure: true`, or `skip-cert-verify: true`.
- `client_template.pin_sha256` adds an additional SHA-256 certificate pin (`pinSHA256` in URI/JSON; optional additional pin semantics in Clash/sing-box are not emitted as pin-only insecure overrides). Pin-only trust (skipping CA verification) is **not offered in M8**; such a profile/template is rejected and documented as a future explicit opt-in decision if ever added.
- Clash output always includes `skip-cert-verify: false`; sing-box output includes `tls.enabled: true` and `tls.insecure: false`; JSON output includes `tls.insecure: false`.
- Template allowlist (non-secret only): `name`, `server` (host override), `sni`, `alpn` (max 8 entries), `pin_sha256` (64 hex, optional colon separators normalized). Unknown keys, secret-like keys (`password`, `token`, `secret`), `insecure`/`skip*` keys, control characters/newlines, invalid hosts/pins are rejected with validation errors. The M6 template `{"alpn":["h3"]}` remains valid. Templates cannot contain credentials.

## 3. Server/host resolution and credential selection

- Render order follows `profile_instances` priority (API ordered `instance_ids`).
- Only enabled, non-decommissioned linked instances with an active/latest valid configuration are rendered. If no linked/eligible instance exists, rendering fails (admin 404/409; public generic 404). There is no implicit all-instance fallback.
- Listen host: if the instance config listen host is wildcard (`:443`, `0.0.0.0`, `::`), the template `server` override is used; otherwise the request `Host` is used only for public delivery fallback, and admin render requires `client_template.server` (conflict otherwise). The request Host is never used for authorization.
- SNI: template `sni` -> first non-IP TLS SAN from the instance config -> resolved host. ALPN: template `alpn` -> `["h3"]`.
- Credential: only active, unexpired, recoverable encrypted credentials can be rendered. Generated credentials (`proxy_password` / generated `userpass`) are encrypted with AES-GCM envelope (AAD binds tenant + credential ID + `client_credential_secret`). For `userpass`, URI uses `username:password` userinfo and Clash/sing-box `password` is `username:password`; for `proxy_password`, the secret is the userinfo username. Human-chosen Argon2id `userpass` credentials store only a verifier (no ciphertext) and therefore cannot be rendered into client configs; rotate/generate a recoverable credential to enable subscription rendering. No admin API keys, master key, stats secret, or callback secret are ever included.

## 4. Subscription lifecycle

- One active subscription per user is enforced by the existing partial unique index; creating while an active subscription exists returns 409 (rotate or revoke first; no silent replacement).
- Token: `h2mp_sub_<8-hex-prefix>_<32-byte CSPRNG base64url>`; stored only as prefix + keyed HMAC-SHA-256 hash; returned once on create/rotate; never logged/audited/listed. Rotation atomically replaces prefix/hash and invalidates the old token immediately.
- Formats: create uses request formats if provided, else profile `subscription_formats` if valid/non-empty, else `["uri","clash","singbox"]`. PATCH replaces formats with `If-Match` optimistic concurrency (`version`), and can extend or clear independent expiry. Public format must be in the subscription's enabled set.
- Expiry: optional independent `expires_at` (future timestamp); omitted means no independent expiry (user expiry still enforced). No automatic renewal in M8. Public delivery fails closed at/after expiry. Revoked/expired subscriptions are retained; no purge job in M8.
- Eligibility on every public/admin render: active subscription, user active/not deleted/not expired, open accounting gaps fail closed, existing M7 quota evaluation denies blocking exhausted/zero quotas and allows `notify_only`; no quota reservations are created by rendering. Public failures are always generic 404.

## 5. Delivery headers, ETag, caching and QR

- Success headers: `ETag: "<sha256(body)>"`, `Cache-Control: no-store`, `Referrer-Policy: no-referrer`, `X-Content-Type-Options: nosniff`, fixed per-format `Content-Type`, fixed `Content-Disposition` filename (`subscription.txt|yaml|json`).
- `If-None-Match` matching the current ETag returns 304 with the same safety headers and no body.
- Public rate limit: default 60 requests per 60 seconds per token hash + resolved client IP (configurable), bounded in-memory key map; excess -> 429 problem.
- QR: `GET /sub/v1/{token}/qr?format=png|svg&size=...` generates locally with `rsc.io/qr` from the URI body (no external service, no script in SVG, no user-controlled text in SVG). CLI `h2mp subscription render --id <id> --format uri --qr png|svg` generates the QR locally from the authenticated render response using the same renderer package. A QR payload decodes to the rendered URI text; automated tests verify PNG structure/QR module matrix against the reference encoder and SVG structure. Full camera/phone QR decoding is **NOT VERIFIED** in automated tests (no decoder/device in CI); evidence notes this limitation.

## 6. Fixtures and compatibility evidence

Checked-in fixtures under `internal/clientconfig/testdata/m8/`:

- `uri.txt` — official `hysteria2://` URI; parsed as URL and checked against pinned Core `URI()`/`parseURI()` query semantics (`sni`, `pinSHA256`, no `insecure`).
- `clash.yaml` — parsed with `gopkg.in/yaml.v3`; asserts `proxies[0].type == hysteria2`, server/port/password/SNI/ALPN, `skip-cert-verify: false`, no `insecure` key.
- `singbox.json` — parsed as JSON; asserts Hysteria2 outbound fields and TLS `enabled=true`, `insecure=false`.
- `json.json` — parsed as JSON; asserts normalized document and URI parity with `uri` output.

All renderer tests assert no forbidden insecure flags appear in any format, and reject newline/YAML injection attempts in names/templates. The same renderer package is used by admin API render, public delivery and CLI QR generation, giving one shared implementation for API/CLI/subscription (UI will reuse the API/renderer in M9). Real third-party client binaries (Clash/Mihomo, sing-box, mobile clients) are not bundled or executed in CI; schema fixture validation is the M8 evidence, and official Core source semantics were verified by inspection. This limitation is recorded for G-B23/G-C17 evidence.

## 7. Known limitations

- No web UI (M9); no UI parity test yet.
- No pin-only insecure trust mode; no obfs/ECH/hopping/Realm fields in M8.
- Human-password `userpass` credentials (Argon2id, non-recoverable) cannot be rendered; generated credentials are required.
- QR decode verified structurally against the reference encoder matrix, not with a camera/decoder library.
- Third-party client parsers validated via checked-in YAML/JSON fixtures and schemas, not by executing Clash/Mihomo or sing-box binaries.
- No subscription purge job or auto-renewal; revoked/expired rows retained.

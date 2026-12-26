# Subscriptions and Client Configuration Rendering

## 1. Format allowlist and native subscription URLs

H2MP supports the closed format allowlist below. The first four IDs are legacy
compatibility fragments and remain available; the last three are complete
native client configurations intended for full-config import.

| Format id | Output | Content type | Target clients |
|---|---|---|---|
| `uri` | Newline-separated official `hysteria2://` URI(s) | `text/plain; charset=utf-8` | Official pinned Hysteria Core v2.14.1 client, generic URI importers |
| `clash` | Clash/Mihomo YAML `proxies:` fragment with `type: hysteria2` | `text/yaml; charset=utf-8` | Legacy fragment consumers that supply their own groups/rules |
| `singbox` | sing-box JSON `{"outbounds":[...]}` fragment | `application/json; charset=utf-8` | Legacy fragment consumers that supply their own route/DNS/groups |
| `json` | Normalized machine-readable server list (`version`, `subscription_id`, `username`, `profile`, `servers[]` with `uri` and TLS metadata) | `application/json; charset=utf-8` | H2MP admin/automation |
| `xray` | Complete Xray JSON configuration with curated Hysteria 2 variants, balancer/observatory automatic selection + fallback, DNS/routing, safe defaults | `application/json; charset=utf-8` | Xray-core v26.12.22 (validator verified) |
| `singbox-full` | Complete sing-box JSON configuration with curated Hysteria 2 variants, selector + URLTest, DNS/routing, Clash API selector control, safe defaults | `application/json; charset=utf-8` | sing-box v1.14.11 (validator verified) |
| `mihomo` | Complete Mihomo/Clash YAML configuration with curated Hysteria 2 variants, select/url-test/fallback groups, DNS/rules, safe defaults | `text/yaml; charset=utf-8` | Mihomo v1.19.36 (validator verified) |

Public URLs reuse the existing token and security model:

- Default: `/sub/v1/{token}` (first enabled format preferring `uri`)
- Native: `/sub/v1/{token}/xray`, `/sub/v1/{token}/singbox-full`, `/sub/v1/{token}/mihomo`
- Legacy: `/sub/v1/{token}/uri`, `/sub/v1/{token}/clash`, `/sub/v1/{token}/singbox`, `/sub/v1/{token}/json`
- QR: `/sub/v1/{token}/qr?format=png|svg&size=64..2048` (URI body)

`POST /api/v1/subscriptions`, rotate, `GET` and list return `url_path` plus `url_paths`
keyed by enabled format. The full token is envelope-encrypted at rest (master key +
record-bound AAD) so the Web Panel always displays copyable native/legacy links on
the subscription detail page; legacy rows without ciphertext require one rotation to
populate persistent links. Default formats for new profiles/subscriptions/plans include
all seven formats. Migration `0013_native_subscription_formats` appends native
formats to existing non-empty profile/plan/subscription format arrays and expands
the delivery-stats format constraint. Unknown format IDs are rejected at
profile/subscription validation and public fetch (generic 404).

### Curated native variants

Every native config contains multiple variants per enabled linked instance:

- `BBR standard` (default), `BBR conservative`, `BBR aggressive`.
- `Reno fallback` (Xray only; sing-box/Mihomo Hysteria2 schemas do not expose Reno).
- `Brutal explicit bandwidth` only when the access-profile client template sets
  both `bandwidth_up_mbps` and `bandwidth_down_mbps` and the server does not set
  `ignore_client_bandwidth`. Rates are never guessed.
- `Port hopping BBR standard` only when the instance has an active H2MP hopping
  profile (actual range + helper firewall redirect). The exact range and interval
  are copied; fixed-port variants remain available.

Obfuscation always matches the server: if the server requires Salamander or
Gecko, every variant uses that obfuscator and password; if the server has no obfs,
no variant emits obfs. Gecko packet-size bounds configured on the server are
emitted in native configs (URI cannot encode them). Xray uses
`protocol: "hysteria"` with `version: 2`, Hysteria transport, TLS, and FinalMask
(`udp` masks and `quicParams`); Xray balancers/observatory are automatic
selection, not a manual selector. sing-box uses a `selector` defaulting to
`auto` (a `urltest` group) and includes a loopback Clash API listener because
sing-box selectors are controlled only through the Clash API. Mihomo uses native
`select`, `url-test`, and `fallback` groups. No non-default QUIC windows, MTU, or
keepalive values are emitted.

## 2. TLS policy

- Default managed profiles use trusted CA verification with `insecure:false`.
  The renderer **never** emits `insecure:1`, `insecure: true`,
  `skip-cert-verify: true`, or `allowInsecure: true`.
- `client_template.pin_sha256` adds an additional SHA-256 certificate pin:
  - URI/JSON: `pinSHA256`.
  - Xray native: `tlsSettings.pinnedPeerCertSha256` (hex SHA-256).
  - Mihomo native: `fingerprint` (hex SHA-256, with `skip-cert-verify: false`).
  - sing-box native: `tls.certificate_public_key_sha256` (base64 SPKI SHA-256
    derived from the instance certificate; sing-box 1.14.11 exposes public-key
    pinning rather than whole-certificate SHA-256). A template pin override that
    differs from the instance certificate cannot be converted to a public-key
    pin; the config remains `insecure: false` and fails closed rather than
    weakening verification.
  - Legacy `clash` and `singbox` fragments do not carry pins; self-signed
    deployments should use a trusted certificate for those fragments.
- Template allowlist (non-secret only): `name`, `server`, `sni`, `alpn` (max 8
  entries), `pin_sha256`, `bandwidth_up_mbps`, `bandwidth_down_mbps`. Bandwidth
  hints must both be set or both absent, each 1..100000 Mbps. Unknown keys,
  secret-like keys, `insecure`/`skip*` keys, control characters/newlines,
  invalid hosts/pins, one-sided or invalid bandwidth hints are rejected. The M6
  template `{"alpn":["h3"]}` remains valid. Templates cannot contain credentials.

## 3. Server/host resolution and credential selection

- Render order follows `profile_instances` priority (API ordered `instance_ids`).
- Only enabled, non-decommissioned linked instances with an active/latest valid
  configuration are rendered. If no linked/eligible instance exists, rendering
  fails (admin 404/409; public generic 404). There is no implicit all-instance
  fallback.
- Listen host: if the instance config listen host is wildcard (`:443`,
  `0.0.0.0`, `::`), the template `server` override is used; otherwise the
  request `Host` is used only for public delivery fallback, and admin render
  requires `client_template.server` (conflict otherwise). The request Host is
  never used for authorization.
- SNI: template `sni` -> first non-IP TLS SAN from the instance config ->
  resolved host. ALPN: template `alpn` -> `["h3"]`.
- Credential: only active, unexpired, recoverable encrypted credentials can be
  rendered. Generated credentials (`proxy_password` / generated `userpass`) are
  encrypted with AES-GCM envelope (AAD binds tenant + credential ID +
  `client_credential_secret`). For `userpass`, URI uses `username:password`
  userinfo and native password fields use `username:password`; for
  `proxy_password`, the secret is the userinfo username / password value.
  Human-chosen Argon2id `userpass` credentials store only a verifier and cannot
  be rendered; rotate/generate a recoverable credential to enable rendering. No
  admin API keys, master key, stats secret, or callback secret is ever included.

## 4. Server-side capabilities for native variants

All new server settings are managed through the Web Panel (Instance Config
editor) and API; routine management does not require SSH/CLI.

- **Obfs**: `salamander` or `gecko`; password 8-256 chars, write-only/redacted,
  preserved across redacted UI round-trips. Gecko bounds default 512/1200 and
  must satisfy `1 <= min <= max <= 2048`. Server YAML renders
  `obfs.gecko.minPacketSize/maxPacketSize`; Salamander/Gecko are mutually
  exclusive.
- **Congestion**: `congestion.type` = `bbr` or `reno`; `bbr_profile` =
  `conservative|standard|aggressive` (BBR only). Local to server endpoint.
- **Bandwidth**: `bandwidth.up_mbps` / `down_mbps` (0..100000; server upload =
  client download, server download = client upload), optional
  `disable_loss_compensation`. Server limits apply only to Brutal.
- **Ignore client bandwidth**: `ignore_client_bandwidth` renders
  `ignoreClientBandwidth: true`; clients use non-Brutal congestion and H2MP omits
  Brutal variants.
- **Port hopping**: only active hopping profiles with actual canonical
  `port_set` and helper firewall redirects are rendered; the exact port set
  (individual ports and ranges) and interval are copied to each format using
  its own syntax (Hysteria URI `host:port1,port2,start-end`; Xray
  `finalmask.udp` `udphop` `remotePorts: "port1,port2,start-end"`; sing-box
  `server_ports: ["N:N", "start:end"]`/`hop_interval`; Mihomo
  `ports: "port1,port2,start-end"`/`hop-interval`; legacy JSON
  `port_set`/`port_ranges`). The base listen port may be included and is served
  directly by Core. Xray v26.12.22 reverses the configured UDP mask list
  internally and requires the dial-handling `udphop` mask at internal index 0,
  so H2MP emits `salamander` (Gecko) first and `udphop` last in JSON; Xray
  base-vs-hopping configs are also validated with real Xray data-plane traffic.
  Xray uses its special `localhost` DNS server (system resolver) to bootstrap
  the Hysteria server hostname before the tunnel exists; Mihomo includes
  `proxy-server-nameserver: [system://]` for the same bootstrap purpose while
  keeping its DoH nameservers for proxied user DNS.

New fields live inside the existing encrypted config revision document and flow
unchanged through API -> Agent desired state -> Helper-rendered Hysteria YAML in
Mode A Standalone, Mode B Control Plane + remote Agents, All-in-one, and Remote
Node paths. Redaction exposes non-secret metadata only; diagnostics summarize
obfuscation and congestion/bandwidth policy without secrets.

## 5. Subscription lifecycle

- One active subscription per user is enforced by the existing partial unique
  index; creating while an active subscription exists returns 409 (rotate or
  revoke first; no silent replacement).
- Token: `h2mp_sub_<8-hex-prefix>_<32-byte CSPRNG base64url>`; stored as prefix +
  keyed HMAC-SHA-256 hash for public lookup/verification plus envelope-encrypted
  token ciphertext (record-bound AAD) for authenticated admin link display; plaintext
  is never stored and `token_hash`/ciphertext are never logged/audited. Rotation
  atomically replaces prefix/hash/ciphertext and invalidates the old token
  immediately. Legacy rows created before migration 0014 have empty ciphertext and
  become displayable after one rotation.
- Formats: create uses request formats if provided, else profile
  `subscription_formats` if valid/non-empty, else all seven default formats.
  PATCH replaces formats with `If-Match` optimistic concurrency (`version`), and
  can extend or clear independent expiry. Public format must be in the
  subscription's enabled set.
- Expiry: optional independent `expires_at` (future timestamp); omitted means no
  independent expiry (user expiry still enforced). Public delivery fails closed
  at/after expiry. Revoked/expired subscriptions are retained.
- Eligibility on every public/admin render: active subscription, user
  active/not deleted/not expired, open accounting gaps fail closed, existing M7
  quota evaluation denies blocking exhausted/zero quotas and allows
  `notify_only`; no quota reservations are created by rendering. Public failures
  are always generic 404.

## 6. Delivery headers, ETag, caching and QR

- Success headers: `ETag: "<sha256(body)>"`, `Cache-Control: no-store`,
  `Referrer-Policy: no-referrer`, `X-Content-Type-Options: nosniff`, fixed
  per-format `Content-Type`, fixed `Content-Disposition` filename
  (`subscription.txt|yaml|json`).
- `If-None-Match` matching the current ETag returns 304 with the same safety
  headers and no body.
- Public rate limit: default 60 requests per 60 seconds per token hash + resolved
  client IP (configurable), bounded in-memory key map; excess -> 429 problem.
- QR: `GET /sub/v1/{token}/qr?format=png|svg&size=...` generates locally with
  `rsc.io/qr` from the URI body (no external service, no script in SVG). CLI
  `h2mp subscription render --id <id> --format uri --qr png|svg` uses the same
  renderer package. Full camera/phone QR decoding is **NOT VERIFIED** in
  automated tests.

## 7. Fixtures, compatibility and research evidence

Checked-in fixtures:

- `internal/clientconfig/testdata/m8/` — legacy `uri.txt`, `clash.yaml`,
  `singbox.json`, `json.json`.
- `internal/clientconfig/testdata/native/` — golden complete native configs
  `xray.json`, `singbox-full.json`, `mihomo.yaml` for a Gecko + hopping +
  explicit-bandwidth + pinned-certificate scenario.

Capability matrix, pinned core versions, sources, client-only vs server-dependent
boundaries, safety/limitations, and verification statuses are in
`../../research/client-subscription-capabilities.md`. Local validation uses actual
Xray `run -test`, sing-box `check`, Mihomo `-t`, and a local sing-box Clash API
selector-change test; third-party GUI client import behavior remains **NOT
VERIFIED** and is not claimed.

## 8. Known limitations

- No pin-only insecure trust mode.
- Human-password `userpass` credentials (Argon2id, non-recoverable) cannot be
  rendered; generated credentials are required.
- Xray has no manual selector equivalent; balancer/observatory is automatic.
- sing-box selector is only controllable via Clash API; the generated config
  binds it to loopback `127.0.0.1:9090`, and GUI client applicability/port
  conflicts are NOT VERIFIED.
- URI cannot encode hop interval, Gecko packet bounds, or Brutal rates. The
  official pinned Hysteria 2 client parses multi-port host syntax
  (`host:port1,port2,start-end`); some third-party URI importers using a
  standard RFC 3986 parser may reject comma/range port syntax, so native
  subscription formats should be used for sing-box/Xray/Mihomo clients.
- No non-default QUIC window/MTU/keepalive tuning is emitted.
- No subscription purge job or auto-renewal; revoked/expired rows retained.

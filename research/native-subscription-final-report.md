# Native Client Subscription Redesign — Final Evidence Report

Date: 2026-12-25

Repository: `D:\Project\hy` (HEAD before work: `9324f39`). No commits, tags,
pushes, releases, or Hysteria core upgrades were performed. No live VPS or
production server was contacted or tested. Pre-existing user changes/untracked
files were preserved.

## 1. Documentation researched, versions and capability matrix

Full matrix: [`research/client-subscription-capabilities.md`](client-subscription-capabilities.md)

Pinned versions verified locally:

- Xray-core `v26.12.22` (`cb0b20ee851d7fd68a903756b0c6ae3cd6486349`)
- sing-box `v1.14.11` (`dd41fd809165ededc39f55d8017713cc7a223b30`)
- Mihomo `v1.19.36` (`d3dadabf36a8bc9b957f3b023e2b41d47cc17cd0`)
- Hysteria 2 `v2.14.1` (`9e099131c474a699d2c310bab676d0d717c497f0`)

Official sources inspected (links are also in the matrix):

- Xray: Hysteria outbound, Hysteria transport, FinalMask, TLS
  (`pinnedPeerCertSha256`), routing/balancers, observatory/burstObservatory,
  DNS, socks/HTTP inbound; source clone tag `v26.12.22`.
- sing-box: Hysteria2 outbound, selector (Clash API only), URLTest, TLS
  (`certificate_public_key_sha256` confirmed in `v1.14.11` generated schema),
  Clash API, DNS/route; live schema generated with `sing-box schema`.
- Mihomo: Hysteria2 proxy, proxy groups (`select`, `url-test`, `fallback`),
  TLS/fingerprint; source tag `v1.19.36`.
- Hysteria 2: full server/client config, port hopping, URI scheme; source tag
  `app/v2.14.1`.

Key source findings used to avoid invalid or misleading configs:

- Xray Hysteria 2 outbound is `protocol: "hysteria"` with `settings.version: 2`
  plus `streamSettings.method: "hysteria"` and `hysteriaSettings`; Gecko is
  enabled through the FinalMask `salamander` UDP mask with `packetSize`
  `"min-max"`.
- Xray `finalmask.udp` first mask is innermost; `udphop` must be first
  (client-only), followed by the obfuscation mask. `udphop` `mode:
  "intervalremote"` + `remotePorts` performs remote-port hopping.
- sing-box `v1.14.11` supports Gecko (`min_packet_size`/`max_packet_size`),
  `bbr_profile`, `up_mbps`/`down_mbps`, `server_ports`/`hop_interval`,
  `selector`, `urltest`, `experimental.clash_api`, and public-key TLS pinning
  (`certificate_public_key_sha256`). Whole-certificate `certificate_sha256` in
  newer docs is NOT accepted by the pinned `v1.14.11` binary.
- sing-box selector is controllable only via Clash API; verified locally with the
  actual binary.
- Mihomo supports Gecko packet-size fields, `bbr-profile`, `up`/`down`,
  `ports`/`hop-interval`, `fingerprint` (hex SHA-256), and native
  select/url-test/fallback groups.
- Hysteria server YAML accepts `obfs.gecko` with `minPacketSize`/`maxPacketSize`,
  `congestion.type`/`bbrProfile`, `bandwidth.up/down`/`disableLossCompensation`,
  and `ignoreClientBandwidth`; verified by starting the pinned Hysteria binary
  on loopback with these fields.

## 2. Architecture and URL structure

Format allowlist is now seven formats:

- Legacy compatibility fragments: `uri`, `clash`, `singbox`, `json`.
- Complete native formats: `xray`, `singbox-full`, `mihomo`.

URLs reuse existing `/sub/v1/{token}` token handling, security, ETag, no-store,
rate limit, fail-closed eligibility, revocation, expiry, quota/gap checks, and
credential selection:

- Default: `/sub/v1/{token}`
- Native:
  - `/sub/v1/{token}/xray`
  - `/sub/v1/{token}/singbox-full`
  - `/sub/v1/{token}/mihomo`
- Legacy:
  - `/sub/v1/{token}/uri`
  - `/sub/v1/{token}/clash`
  - `/sub/v1/{token}/singbox`
  - `/sub/v1/{token}/json`
- QR: `/sub/v1/{token}/qr?format=png|svg&size=64..2048`

Create/rotate responses retain `url_path` and add `url_paths` keyed by enabled
format. Bulk rotate items also include `url_paths`. The Web Panel shows the three
native URLs once at create/rotate, with copy buttons; the token is never
retrievable again. New profiles/subscriptions/plans default to all seven formats.
Migration `0013_native_subscription_formats` (SQLite and PostgreSQL) expands the
delivery stats `format` check constraint for the three native formats and appends
native formats to existing non-empty profile/plan/subscription format arrays
while preserving legacy formats and leaving empty profile arrays for runtime
defaults.

## 3. Curated variants and purposes

Every native config contains per-linked-instance variants:

| Variant | Purpose / capability |
|---|---|
| BBR standard | Balanced default non-Brutal BBR profile |
| BBR conservative | Lower-aggressiveness BBR profile for stability |
| BBR aggressive | Higher-aggressiveness BBR profile for throughput |
| Reno fallback (Xray only) | Simple conservative controller; sing-box/Mihomo Hysteria2 schemas do not expose Reno |
| Brutal explicit bandwidth | Fixed-rate Hysteria Brutal; emitted ONLY when access-profile template explicitly sets both `bandwidth_up_mbps` and `bandwidth_down_mbps` and server `ignore_client_bandwidth` is false; never guessed |
| Port hopping BBR standard | Uses server's actual active hopping range and interval; only emitted when active hopping profile + helper firewall redirect exist |

Selection behavior per core:

- **Xray**: automatic `leastPing` balancer via `burstObservatory` with
  `fallbackTag`; Xray has no manual selector equivalent and the config does not
  pretend balancers are one.
- **sing-box**: `selector` defaulting to `auto` (`urltest` group); selector is
  controllable via included loopback Clash API (`127.0.0.1:9090`). URLTest
  provides automatic latency selection/failover.
- **Mihomo**: native `H2MP` `select` group with `Auto` (`url-test`) and
  `Fallback` (`fallback`) groups plus individual variants and `DIRECT`.

Safe defaults in all native configs:

- TLS verification always enabled; no `insecure: true`, `skip-cert-verify: true`,
  or `allowInsecure`.
- SNI and ALPN preserved from instance/template.
- Xray: `pinnedPeerCertSha256` (hex SHA-256).
- Mihomo: `fingerprint` (hex SHA-256) with `skip-cert-verify: false`.
- sing-box: `certificate_public_key_sha256` (base64 SPKI SHA-256 derived from
  the instance certificate); if template pin override differs from instance
  certificate, the config remains `insecure: false` and fails closed.
- DNS/routing defaults: private IP ranges direct, remote DNS through proxy where
  configured, no geodata file dependency in Xray/Mihomo configs.
- No non-default QUIC windows/MTU/keepalive values.

Obfuscation policy: every variant matches server obfs type/password. Salamander
server -> all variants Salamander; Gecko server -> all variants Gecko with
server-configured packet bounds; no obfs on server -> no obfs fields. There is
never an impossible "no obfuscation" variant when the server requires obfs.

## 4. Server-side capabilities added end-to-end

Core/config/API/UI/Agent/Helper/Mode B/Diagnostics:

- **Gecko obfs**: `core.ConfigInput.Obfs` accepts `salamander` or `gecko`;
  Gecko bounds `min_packet_size`/`max_packet_size` (defaults 512/1200, max 2048,
  min<=max), password write-only/redacted/preserved across redacted UI saves.
  Server YAML emits `obfs.gecko.{password,minPacketSize,maxPacketSize}`.
  Legacy URI/Clash/sing-box/JSON renderers also handle Gecko correctly (URI
  carries `obfs=gecko` + password; native configs carry bounds).
- **Congestion/BBR profile**: `congestion.type = bbr|reno`,
  `congestion.bbr_profile = conservative|standard|aggressive`; server YAML
  `congestion` block; UI fields.
- **Bandwidth + ignoreClientBandwidth**: `bandwidth.up_mbps`/`down_mbps`
  (0..100000 Mbps, server upload = client download, server download = client
  upload), `disable_loss_compensation`, `ignore_client_bandwidth`; server YAML
  `bandwidth` and `ignoreClientBandwidth`; UI fields with direction/limit help.
  Brutal variants omitted when ignore is true or no explicit template hints.
- **Client bandwidth hints**: allowlisted non-secret template keys
  `bandwidth_up_mbps` and `bandwidth_down_mbps`, both-or-neither, 1..100000 Mbps;
  editable in Access profiles Web Panel; no guessed values.
- **Port hopping**: existing active hopping profile/firewall data used; native
  renderers emit exact core syntax only when active range exists; no invented
  ranges/intervals.
- **Persistence/migration**: migration `0013_native_subscription_formats` in
  SQLite and PostgreSQL; schema version now 13; parity/checksum tests pass;
  SQLite migration upgrade test verifies legacy data preserved and new formats
  recorded.
- **Web Panel**: Instance Config editor fields for Gecko bounds,
  congestion/BBR profile, bandwidth limits, loss compensation, ignore client
  bandwidth; corrected SNI guard options (`strict|dns-san`); Access profiles
  formats + bandwidth hint fields; Subscriptions create/rotate displays three
  native URLs; Subscription detail/Plans/Onboarding updated format lists and
  render download extensions.
- **API/OpenAPI/CLI**: format enums/lists updated; `url_paths` documented;
  content types/filenames for `xray`/`singbox-full` (`.json`) and `mihomo`
  (`.yaml`); CLI help strings updated.
- **Diagnostics**: new checks for server obfs type/Gecko bounds and
  congestion/bandwidth/ignoreClientBandwidth policy (no secrets); updated
  self-signed certificate guidance for native pinning.
- **Agent/Helper/Mode B/Remote Node**: no protocol change required; new fields
  are inside the encrypted config document and desired-state YAML; covered by
  API desired-state test and pinned Hysteria server YAML startup check. Routine
  management is entirely through Web Panel/API.

## 5. Example outputs

Golden fixtures (synthetic test data only):

- `implementation/internal/clientconfig/testdata/native/xray.json`
- `implementation/internal/clientconfig/testdata/native/singbox-full.json`
- `implementation/internal/clientconfig/testdata/native/mihomo.yaml`
- Legacy fixtures remain in `implementation/internal/clientconfig/testdata/m8/`.

Illustrative excerpts (full verified fixtures above):

Xray JSON:

```json
{
  "outbounds": [{
    "tag": "Default-edge-1 - BBR standard",
    "protocol": "hysteria",
    "settings": { "version": 2, "address": "203.0.113.10", "port": 443 },
    "streamSettings": {
      "method": "hysteria",
      "security": "tls",
      "tlsSettings": {
        "serverName": "vpn.example.com",
        "alpn": ["h3"],
        "pinnedPeerCertSha256": "aaaa...aaaa"
      },
      "hysteriaSettings": { "version": 2, "auth": "<credential>" },
      "finalmask": {
        "udp": [{
          "type": "salamander",
          "settings": { "password": "<obfs-password>", "packetSize": "512-1200" }
        }],
        "quicParams": { "congestion": "bbr", "bbrProfile": "standard" }
      }
    }
  }],
  "routing": {
    "balancers": [{
      "tag": "h2mp-auto",
      "selector": ["Default-edge-1 - "],
      "fallbackTag": "Default-edge-1 - BBR standard",
      "strategy": { "type": "leastPing" }
    }]
  },
  "burstObservatory": { "subjectSelector": ["Default-edge-1 - "] }
}
```

sing-box JSON:

```json
{
  "outbounds": [
    {
      "type": "hysteria2",
      "tag": "Default-edge-1 - BBR standard",
      "server": "203.0.113.10",
      "server_port": 443,
      "password": "<credential>",
      "obfs": { "type": "gecko", "password": "<obfs-password>", "min_packet_size": 512, "max_packet_size": 1200 },
      "tls": { "enabled": true, "server_name": "vpn.example.com", "insecure": false, "alpn": ["h3"], "certificate_public_key_sha256": ["AAAA...="] },
      "bbr_profile": "standard"
    },
    { "type": "urltest", "tag": "auto", "outbounds": ["..."], "url": "https://www.gstatic.com/generate_204", "interval": "3m", "tolerance": 50 },
    { "type": "selector", "tag": "select", "outbounds": ["auto", "...", "direct"], "default": "auto" },
    { "type": "direct", "tag": "direct" }
  ],
  "route": { "rules": [{ "action": "sniff" }, { "ip_is_private": true, "outbound": "direct" }, { "protocol": "dns", "action": "hijack-dns" }], "final": "select" },
  "experimental": { "clash_api": { "external_controller": "127.0.0.1:9090", "default_mode": "Rule" } }
}
```

Mihomo YAML:

```yaml
mixed-port: 7890
allow-lan: false
bind-address: 127.0.0.1
mode: rule
proxies:
  - name: "Default-edge-1 - Port hopping BBR standard"
    type: hysteria2
    server: "203.0.113.10"
    port: 443
    ports: "20000-20010"
    hop-interval: 30
    password: "<credential>"
    bbr-profile: "standard"
    obfs: "gecko"
    obfs-password: "<obfs-password>"
    obfs-min-packet-size: 512
    obfs-max-packet-size: 1200
    sni: "vpn.example.com"
    skip-cert-verify: false
    fingerprint: "aaaa...aaaa"
    alpn:
      - "h3"
proxy-groups:
  - name: "H2MP"
    type: select
  - name: "Auto"
    type: url-test
  - name: "Fallback"
    type: fallback
rules:
  - IP-CIDR,127.0.0.0/8,DIRECT,no-resolve
  - MATCH,H2MP
```

## 6. Client compatibility results

- **Xray-core v26.12.22**: actual `xray run -test -c` passed for golden fixture
  and all matrix scenarios (Gecko+hopping+Brutal, no-obfs/no-hop/no-BW,
  Salamander+random hopping). Real GUI/Xray JSON client import not tested:
  **NOT VERIFIED**. Xray manual selector: not available/not claimed.
- **sing-box v1.14.11**: actual `sing-box check -c` passed for golden fixture and
  all three matrix scenarios. Actual local runtime test started sing-box on
  loopback, read `GET /proxies`, changed `select` via `PUT /proxies/select`, and
  verified selector `now` changed from `auto` to selected variant:
  **VERIFIED (local runtime/API)**. Third-party GUI selector/import behavior:
  **NOT VERIFIED**.
- **Mihomo v1.19.36**: actual `mihomo -t -f` passed for golden fixture and all
  three matrix scenarios. Third-party Clash/Mihomo GUI import: **NOT VERIFIED**.
- **Hysteria server v2.14.1**: pinned binary accepted and started loopback YAML
  with Gecko, BBR aggressive, bandwidth limits + disableLossCompensation, and
  ignoreClientBandwidth. Real end-to-end tunneling through Xray/sing-box/Mihomo
  clients to a live server: **BLOCKED** (no live server testing authorized).
- **H2MP Mode A/B/All-in-one/Remote Node**: code paths share the same config
  document/desired-state pipeline; API/desired-state tests pass. Live multi-node
  deployment test: **NOT VERIFIED** (no live server testing authorized).

## 7. Test commands and results

All commands run from `implementation/` unless noted.

| Command | Result |
|---|---|
| `go vet ./...` | **PASS** (no output, exit 0) |
| `go test ./... -count=1` | **PASS** (all packages ok; 43 files/7 dirs reported; api 31.9s, app 22.2s, sqlite 9.4s, etc.) |
| `go test -race ./... -count=1` | **BLOCKED (environment)**: `go: -race requires cgo; enable cgo by setting CGO_ENABLED=1`; retry with `CGO_ENABLED=1` failed because GCC is not installed (`cgo: C compiler "gcc" not found`) |
| `npm run build` (in `implementation/web`) | **PASS** (`vue-tsc --noEmit && vite build`, 169 modules transformed) |
| `npm test` (in `implementation/web`) | **PASS** (6 test files, 25 tests passed) |
| `xray run -test -c internal/clientconfig/testdata/native/xray.json` (WSL) | **PASS** (`Configuration OK`) |
| `sing-box check -c internal/clientconfig/testdata/native/singbox-full.json` (WSL) | **PASS** (exit 0) |
| `mihomo -t -f internal/clientconfig/testdata/native/mihomo.yaml` (WSL) | **PASS** (`test is successful`) |
| Matrix validators on 3 scenarios × 3 cores (9 configs) (WSL) | **PASS** (all Xray/sing-box/Mihomo validations passed) |
| Local sing-box selector Clash API test (WSL) | **PASS** (GET/PUT `/proxies/select` changed `now`) |
| Hysteria server loopback YAML startup with Gecko/congestion/bandwidth/ignoreClientBandwidth (WSL) | **PASS** (started and shut down gracefully after timeout) |
| Targeted new tests (also included in `go test ./...`): `TestNativeFixtures`, `TestNativeRenderCuratedVariantsAndSafety`, `TestNativeRenderObfsBrutalAndHoppingPolicy`, `TestParseTemplateBandwidthHints`, core config native tests, `TestNativeSubscriptionFormatsPublicDeliveryAndGating`, `TestInstanceConfigGeckoCongestionBandwidthEndToEndRedaction`, `TestSQLiteM13NativeFormatsMigrationPreservesDataAndEnablesFormats` | **PASS** |

Optional actual-validator Go test: `internal/helper/native_validator_test.go`
(`TestNativeConfigsWithActualCoreValidators`) is skipped unless
`H2MP_XRAY_BIN`, `H2MP_SINGBOX_BIN`, `H2MP_MIHOMO_BIN` are set. It could not be
executed with the Linux validators from this Windows Go environment (Linux
binaries are not executable on Windows; WSL has no Go toolchain), so the exact
manual validator commands above were executed against the same rendered fixtures
and scenarios instead. **NOT VERIFIED as an automated Go test in this
environment**; code is present for Linux/CI execution.

## 8. Status summary

- **PASS**:
  - Native Xray/sing-box/Mihomo renderers with curated variants, selector/auto/
    fallback, DNS/routing, safe TLS defaults, obfs match, explicit Brutal policy,
    active hopping syntax.
  - Server capabilities Gecko obfs, congestion/BBR profile, bandwidth limits,
    loss compensation, ignoreClientBandwidth; validation/YAML/redaction/
    placeholder round-trip/API/desired-state/UI/diagnostics.
  - Three native URLs on create/rotate/bulk responses; Web Panel display; format
    gating/revocation/security fail-closed behavior preserved.
  - Migration 0013 SQLite/PostgreSQL parity; SQLite upgrade behavior test.
  - Golden fixtures and Go/frontend tests; actual core validators on fixtures and
    matrix; local sing-box selector API verification; Hysteria server YAML parse/
    start check.
- **NOT VERIFIED**:
  - Third-party GUI clients (v2rayN, Clash Verge Rev, Hiddify, Karing, mobile)
    import/selector behavior.
  - Live end-to-end data plane through all three native clients and live Mode
    A/Mode B/Remote Node deployment.
  - Automated execution of the optional validator Go test in this Windows
    environment.
  - Camera/phone QR decoding (unchanged).
- **BLOCKED**:
  - `go test -race ./...`: no cgo/C compiler in environment.
  - Live VPS/production tests: explicitly not authorized for this mission.
- **NOT DONE (intentionally)**:
  - No commits, tags, pushes, releases, or Hysteria core upgrades.
  - No live server access; `panel.jol.mom` untouched.

## 9. Remaining limitations and required future server changes

- Third-party GUI client import and selector UX must be manually verified; if a
  GUI client cannot import full Xray JSON or conflicts with sing-box's loopback
  Clash API port `9090`, provide client-specific guidance or configurable local
  ports in a future server change.
- If future GUI support requires Xray manual selection, H2MP cannot provide it
  through Xray balancers/observatory; it would need a client-specific mechanism
  or documented GUI workflow.
- Template `pin_sha256` overrides that differ from the instance certificate
  cannot be converted to a sing-box public-key pin; if needed, future server
  support should store/derive the public key for external pinned certificates.
- Server QUIC window/MTU/keepalive tuning is intentionally not exposed; add
  end-to-end validation/YAML/UI/tests only if justified by evidence.
- Provider firewall rules for hopping ranges and live network reachability remain
  operator responsibilities; diagnostics cannot verify external UDP reachability.
- Run `go test -race ./...` in a CGO-enabled Linux environment and run the
  optional validator test with `H2MP_XRAY_BIN`, `H2MP_SINGBOX_BIN`,
  `H2MP_MIHOMO_BIN` set as part of CI.
- No server changes are required for the current three native configs beyond the
  implemented fields; future core schema additions (e.g. non-default QUIC params,
  ECH, realm, mimic) must be added end-to-end rather than hand-edited.

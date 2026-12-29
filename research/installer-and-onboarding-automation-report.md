# H2MP Complete Installer & First-Run Automation Report

Date: 2026-12-27  
Repository: `D:\Project\hy` (branch `master`)  
Release candidate covered: `1.0.0-m15` (schema 17)  
Pinned Core (unchanged): Hysteria `v2.14.1`, commit `9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2`, size `25313440` bytes.

This report records the implemented remediation, the automated and real-tool evidence executed locally, and the honest boundaries that remain owner/manual actions. A locally created firewall rule or Control Plane database row is **not** treated as proof that a provider/network firewall or external network path is open.

---

## 1. Architecture and dependency map

```text
install.sh (root, Linux amd64)
  ├─ selects one of 3 user-facing profiles:
  │    Standalone | Control Plane only | Remote Node
  │    (choice "4" is accepted only as legacy alias -> Standalone)
  ├─ Remote Node branch:
  │    CP URL + one-time enrollment token + CP CA (never asks panel domain)
  │    -> h2mp-wizard enroll --node-side
  │    -> h2mp-helper install --mode agent (enrolls outbound mTLS)
  └─ Panel branches (Standalone / Control Plane only):
       asks configuration/apex domain + optional panel subdomain
       asks LE email + admin password
       Cloudflare token -> 0600 file in root temp workdir -> wizard fd 3
       -> h2mp-wizard install --profile <...> --apex-domain ... --panel-label ...
              [--ipv4 ...] [--ipv6 ...] [--yes] [--cf-token-fd 3]
         ├─ Stage 0/1: signed bundle verify + self-bootstrap helper + plan
         ├─ Stage 2: h2mp-helper install [--panel-only]
         │    one-time Owner credential via secret pipe; rotated after login
         ├─ Stage 3: apex/panel domain configuration
         │    Cloudflare preflight Zone:Read+DNS:Edit (token never argv/env/log)
         │    PUT /api/v1/domains/configuration
         │      -> idempotent DNS upserts (apex A/AAAA DNS-only;
         │         panel A/AAAA TTL 300, optional proxy)
         │      -> DNS verification + conflicts fail closed
         │      -> separate panel + apex ACME DNS-01 certificates
         │      -> tenant mapping + existing Instance apex SAN/cert migration
         │      -> panel TLS material + server-flags + HTTPS/Agent gateway
         ├─ Stage 3b: POST /api/v1/firewall/reconcile (panel HTTP/HTTPS/Agent)
         │    -> responsible Agent -> helper nftables inet h2mp apply
         │    -> GET /api/v1/firewall/reconciliation per-port report
         │    (Control Plane only: local firewall honestly BLOCKED)
         └─ Stage 5: doctor + expiry watch + summary
  ↓
Web Panel first-run Setup wizard (/onboarding, 7 steps)
  1. Panel TLS & DNS + provider-firewall limitation notice
  2. Full Hysteria 2 Interface form (all Core/H2MP parameters)
       -> create config revision + apply -> Core running
       -> auto link default access profile
       -> auto create/apply Port Hopping profile when enabled
       -> auto reconcile firewall from actual generated config
  3. Automatic dependency view:
       ECH public name cert coverage + DNS + public ECHConfigList
       obfs / congestion / bandwidth / hopping checks
       per-port firewall report:
         local_rule | local_listener | provider_firewall | overall
  4. Access profile linked automatically
  5. Client user created (credential shown once)
  6. Subscription generated; formats derived from authoritative Interface
       ECHConfigList, obfs password/bounds, BBR/Reno, directional Brutal,
       hopping port set/interval, pin/trust, variant counts + exclusions
  7. Connectivity diagnostics (server-state verified, no fake button success)
```

### Mode ownership matrix

| Mode | Panel + panel TLS/DNS | Local Agent/Core | Interface + hopping firewall owner | Local firewall report |
|---|---|---|---|---|
| Standalone | yes | yes | local responsible server Agent | applied/verified locally; provider layer `blocked` |
| Control Plane only | yes | no (panel-only install) | remote node responsible Agent | local panel firewall `BLOCKED`; remote node ports reported on that node |
| Remote Node | no panel/domain input | Agent + Core only | node's own Agent | applied/verified on node; CP never claims local verification |
| Legacy `all-in-one` | yes | yes | identical to Standalone | identical to Standalone |

`all-in-one` is no longer shown in the installer menu. The wizard preserves a
legacy `all-in-one` request in wizard state/records and treats behavior as
Standalone; existing deployment records are not silently rewritten. This was
verified by `TestParseWizardAllInOneLegacyAliasAndDomainFlags` and
`TestOnboardingFull...`/installer script review.

---

## 2. DNS automation

Required records created/verified by `PUT /api/v1/domains/configuration`:

| Record | Hostname | TTL | Proxy | Exact purpose |
|---|---|---:|---|---|
| A | configuration/apex domain `<apex>` | 300 | DNS-only (always) | Hysteria2 configuration/apex endpoint (IPv4); used as subscription server address and TLS identity |
| AAAA | configuration/apex domain `<apex>` | 300 | DNS-only (always) | Hysteria2 configuration/apex endpoint (IPv6); used as subscription server address and TLS identity |
| A | panel hostname `<panel-subdomain>.<apex>` | 300 | optional Cloudflare proxy after explicit `full-strict` acknowledgement | Panel HTTPS, subscription delivery and ACME DNS-01 hostname (IPv4) |
| AAAA | panel hostname `<panel-subdomain>.<apex>` | 300 | optional Cloudflare proxy after explicit `full-strict` acknowledgement | Panel HTTPS, subscription delivery and ACME DNS-01 hostname (IPv6) |

Behavior verified by `TestDomainSetupCreatesFourPurposefulRecordsAndExplicitPanelSubdomain`
and `TestSQLiteM17PanelSubdomainAndFirewallVerificationMigration`:

- Panel subdomain may be any valid lowercase relative DNS subdomain under the
  apex (`panel`, `panel.eu`, `a.b.c`); legacy 5-char labels remain valid.
- Leaving `--panel-label` empty generates a random 5-char lowercase label with
  DB + DNS collision checks.
- Schema 17 (`0017_panel_subdomain_firewall_verification`) relaxes the legacy
  length-5 SQLite/PostgreSQL constraint while preserving existing rows.
- Every record result includes `hostname`, `type`, `content`, `proxied`,
  `created`, `existing`, `purpose`, `verified`; output prints each record and
  its state.
- Idempotent re-run reuses/reuses certificate and mapping; records are upserted
  without duplicates; conflicting existing content fails closed.
- Missing IPv6 is explicitly reported (`DNS AAAA records: NOT CREATED ...`);
  apex records can never be proxied (QUIC/UDP requirement).
- Panel hostname and apex domain are kept separate; client subscriptions use
  the apex domain for server/SNI and the panel hostname only for panel URL and
  subscription route.

Automated provider fixture coverage is PASS. A fresh real Cloudflare run and a
real public-IPv6 AAAA creation were **NOT VERIFIED in this campaign** (see
verdicts; real Cloudflare A/AAAA create/idempotency/conflict was verified in the
earlier m14 campaign, and that capability is preserved).

---

## 3. Managed ports and firewall verification

Managed rule groups synchronized from actual active/generated configs:
`wizard-web`, `interface`, `hopping`. All unrelated desired rules in other
groups are preserved. Conflicts fail closed without mutating rules.

| Managed port | Protocol | Source | Rule group / action | Purpose |
|---|---|---|---|---|
| Panel HTTP (default 80, actual configured port) | TCP | installer/reconcile panel input | `wizard-web` / accept | Panel plain-HTTP listener and HTTP->HTTPS redirect (also ACME HTTP-01 if used) |
| Panel HTTPS (default 443, actual configured port) | TCP | installer/reconcile panel input | `wizard-web` / accept | Panel HTTPS UI/API and public subscription delivery |
| Agent gateway (default 8443) | TCP | installer/reconcile panel input | `wizard-web` / accept | Remote Agent mTLS gateway for node enrollment/management |
| Interface listen UDP port | UDP | active/generated Instance config (`listen`) | `interface` / accept | Hysteria2 Interface inbound UDP listener |
| Each hopping redirect port/range member | UDP | active applied hopping profile port set excluding base listen port | `hopping` / redirect -> base listen port | Port Hopping redirect for the Interface |
| Traffic stats port (default 29031 etc.) | TCP loopback | Instance config | **not public / not managed** | Bound to `127.0.0.1` only; never exposed publicly |

Per-port report fields (`GET /api/v1/firewall/reconciliation` and
`POST /api/v1/firewall/reconcile`):

- `role`, `protocol`, `port`, `port_end`, `instance_id`, `instance_name`,
  `purpose`, `managed_rule_id`, `rule_group`, `action`, `redirect_to_port`.
- `local_rule_status`: `pass | fail | not_verified | blocked` derived from
  live Helper `verified_rules` (parsed from `nft list table inet h2mp`) compared
  with the current desired plan and current rules. A stale success is invalid
  after a failed apply or desired-rule mismatch.
- `local_listener_status`: local TCP loopback probe for panel/Agent ports; UDP
  bind probe for Interface ports; `not_verified` for hopping ports (multi-port
  client testing required) and for remote servers observed from CP.
- `provider_firewall_status`: always `blocked` because no VPS/network provider
  firewall API is integrated.
- `overall_status`: `fail` on conflict/rule/listener failure; `not_verified`
  when local layers are unverified; `blocked` when local layers pass but
  provider/network/external reachability cannot be proven. `pass` is never
  claimed from a local rule alone.
- Every hopping range is expanded to individual ports in the report. Hops
  whose base port is also in the port set are not redirected (Core listens on
  the base port directly).

Additional firewall behavior:

- Reconciliation/apply is scoped to the responsible server (`server_id`,
  `*ForServer` service methods). Remote node tasks target that node's Agent;
  panel ports are never copied to remote nodes; CP desired rows never claim
  local verification.
- Local helper persists the last desired `inet h2mp` script with digest and
  restores it on startup when runtime nftables state is absent (reboot).
- Snapshot/rollback applies/restores only `inet h2mp`; unrelated tables
  (`ip`/`ip6`) are untouched.
- Failed firewall apply is recorded honestly; `POST /api/v1/firewall/reconcile`
  retries apply on the responsible Agent after failure and local rule reports
  recover after successful apply.
- Config apply automatically syncs `interface`/`hopping` desired rules and
  queues firewall apply when a managed firewall layer already exists; hopping
  apply/disable and config changes reconcile rules accordingly.

Provider/network firewall limitation: **BLOCKED / NOT VERIFIED**. H2MP cannot
create or verify VPS/cloud provider firewall rules or external reachability.
The operator must open the listed TCP/UDP ports in the provider firewall and
verify from an external client.

---

## 4. Interface parameters collected by first-run wizard

Every field supported by `core.ConfigInput` plus hopping is collected in
`OnboardingView.vue` with semantics/range/default/validation help; the Detail
editor (`InstanceDetailView.vue`) covers the same fields plus explicit ECH key
rotation.

| Parameter | Values / range / default | Core/H2MP semantics and validation |
|---|---|---|
| Interface name | lowercase letters/digits/hyphens, max 32 | Fixed instance/unit naming; validated by API |
| Listen address/UDP port | `host:port`, default `:443`, port 1-65535 | Host must be IP or empty; empty binds all interfaces |
| SNI guard | `strict` (default) / `dns-san` / `disable` | Rendered as `tls.sniGuard`; strict safest; disable explicitly allowed |
| TLS SANs | comma-separated DNS/IP, at least 1; defaults to apex domain | Normalized lowercase; trusted cert must cover all required SANs (including ECH public name); apex mapping enforces apex SAN |
| Client CA PEM | optional mTLS | Saves client CA; subscriptions fail closed because client cert/key cannot be delivered |
| ECH enabled | bool | Auto-generates X25519 ECH key when key empty; required cert SAN includes ECH public name |
| ECH public name | DNS name, default apex domain | Lowercase, valid DNS labels, no scheme/port/trailing dot; outer SNI |
| ECH config ID | -1 random / 0-255 | Optional; omitted when -1 |
| ECH max name length | 0-255, default 0 | 0 unknown; padding hint |
| ECH AEADs | `aes-128-gcm` (default), `aes-256-gcm`, `chacha20-poly1305` | Up to 3 unique; validated |
| ECH key PEM | write-only optional | Never returned; `[REDACTED]` placeholder preserves existing; omitted/cleared rotates key; public ECHConfigList derived |
| Auth type | `http` (platform-managed, default) / `password` / `userpass` | HTTP callback required for panel users/subscriptions; static password 8-256 chars; userpass 1-64 valid `user:pass` entries |
| Traffic stats port | 1024-65535, default 29031/291xx | Always bound to `127.0.0.1` only; never public; stats secret redacted |
| QUIC obfs type | `none` default / `salamander` / `gecko` | Passwords 8-256; Gecko experimental |
| Obfs password | write-only, auto-generated when type selected and empty | Redacted; preserved with `[REDACTED]` on later edits |
| Gecko min/max packet size | 1-2048, defaults 512/1200, require min<=max | Only valid for Gecko; Salamander rejects packet sizes |
| Non-Brutal congestion | `bbr` (default) / `reno` | Client/server controller when not Brutal |
| BBR profile | `conservative` / `standard` (default) / `aggressive` | Only valid for BBR; rejected for Reno |
| Server upload limit (Mbps) | 0-100000, default 0 unset | Directional: server upload = client download; used by Brutal |
| Server download limit (Mbps) | 0-100000, default 0 unset | Directional: server download = client upload |
| Disable Brutal loss compensation | bool | Requires at least one bandwidth direction; rendered `disableLossCompensation` |
| Ignore client bandwidth | bool | When true server uses configured congestion and subscriptions omit Brutal variants with explicit `brutal_ignored_by_server` exclusion |
| Hopping enabled | bool | On create: create/apply hopping profile linked to Interface; reconciles every redirect port |
| Hopping port set | comma ports/ranges `443,8443,2053-2096`; 1-65535; max 4096 unique | Base listen port served directly; redirects subtract base port |
| Hop interval mode | `fixed` / `random` | Fixed `interval_seconds` 5-86400; random `min<=max` 5-86400 |
| Hop interval seconds/min/max | defaults 5-86400 | Validated against Core udphop semantics |

Legacy/modern compatibility: generic `api/v1` fields remain typed/validated in
`core.ValidateConfigInput`; API redaction hides ECH key, obfs password, auth
password/userpass, client CA, stats secret and HTTP callback credentials.

---

## 5. Dependency behavior (automatic)

### ECH

- Server generates/validates an X25519/HKDF-SHA256 `ECH KEYS` private PEM and
  matching `ECH CONFIGS` public list. The private key is write-only and never
  returned by API/diagnostics/subscription.
- `RequiredCertificateSANs` includes ECH public name, so generated/trusted
  certificate validation covers the outer name. Diagnostics expose ECH public
  name, certificate coverage and DNS resolution.
- Public ECHConfigList is exposed in redacted config metadata and diagnostics;
  distributed in compatible subscription formats (see matrix).
- Key rotation: Detail editor has explicit rotate checkbox (omits key_pem to
  generate a new key); saving with omitted or changed key produces a new
  public ECHConfigList; subscriptions converge to the new list after apply.
- Real Core handshake: PASS with generated key/cert (outer public name) and
  official Core client; wrong/rotated unrelated ECH config is rejected
  fail-closed (negative scenario PASS).

### QUIC obfuscation (Salamander / Gecko)

- Selecting obfs auto-generates an 8+ char password if empty; password is
  redacted and preserved via `[REDACTED]`.
- Salamander renders `obfs.type=salamander` + password; Gecko adds validated
  `minPacketSize`/`maxPacketSize` bounds (defaults 512/1200, max 2048).
- Subscriptions embed matching type/password/bounds in every supported format;
  URI carries type/password but not packet bounds (native formats carry bounds).
- Real Core handshakes PASS for Salamander and Gecko(600-900); wrong obfs
  password rejected fail-closed.

### Non-Brutal congestion and BBR profiles

- `bbr` with profile `conservative|standard|aggressive` or `reno`; Reno with
  BBR profile is rejected at validation.
- Subscriptions emit Cartesian variants: BBR standard/conservative/aggressive
  across Xray/sing-box/Mihomo (plus hopping variant combinations when active);
  Reno fallback is emitted only for Xray (sing-box/Mihomo exclude Reno with
  explicit `reno_unsupported_by_core`). Legacy minimal formats explicitly
  exclude BBR/Reno/Brutal selection.
- Real Core handshakes PASS for BBR aggressive and Reno.

### Brutal directional bandwidth

- Directional semantics: **server upload = client download**, **server
  download = client upload**.
- Interface bandwidth is authoritative when both directions are configured:
  subscription client hints are derived reversed (`client_up = server_down`,
  `client_down = server_up`). If Interface bandwidth is absent, explicit access
  profile template hints are used; rates are never guessed; if none are
  available, Brutal variants are excluded with
  `brutal_bandwidth_not_configured`.
- When `ignore_client_bandwidth=true`, no Brutal variants are emitted and
  diagnostics report `brutal_ignored_by_server`.
- Native formats include explicit `brutalUp`/`brutalDown` (Xray),
  `up_mbps`/`down_mbps` (sing-box), or `up`/`down` (Mihomo) only when
  configured. Real Core handshake PASS for directional Brutal and for
  ignore-client-bandwidth server falling back to configured BBR.

### Port Hopping

- API validates/normalizes arbitrary UDP port sets/ranges; create/apply
  reserves allocation, removes previous hopping rules, creates redirect rules
  (base listen port excluded), enqueues firewall apply on the responsible
  Agent; disable deletes redirects/removes allocation.
- Firewall report expands every hopping port individually; diagnostics report
  active/inactive status and port set/interval.
- Subscriptions include exact port set and fixed or random interval in native
  formats; URI includes port set but cannot encode hop interval (documented
  limitation/exclusion).
- Real nftables helper relay test and isolated-netns official pinned Core
  client/server hopping E2E PASS (including post-hop echo through redirect
  table and rollback); no provider firewall claim is made.

### TLS / SNI guard / certificates

- SNI guard `strict` (default), `dns-san`, `disable` validated/rendered; SANs
  normalized and checked; trusted certificates selected/applied automatically
  covering required SANs including ECH public name.
- Apex/panel separated certificates are validated against their exact hostname
  before mapping commit; existing Instance configs are migrated to apex SAN +
  trusted apex certificate with apply operation.
- Negative real Core handshake with wrong SNI under `strict` rejected.

---

## 6. Subscription compatibility matrix

Rendered from authoritative active Interface config + linked instances. Tested
in `TestOnboardingFullInterfaceDependenciesSubscriptionsAndFirewall` with
ECH+Gecko(600-900)+BBR aggressive+Brutal(server up=30/down=20 => client
up=20/down=30)+hopping(20000-20002)+trusted certificate.

| Format | ECH | Obfs (Salamander/Gecko) | Hopping port set | BBR variants/profiles | Reno | Brutal directional | Pin/trust behavior | Notes/exclusions |
|---|---|---|---|---|---|---|---|---|
| `uri` (legacy Hysteria2 URI) | not encodable; excluded/documented | yes (type + password; Gecko bounds not encodable) | yes port set; hop interval not encodable | excluded (legacy minimal) | excluded | excluded | pin supported | Explicit format diagnostics exclusions |
| `clash` (legacy Clash proxies) | yes | yes | yes | excluded | excluded | excluded | trusted cert required (no pin) | Minimal per-instance proxy |
| `singbox` (legacy sing-box) | yes (ECH CONFIGS PEM) | yes | yes | excluded | excluded | excluded | trusted cert required | Minimal outbound; no selector groups |
| `json` (generic subscription JSON) | yes | yes | yes | yes | yes | yes | pin included when needed | Structured subscription metadata |
| `xray` (complete config array) | yes (`echConfigList`) | yes incl. Gecko `packetSize` | yes (`remotePorts`) | yes 3 BBR profiles | yes Reno fallback | yes `brutalUp`/`brutalDown` | pin/trust handling | Deprecated `xray-fragment` alias inert for QUIC (explicit warning) |
| `singbox-full` | yes | yes incl. min/max packet sizes | yes (`20000:20002`) | yes 3 BBR profiles | excluded (`reno_unsupported_by_core`) | yes `up_mbps`/`down_mbps` | SPKI/cert pin handling | Deprecated fragment alias inert; explicit diagnostics exclusion |
| `mihomo` | yes (`ech-opts`) | yes incl. Gecko sizes | yes | yes 3 BBR profiles | excluded | yes `up`/`down` | fingerprint handling | Explicit limitation for missing Reno/loss-compensation toggle |

Counts/exclusions verified in diagnostics response:
`counts = {variants: 26, excluded: 10, formats: 9}` (includes aliases), no
secret/ECH private key leakage; all compatible formats receive ECHConfigList
or ECH CONFIGS PEM; URI excludes ECH; private `BEGIN ECH KEYS` never appears.
Rotation converges subscriptions to new ECHConfigList; ignore-client-bandwidth
removes Brutal variants and reports `brutal_ignored_by_server`.

---

## 7. Tests executed and actual results

All commands were run in the current repository working tree after final code
changes.

### 7.1 Full Go suite and vet (Windows, Go 1.27.3)

Command:
```powershell
go test ./... -count=1
go vet ./...
```

Result: **PASS** — all test packages pass, including
`cmd/h2mp-wizard`, `internal/api`, `internal/app`, `internal/helper`,
`internal/store/migrations`, `internal/store/sqlite`, `internal/store/postgres`,
`internal/cli`, `internal/install`, `internal/clientconfig`, `internal/core`,
`internal/domain`, `internal/network`, `internal/web`.
`go vet ./...` exit 0 with no output.

> During an intermediate run one unrelated Windows-only file-lock test
> `TestRemoteAgentProxyLongPollTimeoutFallsBackToShortPollAndRecovers`
> flaked (`journal.json` in use); immediate rerun passed and a subsequent full
> `go test ./...` passed cleanly.

Targeted onboarding/API tests output:
```text
=== RUN   TestDomainSetupCreatesFourPurposefulRecordsAndExplicitPanelSubdomain
--- PASS: TestDomainSetupCreatesFourPurposefulRecordsAndExplicitPanelSubdomain
=== RUN   TestFirewallReconcileReportsEveryPortAndHonorsResponsibleNode
--- PASS: TestFirewallReconcileReportsEveryPortAndHonorsResponsibleNode
=== RUN   TestOnboardingFullInterfaceDependenciesSubscriptionsAndFirewall
--- PASS: TestOnboardingFullInterfaceDependenciesSubscriptionsAndFirewall
=== RUN   TestMultiInterfaceConfigChangeIdempotencyHoppingDisableAndFailureRecovery
--- PASS: TestMultiInterfaceConfigChangeIdempotencyHoppingDisableAndFailureRecovery
PASS
```

New/updated focused tests cover:

- `TestPanelSubdomainValidationAndMappingSeparation` (domain validation/mapping).
- `TestSQLiteM17PanelSubdomainAndFirewallVerificationMigration` (schema 17
  upgrade, legacy row preserved, arbitrary panel subdomain accepted, firewall
  verification JSON default).
- `TestSNIGuardDisableECHCertificateSANsAndKeyRotation` (SNI disable, ECH
  public name in SANs, redaction, key rotation changes ECHConfigList).
- `TestParseObservedRulesExtractsTypedLiveRulesOnly` (live nft rule parser).
- `TestParseWizardAllInOneLegacyAliasAndDomainFlags` (legacy alias preserved,
  apex/panel/ipv4/ipv6/proxied parsing).
- `TestFirewallReconcileReportsEveryPortAndHonorsResponsibleNode` (every panel/
  interface/hopping port report, conflict fail-closed, remote node ownership,
  no CP verification claim, no panel ports copied to node).
- `TestOnboardingFullInterfaceDependenciesSubscriptionsAndFirewall` (full form
  config, ECH/Gecko/BRR/Brutal/hopping/firewall/subscriptions counts,
  ECH rotation, ignoreClientBandwidth).
- `TestMultiInterfaceConfigChangeIdempotencyHoppingDisableAndFailureRecovery`
  (multi-Interface, port move removes old rule, idempotent reconcile no task,
  hopping individual ports/disable removal, failed apply FAIL + reconcile retry
  recovery).
- Frontend Vitest suite and build (below).

### 7.2 Frontend validation (Windows, Node 26.13.0 / npm 11.20.0)

Commands and outputs:
```text
npm run typecheck  -> PASS (vue-tsc --noEmit)
npm run lint       -> PASS (eslint . --max-warnings=0)
npm test           -> PASS (7 files, 26 tests)
npm run build      -> PASS (vite production build into internal/web/dist)
```

### 7.3 Real nftables tests (WSL2 Ubuntu 24.04, unprivileged `unshare -Urn`, nftables 1.0.9)

Commands:
```bash
wsl.exe -e bash -n /mnt/d/Project/hy/install.sh
wsl.exe -e bash /mnt/c/Users/X/AppData/Local/Temp/opencode/run_root_fw_tests.sh
```
The script runs `go test ./internal/helper -run 'TestRootFirewallApplyObserveVerifiedRulesAndRestoreAfterReboot|TestM10RootFirewallPortRangePreservesUnrelated|TestRootNftablesSnapshotApplyRollbackPreservesUnrelated|TestDesiredFirewallPersistLoadAndTamperDetection' -count=1 -v`
inside an isolated user+net namespace as mapped root.

Actual output:
```text
=== RUN   TestDesiredFirewallPersistLoadAndTamperDetection
--- PASS: TestDesiredFirewallPersistLoadAndTamperDetection (0.06s)
=== RUN   TestRootFirewallApplyObserveVerifiedRulesAndRestoreAfterReboot
--- PASS: TestRootFirewallApplyObserveVerifiedRulesAndRestoreAfterReboot (0.85s)
=== RUN   TestM10RootFirewallPortRangePreservesUnrelated
--- PASS: TestM10RootFirewallPortRangePreservesUnrelated (0.55s)
=== RUN   TestRootNftablesSnapshotApplyRollbackPreservesUnrelated
--- PASS: TestRootNftablesSnapshotApplyRollbackPreservesUnrelated (0.80s)
PASS
ok  	h2mp.local/h2mp/internal/helper	2.560s
```
`bash -n install.sh` exit 0 (no syntax errors).

### 7.4 Real pinned Core handshake matrix (WSL2, pinned `dist/hysteria-linux-amd64`)

Command:
```bash
H2MP_CORE_INTEGRATION=1 H2MP_CORE_INTEGRATION_BIN=/mnt/d/Project/hy/implementation/dist/hysteria-linux-amd64 \
  go test ./internal/helper -run '^TestOnboardingRealCoreHandshakeMatrix$' -count=1 -v
```

Actual output:
```text
=== RUN   TestOnboardingRealCoreHandshakeMatrix
--- PASS: TestOnboardingRealCoreHandshakeMatrix (13.16s)
    --- PASS: .../ech-salamander-bbr-aggressive (2.17s)
    --- PASS: .../gecko-reno (1.36s)
    --- PASS: .../brutal-directional-bbr-standard (1.05s)
    --- PASS: .../ignore-client-bandwidth-falls-back-to-bbr (1.02s)
    --- PASS: .../ech-wrong-config-rejected (0.86s)
    --- PASS: .../strict-sni-wrong-sni-rejected (0.88s)
    --- PASS: .../wrong-obfs-password-rejected (5.80s)
PASS
ok  	h2mp.local/h2mp/internal/helper	13.259s
```

Additional real pinned Core telemetry/limits integration:
```text
=== RUN   TestM14RealCoreTelemetryLimitsAndLiveMonitoring
--- PASS: TestM14RealCoreTelemetryLimitsAndLiveMonitoring (6.34s)
PASS
ok  	h2mp.local/h2mp/internal/helper	6.383s
```

### 7.5 Real nftables + pinned Core Port Hopping E2E (two isolated netns)

Command script uses `unshare -Urnm` with private `/run`, two network namespaces
(`m10srv` / `m10cli`), veth pair `10.99.0.1/24`/`10.99.0.2/24`, official pinned
Core server in server ns, Helper `OpFirewallApply` range redirect
`20000-20010 -> :24443`, official pinned Core client in client ns, echo before
and after hop interval, and rollback. Actual output:
```text
=== RUN   TestM10CoreHoppingE2E
--- PASS: TestM10CoreHoppingE2E (6.83s)
PASS
ok  	h2mp.local/h2mp/internal/helper	6.874s
```
This runs the unmodified pinned Core v2.14.1 (hash/size re-checked above).

---

## 8. Criterion verdicts

Verdict legend: **PASS** = implemented and verified with automation/real tool
output in this campaign; **BLOCKED** = cannot be automated/verified in this
environment and requires external/provider action; **NOT VERIFIED** = no
live/manual run performed in this campaign; **FAIL** = criterion failed.

| # | Criterion | Verdict | Evidence / reason |
|---:|---|---|---|
| 1 | Installer asks only profile-specific inputs; panel modes ask apex domain + panel subdomain; Cloudflare token via secure credential step | PASS | `install.sh` code + `bash -n` + wizard flag tests; token 0600 file on fd 3; live interactive tty run NOT VERIFIED |
| 2 | Remote Node asks no panel domain; enrolls via CP URL/token | PASS (implementation) / NOT VERIFIED (live VPS enrollment) | `install.sh` node branch + `h2mp-wizard enroll --node-side` tests; no fresh VPS run this campaign |
| 3 | Automatically create/verify four required DNS records, purpose per record, separate apex/panel, idempotent/retryable, correct proxy/TTL, no manual DNS | PASS (automation tests) / NOT VERIFIED (fresh real Cloudflare + public IPv6 AAAA) | API/domain tests pass; real Cloudflare retained from prior campaign; IPv6 AAAA creation not run |
| 4 | Auto-configure every required TCP/UDP port from generated config; manage H2MP firewall; detect conflicts; preserve unrelated; idempotent; verify each port; reconcile after reboot/config changes; report every port individually; created rule != open port | PASS (local/real nftables + API) | nftables root tests, restore/reboot test, API multi-interface/config change/failure recovery/conflict tests; per-port report never claims PASS overall |
| 5 | Provider/network firewall automation or honest limitation | BLOCKED | No provider firewall API integrated; every port reports `provider_firewall=blocked` + manual action; external reachability NOT VERIFIED |
| 6 | First-run Interface wizard collects all fields with semantics/ranges/defaults/validation/UI explanations | PASS (code/typecheck/lint/build) / NOT VERIFIED (browser click-through) | Full form audit in section 4; UI compiles/lints/tests; no Playwright/browser run this campaign |
| 7 | ECH dependencies automatic (key/cert/DNS/ECHConfigList/client distribution/rotation/real handshake) | PASS | API rotation test, config redaction, subscription distribution, real Core positive/negative handshakes |
| 8 | Gecko/Salamander server+client passwords/constraints and handshakes | PASS | Validation tests, subscription format checks, real Core handshakes, wrong obfs rejection |
| 9 | Non-Brutal congestion BBR/Reno + BBR profiles | PASS | Validation/native variants, real Core BBR aggressive + Reno handshakes |
| 10 | Brutal directional bandwidth semantics and no Brutal variants when server ignores client bandwidth | PASS | API test asserts client hints reversed from Interface bandwidth (20 up / 30 down from server 30 up / 20 down), ignore=true suppression + diagnostic exclusion; real Core directional/ignore handshakes |
| 11 | Port Hopping server profile + client port set + all firewall layers + real multi-port connectivity + verify every port | PASS (local/real); NOT VERIFIED (external VPS) | Real two-netns pinned Core E2E, real nftables relay/restore, API per-port individual report/hopping apply-disable; provider layer remains blocked |
| 12 | TLS/SNI guard certificates/SANs/behavior | PASS | SNI guard strict/dns-san/disable validation/render tests, ECH public name SAN coverage, real wrong-SNI rejection |
| 13 | Interface config authoritative; subscription generation compatible + Cartesian variants + counts/exclusions, no silent omission | PASS | API subscription/diagnostics test covers 7 formats + 9 counted incl. aliases, 26 variants/10 exclusions, secret/key leak checks |
| 14 | Modes: Standalone / Control Plane only / Remote Node; Standalone vs All-in-one inspection; remove All-in-one from user-facing menu while preserving stored values | PASS | Wizard test preserves legacy label; install.sh menu shows 3 profiles, choice 4 maps alias; control-plane BLOCKED / remote ownership tests |
| 15 | Mode-aware inputs/DNS/TLS/firewall/onboarding/feature ownership; mandatory independent automation and tests for every mode; multi-node/multi-Interface | PASS (automation) / NOT VERIFIED (simultaneous live multi-node VPS) | API tests for remote ownership/no CP claim, multi-Interface lifecycle; code paths for modes; no live multi-VPS run |
| 16 | E2E fresh install -> domain -> panel subdomain -> Cloudflare -> DNS/TLS/firewall -> login -> wizard -> client/subscription -> connect; no manual DNS/firewall/ECH/obfs/hopping/SSH in normal onboarding | NOT VERIFIED (fresh live VPS end-to-end) | Individual components verified; no clean live VPS run performed in this campaign (existing test VPS not clean/current) |
| 17 | Reboot persistence | PASS (simulated reboot real nftables) / NOT VERIFIED (full host reboot) | Helper startup restore re-applies persisted desired table and observation returns 4 verified rules; earlier campaign had live VPS reboot evidence |
| 18 | Idempotent re-run | PASS | Domain mapping/DNS upsert/API idempotent reconcile no-task/helper repeated apply tests |
| 19 | Failure recovery/rollback | PASS | Failed apply reported FAIL per port, reconcile retries apply and recovers; real nftables snapshot rollback preserves unrelated tables; existing Core config rollback tests pass |
| 20 | Pinned Hysteria Core not upgraded | PASS | File SHA-256/size match pinned values; config references v2.14.1 |
| 21 | Full test suite / vet / frontend gates | PASS | `go test ./... -count=1`, `go vet ./...`, typecheck/lint/26 tests/build |

---

## 9. Remaining manual actions (with reasons)

1. **Open provider/network firewall ports** listed in the per-port report
   (panel TCP 80/443, Agent gateway TCP 8443, each Interface UDP listen port,
   each hopping redirect port) in the VPS/cloud provider firewall or upstream
   network firewall, and verify from an external client. Reason: no provider
   firewall API is integrated and the server cannot prove provider/external
   reachability.
2. **Fresh live multi-mode VPS acceptance** (Standalone, Control Plane only,
   Remote Node) using `install.sh` with real Cloudflare DNS/Let's Encrypt
   (staging/production as owner chooses), including a host with real public IPv6
   to exercise AAAA creation and a remote node enrollment. Reason: no clean
   live VPS run was performed in this campaign; existing `109.248.162.57` host
   had an unrelated accounting-gap history and schema/version state that should
   not be treated as a clean fresh-install fixture.
3. **Real public-IPv6 AAAA verification**: run installer on a dual-stack host
   and confirm both apex and panel AAAA records created/verified; on IPv4-only
   hosts the wizard intentionally reports `DNS AAAA records: NOT CREATED`.
4. **Browser/GUI click-through** of the 7-step onboarding wizard, real
   third-party client import (v2rayN/Clash Verge/Hiddify/Karing/mobile) and
   owner GUI acceptance. Reason: this campaign validated UI compilation/lint/
   Vitest and generated config structure/real Core handshakes, not third-party
   GUI execution.
5. **Provider DNS beyond Cloudflare** and production signing ceremony/trust
   root distribution remain out of scope/owner-controlled. Release bundles are
   campaign-signed pre-releases unless owner completes
   `implementation/docs/release-ceremony.md`.

---

## 10. Reference files changed

- Installer/wizard: `install.sh`, `implementation/cmd/h2mp-wizard/{install,client,state,main}.go`, related tests.
- Core/TLS/ECH: `implementation/internal/core/{config,document,ech}.go`, tests.
- Domain/migrations: `implementation/internal/domain/domains.go`, `implementation/internal/store/migrations/{sqlite,postgres}/0017_panel_subdomain_firewall_verification.sql`, SQLite/Postgres repositories, `m0017_migration_test.go`.
- Firewall/network: `implementation/internal/app/{firewall_reconcile.go,firewall.go,hopping.go,instances.go}`, `implementation/internal/helper/firewall_linux.go`, `implementation/internal/network/firewall.go`, `implementation/internal/agent/m10_network.go`, API handlers/routes.
- Subscriptions/client config: `implementation/internal/clientconfig/{render.go,variants.go,native.go}`, `implementation/internal/app/{subscriptions.go,diagnostics.go,domains.go}`.
- Web UI: `implementation/web/src/views/{OnboardingView.vue,InstanceDetailView.vue}`, `implementation/web/src/api/types.ts`, rebuilt `implementation/internal/web/dist/`.
- Docs/release: `README.md`, `implementation/docs/{installer-wizard.md,first-run-setup.md,standalone-installation.md,release-notes-m13.md}`, `research/installer-and-onboarding-automation-report.md`.

---

## 11. Release publication evidence (`1.0.0-m15`)

Authorized by the owner after completion: changes were committed, pushed to
`origin master`, tagged, built reproducibly from a clean clone of the pushed
commit, and published as a GitHub pre-release.

- **Source commit:** `f8b684844d526cfdcc6a0581ab2f92d4102d2592`
  (`feat: complete installer and first-run onboarding automation for 1.0.0-m15`),
  pushed to `origin master`.
- **Release tag:** annotated tag `v1.0.0-m15` (tag object
  `2967ae4f5c9e05dd702cb6315ba800dce64ff0b9` -> commit
  `f8b684844d526cfdcc6a0581ab2f92d4102d2592`), pushed to `origin`.
- **GitHub pre-release:** <https://github.com/AhmadGolbooee/h2mp/releases/tag/v1.0.0-m15>
  (release ID `499053140`, `draft=false`, `prerelease=true`, 17 uploaded assets).
- **Clean-clone build:** cloned from the committed repository into a clean
  temporary directory (`HEAD=f8b684844d526cfdcc6a0581ab2f92d4102d2592`,
  `git status --porcelain` empty), build date `2026-12-27T01:18:39Z`,
  `dirty=false`; standalone and agent channels each built twice into separate
  output directories:
  - `release-reproducibility.log`: **DIFFERENCES=0**; every bundle file
    compared (standalone 20 files, agent 18 files); both `.tar.gz` files
    byte-identical across builds.
  - Standalone manifest SHA-256
    `06295ef20b1657ea23170a7c488281dc0388f60ee6a34253c846c1cac46d2483`,
    standalone tar SHA-256
    `6ea7d166723a178549c55dfde1de6c4568c8d26c8f91920c1dc3b43e409b5997`
    (size `46147942`).
  - Agent manifest SHA-256
    `3b20326a4be6536de92b3d7a8278420c300ddd85782a96377492448e6f3383c4`,
    agent tar SHA-256
    `9c356eb087262ee08d90a0dcb2239c8afb2f4d5b3912fd14225ea7dcad61994e`
    (size `36708762`).
- **Bundle verification (`bundle-verify.log`):** standalone extracted
  `sha256sum -c SHA256SUMS` all OK and `h2mp update verify --bundle .
  --public-key public.key` PASS (`artifacts=16`, `ok=true`); agent extracted
  `sha256sum -c SHA256SUMS` all OK, `bin/h2mp-server` and
  `units/h2mp-server.service` absent (`AGENT_BUNDLE_EXCLUDES_SERVER=pass`), and
  `release-tool verify` PASS (`artifacts=14`); `BUNDLE_VERIFY_ALL=pass`.
- **Public download/API verification (`public-download-verify.log`,
  `github-release-public-verify.json`):** unauthenticated GitHub release API
  shows 17 assets with GitHub digests matching local SHA-256 values for all 16
  listed assets (`release-assets.sha256` itself present but not self-listed);
  unauthenticated public downloads of both tarballs, `install.sh`, `public.key`
  and `release-assets.sha256` matched local hashes (`PUBLIC_RELEASE_VERIFY=PASS`).
- **Key asset SHA-256 values:**
  - `install.sh`: `3f4440a35567304aa132cc3bd2abe28984318178264dc763d1861d6424167849`
  - `public.key`: `691a87060db3fb39a7b01bb90eabdc977ad5214a2b3a388e084e98e97b5ff9b5`
  - `release-assets.sha256`: `b14f4a34209be7cd7d9cbc1479078b4afe039915c2de0ba416b8d624684a280a`
  - standalone `SHA256SUMS`: `cedced53e4d52f9496b8806bc4c68a3b9278c05f00784ccc3aa1c2074588b327`
  - agent `SHA256SUMS`: `40602402167aaca48de505380f1980830bddf31fe312eafd8663f729f67f3b72`

---

## 12. Release publication evidence (`1.0.0-m15.1`)

Authorized by the owner after completion: changes were committed, pushed to
`origin master`, tagged, built reproducibly from a clean clone of the pushed
commit, and published as a GitHub pre-release.

- **Source commit:** `1915d52d197df43817b12d033b23922cbfa5c1e1`
  (`fix(wizard): handle firewall reconcile task id and warn-continue (1.0.0-m15.1)`),
  pushed to `origin master`.
- **Release tag:** annotated tag `v1.0.0-m15.1` (tag object
  `e6cca2246c9f37e03e61cfd26a31560f69ab589f` -> commit
  `1915d52d197df43817b12d033b23922cbfa5c1e1`), pushed to `origin`.
- **GitHub pre-release:** <https://github.com/AhmadGolbooee/h2mp/releases/tag/v1.0.0-m15.1>
  (release ID `499090064`, `draft=false`, `prerelease=true`, 17 uploaded assets).
- **Clean-clone build:** cloned from the committed repository into a clean
  temporary directory (`HEAD=1915d52d197df43817b12d033b23922cbfa5c1e1`,
  `git status --porcelain` empty), build date `2026-12-27T02:08:10Z`,
  `dirty=false`; standalone and agent channels each built twice into separate
  output directories:
  - `release-reproducibility.log`: **DIFFERENCES=0**; every bundle file
    compared (standalone 20 files, agent 18 files); both `.tar.gz` files
    byte-identical across builds.
  - Standalone manifest SHA-256
    `a0fe358ff372f01c653050bdef18e167d72b75d837f8094be37f4fda46470e6f`,
    standalone tar SHA-256
    `37739c3a08e0809b553b76525d5d9ac63b6b3029c9704bf2b2f5a6fed4194d7d`
    (size `46149108`).
  - Agent manifest SHA-256
    `61afb09ac4c3987fcd2cbfdf4abd1f09f56f7c7e1d54d4b2ede727aad7baa608`,
    agent tar SHA-256
    `4f6913de1c8d8fa33dca0426921bfc5c1684a5ac7f44a55fa5be7491a2eba739`
    (size `36709732`).
- **Bundle verification (`bundle-verify.log`):** standalone extracted
  `sha256sum -c SHA256SUMS` all OK and `h2mp update verify --bundle .
  --public-key public.key` PASS (`artifacts=16`, `ok=true`); agent extracted
  `sha256sum -c SHA256SUMS` all OK, `bin/h2mp-server` and
  `units/h2mp-server.service` absent (`AGENT_BUNDLE_EXCLUDES_SERVER=pass`), and
  `release-tool verify` PASS (`artifacts=14`); `BUNDLE_VERIFY_ALL=pass`.
- **Public download/API verification (`public-download-verify.log`,
  `github-release-public-verify.json`):** unauthenticated GitHub release API
  shows 17 assets with GitHub digests matching local SHA-256 values for all 16
  listed assets (`release-assets.sha256` itself present but not self-listed);
  unauthenticated public downloads of both tarballs, `install.sh`, `public.key`
  and `release-assets.sha256` matched local hashes (`PUBLIC_RELEASE_VERIFY=PASS`).
- **Key asset SHA-256 values:**
  - `install.sh`: `6b024925ed9fb88cdf1ab512e3f899577f6e0a643537f79023c959821c898763`
  - `public.key`: `691a87060db3fb39a7b01bb90eabdc977ad5214a2b3a388e084e98e97b5ff9b5`
  - `release-assets.sha256`: `9ee64ba550efccf163490a144788caf388103787affbb3f321ee1f08a9943b84`
  - standalone `SHA256SUMS`: `1bc3d456bb47488ce08846203ba6d9c2d62885e9fad2a5f274a4695bc1539980`
  - agent `SHA256SUMS`: `5fdf1139a1a1d48c1f6ed99bcf8ee9b8c3ee28f1b857e762fc6af41b0b3f7a0a`
- Evidence copies live outside git in `dist/m15.1-release-evidence/` and
  `dist/release-assets-m15.1/` (binaries, tarballs and private keys are never
  committed).

---

## 13. Follow-up remediation (`1.0.0-m15.2`)

After live use of `1.0.0-m15.1` on a two-server Control Plane + Remote Node
deployment, the following gaps were found and fixed:

- **No CLI needed for Remote Node Interfaces:** the Web Panel Create Instance
  modal and Setup Wizard now load `/api/v1/servers`, show a **Server**
  selector (local or enrolled Remote Node), default to local when present or
  the first online Remote Node on Control Plane-only panels, and pass
  `server_id` on create. Forms warn and block creation when no server is
  enrolled.
- **Automatic obfs password on first enable:** the Instance Detail editor
  now tracks `obfs.password_configured` from redacted config, auto-generates a
  strong password when Salamander/Gecko is newly enabled, and the API
  auto-generates a password when a `[REDACTED]` placeholder has no previous
  stored value (instead of failing with `previous obfs password is
  unavailable`). Subscriptions automatically receive the generated password.
- **Control Plane-only DNS ownership:** `panel_only` is sent by the wizard for
  the `control-plane` profile and persisted in mapping address metadata;
  Control Plane-only setup creates only panel A/AAAA records (panel A/AAAA
  remain proxied-optional, apex certificate still issued for the Remote Node).
  Verification reports `panel_only` and does not require apex DNS on the panel
  host.
- **Remote Node DNS ownership:** `install.sh` Remote Node mode asks for the
  apex domain and Cloudflare token (hidden, 0600 file passed on fd 3); the
  wizard `enroll --node-side` creates/updates the apex A/AAAA records for the
  node's public IPv4/IPv6 using Cloudflare `ReplaceAddressRecord` (DNS-only,
  TTL 300), verifies resolution, updates a single existing record pointing to
  another host, fails closed on ambiguous conflicts, and explicitly reports
  missing IPv6. `UpsertAddressRecord` keeps fail-closed conflict semantics for
  panel/Standalone setup.
- **Tests added:** `TestControlPlanePanelOnlySetupCreatesOnlyPanelRecords`,
  `TestObfsPlaceholderWithoutPreviousPasswordAutoGenerates`,
  `TestReplaceAddressRecordUpdatesSingleConflictWhileUpsertFailsClosed`,
  `TestEnrollNodeSideAcceptsApexDNSFlags`.
- **Verification:** full Go suite (`go test ./... -count=1`) PASS, `go vet
  ./...` PASS, frontend typecheck/lint/26 Vitest tests/build PASS, `bash -n
  install.sh` PASS, real nftables helper tests PASS.

### Release publication evidence (`1.0.0-m15.2`)

- **Source commit:** `ad80bd165c4954d650eadcc06db11ccff070d8c1`
  (`feat: no-CLI server selection, obfs auto-password and mode-aware DNS (1.0.0-m15.2)`),
  pushed to `origin master`.
- **Release tag:** annotated tag `v1.0.0-m15.2` (tag object
  `c8551608856f49611eafeaa83415ed6f9f7cbd16` -> commit
  `ad80bd165c4954d650eadcc06db11ccff070d8c1`), pushed to `origin`.
- **GitHub pre-release:** <https://github.com/AhmadGolbooee/h2mp/releases/tag/v1.0.0-m15.2>
  (release ID `499960484`, `draft=false`, `prerelease=true`, 17 uploaded assets).
- **Reproducible clean-clone builds:** build date `2026-12-27T20:07:54Z`,
  `dirty=false`; standalone manifest
  `73ab0daf5a93f0c6b9065e29c0041b866972b5ac5292bce2d74b69c7d2bd6174`,
  standalone tar
  `43b36cd87ffd224d2a785bff3193826e97d69e2f4b85b9354874d14aa5ea8cb1`
  (`46160635` bytes); agent manifest
  `c7cd35ce173d81293a665d5fc1f4947072959376b912ed1b98bb2faaa919d054`,
  agent tar
  `76b6c8775039e2c3d47dce0da9bb341a1c042aaeb8bb689b60106a0717f2f688`
  (`36720456` bytes); `DIFFERENCES=0`.
- **Bundle and public verification:** standalone `h2mp update verify` PASS
  (16 artifacts), agent `release-tool verify` PASS (14 artifacts) and excludes
  `h2mp-server`; public release API/asset digests and unauthenticated downloads
  of both tarballs/install.sh/public.key/release-assets.sha256 matched local
  hashes (`PUBLIC_RELEASE_VERIFY=PASS`).
- **Key asset SHA-256:** `install.sh`
  `464cd7a1586c522cb43626fed8bf21ab3adb32a7d0cc88fc959750bfec7723d8`,
  `public.key`
  `691a87060db3fb39a7b01bb90eabdc977ad5214a2b3a388e084e98e97b5ff9b5`,
  `release-assets.sha256`
  `784ed5024eed183e5e008ef02d0eb20492fc982d6f5e0a23bbdd873968833e0b`.
- Evidence copies live outside git in `dist/m15.2-release-evidence/` and
  `dist/release-assets-m15.2/`.

---

## 14. Cloud Panah static website + installer integration and release (`1.0.0-m16`)

The `1.0.0-m16` release candidate adds the Cloud Panah static website and
automatic serving on the configured main/apex domain while keeping the H2MP
panel on its separate panel subdomain.

- **Website:** `cloud-panah/{index.html,styles.css,app.js}` — Persian RTL
  responsive frontend (landing, pricing, browser-local registration/login,
  dashboard, file manager with 2 MB/s upload progress/download/preview/delete,
  categories, recent files, shared links, plans, profile/settings, password
  change). All state is browser-local; no backend/API/external requests.
- **Installer/helper:** standalone bundles include `website/cloud-panah/*`
  (signed manifest artifacts), install atomically to
  `/usr/local/share/h2mp/cloud-panah`, snapshot/restore on upgrade rollback,
  remove on uninstall, and tolerate legacy bundles without website files.
- **Server:** `h2mp-server` shared 443 listener selects the website certificate
  via SNI for the apex host and the panel certificate for all other hosts;
  Host-based routing serves static files + `/healthz` on the website host
  (`/api` and `/sub` 404 there) while other hosts continue to the panel handler.
  Added `--website-dir`, `--website-host`, `--website-tls-cert`,
  `--website-tls-key` and `H2MP_SERVE_WEBSITE_*` env mappings.
- **Wizard:** apex mode writes `/etc/h2mp/panel-tls/website.{crt,key}`, enables
  website flags only when website files exist, and runs a local loopback HTTPS
  health check with the website Host header.
- **Release tooling fix:** `release-tool sign` now includes nested `website/`
  artifacts in the signed manifest and SHA256SUMS (fixed in `b7a0fea` and
  `f210c10` after verifying the bundle manifest covered the website files).
- **Verification:** full `go test ./... -count=1` PASS, `go vet ./...` PASS,
  `bash -n install.sh` PASS; 62-check headless browser audit against the site
  served with the production CSP PASS (zero console/CSP errors; desktop/tablet/
  mobile overflow checks); reproducible clean-clone builds `DIFFERENCES=0`
  (43 files compared); standalone bundle verifies 19 artifacts including
  `website/cloud-panah/{app.js,index.html,styles.css}`; agent bundle verifies
  14 artifacts and excludes `h2mp-server` and `website/`.
- **NOT VERIFIED:** privileged fresh-VPS install, public Let's Encrypt
  issuance and reboot recovery of the new website-serving path were not
  executed in this environment; validate on a disposable host after release.

### Release publication evidence (`1.0.0-m16`)

- **Source commit:** `f210c10b8dee7f2ec62ffd6d58163118042411b9`
  (`fix(release): walk nested website paths in bundle manifest (1.0.0-m16)`),
  pushed to `origin master`; feature commit `08eaa39`, release-tool manifest
  fixes `b7a0fea` and `f210c10`.
- **Release tag:** annotated tag `v1.0.0-m16` (tag object
  `f14fcbb45e874c321f7e70147cc53592d371ab54` -> commit
  `f210c10b8dee7f2ec62ffd6d58163118042411b9`), pushed to `origin`.
- **GitHub pre-release:** <https://github.com/AhmadGolbooee/h2mp/releases/tag/v1.0.0-m16>
  (release ID `500186425`, `draft=false`, `prerelease=true`, 17 uploaded assets).
- **Reproducible clean-clone builds:** build date `2026-12-28T00:52:38Z`,
  `dirty=false`; standalone manifest
  `502d0372344dbe89acd3fc13779752a2aef8d0d363274b9c224f06f6691a872a`,
  standalone tar
  `ff78083042e5b83fd7222a3bf0a5d8bae4fc2661cbc78f4ac7c58092d7d34e47`
  (`46246669` bytes); agent manifest
  `152891e6a7e8bc5bbfae9399d85e851a59b2ea4a8c77e34e3da23aaf2a49e14e`,
  agent tar
  `3f1b260ef0c7c348bd27cbf3c006c2e1a5d3fda63950d19d72984350c16a14f4`
  (`36784188` bytes); `DIFFERENCES=0` (43 files compared).
- **Bundle and public verification:** standalone `h2mp update verify` PASS
  (19 artifacts, includes three website files), agent `release-tool verify`
  PASS (14 artifacts) and excludes `h2mp-server` and `website/`; public release
  API digests and unauthenticated downloads of both tarballs, `install.sh`,
  `public.key` and `release-assets.sha256` matched local hashes
  (`PUBLIC_RELEASE_VERIFY=PASS`).
- **Key asset SHA-256:** `install.sh`
  `464cd7a1586c522cb43626fed8bf21ab3adb32a7d0cc88fc959750bfec7723d8`,
  `public.key`
  `691a87060db3fb39a7b01bb90eabdc977ad5214a2b3a388e084e98e97b5ff9b5`,
  `release-assets.sha256`
  `d12b435583299e6e56741e4e5484d510dd56ec8a55cde59db7cb441e3a6ea7db`.
- Evidence copies live outside git in `dist/m16-release-evidence/` and
  `dist/release-assets-m16/`.

---

## 15. Optional Manual DNS & HTTP-01 certificates (`1.0.0-m17`)

`1.0.0-m17` makes Cloudflare optional during installation while preserving the
existing Cloudflare API path.

- **Installer/CLI:** `install.sh` and `h2mp-wizard install` ask for a DNS
  configuration method: `1) Cloudflare API` or `2) Manual DNS`. New
  `--dns-method cloudflare|manual` flag (a supplied Cloudflare token still
  implies Cloudflare for backward compatibility). Manual DNS requires no
  Cloudflare account or token. `install.sh` VERSION/TAG bumped to `1.0.0-m17`
  (fixed before final publication; the first draft release was deleted and
  republished from commit `b57f379` with the updated installer asset).
- **Manual DNS flow:** prints every required record (`Type`, `Name`, `Value`,
  `TTL`, `Proxy`, `Purpose`) for A/AAAA, waits up to 10 minutes for public
  propagation via `/api/v1/wizard/dns-verify` (or direct resolver checks on the
  Remote Node), and fails closed if records do not match.
- **Certificates without Cloudflare:** manual DNS hostnames pointing at the
  server use ACME HTTP-01 through the existing ACME pipeline (Standalone apex +
  panel, legacy panel hostname, Control Plane panel hostname). In Control
  Plane-only mode the apex certificate (apex DNS points at the Remote Node)
  uses two-step manual DNS-01 (`/api/v1/wizard/manual-dns-challenge` prepare
  returns the TXT record; `/complete` waits for propagation, answers the
  challenge and stores the certificate with the `wizard-apex-` name so domain
  setup reuses it). Manual DNS-01 apex certs are not auto-renewed.
- **HTTP-01 renewal:** the panel's port-80 redirect listener serves active
  HTTP-01 challenge tokens from the in-process token store, so HTTP-01
  certificates renew automatically after the redirect listener owns port 80.
- **Remote Node:** `install.sh` node profile and `h2mp-wizard enroll --node-side`
  ask the same Cloudflare vs Manual DNS question for apex A/AAAA records;
  manual mode displays records and verifies propagation without reading a
  Cloudflare token.
- **API compatibility:** domain setup accepts `dns_method=manual` without
  `dns_provider_id` and optional `http01_listen`; wizard panel-certificate
  accepts `challenge=http01` without a provider; DNS-01 still requires a
  provider. Existing Cloudflare requests/behavior are unchanged.
- **Tests added:** `TestManualDNSDomainSetupWithHTTP01AndPropagationCheck`,
  `TestManualDNSPanelOnlyReusesManualDNS01ApexCertificate`,
  `TestWizardPanelCertificateHTTP01RequiresNoDNSProvider`,
  `TestCheckAddressRecordResolutionManualDNSValidation`,
  `TestIssueHTTP01WithExternalTokenHandler`,
  `TestParseWizardDNSMethodFlag`, `TestResolveDNSMethodPromptAndInference`,
  `TestManualAddressRecordsAndPrinting`,
  `TestVerifyManualDNSRecordsCallsWizardDNSVerify`,
  `TestEnsureManualWizardCertificateFlow`,
  `TestProvisionNodeApexDNSManualNoCloudflareToken`,
  `TestEnrollNodeSideAcceptsManualDNSMethodFlag`,
  `TestWizardApexManualDNSEndToEnd`,
  `TestWizardApexManualDNSPanelOnlyEndToEnd`; existing Cloudflare DNS/provider
  acceptance tests continue to pass.
- **Verification:** full `go test ./... -count=1` PASS, `go vet ./...` PASS,
  `bash -n install.sh` PASS; clean-clone reproducible builds `DIFFERENCES=0`
  (43 files compared); standalone bundle verifies 19 artifacts (including
  `website/cloud-panah/*`), agent bundle 14 artifacts (no `h2mp-server`, no
  website); public release verification PASS.
- **NOT VERIFIED:** real public-DNS/Let's Encrypt manual DNS installation on a
  fresh VPS (HTTP-01 public reachability and real TXT propagation) remains an
  owner validation step; automated tests used loopback ACME fixtures and
  deterministic DNS fixtures.

### Release publication evidence (`1.0.0-m17`)

- **Source commit:** `b57f3797b9f3dd489379168298ccb8546d4b03fb`
  (`fix(installer): bump installer version to 1.0.0-m17 (1.0.0-m17)`), pushed
  to `origin master`; feature commit `a71dbf2`.
- **Release tag:** annotated tag `v1.0.0-m17` (tag object
  `8d8afb2a980a18c33f548072697c8834a983f3ea` -> commit
  `b57f3797b9f3dd489379168298ccb8546d4b03fb`), pushed to `origin`.
- **GitHub pre-release:** <https://github.com/AhmadGolbooee/h2mp/releases/tag/v1.0.0-m17>
  (release ID `501344675`, `draft=false`, `prerelease=true`, 17 uploaded assets).
- **Reproducible clean-clone builds:** build date `2026-12-28T19:02:29Z`,
  `dirty=false`; standalone manifest
  `6033e24d7dde303c41135207e20ac98c318d94b5171610becdb6ef4c37eb0d1f`,
  standalone tar
  `9078aed956d0c6e68cc9f3c6da0ea8630e0213dec32808a76d265023201c2835`
  (`46304031` bytes); agent manifest
  `6954361a2d07cf042260ec2a7bf0e9eb31f10f0c2f32903735a7f86c4313f173`,
  agent tar
  `2aa9b7d9ff395a75fc1e57d62ff07b71f7a98215de1662a038682a63d7e135c6`
  (`36789487` bytes); `DIFFERENCES=0` (43 files compared).
- **Bundle and public verification:** standalone `h2mp update verify` PASS
  (19 artifacts), agent `release-tool verify` PASS (14 artifacts) and excludes
  `h2mp-server`/`website/`; public release API digests and unauthenticated
  downloads of both tarballs, `install.sh`, `public.key` and
  `release-assets.sha256` matched local hashes (`PUBLIC_RELEASE_VERIFY=PASS`).
- **Key asset SHA-256:** `install.sh`
  `248d8cb624bc39094ff2b7f66a4ddfbfd83ecb4b96803fd8f93f5861fc7d79e8`,
  `public.key`
  `691a87060db3fb39a7b01bb90eabdc977ad5214a2b3a388e084e98e97b5ff9b5`,
  `release-assets.sha256`
  `fdd185ef220164f5b74e7d249ddd2bb91c0eef573e5605ee84774f6756a35b36`.
- Evidence copies live outside git in `dist/m17-release-evidence/` and
  `dist/release-assets-m17/`.

---

## 16. Website directory permission hotfix (`1.0.0-m17.1`)

Live fresh-install validation of `1.0.0-m17` on an Ubuntu 24.04 VPS exposed a
startup failure after TLS wiring:

- `h2mp-server.service` restarted continuously with
  `error: server: website files: lstat /usr/local/share/h2mp/cloud-panah: permission denied`,
  so the wizard's local HTTPS health check on `127.0.0.1:443` failed with
  `connection refused`. DNS records, both certificates, TLS material and website
  files had been created successfully; the parent path
  `/usr/local/share/h2mp` was `drwx------ root root` because `installWebsite`
  ran under the installer's `umask 077` and only chmodded the leaf
  `cloud-panah` directory. The unprivileged `h2mp` user could not traverse it.
- **Fix:** `ensureWebsiteDirectories` now creates/chmods the parent
  `/usr/local/share/h2mp` and the website root to `0755 root:root` on install
  and on upgrade rollback restore. `install.sh` VERSION/TAG bumped to
  `1.0.0-m17.1`.
- **Immediate workaround for already-installed hosts:**
  `chmod 0755 /usr/local/share/h2mp && systemctl restart h2mp-server`.
- **Tests added:** `TestInstallWebsiteEnsuresTraversableParentDirectory` and
  `TestServeWebsiteHostRoutingAndTLS`; full `go test ./... -count=1`, `go vet
  ./...` and `bash -n install.sh` PASS.
- **Verification:** clean-clone builds `DIFFERENCES=0` (43 files compared);
  standalone verifies 19 artifacts (with `website/cloud-panah/*`), agent 14
  artifacts (no `h2mp-server`, no website); public release verification PASS.

### Release publication evidence (`1.0.0-m17.1`)

- **Source commit:** `d7c825a2e3a1db9e1fccf864e283195a5ce41551`
  (`fix(installer): make website parent directory traversable for h2mp-server (1.0.0-m17.1)`),
  pushed to `origin master`.
- **Release tag:** annotated tag `v1.0.0-m17.1` (tag object
  `d57a8bc5647c125652f8907cd2df37c294b08cb7` -> commit
  `d7c825a2e3a1db9e1fccf864e283195a5ce41551`), pushed to `origin`.
- **GitHub pre-release:** <https://github.com/AhmadGolbooee/h2mp/releases/tag/v1.0.0-m17.1>
  (release ID `501415109`, `draft=false`, `prerelease=true`, 17 uploaded assets).
- **Reproducible clean-clone builds:** build date `2026-12-28T20:04:58Z`,
  `dirty=false`; standalone manifest
  `edda1aa0c00b4eba28e238883037569cd27debb08f05fdc644d3bdd760d14129`,
  standalone tar
  `d32e2c0f8081bb495da2740eec1dbdaa21c298c526ba3e141bade026711d40fb`
  (`46305265` bytes); agent manifest
  `bd333ebc6b02d21e010e17ab04bc1fb80f7fe204f2aad0908fe3968da12735af`,
  agent tar
  `3799893d5e664ae995cccace7b7cc2c1ec6976867bdcb7eddbecba69feafb9f5`
  (`36790645` bytes); `DIFFERENCES=0` (43 files compared).
- **Bundle and public verification:** standalone `h2mp update verify` PASS
  (19 artifacts), agent `release-tool verify` PASS (14 artifacts) and excludes
  `h2mp-server`/`website/`; public release API digests and unauthenticated
  downloads of both tarballs, `install.sh`, `public.key` and
  `release-assets.sha256` matched local hashes (`PUBLIC_RELEASE_VERIFY=PASS`).
- **Key asset SHA-256:** `install.sh`
  `2fbbc8ab6048d8016f12f2b46aa9dea7b527008de797c44b8b75839e42ee94be`,
  `public.key`
  `691a87060db3fb39a7b01bb90eabdc977ad5214a2b3a388e084e98e97b5ff9b5`,
  `release-assets.sha256`
  `22b07e3f9f6fa0c6e439e0e3c21bff404621e2a46b5624d682c5492403f91f23`.
- Evidence copies live outside git in `dist/m17.1-release-evidence/` and
  `dist/release-assets-m17.1/`.

---

## 17. ACME contact email hotfix and SoosisVPN Phase 1A foundation (`1.0.0-m17.2`)

Live standalone installation on a VPS failed during certificate issuance:

`error: domain provisioning failed: PUT /api/v1/domains/configuration failed (422 Validation failed): ACME account registration failed: 400 urn:ietf:params:acme:error:invalidContact: Error validating contact(s) :: contact email contains non-ASCII characters`

- **Cause:** the submitted email contained non-ASCII characters (for example an
  invisible RTL/bidi mark or Persian digit pasted into the address), which
  Let's Encrypt rejects. Because the installation was resumable and had already
  stored the reserved `wizard` ACME account, later attempts kept reusing the bad
  contact and failed forever.
- **Fix:** `acme.ValidateContactEmail` trims/lowercases and requires an
  ASCII-only, well-formed address (rejects empty, overlong, non-ASCII,
  non-printable, malformed local/domain parts). `install.sh` prompts with an
  ASCII-only regex; the wizard validates `--email` before calling the API; panel
  account creation and certificate issuance validate contacts; and
  `ensureWizardACMEAccount` updates an existing `wizard` account's stored
  contact email when resumed with a valid address, healing previously stored bad
  contacts.
- **Tests added:** `TestValidateContactEmailRejectsNonASCIIAndMalformed` and
  `TestWizardACMEAccountContactEmailUpdatedOnResume`. Full `go test ./... -count=1`,
  `go vet ./...` and `bash -n install.sh` PASS.
- **Also included in this release:** SoosisVPN Phase 1A multisubscription
  foundation from the user-committed `8be9cb8` (multiple independent active
  subscriptions per user with cloned quota/credentials and isolated accounting;
  forward-only migrations `0018_multisub_schema`, `0019_commerce_schema`,
  `0020_retention_triggers_grants`, schema 20; `docs/soosisvpn/` baseline).
- **Honest boundary:** automated ACME/DNS validation uses loopback mocks and
  deterministic fixtures; a real production Let's Encrypt issuance on public DNS
  was not re-run in this environment.

### Release publication evidence (`1.0.0-m17.2`)

- **Source commit:** `308b3442e5f4e26beb72b83cc8db85a673e5b3cf`
  (`docs: describe 1.0.0-m17.2 multisubscription changes and schema 20`), on top
  of `8be9cb8` (`feat(soosisvpn): implement phase 1A multisubscription foundation`),
  pushed to `origin master`.
- **Release tag:** annotated tag `v1.0.0-m17.2` (tag object
  `461356ccb3d94260deb5e6d41a5fc114a498d4f6` -> commit
  `308b3442e5f4e26beb72b83cc8db85a673e5b3cf`), pushed to `origin`.
- **GitHub pre-release:** <https://github.com/AhmadGolbooee/h2mp/releases/tag/v1.0.0-m17.2>
  (release ID `501724642`, `draft=false`, `prerelease=true`, 17 uploaded assets).
- **Reproducible clean-clone builds:** build date `2026-12-29T01:33:35Z`,
  `dirty=false`; standalone manifest
  `be2a165be4431b7332f1d8bf2489eb3031cb9fb001b2bcd40809ae42df394161`,
  standalone tar
  `592211105f1e55818e58aa14b7cf490dfebed7bb43beded8a936382388ae58d0`
  (`46359423` bytes); agent manifest
  `e2aee1f16a1e63b55ff8bc68ec9cadea3ded0f1073cc9cbd19baabbce92f8952`,
  agent tar
  `8df17d0f77bc221713eb04014ca5ee9fb00b3c153346bcccf27dddabd2240e66`
  (`36847160` bytes); `DIFFERENCES=0` (43 files compared).
- **Bundle and public verification:** standalone `h2mp update verify` PASS
  (19 artifacts), agent `release-tool verify` PASS (14 artifacts) and excludes
  `h2mp-server`/`website/`; public release API digests and unauthenticated
  downloads of both tarballs, `install.sh`, `public.key` and
  `release-assets.sha256` matched local hashes (`PUBLIC_RELEASE_VERIFY=PASS`).
- **Key asset SHA-256:** `install.sh`
  `88621272ed8ff2b18ffad798651ebe716f480ef30d20c1209599605b3d124120`,
  `public.key`
  `691a87060db3fb39a7b01bb90eabdc977ad5214a2b3a388e084e98e97b5ff9b5`,
  `release-assets.sha256`
  `659014646f3246e1e9cc3dfc72054a117aad624d2c06bd01e4f40ab91c5be223`.
- Evidence copies live outside git in `dist/m17.2-release-evidence/` and
  `dist/release-assets-m17.2/`.

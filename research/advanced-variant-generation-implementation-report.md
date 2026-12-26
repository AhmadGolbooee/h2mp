# Advanced Hysteria 2 Variant Generation — Implementation Report

Date: 2026-12-26  
Project: H2MP (`D:\Project\hy`)  
Scope: implemented approved findings from `research/advanced-hysteria2-singbox-xray-mihomo-parameters-research.md`: per-Core Cartesian client variants (Xray, sing-box, Mihomo), required server-side support including ECH, non-secret Web Panel/API diagnostics, tests, and real pinned Core validator checks.

Baselines used for validation: Hysteria Core `v2.14.1`, sing-box `v1.14.11`, Xray `v26.12.22`, Mihomo `v1.19.36`.

---

## 1. Summary and outcome

Implemented end-to-end:

- **Cartesian variant generation** independently per native Core/format:
  - Congestion dimension: BBR `standard`, `conservative`, `aggressive` (all three cores), Xray-only Reno, conditional Brutal with explicit admin template rates and server `ignoreClientBandwidth=false`.
  - Hopping dimension: base port variant plus, only when an active applied hopping profile exists, every congestion variant combined with exact server hop range/interval.
  - Server-authoritative settings (obfuscation type/password/Gecko bounds, TLS/CA/pin mapping, ECH key/config, hopping range/interval) are fixed and matched to server, never permuted.
- **Machine-readable exclusions/reasons** for unavailable combinations and unsupported/inert features.
- **Stable unique identities** (ID, tag/name, Core, format, effective metadata) across instances and duplicate display names.
- **Correct format-specific TLS pin mapping** without `insecure`/`allowInsecure`/`skip-cert-verify: true`; sing-box whole-certificate pin unmappable case and server mTLS (`clientCA`) fail closed.
- **Server-side ECH support** end to end: key generation/import/validation, deterministic `ech.keyPath` YAML, encrypted config document storage, Agent desired-state delivery, helper private `0600` file write, client ECHConfigList emission for Xray/sing-box/Mihomo, redaction, diagnostics and Web Panel editor.
- **Fragment alias honesty**: `xray-fragment` and `singbox-full-fragment` remain importable compatibility aliases but are clearly deprecated/inert for Hysteria2 QUIC/UDP, never recommended/auto-selected, and never generated as effective variants. Gecko remains the only protocol-native experimental QUIC handshake fragmentation/padding option. Starifly/Exclave are documented as external Android GUI TLS-over-TCP-only features.
- **Web Panel diagnostics** on subscription detail and instance diagnostics showing Core, format, effective settings, compatibility, experimental warnings, conditional-unavailable explanations, exact-representation warnings and notes.
- **No secrets** (proxy credential, obfs password, ECH private key, server password) in diagnostics/API redaction/logs.

No database migration was required: ECH key material is stored inside the existing encrypted `server_configurations.config_document` JSON; no new columns/tables were added and schema stays at 14. All existing schema/migration tests remain valid.

---

## 2. Files changed

### Client renderer / diagnostics
- `implementation/internal/clientconfig/variants.go` (new): Cartesian dimensions, stable variant IDs, diagnostics model, ECH config-list validation/PEM conversion, TLS pin mapping metadata, mTLS and sing-box pin fail-closed checks, format exact-representation diagnostics.
- `implementation/internal/clientconfig/native.go`: Cartesian entries, ECH native emission (Xray `tlsSettings.echConfigList`, sing-box `tls.ech.config` PEM lines, Mihomo `ech-opts`), sing-box SPKI pin fail-closed, stable IDs.
- `implementation/internal/clientconfig/render.go`: Instance ECH/mTLS projection, diagnostic server build without credential, ECH config-list validation, global mTLS fail-closed render refusal.
- `implementation/internal/clientconfig/native_render_test.go`: Xray array config test adaptation and fixture update support.
- `implementation/internal/clientconfig/testdata/native/{xray.json,singbox-full.json,mihomo.yaml}`: regenerated for Cartesian variants.
- `implementation/internal/clientconfig/variants_test.go` (new): Cartesian completeness/uniqueness, conditional rules, exclusions/reasons, Gecko/Salamander propagation, ECH propagation/fail-closed, pin mapping/trusted/mappability, mTLS fail-closed, fragment aliases/inert warnings, no-secret diagnostics, multi-instance topology.
- `implementation/internal/domain/subscription.go`: clarified deprecated/inert fragment-alias comment.

### Server config / ECH / Agent / Helper
- `implementation/internal/core/ech.go` (new): RFC 9849 X25519/HKDF-SHA256 ECH key generation, ECH KEYS/ECH CONFIGS PEM validation, config-list derivation/base64, `ECHInput` normalization/placeholder handling.
- `implementation/internal/core/config.go`: `TLSInput.ECH`, ECH validation/normalization, deterministic `ech.keyPath` YAML, ECH keyPath invariant, redacted ECH metadata (`key_pem: "[REDACTED]"`, `key_configured`).
- `implementation/internal/core/document.go`: unresolved ECH placeholder rejection; desired-state ECH key delivery and bounds check.
- `implementation/internal/core/ech_test.go` (new): ECH keygen/validation/tamper/mismatch tests, config render/redaction/document round-trip/desired-state/placeholder tests.
- `implementation/internal/agentproto/protocol.go`: write-only `DesiredStateResponse.ECHKeyPEM`.
- `implementation/internal/agent/m5_core.go`: desired-state ECH key validation and `ech-keys.pem` file write with expected `0600` mode.
- `implementation/internal/agent/m5_core_test.go`: fake helper ECH mode and desired-state ECH write/validation tests.
- `implementation/internal/helper/files_linux.go`: allowlist `ech-keys.pem` with owner CoreUID and `0600` mode.
- `implementation/internal/helper/m5_integration_linux_test.go`: Linux helper ECH key file/mode expectation.
- `implementation/internal/helper/native_validator_test.go`: actual pinned validator runs across Cartesian scenarios, ECH, Salamander/Gecko, random/fixed hopping, ignore-bandwidth/trusted cert, and deprecated fragment import aliases.

### App / API / Web Panel
- `implementation/internal/app/subscriptions.go`: ECHConfigList projection from decrypted server ECH key; mTLS flag projection; `SubscriptionVariantDiagnostics` non-secret diagnostics endpoint logic.
- `implementation/internal/app/instances.go`: ECH placeholder rejection on create; secret resolution calls; managed options capability list updated.
- `implementation/internal/app/instances_m6.go`: `previousECHKeyPEM`/`resolveECHKeyPEM` redacted round-trip preservation.
- `implementation/internal/app/instances_m8.go`: ECH placeholder resolution on config validation/diff.
- `implementation/internal/app/diagnostics.go`: ECH check, QUIC handshake shaping/fragmentation clarification, accurate TLS pin wording, ignoreClientBandwidth/obfs/congestion diagnostics retained.
- `implementation/internal/api/handlers_subscriptions.go`: `GET /api/v1/subscriptions/{id}/diagnostics` handler.
- `implementation/internal/api/routes.go`: documented route registered with `subscription:read`.
- `implementation/internal/api/advanced_variants_test.go` (new): end-to-end API/server test for ECH+Gecko+hopping+Brutal, server ECH redaction/desired state, diagnostics counts/exclusions/no secrets, native config ECH/pin/hopping/gecko output, deprecated fragment alias compatibility.
- `implementation/internal/api/native_subscriptions_test.go`: aligned Xray observatory assertion.
- `implementation/docs/release-notes-m13.md`: added `1.0.0-m13.9` release candidate note.
- `install.sh`: installer version/tag updated to `1.0.0-m13.9`.
- `implementation/web/src/api/types.ts`: diagnostics TypeScript types.
- `implementation/web/src/views/SubscriptionDetailView.vue`: variant diagnostics card (formats/exactness/deprecated/inert warnings, per-Core variants/effective settings/compatibility/warnings, excluded reasons, notes), deprecated fragment alias labels, updated format help.
- `implementation/web/src/views/InstanceDetailView.vue`: ECH editor fields (public name, config ID, max name length, AEADs, write-only key PEM) and config load/save round-trip.
- `implementation/web/src/views/AccessProfilesView.vue`: updated template help describing Cartesian variants and diagnostics.
- `implementation/internal/web/dist/**`: rebuilt embedded Vue SPA.

---

## 3. Support matrix

### 3.1 Server-side support

| Area | Implementation | Status |
|---|---|---|
| Hysteria server config/YAML | ECH `TLSInput.ECH` → `ech:\n  keyPath: "/etc/h2mp/instances/<name>/tls/ech-keys.pem"`; existing obfs/congestion/bandwidth/ignoreClientBandwidth preserved; deterministic/validated/redacted | PASS (unit + API + document round-trip) |
| Domain/access profiles | Existing allowlisted template `bandwidth_up_mbps`/`bandwidth_down_mbps` used for conditional Brutal; profile validation unchanged and preserved | PASS |
| Schema/migrations | No schema change needed; ECH key stored in encrypted config document JSON; schema remains 14; all migration tests pass | PASS |
| APIs | New subscription diagnostics endpoint; config validation/redaction/desired-state extended; OpenAPI route documented; RBAC `subscription:read` | PASS |
| Agent/helper delivery | `DesiredStateResponse.ECHKeyPEM` write-only; agent validates ECH key + YAML and writes `ech-keys.pem` mode `0600`; helper allowlist updated; fail-closed invalid key rejection | PASS (unit/desired-state/helper compile; Linux root integration opt-in) |
| Firewall/port hopping | Existing active applied hopping profile + helper firewall redirect remains authoritative; client Cartesian hopping variants only emitted when active; exact range/interval propagated | PASS (unit/API tests; actual validators) |
| Obfuscation | Server Salamander/Gecko already supported; every variant matches server type/password and Gecko min/max bounds; server YAML invariant preserved | PASS |
| TLS/CA/pin/ECH | ECH keygen/import/validation + matching ECHConfigList per core; pin mapping format-specific; trusted cert CA mode; whole-cert-to-SPKI unmappable sing-box fails closed; mTLS `clientCA` fail closed with exclusion reason; never `insecure`/`allowInsecure` | PASS (unit/API/validators; mTLS fail-closed tests) |
| Web Panel | Instance ECH editor; subscription variant diagnostics card; deprecated fragment labels/format help; embedded SPA rebuilt | PASS (typecheck/lint/vitest/build) |

### 3.2 Client Core/format matrix

| Capability | Xray (`xray`) | sing-box (`singbox-full`) | Mihomo (`mihomo`) |
|---|---|---|---|
| BBR `standard`/`conservative`/`aggressive` | Yes (`finalmask.quicParams.congestion=bbr`, `bbrProfile`) | Yes (`bbr_profile`) | Yes (`bbr-profile`) |
| Reno | Yes (`congestion=reno`) | Excluded: `reno_unsupported_by_core` | Excluded: `reno_unsupported_by_core` |
| Brutal explicit bandwidth | Yes (`brutalUp`/`brutalDown` `"N mbps"`) only with template hints and server `ignoreClientBandwidth=false` | Yes (`up_mbps`/`down_mbps`) conditional | Yes (`up`/`down` `"N Mbps"`) conditional; limitation: no loss-compensation toggle |
| Port hopping Cartesian combos | Yes (`finalmask.udp` `udphop` `intervalremote`, `remotePorts`, exact interval) | Yes (`server_ports`, `hop_interval`, optional `hop_interval_max`) | Yes (`ports`, `hop-interval`) |
| Salamander/Gecko match | Yes (`finalmask.udp` `salamander`, Gecko via non-empty `packetSize`) | Yes (`obfs.type/password/min_packet_size/max_packet_size`) | Yes (`obfs`, `obfs-password`, Gecko bounds) |
| ECH (server-matched) | Yes (`tlsSettings.echConfigList` base64) | Yes (`tls.ech.enabled=true`, `tls.ech.config` PEM lines) | Yes (`ech-opts.enable=true`, `ech-opts.config` base64) |
| TLS pin mapping | Whole-cert SHA-256 hex → `pinnedPeerCertSha256` | SPKI SHA-256 base64 → `certificate_public_key_sha256`; unmappable whole-cert pin excluded/fails closed (`tls_pin_unmappable_for_singbox`) | Whole-cert SHA-256 hex → `fingerprint`; `skip-cert-verify: false` |
| Trusted CA cert | Pin dropped; system CA verification; no insecure | Pin dropped; system CA verification; no insecure | Pin dropped; system CA verification; no insecure |
| TCP/TLS fragment fields | `xray-fragment` alias only (deprecated/inert for QUIC); excluded as effective variant (`tls_fragment_inert_for_quic`) | `singbox-full-fragment` alias only (deprecated/inert for QUIC, v1.14.11 boolean `record_fragment`); excluded as effective variant (`tls_fragment_inert_for_quic`) | No Hysteria2 TLS fragment field; excluded (`tls_fragment_unsupported_by_core`) |
| External GUI fragmentation | Starifly/Exclave/ByeDPI documented external TCP/TLS-only or separate tools; not encodable; not Hysteria2 QUIC | Same | Same |
| mTLS client cert | Not deliverable → all variants excluded/fail closed (`mtls_client_certificate_required`) | Same | Same |
| Extra limitations | No Hysteria inbound ignore/bandwidth parity; `udphop` mask vs docs drift; no Hysteria mux | Single window sets init+max; no Reno/loss toggle; `udp_fragment` not handshake shaping | No Reno/loss toggle/TLS fragment/Chrome parrot toggle; realm client subset; smux/client-fingerprint N/A |

---

## 4. Cartesian variant counts and examples

Dimensions: congestion options `C` × hop states `H` (`base`, plus `hop` only when active applied hopping profile exists). No arbitrary cap is applied; every valid combination is emitted.

Example with profile bandwidth hints `50/200 Mbps`, server `ignoreClientBandwidth=false`, active hopping range `20000-20010`, fixed `30s`:

| Core/format | Congestion options | Hop states | Variants per instance |
|---|---|---|---|
| Xray / `xray` | BBR standard, BBR conservative, BBR aggressive, Reno, Brutal | base + hop | **10** |
| sing-box / `singbox-full` | BBR standard, BBR conservative, BBR aggressive, Brutal | base + hop | **8** |
| Mihomo / `mihomo` | BBR standard, BBR conservative, BBR aggressive, Brutal | base + hop | **8** |

Example variant keys/tags:
- Base: `bbr-standard` (`<instance> - BBR standard`), `bbr-conservative`, `bbr-aggressive`, `reno` (Xray only), `brutal`.
- Hopping: `bbr-standard-hop` (`<instance> - Port hopping BBR standard`), `bbr-conservative-hop`, `bbr-aggressive-hop`, `reno-hop` (Xray only), `brutal-hop`.
- Stable IDs: `<format>:<instanceID>:<variantKey>` (for example `xray:inst-1:bbr-conservative-hop`), unique even when two instances share a display name; tags remain display-name compatible with deterministic suffixing for duplicate names.

Conditional examples:
- No bandwidth hints, no active hop: Xray 4, sing-box 3, Mihomo 3.
- `ignoreClientBandwidth=true`, active hop + hints: Xray 8, sing-box 6, Mihomo 6 (Brutal excluded).
- No active hop with hints: Xray 5, sing-box 4, Mihomo 4 (hop combinations excluded with reason).
- Random hop `15-45s`: effective metadata has `mode=random`, `min_interval_seconds=15`, `max_interval_seconds=45`; Xray interval `"15-45"`, sing-box `hop_interval: "15s"` + `hop_interval_max: "45s"`, Mihomo `hop-interval: "15-45"`.

---

## 5. Exclusions and machine-readable reasons

Diagnostics expose `excluded[].reason.code` and `reason.message`:

| Code | Meaning |
|---|---|
| `reno_unsupported_by_core` | sing-box/Mihomo Hysteria2 has no Reno selector (base and hop combinations excluded) |
| `brutal_bandwidth_not_configured` | No explicit both-sided `bandwidth_up_mbps`/`bandwidth_down_mbps` template hints |
| `brutal_ignored_by_server` | Server `ignoreClientBandwidth=true` overrides client Brutal hints |
| `port_hopping_not_active` | No active applied hopping profile; hop combinations excluded (exact base variants still emitted) |
| `obfs_required_by_server` | Server obfuscation fixed; no plaintext variant is generated |
| `ech_not_configured_on_server` | Server has no enabled ECH key material; ECH is omitted |
| `tls_fragment_inert_for_quic` | Xray/sing-box TCP/TLS fragment fields are TCP/TLS-only and inert for Hysteria2 QUIC/UDP |
| `tls_fragment_unsupported_by_core` | Mihomo Hysteria2 has no TLS fragment/record_fragment field |
| `tls_pin_unmappable_for_singbox` | sing-box v1.14.11 requires SPKI SHA-256 base64; whole-cert pin cannot be mapped → render fails closed |
| `mtls_client_certificate_required` | Server `tls.clientCA` mTLS client certs are not deliverable in subscriptions → render fails closed |

Format diagnostics mark legacy `uri`/`clash`/`singbox`/`json` as `exact_representation=false` with specific omission warnings (Gecko bounds, hop interval, ECH, BBR/Reno/Brutal variants, pins, selectors). Fragment aliases are marked `deprecated=true`, `inert_for_hysteria2=true`, `exact_representation=false`, with `fragment_alias_deprecated` and `tls_fragment_inert_for_quic` warnings; they remain importable for backward compatibility but are never recommended or auto-selected.

---

## 6. ECH server/client implementation details

- Server input (write-only key):
  ```json
  {
    "tls": {
      "ech": {
        "enabled": true,
        "public_name": "public.example.com",
        "config_id": 0,
        "max_name_length": 0,
        "aeads": ["aes-128-gcm"]
      }
    }
  }
  ```
  Omitting `key_pem` generates a fresh X25519/HKDF-SHA256 RFC 9849 key; providing `key_pem` accepts Hysteria/sing-box-compatible `ECH KEYS` (and matching `ECH CONFIGS`) PEM. `[REDACTED]` placeholders are resolved from the previous revision on update; unresolved placeholders are rejected.
- Server YAML: top-level `ech:\n  keyPath: "/etc/h2mp/instances/<name>/tls/ech-keys.pem"`; private key delivered only over authenticated Agent desired state; helper writes it atomically mode `0600` owned by CoreUID; API config metadata returns only `{enabled, public_name, max_name_length, aeads, key_pem: "[REDACTED]", key_configured}`.
- Client emission only when valid matching server ECH is present:
  - Xray: `tlsSettings.echConfigList` = base64 ECHConfigList.
  - sing-box v1.14.11: `tls.ech = {enabled: true, config: ["-----BEGIN ECH CONFIGS-----", ...]}`.
  - Mihomo: `ech-opts = {enable: true, config: "<base64 ECHConfigList>"}`.
- Diagnostics effective metadata exposes only `ech.enabled/source/config_list_configured`; no key or config value is returned in diagnostics.
- `ValidateInstanceConfig`/revision/diff redaction round-trip preserves the stored ECH key; config rollback preserves original key material.
- Actual Hysteria Core server startup with ECH key file was not executed in this environment (binary available only via WSL non-root paths and fixed `/etc/h2mp/...` cert paths); ECH key format matches Hysteria v2.14.1 source `app/internal/utils/ech*.go` and was validated structurally + via all three client validators consuming derived config lists.

---

## 7. Verification commands and results

All commands below were run after the implementation. After the implementation commit and report were prepared, the user explicitly authorized commit/push, release publication, and updating the VPS; those actions are recorded in Section 10.

| Command | Result |
|---|---|
| `go test ./... -count=1` (implementation/) | **PASS** — all packages `ok` (including `internal/core`, `internal/clientconfig`, `internal/app`, `internal/api`, `internal/agent`, `internal/helper`, `internal/web`, migrations/store) |
| `wsl -d Ubuntu-24.04 -- bash -lc "cd /mnt/d/Project/hy/implementation && CGO_ENABLED=1 /opt/go/bin/go test -race ./internal/clientconfig ./internal/core -count=1"` | **PASS** (`ok` both packages) |
| `wsl ... H2MP_XRAY_BIN=/home/x/h2mp-w2/tools/xray H2MP_SINGBOX_BIN=/home/x/h2mp-w2/tools/sing-box H2MP_MIHOMO_BIN=/home/x/h2mp-w2/tools/mihomo /opt/go/bin/go test ./internal/helper -run TestNativeConfigsWithActualCoreValidators -count=1 -v` | **PASS** — actual pinned validators accepted every generated Xray, sing-box, Mihomo and fragment-alias config across scenarios: `gecko-hopping-brutal`, `no-obfs-no-hop-no-bw`, `salamander-random-hop`, `ech-gecko-hopping-brutal`, `ignore-bandwidth-trusted-cert` |
| `wsl ... /opt/go/bin/go test ./internal/helper -count=1` | **PASS** (Linux build/helper non-root tests) |
| `npm run typecheck` (implementation/web) | **PASS** (`vue-tsc --noEmit`) |
| `npm run lint` | **PASS** (`eslint . --max-warnings=0`) |
| `npm test -- --run` | **PASS** — 6 test files / 25 tests |
| `npm run build` | **PASS** — 173 modules transformed, embedded `internal/web/dist` rebuilt |
| Targeted tests: `TestCartesianCompletenessAndUniqueness`, `TestCartesianConditionalDimensions`, `TestCartesianObfsGeckoBoundsPropagationAllCores`, `TestECHPropagationAndFailClosed`, `TestTLSPinMappingPerCoreAndFailClosed`, `TestFragmentationAliasesDeprecatedInertAndBackwardCompatible`, `TestVariantDiagnosticsNoSecretsAndRenderedTopology`, `TestMTLSClientCertificateFailsClosedAndIsDiagnosed`, `TestECHKeyGenerationValidationAndConfigList`, `TestConfigInputECHGenerateRenderRedactAndDesiredState`, `TestAdvancedVariantDiagnosticsAndNativeECHGeckoHoppingEndToEnd`, `TestWriteDesiredFilesWritesECHKeyWithPrivateMode` | **PASS** |

Actual validator versions confirmed in WSL:
- `Xray 26.12.22 (Xray, Penetrates Everything.) cb0b20e (go1.27.5 linux/amd64)`
- `sing-box version 1.14.11`
- `Mihomo Meta v1.19.36 linux amd64 with go1.26.12`

### Status table

| Area | Status |
|---|---|
| Cartesian variant generation & uniqueness | **PASS** |
| Conditional dimensions (Reno/Brutal/hopping) & exclusions/reasons | **PASS** |
| Obfuscation matching & Gecko bounds propagation | **PASS** |
| ECH server key/config/redaction/Agent/Helper path | **PASS** (unit/API/desired-state; Linux root helper opt-in test compiled/present) |
| ECH client matching emission all three cores | **PASS** (unit/API/actual validators) |
| TLS pin mapping/trusted CA/no-insecure/mTLS fail-closed | **PASS** |
| Fragment aliases deprecated/inert + backward-compatible import | **PASS** (unit/API/actual validators) |
| Web Panel/API diagnostics & no-secret redaction | **PASS** |
| Full Go test suite | **PASS** |
| Race tests (clientconfig/core) | **PASS** |
| Frontend typecheck/lint/unit/build | **PASS** |
| Actual pinned Xray/sing-box/Mihomo validators | **PASS** |
| Signed release build (standalone + agent, reproducible double build) | **PASS** |
| GitHub pre-release publication `v1.0.0-m13.9` | **PASS** (17 assets uploaded) |
| VPS upgrade to `1.0.0-m13.9` (schema 14), services/health/SPA/OpenAPI checks | **PASS** |
| Actual Hysteria Core v2.14.1 server runtime startup with ECH key file | **NOT VERIFIED** in this environment (key format matches pinned source, client validators accept derived ECH config list; existing VPS instance preserved running with existing non-ECH server config) |
| Third-party GUI import/refresh/selector/variant selection (v2rayN/Clash Verge/Hiddify/Karing/NekoBox) | **NOT VERIFIED** |
| Live data-plane DPI behavior of Gecko/hopping/Brutal/ECH | **NOT VERIFIED** (no live client traffic) |
| Starifly/Exclave GUI behavior with Hysteria2 | **NOT VERIFIED** (documented as external TLS/TCP-only) |

---

## 8. Manual acceptance steps

1. Open an instance → Config editor → enable **ECH**, provide a valid public outer SNI (e.g. `public.example.com`), save a new revision, apply; verify instance diagnostics shows ECH pass and config revisions show `key_pem: "[REDACTED]"` without private key material.
2. In Access profiles, set explicit `bandwidth_up_mbps`/`bandwidth_down_mbps`; link the ECH/Gecko/hopping-enabled instance; open the user subscription detail page.
3. On the subscription detail page verify **Variant diagnostics** shows:
   - Xray 10 / sing-box 8 / Mihomo 8 variants for hints + active hop + Brutal (or conditional lower counts with explicit exclusion reasons), each with Core, format, effective settings, compatibility/experimental warnings, and unique IDs.
   - Exact-representation warnings for legacy `uri`/`clash`/`singbox`/`json` and deprecated/inert warnings for `xray-fragment`/`singbox-full-fragment`.
   - No proxy credential, obfs password, ECH private key, or certificate pin value in diagnostics/API responses.
4. Download/render `/sub/v1/{token}/xray`, `/singbox-full`, `/mihomo`: confirm ECH config, Gecko bounds, hopping range/interval, all Cartesian variants, TLS pin types, and no insecure flags. Import into actual clients and verify handshake/data-plane behavior (outside automated scope).
5. Optionally validate configs locally with pinned binaries:
   - `xray run -test -c <single xray doc>`
   - `sing-box check -c <singbox-full config>`
   - `mihomo -t -f <mihomo config>`
6. Confirm legacy fragment alias URLs still return 200/importable configs but are labelled deprecated/inert and never selected by default/recommendations.
7. Verify server mTLS (`tls.client_ca_pem`) configuration fails subscription rendering closed and diagnostics reports `mtls_client_certificate_required`.

---

## 9. Remaining limitations / blockers

- ECH server runtime startup with the pinned Hysteria binary was not executed against the fixed `/etc/h2mp/...` path layout in this non-root Windows/WSL test environment; key/config structure matches pinned Hysteria source and client validators.
- mTLS client certificates/keys are not stored/delivered in H2MP subscription state; server `tls.clientCA` intentionally fails closed for subscription rendering with machine-readable diagnostics.
- Legacy minimal formats (`uri`, `clash`, `singbox`, `json`) cannot represent full advanced settings/variants; exact-representation warnings are exposed instead of falsely claiming parity.
- Starifly/Exclave/ByeDPI are external Android GUI tools and cannot be embedded; Gecko is H2MP's server-matched QUIC-native experimental alternative.
- Third-party GUI import UX and real network DPI/data-plane behavior remain manual/NOT VERIFIED.
- No schema migration was added (not needed); existing schema version 14 and forward-only migration guarantees are preserved.

---

## 10. Release publication and VPS update (authorized follow-up)

User explicitly authorized commit/push, publishing a release, and updating the server after implementation, using the stored credentials/token directly.

### 10.1 Git and release

- Implementation commit: `12a04f6e2a2e3940d53997daa777d51942d40752` — pushed to `origin master`.
- Installer version-bump commit: `fe7e8034eed1f84f3574d809efe6782e0b252f8b` — `install.sh` now targets `1.0.0-m13.9`; pushed to `origin master`.
- Release tag: `v1.0.0-m13.9` (points to `fe7e8034eed1f84f3574d809efe6782e0b252f8b`).
- GitHub pre-release: `https://github.com/AhmadGolbooee/h2mp/releases/tag/v1.0.0-m13.9` — 17 uploaded assets.
- Build: clean local clone in WSL (`release-src-m139`), two independent builds (`dist-m139-a`, `dist-m139-b`), `REPRODUCIBLE`, all verify/checksum/content-separation checks exit 0, version/commit/date `1.0.0-m13.9` / `fe7e803...` / `2026-12-26T01:25:51Z`, pinned Core `v2.14.1` hash `a6890bfd...53db2` size `25313440`.

Release checksums (`release-assets.sha256` staged at `D:\Project\hy\dist\release-assets-m13.9`):
- Standalone tar: `836672c995931900057c8612bbfc4e38cab637c4e03c48773e935e18bcb42fb8` (45,891,662 bytes)
- Agent tar: `740aef64226e2c5213e3b1841721ed27f17a14d0f207d448b529369866081be8` (36,623,794 bytes)
- Standalone manifest: `4d1c824766aab205a2687bf5cd8533588d6266c7cdd017fd25a8af653752f7d1`; signature `9111143b8d6a8b33df3abe8f4934a80993971da4aa5953d89954a64a7f6b8670`
- Agent manifest: `648f1d64a3be3f0294325688be6b498bcc287b56fca61ac45e675e952b3bc693`; signature `97c7f8ccafe5b251ebb725aece2de1fbe926ebc6f423ffea911f15cda54bb223`
- `install.sh`: `4203bf08a0a6d43d916f75f8082a9cac71f3096496ef677d5ad9127c42e2d858`

### 10.2 VPS update (`185.230.137.46` / `panel.jol.mom`)

- Pre-state: `1.0.0-m13.7`, schema 13, all services + `h2mp-instance@edge` active, local/public health 200, Core `v2.14.1` UDP `*:443` running.
- VPS downloaded the exact GitHub Release standalone tarball, verified SHA-256 `836672...42fb8`, verified signature with `/root/trusted-release-m13.4.pub`, then upgraded with the **new bundle helper**:
  `"/root/h2mp-1.0.0-m13.9-linux-amd64/bin/h2mp-helper" upgrade --bundle /root/h2mp-1.0.0-m13.9-linux-amd64 --public-key /root/trusted-release-m13.4.pub --confirm --mode standalone --json`
- Result: `upgraded 1.0.0-m13.7 -> 1.0.0-m13.9 (schema 14)`, pre-upgrade backup `/var/lib/h2mp/backups/pre-upgrade-1.0.0-m13.7-20261226T013301Z.h2mpbak`, `services_started: true`, Core hash unchanged `a6890bfd...53db2`.
- Post-state: `h2mp-server`, `h2mp-agent`, `h2mp-authd`, `h2mp-helper`, `h2mp-instance@edge` all `active`; `h2mp-server version` and `h2mp-wizard version` = `1.0.0-m13.9`; `install.json` = version `1.0.0-m13.9`, schema 14; SQLite `schema_migrations` max 14, `installation_row=(14, '1.0.0-m13.9')`, `PRAGMA integrity_check=ok`; local/public `/healthz` = 200; listener set preserved (UDP `*:443`, loopback stats `127.0.0.1:29031`, TCP `*:443`/`*:80`/`*:8443`); `h2mp-helper doctor --json` `ok: true`; OpenAPI exposes `/api/v1/subscriptions/{id}/diagnostics`; embedded SPA serves rebuilt `SubscriptionDetailView-ukccc-Ou.js` containing `Variant diagnostics` and `InstanceDetailView-Q66MCE-M.js` containing ECH editor UI.
- Existing VPS instance config was preserved (no server config mutation was performed by this deployment; ECH/advanced settings remain available in the editor for future revisions).

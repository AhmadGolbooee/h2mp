# Post-Report Live Subscription Fix Report

Date: 2026-12-26  
Project: H2MP (`D:\Project\hy`)  
Scope: all changes and verification performed **after** the previous implementation report (`research/advanced-variant-generation-implementation-report.md`, last updated at commit `eb3abb7`).

No application code was changed in this phase. No release rebuild or server binary upgrade was performed in this phase; the server remains `1.0.0-m13.9` (schema 14), commit `fe7e8034eed1f84f3574d809efe6782e0b252f8b`.

---

## 1. Starting state (live subscription audit)

A live subscription on `panel.jol.mom` was inspected through its public native endpoints:

- `xray`: 4 variants (BBR standard/conservative/aggressive + Reno) + 1 aggregate config = 5 JSON documents.
- `singbox-full`: 3 variants (BBR standard/conservative/aggressive).
- `mihomo`: 3 variants (BBR standard/conservative/aggressive).

Root-cause inspection (authenticated admin API, non-secret fields only) showed:

- Instance `edge` (`01a2ad8c-43bd-7c21-ae49-ee1859e34618`): running, `ignore_client_bandwidth=false`, `tls.sni_guard=strict`, SANs `["panel.jol.mom"]`, no `clientCA`, no ECH, `obfs.type=salamander` (password redacted), no congestion/bandwidth override (server default BBR standard).
- Default access profile (`01a2ad8c-43cb-7a01-81a2-8b09706e8185`), version 2: template had `name/server/sni/alpn` only, **no `bandwidth_up_mbps` / `bandwidth_down_mbps`** → Brutal dimension excluded with `brutal_bandwidth_not_configured`.
- `hopping_profiles`: empty → hopping dimension excluded with `port_hopping_not_active`.
- Existing firewall rules: six `wizard-web` TCP accept rules for 80/443/8443 (duplicated historical entries); port allocations included TCP `20000` adapter only. Firewall plan had `desired_rules=6`, `actual_known=true`, `drift=false`.

Therefore the generator correctly emitted only the base Cartesian combinations under the then-current server/profile state (not a code defect).

---

## 2. Live server data/configuration changes (no code edits)

All changes were made through the authenticated H2MP admin API on the live VPS (`185.230.137.46`, `panel.jol.mom`). No source files, migrations, or binaries were modified.

### 2.1 Access profile template — enabled explicit Brutal hints

- Profile: `Default` (`01a2ad8c-43cb-7a01-81a2-8b09706e8185`), default profile.
- `PATCH /api/v1/access-profiles/{id}` with `If-Match: "2"` → HTTP 200, profile version now **3**.
- Preserved existing template fields (`name=edge`, `server=panel.jol.mom`, `sni=panel.jol.mom`, `alpn=["h3"]`) and all small subscription formats.
- Added:
  - `bandwidth_up_mbps: 100`
  - `bandwidth_down_mbps: 100`
- Effective result: Brutal dimension now valid because template supplies both explicit rates and server `ignoreClientBandwidth=false`.

### 2.2 Hopping profile — created, applied and firewall redirect active

- Created hopping profile via `POST /api/v1/hopping-profiles` (HTTP 201):
  - ID: `01a2b01d-03eb-7d48-a03f-49d8cae632b1`
  - Name: `auto-hop`
  - Instance: `edge` (`01a2ad8c-43bd-7c21-ae49-ee1859e34618`)
  - Protocol: `udp`
  - Port range: `21000-21010` (11 ports; base port 443 not inside range)
  - Interval: `fixed`, `30s`
  - Enabled: `true`
- Applied via `POST /api/v1/hopping-profiles/{id}/apply` with `{"confirm":true}` → HTTP 202:
  - Operation ID: `01a2b01d-057e-7d27-88b5-16bcbadb831f`
  - Polled operation status: `succeeded`, no error code/message.
- Final hopping profile state from DB/API:
  - `enabled=1`, `status=active`, `applied_at=2026-12-26T02:10:21.829971140Z`, `last_error=null`.
- Managed firewall/port state after apply:
  - New firewall rule: `rule_group=hopping`, `protocol=udp`, `port_start=21000`, `port_end=21010`, `action=redirect`, `redirect_to_port=443`, `enabled=1`.
  - New active port allocation: `protocol=udp`, `21000-21010`, `purpose=hopping`, `status=active`.
  - Existing six `wizard-web` TCP accept rules preserved unchanged; existing TCP `20000` adapter allocation preserved.

### 2.3 Instance/server config left unchanged

- No new config revision was created for instance `edge`.
- Still active: generation 4, running.
- Still `ignoreClientBandwidth=false`, `obfs.type=salamander`, no ECH, no mTLS client CA, no server bandwidth limit override.
- Explicit server-authoritative settings remain fixed and matched by all generated client variants:
  - Obfuscation: Salamander (password shared server-side; redacted in API).
  - TLS: SNI/ALPN/certificate trust as instance config.
  - ECH: disabled (no server ECH key; client variants omit ECH with reason `ech_not_configured_on_server`).
  - Hopping: UDP `21000-21010`, fixed `30s`.

---

## 3. Live subscription verification after fix

The same public subscription endpoints were fetched again and parsed (no substitution; live response):

| Core / format | Live result | Breakdown |
|---|---:|---|
| `xray` | **10 variants + 1 aggregate = 11 JSON documents** | BBR standard ×2 (base/hop), BBR conservative ×2, BBR aggressive ×2, Reno ×2, Brutal ×2 |
| `singbox-full` | **8 Hysteria2 outbounds** | BBR standard/conservative/aggressive × base/hop (6) + Brutal × base/hop (2) |
| `mihomo` | **8 Hysteria2 proxies** | BBR standard/conservative/aggressive × base/hop (6) + Brutal × base/hop (2) |

Additional live checks:
- All Xray variants have `finalmask.udp` Salamander mask matching the server; no plaintext or non-matching obfs variant was produced.
- Hopping present in every core: Xray `udphop` masks with range `21000-21010` and interval `30`; sing-box `server_ports` + `hop_interval`; Mihomo `ports: "21000-21010"` + `hop-interval: 30`.
- Brutal present in every core: Xray `brutalUp/brutalDown` `100 mbps`; sing-box `up_mbps/down_mbps` `100`; Mihomo `up/down` `"100 Mbps"`.
- Xray variants include Reno only for Xray; sing-box/Mihomo do not advertise unsupported Reno (diagnostics exclusion reason `reno_unsupported_by_core`).
- Fragment aliases `xray-fragment` / `singbox-full-fragment` remain importable deprecated/inert compatibility aliases, not additional effective variants.
- No code changes were required to produce these counts; the existing `1.0.0-m13.9` generator followed the updated profile/hopping state.

---

## 4. Repository state after this work

- HEAD after previous report: `eb3abb7edf9f632b1fc32b00cb8d86fae90712fa` (only change after release commit was `research/advanced-variant-generation-implementation-report.md`).
- No application source/binary/frontend/migration changes were made after that report.
- Latest published release remains `v1.0.0-m13.9`:
  - Source commit `fe7e8034eed1f84f3574d809efe6782e0b252f8b`
  - Build date `2026-12-26T01:25:51Z`
  - URL `https://github.com/AhmadGolbooee/h2mp/releases/tag/v1.0.0-m13.9`
- Live VPS remains:
  - H2MP `1.0.0-m13.9`, schema 14, SQLite integrity `ok`, installation row `(14, '1.0.0-m13.9')`
  - Services active: `h2mp-server`, `h2mp-agent`, `h2mp-authd`, `h2mp-helper`, `h2mp-instance@edge`
  - Local/public health 200; doctor `ok: true`; OpenAPI diagnostics route and rebuilt SPA diagnostics/ECH chunks served live.
- Pre-existing unrelated local files remain untouched:
  - Modified: `architecture/implementation/gate-matrix.md`
  - Untracked: `h2mp-acc-rootfs.tar`, `research/independent-full-project-audit.md`

---

## 5. Why not every parameter was permuted

- Obfuscation type/password is server-authoritative: Hysteria2 server `obfs.type=salamander` only accepts matching Salamander clients. Generating Gecko/none variants for the same instance would produce non-working combinations; research requirements therefore match server obfs and expose incompatible alternatives only as excluded reasons.
- ECH requires matching server ECH key material and is not enabled on the live instance; emitting ECH clients without server ECH would fail closed.
- TLS/SNI/ALPN/CA/pin/mTLS, server `ignoreClientBandwidth`, and hopping range/interval are server-authoritative and fixed per instance.
- Client-side tuning knobs such as QUIC windows, idle timeout, keepalive, MTU, cwnd, Chrome parrot/uTLS fingerprint and arbitrary Brutal rates are either core-dependent or unbounded; they were intentionally not auto-permuted in the approved implementation. Adding a finite preset list for these would require an explicit code change and is outside this no-code server-data fix.
- All valid Cartesian combinations of the implemented dimensions (congestion/profile × base/hop hopping) are now generated automatically for this subscription: **10 / 8 / 8** per instance (plus one Xray aggregate config).

---

## 6. Status summary

| Item | Status |
|---|---|
| Code changes after last report | **NONE** |
| Live profile Brutal hints (100/100 Mbps) | **PASS** (profile v3) |
| Live hopping profile created/applied | **PASS** (`auto-hop`, UDP `21000-21010`, fixed 30s, active) |
| Firewall redirect UDP `21000-21010` → `443` | **PASS** (managed `hopping` rule, active allocation) |
| Live subscription Cartesian counts | **PASS** (Xray 10+1, sing-box 8, Mihomo 8) |
| Instance config unchanged | **PASS** (gen 4 running, Salamander, no ECH/mTLS) |
| Release re-build/re-publish in this phase | **NOT NEEDED** (no code changes; `v1.0.0-m13.9` remains latest) |
| Actual ECH server startup on VPS | **NOT VERIFIED** (ECH not enabled on live instance) |
| Real-network data-plane speed test of BBR vs Brutal variants | **NOT VERIFIED** |

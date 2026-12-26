# M14 Post-Deployment Remediation Report

Date: 2026-12-27 (UTC)  
Target: H2MP live VPS `31.15.17.226`, panel `https://wze06.qutb.ir/`, apex `qutb.ir`  
Build: `1.0.0-m14`, commit `d22aba6bfd75f1b215343fe003d2d7ae29603c4c`, schema 16  
Core: pinned Hysteria Core `v2.14.1`, commit `9e099131c474a699d2c310bab676d0d717c497f0`, SHA-256 `a6890bfd5daacd4ff253e30a7ae942e418045f6b118aa861763be82b87a53db2` (unchanged)  
Local repository: `D:\Project\hy`, branch `master`; no tag/release/push was performed.

## 1. Executive Summary

The M14 post-deployment remediation is complete except for owner-run GUI acceptance and live backup cutover:

- Arbitrary UDP Port Sets were implemented end-to-end, migrated to schema 16, deployed, and validated with all 18 candidate ports in the final Port Set.
- Port Hopping and Brutal are active and verified live with real client traffic.
- All subscription formats were retrieved publicly and validated with real pinned `xray`, `sing-box`, and `mihomo` binaries; real data-plane client tests passed for URI, sing-box, Xray, and Mihomo.
- A live-discovered startup defect was fixed: `h2mp-helper` retagged the shared `/run/h2mp` directory to group `h2mp-agent`, preventing `h2mp-authd` from reaching the CP Unix socket and causing limited subscriptions to fail closed in offline mode. Fixed in commit `d22aba6`; live limited-subscription decisions now use CP atomically and return `connection_limit_reached`.
- Connection limits were verified live for limit 1 and limit 2, including abrupt packet-drop interruption, slot release, recovery, and cross-Interface enforcement across two live Interfaces.
- A full VPS reboot restored the nftables firewall from the helper desired-state file, preserved schema 16, services, subscriptions, limits, Gecko/Brutal/hopping, and data-plane connectivity.
- A fresh post-deployment encrypted backup was created, verified, previewed, restored into an isolated workspace, and compared against live data. Live cutover was not attempted because no explicitly approved maintenance window exists; live cutover is reported `BLOCKED`.
- Final regression, race, security, and secret scans passed; temporary secrets and test backup artifacts were removed and the original owner password hash was restored.

## 2. Code Changes Deployed

| Commit | Change |
|---|---|
| `7f64dc2` | Arbitrary UDP Port Set parsing/normalization and schema 16 migration in SQLite and PostgreSQL; loopback-safe redirects using `iifname != "lo"`; helper desired-firewall persistence and boot restore; subscription renderers/UI for port sets; migration/domain/renderer tests. |
| `a7619d9` | Fixed live-discovered client compatibility issues: Xray FinalMask order is `salamander` then `udphop` (Xray reverses internally); Xray direct DNS bootstrap uses special address `localhost`; Mihomo adds `proxy-server-nameserver: [system://]`; server startup synchronizes the persisted `installation` row schema/version. |
| `d22aba6` | Fixed helper runtime-directory regression: added `--socket-dir-group` support, only set directory group when creating a missing directory, never retag existing shared `/run/h2mp`, ordered helper after `h2mp-server`, and added a Linux regression test. This restored authd CP socket access and live concurrent-limit enforcement. |

## 3. Build, Deployment, and Persistence

- Built twice from a clean clone of commit `d22aba6`; both builds produced identical SHA-256 sums (`REPRODUCIBLE: 0 differences`).
- Deployed binary SHA-256 values:
  - `h2mp` `64d7b83ff878fcbacccf873226537ca110aa04e6f9529741febd47bd9b9bdef6`
  - `h2mp-server` `c888f19fe5169c9cc1a6ef1b76e7b4f2e7af202016216773fa1dea5fda636440`
  - `h2mp-agent` `3c1c2fe833be9f6dedc374418d346068d2526b490d3fe76b63677ff3e70cfcb7`
  - `h2mp-helper` `66cef64074c97e73898cb1ef54c7bc9fd5198c947638aed1b9441ee4e65d7d3e`
  - `h2mp-authd` `e6a9b9fd951cbb211493e38a7c5b60956debb7a905255e1ff0350cd1805a216f`
  - `h2mp-wizard` `2f7a35d2ab404add9aaf6582cb25f5a7ddc8783b5c7fc31be9163d0e418c951a`
- Live `/usr/local/lib/h2mp/h2mp version --json` reported version `1.0.0-m14`, commit `d22aba6bfd75f1b215343fe003d2d7ae29603c4c`, build date `2026-12-26T19:53:11Z`, dirty `false`.
- Schema migrated 15 → 16. Live queries reported `schema_migrations max(version)=16` and `installation=(16, '1.0.0-m14')`.
- `/var/lib/h2mp/install.json` records commit `d22aba6...`, build date `2026-12-26T19:53:11Z`, schema 16.
- Services active after deployment and after reboot: `h2mp-helper`, `h2mp-server`, `h2mp-agent`, `h2mp-authd`, `h2mp-instance@edge`.
- `/run/h2mp` is `h2mp:h2mp` mode `0750`; authd traversal of `/run/h2mp/authd.sock` verified as UID `h2mp-authd`.
- Existing apex `qutb.ir`, panel `wze06.qutb.ir`, existing TLS certificates, users, subscriptions, tokens, and unrelated untracked files were preserved.

## 4. Port Set and 18-Port Validation

Final active hopping profile `edge-all-ports` (profile ID `01a2b3bd-37be-7f3a-b30d-9fa9798cf1df`, version 5, status `active`, fixed interval 10 s):

```text
53,80,123,443,500,2052-2053,2082-2083,2086-2087,2095-2096,3478,4500,8080,8443,8880
```

Live nftables had 13 redirect rules covering all 18 ports, each using `iifname != "lo" udp dport <set> redirect to :443`; the desired firewall file `/var/lib/h2mp/helper/firewall/desired.json` existed with mode `0600` and matching rules.

Automated per-port validation used the official Hysteria client from the WSL test path against real VPS traffic (ping `pong`, 32,768-byte download, 15,360-byte upload):

| Port | Result | Automated Evidence / Note |
|---:|---|---|
| 443 | PASS | ping `pong`; download 32768; upload 15360 |
| 8443 | PASS | ping `pong`; download 32768; upload 15360 |
| 2053 | PASS | ping `pong`; download 32768; upload 15360 |
| 2083 | PASS | ping `pong`; download 32768; upload 15360 |
| 2087 | PASS | ping `pong`; download 32768; upload 15360 |
| 2096 | PASS | ping `pong`; download 32768; upload 15360 |
| 80 | PASS | ping `pong`; download 32768; upload 15360 |
| 8080 | PASS | ping `pong`; download 32768; upload 15360 |
| 8880 | PASS | ping `pong`; download 32768; upload 15360 |
| 2052 | PASS | ping `pong`; download 32768; upload 15360 |
| 2082 | PASS | ping `pong`; download 32768; upload 15360 |
| 2086 | PASS | ping `pong`; download 32768; upload 15360 |
| 2095 | PASS | ping `pong`; download 32768; upload 15360 |
| 53 | FAIL | Automated client from WSL timed out (`connect error: timeout: no recent network activity`); earlier packet probe saw zero UDP/53 packets reach VPS prerouting while UDP/123 reached 5/5, attributed to test path/provider filtering. Owner-manual evidence is separate below. |
| 123 | PASS | ping `pong`; download 32768; upload 15360 |
| 3478 | PASS | ping `pong`; download 32768; upload 15360 |
| 500 | PASS | ping `pong`; download 32768; upload 15360 |
| 4500 | PASS | ping `pong`; download 32768; upload 15360 |

Owner-manual evidence (separate from the automated matrix): the owner reported manually testing all ports one by one and that all worked, including port 53. Based on that separate evidence, port 53 was restored into the final active Port Set and remains active in nftables, desired firewall state, allocations, and subscription rendering. The automated path for port 53 remains `FAIL` above and is not relabeled as an automated PASS.

Additional hopping checks:
- Hopping movement test before reboot: `2096 → 80 → 2082 → 3478 → 2052`, 54/54 pings, 4 downloads.
- Post-reboot live clients using hopping and Brutal passed (see sections 6 and 7).

## 5. Brutal Activation

- Server materialized config: Gecko obfuscation `512–1200`, `congestion: bbr/standard`, `bandwidth.up: 30 mbps`, `bandwidth.down: 20 mbps`, `ignoreClientBandwidth: false`; loss compensation not disabled.
- Default access profile template: bandwidth hints `bandwidth_up_mbps=20`, `bandwidth_down_mbps=30`.
- Core log evidence: Brutal connection `tx=3750000` bytes/s (30 Mbps), BBR connection `tx=0`.
- Measurements on the test path:
  - BBR post-config: ~36.14 Mbps down / 20.71 Mbps up, average latency 395.68 ms, CPU 8.5%.
  - Brutal: ~24.45 Mbps down / 11.93 Mbps up, average latency 629.25 ms, CPU 8.1%.
- Brutal + Port Hopping combined test: 3 hops (`2096, 2052, 3478`), 31/31 pings, 4 × 1 MiB downloads, server `tx=3750000`.
- Post-reboot live `singbox-full-brutal-hop`, Xray hopping/Brutal, and Mihomo full client tests passed.

## 6. Subscription Formats and Client Data Plane

Public retrieval of all 9 formats returned HTTP 200 with apex `qutb.ir`, no panel host, Gecko representation, port-set syntax, ETag present, no insecure flags:

- `uri`, `clash`, `singbox`, `json`, `xray`, `xray-fragment`, `singbox-full`, `singbox-full-fragment`, `mihomo`

Validation with real pinned binaries:

- Xray: 22 live documents passed (`xray` 11 + `xray-fragment` 11).
- sing-box: live full and full-fragment configs passed `sing-box check`.
- Mihomo: live full config passed `mihomo test`.

Live data-plane tests (post-reboot, against real target server through VPS):

- URI: PASS, ping `pong`, download 65536.
- `singbox-full` Brutal + hopping: PASS, download 65536.
- Legacy `singbox`: PASS, download 65536.
- Xray (including hopping/Brutal outbound): PASS, download 65536.
- Mihomo full: PASS, download 65536.
- Mihomo legacy: PASS, download 65536.

## 7. Reboot and Restart Recovery

- Full VPS reboot changed boot ID to `3d3f6b0f-67d3-491d-b86f-ad850eca670a`.
- After reboot, all five fixed services were active; `/run/h2mp` remained `h2mp:h2mp 0750`; helper did not retag the directory.
- The helper restored `inet h2mp` from `/var/lib/h2mp/helper/firewall/desired.json`: 13 redirect rules, all `iifname != "lo"`, covering all 18 ports including 53.
- Schema 16, installation `(16, '1.0.0-m14')`, hopping profile `edge-all-ports` with the 18-port set and 10 s interval all persisted.
- Public subscription retrieval and pinned validators passed after reboot; live URI/sing-box/Xray/Mihomo data-plane tests passed after reboot.
- Explicit `systemctl restart h2mp-agent.service` and `systemctl restart h2mp-instance@edge.service` left all services active, firewall intact, and live URI traffic PASS.
- Loopback DNS check: `qutb.ir` and `example.com` resolved normally; only systemd-resolved loopback listeners were on port 53, and the VPS `inet h2mp` table redirected external UDP/53 with `iifname != "lo"`.

## 8. Concurrent Connection Limits and Lease Lifecycle

### 8.1 Regression found and fixed

Before commit `d22aba6`, limited subscriptions were denied with `connection_limit_authority_unavailable`. Root cause: helper retagged `/run/h2mp` group to `h2mp-agent`, so `h2mp-authd` could not traverse to `/run/h2mp/authd.sock`; authd fell back to offline snapshot policy, which intentionally fails closed for limited subscriptions. After fix, direct CP decision probes returned HTTP 200 with `allow: true` and real connection reservations; live limit decisions returned `connection_limit_reached` with active/limit metadata.

### 8.2 Limit 1: abrupt interruption, release, and recovery

Environment: real official Hysteria client via WSL; VPS packet-drop fault via temporary `inet camp_fault` nftables rule dropping inbound UDP/443 from the client IP; API reservation state and `/monitoring/live` sampled with UTC timestamps.

- Baseline: client connected and traffic worked; active connections `1` (limit `1`); live user sessions `1`.
- Second client while active: forwarder not ready, ping denied; no second reservation.
- Fault added: `2026-12-26T19:57:15.877025Z`.
- During fault: active stayed `1` at 5 s, 12 s, and 20 s (no false release while Core considered the session alive).
- Released after fault: `2026-12-26T19:57:50.411576Z` (≈31.9 s after fault), reservation status `released`, reason `online_disconnect` (`released_at=2026-12-26T19:57:48.778799476Z`); live sessions `0`.
- Fault removed: `2026-12-26T19:57:51.438340Z`.
- Recovery client connected and passed ping/download; active `1` at `2026-12-26T19:58:02.843942Z`.
- Clean disconnect released slot: active `0` at `2026-12-26T19:58:15.819191Z`.

### 8.3 Limit 2: two devices and cross-Interface enforcement

Environment: temporary second Interface `edgetmp2` on UDP 4445 linked with `edge` (443) in a temporary access profile; real `sing-box` clients via WSL.

- Two devices allowed: active `2` (limit `2`), sessions split `edge=1`, `edgetmp2=1`.
- Third device on `edge:443`: HTTP `502` through client, denied; active remained `2` and sessions remained `2`.
- Audit evidence combined: authd event `reason=connection_limit_reached` for the test user and CP event `limit=2`, `active_connections=2`, `source=auth_decision`.
- Disconnecting the second Interface client released one slot after 9.6 s: active `1`.
- Reconnecting a client via `edge` succeeded (HTTP 200), active returned to `2` with both sessions on `edge`.
- Cleanup released all slots after 36.2 s: active `0`.
- Temporary cross-Interface instance was stopped/decommissioned; temporary user and subscription were deleted/revoked. Decommissioned inventory history and the test access profile remain recorded by the API's soft-delete/decommission semantics, but are inactive and not listening.

## 9. Backup, Isolated Restore, Rollback, and Cutover Decision

Fresh post-deployment backup:

- Backup ID `01a2b420-4c97-7c7d-9c8d-3752125940da`, scope `control_plane`, status `completed`, schema 16, size 21,230,053 bytes.
- Verification with correct recovery key: HTTP 200, `verified: true`, no errors.
- Negative verification with wrong key: HTTP 200, `verified: false`.
- Restore preview: HTTP 200, `compatible: true`, `key_verified: true`, schema 16.
- Isolated restore: HTTP 200, `status: succeeded`, `integrity_ok: true`, `live_cutover: false`, schema 16, workspace file `01a2b420-5d31-7265-b983-58fc2069ae8e.db` mode `0600`.
- Isolated restore vs live comparison:
  - schema: live 16 / restore 16
  - installation: live `(16, 1.0.0-m14)` / restore `(16, 1.0.0-m14)`
  - users: live 7 (4 active) / restore 7 (4 active)
  - subscriptions: live 7 (4 active) / restore 7 (4 active)
  - instances: same set (`edge` running; decommissioned test entries preserved)
  - hopping profile: same active profile, port set, 10 s interval
  - profiles and credentials: same
  - audit events: live 487 / restore 484 (expected additional live audit events after the backup snapshot)
- Live data remained intact; live cutover was `false`.

Rollback procedure prepared (not executed against live DB because no maintenance window was approved):

1. Create/verify a fresh backup with operator-held recovery key (`backup create`, `backup verify`, `backup preview`).
2. For isolated verification, use `backup restore --confirm "RESTORE <id>"` and compare key tables; live DB is not overwritten.
3. For an approved maintenance window only: stop `h2mp-instance@<name>`, `h2mp-agent`, `h2mp-helper`, `h2mp-server`, `h2mp-authd`; confirm `/run/h2mp/agent.sock` is absent; run offline `h2mp --yes --output json restore --backup <archive> --db /var/lib/h2mp/h2mp.db --master-key /var/lib/h2mp/master.key --recovery-key-env H2MP_RECOVERY_KEY`; retain the preserved pre-restore DB; restart units in order authd → server → helper → agent → instances; re-materialize instance configuration/authd state if required; verify health, subscriptions, firewall, and real client traffic.
4. If rollback fails, restore the preserved pre-restore DB and restart units; do not delete the verified backup until acceptance completes.

Live offline restore cutover result: `BLOCKED` — no explicitly approved maintenance window; live DB was never overwritten. Test backup archives, restore workspace, and temporary recovery keys were removed during cleanup after evidence collection.

## 10. Regression, Race, Security, and Secret Checks

- `go vet ./...` passed.
- Full Go test suite with PostgreSQL 16 test DSN passed (`go test -count=1 -p 1 ./...`), including SQLite/PostgreSQL stores, M16 migration tests, app, API, authd, helper, server, clientconfig, backup, pgbackup, and CLI packages.
- Targeted race tests passed for `internal/domain`, `internal/store/sqlite`, `internal/app`, `internal/api`, `internal/authd`, `internal/helper`, `internal/server`, `internal/clientconfig` (`go test -race -count=1 ...`).
- Frontend passed `npm run typecheck`, `npm run lint`, Vitest (`7 files / 26 tests`), and production build.
- Diff secret scan over `4f6f86e..HEAD`: no recovery keys, subscription tokens, private keys, or embedded auth userinfo in changed source. The only pattern hit was the non-secret UI label `private_key` in a built frontend asset.
- Working tree remains clean except the two pre-existing untracked files: `h2mp-acc-rootfs.tar` and `research/m14-live-vps-acceptance-report.md`.
- Cleanup completed: temporary target servers/scripts/logs removed; temporary deployment/backup directories removed; temporary backup archives and restore workspace removed; 93 curl API sessions revoked; original owner password hash restored from `/root/camp-owner-hash.bak`; temporary admin password now rejected with HTTP 401; remaining admin sessions are the owner browser session and wizard session; temporary local secret/key/password files deleted.

## 11. Owner-Run GUI Client Acceptance (NOT VERIFIED)

GUI client acceptance remains owner-run and is not marked PASS until the owner reports results. Prepared checklist:

- [ ] Import each subscription format from the panel Subscriptions page (URI, Clash/Mihomo, sing-box full, Xray, Mihomo) using an owner-controlled client.
- [ ] Confirm server/SNI is `qutb.ir` (no panel hostname) and Gecko obfuscation works.
- [ ] Confirm normal connection, ping, and download through each GUI client.
- [ ] Confirm Port Hopping moves across ports and traffic survives interval changes.
- [ ] Confirm Brutal bandwidth settings are accepted by the GUI client where supported.
- [ ] Confirm all 18 ports, including UDP 53, with the owner's client/network path; record exact client version, OS, network, timestamp, and result.
- [ ] Confirm the owner's existing users/subscriptions/tokens still work.

## 12. Residual Notes

- Automated port 53 result is `FAIL` on the WSL test path; owner-manual evidence reports port 53 works. Port 53 remains in the final active Port Set.
- Live backup cutover is `BLOCKED` pending an explicitly approved maintenance window.
- Temporary test fixtures created during remediation: decommissioned instances `edgetmp`, `edgetmp2` and test access profiles `m14limitxtest`, `m14multi` remain in history because API decommission/soft-delete preserves records; none are active or listening. Existing active users/subscriptions were preserved.
- Live deployed build remains `1.0.0-m14` with commit metadata `d22aba6...`; the authorized follow-up release is `1.0.0-m14.1` from source commit `26c72bc...` (same remediation code plus release/installer/docs metadata).

## 13. Release Publication Evidence (`1.0.0-m14.1`)

Authorized follow-up: commits through `26c72bc` (`7f64dc2`, `a7619d9`, `d22aba6`, `b693ad0`, `26c72bc`) were pushed to `origin master`, tagged, built reproducibly from a clean clone of the pushed commit, and published as a GitHub pre-release.

- **Source commit:** `26c72bcd93702cdc968e6da73891e9d9949ac341` (`chore: prepare 1.0.0-m14.1 remediation release`), pushed to `origin master`.
- **Release tag:** annotated tag `v1.0.0-m14.1` (tag object `961528acb0fbbb56dd8ca55451fd15b35f1309e0` → commit `26c72bcd93702cdc968e6da73891e9d9949ac341`), pushed to `origin`.
- **GitHub pre-release:** <https://github.com/AhmadGolbooee/h2mp/releases/tag/v1.0.0-m14.1> (release ID `498899321`; `draft=false`, `prerelease=true`; 17 uploaded assets).
- **Build:** clean WSL clone of the pushed commit, build date `2026-12-26T21:35:36Z`, `version=1.0.0-m14.1`, `dirty=false`, Go `1.27.5`, pinned Hysteria Core `v2.14.1` SHA-256 `a6890bfd...53db2` / size `25313440`; two independent builds for standalone and agent channels matched with 0 differences.
- **Verification:** local `release-tool verify` PASS for both channels (standalone 16 artifacts, agent 14 artifacts); `sha256sum -c SHA256SUMS` PASS both channels; standalone downloaded bundle `h2mp update verify --bundle . --public-key public.key` PASS; agent bundle `release-tool verify` PASS and correctly excludes `h2mp-server` binary/unit; public downloads of both tarballs, `public.key`, `install.sh`, and all listed assets matched `release-assets.sha256`; remote API asset list has 17 uploaded assets with GitHub digests matching local SHA-256 values.
- **Signing identity:** existing campaign Ed25519 public key raw hex `61032763929db2c40dd12613105d6db9d4a5caf5745c6773d8b65c39552cffb6`, fingerprint `SHA256:1dd7bfede061f3f126290d656d5341b4caf78f642104846094be6cd24d74b147`; `public.key` SHA-256 `691a87060db3fb39a7b01bb90eabdc977ad5214a2b3a388e084e98e97b5ff9b5`; private key material was never committed or logged. Production signing ceremony remains owner-controlled.
- **Key release asset SHA-256 values:**

| Artifact | SHA-256 |
|---|---|
| `h2mp-1.0.0-m14.1-linux-amd64.tar.gz` | `2db5717986016e0fe4bcb951f070cc157bea47e4e689d4a13843c74a0b04d75d` |
| `h2mp-agent-1.0.0-m14.1-linux-amd64.tar.gz` | `265cdd71b68719a28f033659561a2988d1b31273a878710e2ce38cbd65b745ee` |
| standalone `manifest.json` / `manifest.sig` | `91fb1a2751f38d09dcd95a7c2aece0ad6c0616ddd40a4ce58651708055413686` / `d7ae821d384164353058be195064263f79f060c4d04482c1b0bd07d74a9d33cd` |
| agent `manifest.json` / `manifest.sig` | `277d982aacf3ce5f5ca64863a444cce6eb2ee530daf80f9eaa7eced6c68747b4` / `54281c209baa9eaeb0884225e1ed1683b903bb3b838dce2a4898241d1d5f6d6c` |
| `install.sh` / `public.key` / `release-assets.sha256` | `fc8240714aa271b17a595a0f5b3af5c256d124718e133a154bfa3e927d3cd2d2` / `691a87060db3fb39a7b01bb90eabdc977ad5214a2b3a388e084e98e97b5ff9b5` / `6923231457b0880fd7cc763ee02584562b54005f3bb060672d54d3d3e52b668d` |

- **Release body:** describes the remediation fixes, verification results, signing identity, and known boundaries (port 53 automated `FAIL` vs owner-manual evidence, owner GUI acceptance pending, live backup cutover `BLOCKED` pending an approved maintenance window).

## 14. Post-Release Incident and Fix (`1.0.0-m14.2`)

After the `1.0.0-m14.1` release, a live installation (`109.248.162.57`, panel `abcde.qutb.ir`) returned generic HTTP 404 `subscription not available` for every public subscription format.

- **Root cause:** applying Core config generation 2 rotated the instance loopback stats secret. The Agent continued polling Core with the previous cached accounting-target secret and received `stats_unauthorized` three times (22:47:08–22:47:19 UTC) before its next 15-second accounting-targets refresh. This recorded a durable open accounting gap (`kind=stats_unavailable`, detail `Core loopback stats poll failed: stats_unauthorized`). Subscription rendering intentionally fails closed whenever an open accounting gap affects the user/instance, so all subscriptions returned generic 404 even though Core `/online` and `/traffic` returned HTTP 200 with the current secret after target refresh.
- **Immediate remediation:** reconcile the accounting gap with evidence in `Infrastructure → Reconciliation` (`POST /api/v1/accounting/gaps/{id}/resolve` with a 64-hex evidence SHA-256). This closes the gap by audited evidence without fabricating or editing usage bytes.
- **Code fix:** commit `a5bd404` (`fix(agent): refresh accounting targets on stats auth failure`) makes the Agent force an immediate accounting-targets refresh on `stats_unauthorized` before failures accumulate into a durable gap. Added regression test `TestAccountingUnauthorizedRefreshesTargetsWithoutGap`; existing accounting WAL/outage tests and `go test -count=1 ./internal/agent ./internal/core ./internal/app ./internal/api` passed.
- **Release:** `1.0.0-m14.2`, tag `v1.0.0-m14.2` (tag object `1b6edf2bf5a74495ef544a8f81f862db892eeae2`), source commit `df2bec950ca9d77c1132beaf29520b0ce8d95f7f`, release ID `498975796`, URL <https://github.com/AhmadGolbooee/h2mp/releases/tag/v1.0.0-m14.2> (`draft=false`, `prerelease=true`, 17 verified assets). Reproducible builds matched with 0 differences; public downloads and bundle verification passed.
  - Standalone tar SHA-256: `5d47dd8d7dbf434e4345a9f361efd972bc5a42362ecc391f0473eb2fc25eba0b`
  - Agent tar SHA-256: `4164df9f7255fb245770a194ee866878289ed85181eb7e9053db7ffd7a7100b4`
  - Standalone manifest SHA-256: `e83639da27b3424214ccae79d7cccf0e2e10eeae91c5633eabf3dffda7fa7376`
  - Agent manifest SHA-256: `53c4dfe046cb41074c0ad01715ff0e3eab0aca3694fb4d467d4fd495e659ae6e`
- **Existing installations:** open `stats_unavailable` gaps created before upgrading require evidence-based reconciliation; the patch prevents new post-config-apply gaps but does not silently close existing accounting gaps. Schema remains 16.

# Phase 2 — Core vs Panel Capabilities

- Question answered: what does the Hysteria 2 core (`#1 HyNetworks/hysteria`) already provide, what must a management platform add around it, and how did the 18 inspected repositories split that responsibility?
- Basis: `analysis/repos/01-apernet-hysteria.md` (canonical core) and the 17 other per-repository reports; no code executed. This is a capability boundary analysis, not the Phase 3 target architecture.
- Status vocabulary as in `analysis/feature-extraction.md`.

## 1. What the core provides (source-verified, `#1`)

| Area | Core capability | Evidence | Notes / limits |
|---|---|---|---|
| Protocol | Hysteria 2 over QUIC/HTTP/3; TCP streams and UDP datagrams; HTTP/3 auth handshake with status 233 + padding header | `PROTOCOL.md`; `core/server/server.go:49-268`; `core/client/client.go:45-241`; `core/internal/integration_tests/` | Authoritative; MIT |
| Config | Full server YAML schema `listen`, `realm`, `obfs`, `tls`, `acme`, `ech`, `quic`, `mimic`, `congestion`, `bandwidth`, `ignoreClientBandwidth`, `speedTest`, `disableUDP`, `udpIdleTimeout`, `auth`, `resolver`, `sniff`, `acl`, `outbounds`, `trafficStats`, `masquerade`; default fillers run in fixed order | `app/cmd/server.go:74-96`, `:1682-1706` | Schema is version-coupled (ECH ≥2.10, Mimic ≥2.12 per `#11 45-wizard.sh:1295-1309`) |
| Client config | QUIC transport, `udphop`, obfs, TLS, auth, SOCKS5/HTTP, TCP/UDP forwarding, TProxy/redirect/TUN, mimic, `lazy`, `fastOpen` | `app/cmd/client.go:74-121` | TProxy/redirect Linux-only (`*_others.go` stubs) |
| Authentication | `password`, `userpass` (auth id = username), HTTP callback (`POST {addr,auth,tx}` → `{ok,id}`, optional `insecure`), external `command` (auth id = stdout) | `app/cmd/server.go:1480-1499`; `extras/auth/*.go` | `password` id is `"nobody"`/empty semantics — no per-user identity; `command` spawns a process per attempt |
| Traffic/accounting hooks | `TrafficLogger.LogTraffic(id, tx, rx) bool`; returning `false` terminates the stream/datagram (native kick); `EventLogger` for online state / stream trace | `core/server/config.go:237-296`; `core/server/copy.go:52,59`; `core/server/server.go:395,408` | In-memory only; lost on restart; no persistence |
| Built-in stats API | `GET /`, `GET /traffic[?clear=true]`, `POST /kick`, `GET /online`, `GET /dump/streams`; optional `secret` as exact `Authorization` header | `extras/trafficlogger/http.go:21-135` (`:103` compare) | Plain HTTP; non-constant-time compare; empty secret = open; `/dump/streams` leaks addresses/auth ids — must be loopback/firewalled |
| ACL | Legacy text ACL + expr rules (`proto`, `dst.*`, `auth.id`, `auth.user`, `client.*`), geoip/geosite, LRU cache, outbounds `direct`/`socks5`/`http` + `reject`, per-rule `hijack` | `app/cmd/acl.go:26-136`; `extras/outbounds/acl/expr_*`, `acl.go:25-124`, `v2geo/load.go` | **Not deny-by-default**: unmatched → `default` = `direct` unless explicit `reject` fallback (`acl.go:45-98`); geo files external/downloaded |
| DNS / sniff | Resolver types udp/tcp/tls/https/system wrapped by outbound routing; TLS/QUIC/HTTP sniff with optional domain rewrite | `app/cmd/server.go:205-256`, `:1275-1424` | — |
| TLS / certs | Local cert/key; `sniGuard` = `dns-san` (default) / `strict` / `disable`; `clientCA` mTLS; `pinSHA256`; ECH key + tests; ACME HTTP-01/TLS-ALPN-01/DNS-01 via certmagic/lego with 8 libdns providers | `app/cmd/server.go:124-168`, `:954-1204`; `app/internal/utils/certloader.go`, `ech*.go` | `dns-san` is not strict; `pinSHA256` is a client config knob |
| QUIC / congestion | Receive windows, idle timeout, max streams, PMTU, stateless reset; Brutal + BBR/Reno, `bbrProfile`, `ignoreClientBandwidth` | `app/cmd/server.go:170-190`, `:1206-1273`, `:1426-1458`; `core/internal/congestion/*` | Bandwidth values trusted/operator-set unless `ignoreClientBandwidth` |
| Obfs | Salamander; Gecko (fragments/pads QUIC long-header packets on top of Salamander) | `extras/obfs/salamander.go`, `gecko.go`, `gecko_frame.go` | Traffic camouflage, not auth |
| Port hopping | Server `listen` port union + native firewall redirect (nftables/iptables, `HYSTERIA_FIREWALL_BACKEND`); client `udphop` | `app/cmd/server.go:339-389`; `app/internal/firewall/firewall_linux.go`; `extras/transport/udphop/*` | Server redirect Linux-only; root needed |
| Realm / mimic | Realm (STUN/punch/heartbeat/port map) both sides; Mimic external process (Linux) on client | `app/cmd/server.go:98-106`, `:391-540`; `app/cmd/client.go:90-100`, `:451-462`; `extras/realm/*`; `app/internal/mimic/*` | Realm trusts realm operator; Mimic external binary supply chain |
| Masquerade | 404 / file / proxy / string; separate `listenHTTP`/`listenHTTPS`/`forceHTTPS`; proxy http/https/unix with optional insecure upstream | `app/cmd/server.go:287-334`, `:1618-1680`; `extras/masq/server.go` | Separate listeners widen TCP surface; `file` rejects CONNECT |
| Speed test | Server `speedTest: true` + CLI `speedtest` | `app/cmd/server.go:88`; `app/cmd/speedtest.go`; `extras/outbounds/speedtest/*` | Bandwidth amplification if left on |
| Share URI / QR | `hysteria share [--qr]`, URI parse, QR rendering | `app/cmd/share.go:1-70`; `app/cmd/client.go:531-625`; `app/internal/utils/qr.go` | Single credential URI; no subscription server |
| Cert generation | ECDSA P-256 self-signed, SAN DNS/IP, SHA-256 pin output, key 0600 / cert 0644 | `app/cmd/cert.go:34-200` | Correct baseline for self-signed |
| Update | Version **check only** (`api.hy2.io/v1/update`; client routes via tunnel); no auto-install | `app/cmd/update.go`; `app/internal/utils/update.go:15-80` | Leaks version/platform on server check |
| CLI helpers | `acl translate`, `acl test`, `ping`, `cert`, `share`, `server`, `client`, `speedtest` | `app/cmd/*.go` | — |

### Core explicitly does NOT provide
`Not found` in `#1`: persistent database, user CRUD/quotas/expiry/device limits, subscription server, web admin panel, multi-node orchestration, node agents, admin auth/sessions/RBAC/API tokens, webhooks/Telegram/notifications, scheduled jobs beyond update check, metrics/Prometheus, backup/restore, systemd/installer scripts, panel TLS/ACME, panel audit/log management. Traffic stats and online state are in-memory only.

## 2. What panels add — and how they attach to the core

Every panel in the set is an **augmentation layer** around the core (or around sing-box). They add the same fundamental missing pieces — identity/quota state, config generation, traffic polling, subscriptions, admin UI, and lifecycle operations — through three integration mechanisms:

| Integration mechanism | How it works | Repos using it |
|---|---|---|
| A. HTTP auth callback + stats polling + kick | Core `auth.type: http` POSTs `{addr, auth, tx}` to panel; panel checks user/quota/expiry and returns `{ok, id}`; panel polls `GET /traffic?clear=true`, adds deltas, calls `POST /kick` for violators | `#2` (`routes/auth.js:93-178`, `syncService.js:1495-1568,1766-1780`), `#3` (`user_auth.go:51-111`, `traffic.py:57-178`), `#4` (`service/hysteria2_api.go:17-99`, `service/cron.go:51-134`), `#6` (Python callback + `traffic.py`), `#8` (broken callback — `FL-06`) |
| B. Static config rewrite | Panel writes `auth.userpass`/`password` into YAML/JSON config and restarts or reloads; no dynamic callback; revocation requires config change | `#5` (YAML `auth.userpass` via SSH `ctl.sh`), `#13` (CLI `h2` writes config + systemctl), `#10`, `#11`, `#12`, `#15`, `#16`, `#18` (installer templates, single password) |
| C. In-process / embedded engine | Panel embeds the data plane and reads stats/users/sessions directly, or generates sing-box JSON | `#9` (embedded patched sing-box, in-process stats/WS, live user swap), `#7` (separate sing-box + v2ray API), `#17` (independent cores driven by manifests) |

### 2.1 Traffic accounting and quota enforcement compared to core primitives

| Repo | Poll/enforcement design | Evidence | Loss window / failure mode |
|---|---|---|---|
| `#1` core | In-memory `LogTraffic`; HTTP `/traffic[?clear=true]` resets counters atomically | `core/server/config.go:269-296`; `extras/trafficlogger/http.go:21-71` | Everything lost on core restart; `clear=true` is non-idempotent (crash after clear before DB commit loses traffic) |
| `#5` | 1 s poll → SQLite WAL (durable), SignalR push 1 s; **no quota/expiry** | `HysteriaTrafficClient.cs:18-70`; `TrafficService.cs`; `SqliteTrafficRepository.cs` | Smallest window (1 s); no enforcement |
| `#4` | 30 s poll into SQLite; kick cron; SQL predicate at auth; device count via `/online` (racy); optional `HYSTERIA2_TRAFFIC_TIME` multiplier | `service/cron.go:51-134`; `service/hysteria2_api.go:17-40`; `proxy/hysteria2_api.go:26-74` | Up to 30 s loss; multiplier can misbill |
| `#3` / `#19` | 60 s poll in `traffic.py`; quota kick; Go auth checks quota/expiry at auth | `traffic.py:57-178`; `user_auth.go:96-107` | Up to 60 s overuse before kick |
| `#2` | 5-min poll + `bulkWrite $inc`; auth-time quota check from cached counters; disable + kick; `expireScheduler.js` boot catch-up + watchdog | `syncService.js:1495-1568,1766-1780`; `routes/auth.js:132-143`; `expireScheduler.js` | Up to 5 min overuse; auth fails open on Redis error; deterministic passwords |
| `#9` | In-process stats, pending-write tests, local/cluster sessions | `service/stats.go`; `service/statsPending_test.go`; `service/sessions.go:30-301` | No HTTP polling hop; still periodic flush to SQLite |
| `#7` | sing-box v2ray API cumulative deltas folded by arq health job; quota/expiry fields exist but no automatic re-push | `services/health.py:85-120,420-442` | Silent accounting loss if node has apt sing-box without `with_v2ray_api` (`ZP-07`) |
| `#17` | Read-only per-user reconciliation; warns at 80%, never kicks | `src/health.rs`; README:123 (`ABX-09`) | Warn-only |
| `#8` | Scripts `save_traffic.py`, `online_detector.py` exist but systemd units not installed by `install.sh` | `install.sh`, report `#8` §3 | Effectively not running; auth ignores quota anyway (`FL-06`) |
| `#10` | Panel sums aggregate `/traffic` only | `h2-panel.py` | No per-user attribution |
| `#11` | Read-only terminal tables (`/traffic`, `/online`, `/dump/streams` via `yq`) | `80-stats.sh:40-187` | No accounting/enforcement |
| `#12`, `#13`, `#15`, `#16`, `#18` | Not found | — | Single shared password |

Key boundary conclusion: the core's `clear=true` + in-memory counters means **any quota design is bounded by the polling interval and the non-idempotent clear**; the only repo that minimised this was `#5` (1 s → SQLite WAL) and the only one eliminating the polling hop was `#9` (in-process). None of the binary-based panels solved exactly-once accounting.

## 3. Panel-specific gaps beyond the core boundary

These are capabilities the panels **fail to provide even though the core supports them**, or where panels actively degrade the core:

| Gap / degradation | Repos | Evidence |
|---|---|---|
| Partial core config schema (drops fields) | `#4` omits realm, clientCA, expr ACL; `#2` emits a subset; `#5` strips masquerade + bandwidth and forces `ignoreClientBandwidth: true`; `#7` emits sing-box schema not Hysteria YAML | `model/bo/hysteria2.go:3-226`; `configGenerator.js:276-575`; `YamlConfigRepository.cs` (`NormalizeAsync`) |
| No validation before config write/restart | `#3` raw JSON endpoint (`BLZ-13`); `#12`/`#15`/`#16`/`#18` unquoted heredoc injection (`NDG-06`, `FLM-05`, `MSH-04`, `EVO-06`); `#4` cycle (config applied, no `hysteria check` in evidence) | per-repo findings |
| Self-signed certs without SAN / forced `insecure` | `#12`, `#13`, `#15`, `#18`; `#2` emits `insecure=1` instead of `pinSHA256`; `#3`/`#6` templates keep `tls.insecure: true`; `#4` forces callback `auth.http.insecure: true` | `NDG-04`, `SOD-02`, `FLM-06`, `EVO-07`, `#2 §4 item 10`, `BLZ-11` |
| ACME broken or misconfigured | `#12` invalid schema (`NDG-05`), `#18` typo (`EVO-05`), `#15` `--insecure` (`FLM-12`), `#16` hard-coded disposable email (`MSH-05`) | per-repo findings |
| Port hopping absent or destructive | absent in `#3`/`#6`/`#19`, `#5`, `#7`, `#8`, `#13`, `#16`; `#6` non-persistent (`ANY-11`); `#2` skips same-VPS nodes; `#15`/`#18` flush whole NAT chain (`FLM-04`, `EVO-02`); `#12` broad uninstall delete (`NDG-07`) | per-repo reports |
| Quota/expiry not enforced | `#5`, `#10`, `#11`, `#12`, `#13`, `#15`, `#16`, `#18` (none); `#7` fields only (`ZP-09`); `#17` warn-only (`ABX-09`); `#8` ignores at auth (`FL-06`) | per-repo reports |
| Device/user revocation unsupported or cosmetic | `#12` `delete_client` cosmetic (`NDG-02`); single-password scripts cannot revoke one user; `#5` static userpass requires config rewrite | `#12` report; `#5` `UserService.cs` |
| Subscription endpoint missing or unsafe | no server in `#5`, `#11`, `#12`, `#13`, `#17` (files only), `#16` (docs), `#15`, `#18`; `#4` unauthenticated `conPass` path without disabled/expiry check; `#10` single static profile over HTTP; `#3` token = password (`BLZ-05`, `BLZ-10`); `#8` partial and wrong pin | per-repo reports |
| Admin security below acceptable baseline | `#3`/`#6`/`#8`/`#10`/`#16`/`#4` (see `security-audit/initial-findings.md` T4) | per-repo findings |
| Stats API exposed beyond loopback | `#2` opens `:9999` to world; `#5` relies on optional UFW; `#10`/`#11` reuse weak/auth password as stats secret | `nodeSetup.js:985-993`; `install.sh:185-252`; `GEO-01`; `HIH-03` |
| Multi-node architecture absent or unsafe | static `nodes.json` (`#3`); `#6`/`#8` untrusted heartbeats; single host in all others except `#2`, `#7`, `#9` | per-repo reports |
| Update integrity weak | unpinned downloads in nearly all; checksum/signed only in `#17`, `#9` (same-origin), `#2` (updater request) | `analysis/dependency-analysis.md` §3.2 |
| Database migrations / encryption weak | no migration framework `#2`, `#3`, `#4`, `#5`, `#8`; unauth MongoDB `#3`; weak CryptoJS KDF `#2`; plaintext/weak DB password `#8` | per-repo reports |

## 4. Boundary summary: who should own which capability

This table states the proven split from source evidence (design constraint for later phases, not a Phase 3 architecture):

| Capability | Core (`#1`) role | Management platform role | Proven reference in the set |
|---|---|---|---|
| Protocol, QUIC, obfs, TLS/ACME/ECH, ACL, masquerade, realm/mimic, port-hopping listen ranges | Owns implementation and config schema | Expose a typed, validated subset + pass-through advanced block; never re-implement | `#1`; typed model idea from `#4`; wizard coverage from `#11` |
| Dynamic multi-user auth / quota / expiry | Provides HTTP auth callback contract; static `userpass` otherwise | Owns identity store, callback decision logic (fail-closed), password storage, revocation, kick loop | `#2`, `#4`, `#3` (callback); `#9` if embedding |
| Traffic accounting | In-memory counters + stats API (must be loopback/protected) | Owns durable counters, poll interval, exactly-once checkpointing, quota sweep | `#5` poller/WAL; `#9` in-process stats |
| Online state / kick | `/online`, `/kick`, `LogTraffic` false | Owns session UI + kick policy, by stable user ID | `#9` sessions/WS; `#2`/`#4` kick loops |
| Subscriptions / client configs | Only `share` URI/QR and client config schema | Owns tokens, format renderers, headers, rotation, versioned profiles, validation against real clients | `#9` `sub/*`; `#2` format breadth; `#11` CI client validation |
| Certs (self-signed/ACME) | Core ACME + `cert` SAN/pin | Owns panel TLS separately; never emit `insecure=1` when SAN/pin possible | `#1 cert.go`; `#9` cert service |
| Admin UI, auth, sessions, RBAC, API tokens | None | Owns entirely | `#9` login guard/session/CSRF; `#2` scoped hashed keys |
| Multi-node provisioning/sync | None | Owns agent/transport, host-key pinning, tokens, config push, health | `#9` nodeSync; `#7` TOFU; `#2` agent/assignment design |
| Backup/restore, updates, migrations | None (update check only) | Owns encrypted backups, signed/verified staged updates with rollback, versioned migrations | `#17` OTA/backup-key/tx; `#9` SHA256SUMS + smoke test; `#7` Alembic |
| Notifications/webhooks/scheduled jobs/monitoring | zap logs + stats API only | Owns worker/job scheduler, signed webhooks, alerts, audit log | `#2` cron catalog, HMAC webhooks, probes; `#7` arq worker; `#9` notify bus + live sessions |
| Host bootstrap/firewall/service supervision | Ships binary/Docker only | Owns installer/units/firewall manager that never flushes global chains and uses least privilege | `#13` validators/rollback; `#11` firewall tagging + CI; `#17` transactional host apply |
| Internationalization / UX | English CLI | Owns i18n with validated catalogs and RTL | `#9`, `#17`, `#11`, `#2` |

## 5. Anti-patterns of the core/panel boundary observed in source

1. Treating the core's plain HTTP stats API as trusted — exposing `:9999` publicly or reusing weak secrets (`#2 §4 item 8`, `#5 §4 item 4`, `GEO-01`, `HIH-03`).
2. Sending credentials to the auth callback over `insecure` TLS (`#2 §4 item 9`, `#4 §4 item 7`) or comparing them with non-constant-time Python `!=` (`#6 ANY-02`).
3. Polling `/traffic?clear=true` slowly and non-idempotently and treating the result as exact billing (`#2` 5 min, `#3` 1 min, `#4` 30 s).
4. Assuming the core grants deny-by-default or strict SNI: default ACL falls through to `direct` and default `sniGuard` is `dns-san` (`#1 extras/outbounds/acl.go:45-98`; `app/cmd/server.go:954-1050`).
5. Duplicating part of the core schema in a UI model and letting it drift, or writing raw JSON/YAML without a dry-run validation (`#3 BLZ-13`, `#4` omissions, `#5` stripping, `#12`/`#15`/`#16`/`#18` heredoc injection).
6. Running the panel or agent as root and shelling out to host commands when the core can run unprivileged (`#3`, `#6`, `#10`, `#11`, `#12`; contrasted with `#13`'s `hysteria` group/640 config and `#5`'s restricted sudoers helper, which still has its own risk).
7. Wrapping static single-password configs in a web UI and calling it user management (`#10`, `#12` "Client Management" claim — `NDG-02`).

## 6. Open questions

- Whether Hysteria core enforces the ACL `default` outbound differently when `outbounds` is present was taken from the compiled engine code reading (`acl.go:45-98`), not dynamic testing.
- The exact behaviour of clients receiving `insecure=1` together with `pinSHA256` (`#13 SOD-02`) determines whether the pin is effective; unverified in Phase 2.
- `#5`'s 1-second polling accuracy was not benchmarked; its loss window is inferred from code, not measured.

# Phase 3 — Feature Priorities

- Method: qualitative, evidence-based prioritisation of the 50 canonical features from `analysis/feature-extraction.md`. It is a planning decision, not a validated estimate; no implementation work has been done.
- Priorities apply to **features as product capabilities** across both deployment profiles. A feature can have lower-priority sub-capabilities that are called out in the PRD.

## 1. Prioritisation model

| Criterion | Weight | Meaning | Evidence source |
|---|---:|---|---|
| Security impact | 25% | Does it remove a Critical/High finding or protect core secrets/admin plane? | `security-audit/initial-findings.md` |
| User value | 20% | Does it enable the primary operator workflow (serve users securely, manage them, recover)? | `analysis/feature-extraction.md`, `comparison/feature-matrix.md` |
| Dependency criticality | 15% | Is it a prerequisite for other P0/P1 features? | `analysis/core-vs-panel-capabilities.md`; roadmap |
| Operational risk of omission | 15% | What happens (data loss, outage, lockout, billing error) if absent? | Phase 2 findings (T5, T7, T9) |
| Technical complexity | 10% (inverse) | Simpler, well-understood designs score higher when value is equal | `analysis/architecture-comparison.md` |
| Maintenance cost | 10% (inverse) | Ongoing burden (schema drift, external binaries, protocol churn) | `analysis/dependency-analysis.md` |
| Competitive uniqueness | 5% | Differentiator beyond table stakes | `comparison/feature-matrix.md` |

Rules:
- A capability does not become P0 because it is impressive, present in many repos, or requested by a single reference. P0 requires a direct security, correctness or core-workflow justification.
- P0 = required for a secure, functional **standalone** production system.
- P1 = required for the **Minimum Complete Production Release** (adds centralized Mode B, resilience, backup, monitoring/alerts, signed updates).
- P2 = advanced capability after the MCPR.
- P3 = optional integration / future extension; may be deferred indefinitely.
- "Excluded" = intentionally not built (see `product-scope.md` §4.3).

## 2. Priority summary

| Priority | Count | Meaning | Gate |
|---|---:|---|---|
| P0 | 21 | Essential safe, functional standalone platform | First usable production gate (Mode A complete) |
| P1 | 17 | Complete production release: centralized mode, resilience, observability, recovery | **MCPR** |
| P2 | 7 | Advanced / scale / convenience | Post-MCPR |
| P3 | 5 | Optional integrations / future extensions | Opportunity-driven |
| Excluded / future plugin | 0 feature IDs (PANEL-08/PANEL-18 are P3 or excluded as noted) | Not in baseline | — |

Feature class assignment:
- **Core requirements:** P0 + P1 capabilities that are part of the required product.
- **Advanced requirements:** P2.
- **Optional integrations:** Telegram (PANEL-13), Mimic (CORE-09), generic webhooks/notifications (PANEL-14) as P2/P3.
- **Future extensions:** ECH (CORE-13), multi-protocol (PANEL-08), migration tooling (PANEL-18), MCP (part of PANEL-16).
- **Unsupported or intentionally excluded:** list in `product-scope.md` §4.3.

## 3. Feature prioritisation table (all 50)

Legend: Class — C=Core requirement, A=Advanced, O=Optional integration, F=Future extension. Complexity — S/M/L/XL (relative engineering complexity; no time estimate). MCPR = included in Minimum Complete Production Release.

| ID | Feature | Class | Priority | MCPR | Complexity | Key dependencies | Rationale (evidence) |
|---|---|---|---|---|---|---|---|
| CORE-01 | Hysteria 2 protocol / QUIC data plane | C | P0 | Yes | M | Core binary #1 | The product exists to manage this data plane; official core is authoritative (`#1 core/server/server.go:49-268`) |
| CORE-02 | Server configuration surface | C | P0 | Yes | L | CORE-01, validation | Every management action results in core config; typed schema avoids `#3 BLZ-13`/`#4` drift/`#12 NDG-06` injection |
| CORE-03 | Client configuration surface & local proxy modes | C | P0 | Yes | M | CORE-15/16, subscriptions | Subscription output must parse in real clients; `#11` CI validates against real clients |
| CORE-04 | QUIC tuning | C | P1 | Yes | M | CORE-02 | Performance/reliability tuning; lower urgency than correct secure defaults |
| CORE-05 | Congestion control (Brutal/BBR/Reno) | C | P1 | Yes | M | CORE-02 | Production throughput control; `#1 app/cmd/server.go:1426-1458` |
| CORE-06 | Obfuscation (Salamander/Gecko) | C | P1 | Yes | M | CORE-02 | Censorship resistance is a core Hysteria value; schema must be version-aware (Gecko in newer cores) |
| CORE-07 | Port hopping | C | P1 | Yes | L | OPS-03, ports data model | High operational value but firewall complexity; `#15`/`#18` show destructive implementations to avoid |
| CORE-08 | Realm | A | P2 | No | L | CORE-02, CORE-03 | NAT traversal; complex external realm trust (`analysis/core-vs-panel-capabilities.md` §1) |
| CORE-09 | Mimic | O | P3 | No | L | CORE-02 external process | External binary supply chain risk (`ABX-04`, `#1 mimic`); opt-in only |
| CORE-10 | Masquerade | C | P1 | Yes | M | CORE-02 | Needed for realistic camouflage; `#5` strips it, `#1` supports file/proxy/string |
| CORE-11 | TLS hardening and certificate verification | C | P0 | Yes | M | CORE-16/12 | `insecure=1` and SAN-less certs are a systemic High finding (T6); mandatory secure defaults |
| CORE-12 | ACME automation | C | P1 | Yes | L | CORE-11, domains, DNS providers | Production TLS automation; `#12 NDG-05`, `#15 FLM-12`, `#18 EVO-05` show broken/unsafe attempts |
| CORE-13 | ECH | F | P3 | No | L | CORE-02, core ≥2.10 | Advanced privacy; version-coupled (`#11 45-wizard.sh:1295-1309`) |
| CORE-14 | Speed test | A | P2 | No | S | CORE-01 | Diagnostic convenience; bandwidth amplification if left enabled (`analysis/core-vs-panel-capabilities.md` §1) |
| CORE-15 | Share URI and QR generation | C | P0 | Yes | S | CORE-03 | Core operator workflow; `#1 app/cmd/share.go:1-70` |
| CORE-16 | Self-signed certificate generation | C | P0 | Yes | S | CORE-11 | Needed before ACME; must use SAN+pin (`#1 app/cmd/cert.go:34-200`) unlike `#12/#13/#15/#18` |
| CORE-17 | Update check and verified self-update | C | P1 | Yes | L | Supply chain, OPS-01/02 | Unpinned updates are systemic T1; secure signed update required, version check alone optional |
| AUTH-01 | Authentication backends (password/userpass/HTTP/command) | C | P0 | Yes | M | CORE-01, AUTH-02 | HTTP callback is the dynamic model; static password is legacy/limited; `command` excluded from managed cores (process-per-auth DoS) |
| AUTH-02 | HTTP authentication callback | C | P0 | Yes | L | AUTH-01/03/04, local adapter | Dynamic identity/quota/expiry is the platform's core differentiator; plaintext/non-constant-time/fail-open flaws in `#2/#4/#6/#8` |
| AUTH-03 | User management CRUD and subscription identity | C | P0 | Yes | M | DB, audit | Primary operator workflow; replaces single shared password (`#12 NDG-02`) |
| AUTH-04 | Quota and expiry enforcement | C | P0 | Yes | L | AUTH-02/06 | Core product value; ignored by `#8 FL-06` and absent in most installers |
| AUTH-05 | Device limits (IP/online/HWID) | A | P2 | No | L | AUTH-02/07 | Online/IP limiting is P1 sub-capability? See note; HWID requires client cooperation and is P2 |
| AUTH-06 | Traffic accounting and enforcement | C | P0 | Yes | L | CORE-01 stats, agent buffer | Billing/quota correctness; `clear=true` loss window (`#1 extras/trafficlogger/http.go:21-71`); design uses non-clear cumulative polling |
| AUTH-07 | Kick, online state and live sessions | C | P0 | Yes | M | AUTH-02/06, stats API | Enforcement and operator control; `/kick`, `/online`, `LogTraffic=false` |
| PANEL-01 | Multi-node architecture and provisioning | C | P1 | Yes | XL | PANEL-02, servers, instances | Mode B core requirement; not needed for Mode A, so P1 not P0 |
| PANEL-02 | Node agent, remote transport and heartbeat | C | P1 | Yes | XL | PANEL-01, security architecture | Required for Mode B and offline behavior; `#6 ANY-03/04`, `#8 FL-04/05` show trust failures |
| PANEL-03 | Admin authentication and sessions | C | P0 | Yes | M | Security architecture | Without secure admin auth no deployment is safe (`BLZ-01/02`, `#4` defaults, `#10` Basic) |
| PANEL-04 | Admin RBAC, 2FA, API keys and token scopes | C | P1 | Yes | L | PANEL-03 | P0 subset: owner/operator/viewer roles enforced in service layer; TOTP + scoped API keys complete at P1 |
| PANEL-05 | Web panel / UI | C | P0 | Yes | L | API, PANEL-03 | Required standalone deliverable; must be usable with validation and safe defaults |
| PANEL-06 | Subscription generation and delivery | C | P0 | Yes | L | AUTH-03, CORE-15, sub formats | Primary user-facing deliverable; `#4` unauth/expiry bug, `#3` token=password (`BLZ-05`) |
| PANEL-07 | Subscriber self-service dashboard | A | P2 | No | M | PANEL-06, AUTH-06 | Convenience/transparency; not required for operators to run the service |
| PANEL-08 | Multi-protocol support beyond Hysteria 2 | F | P3 | No | XL | plugin boundary | Excluded from baseline; `#6` WireGuard/3proxy, `#7`/`#9` show licence/privilege/scope costs |
| PANEL-09 | Database schema and migrations | C | P0 | Yes | M | Data model | Prerequisite for every stateful feature; `#7` Alembic positive, `#2/#3/#4/#5` lack migrations |
| PANEL-10 | Panel TLS / ACME | C | P0 | Yes | M | CORE-12 | `#10 GEO-02` plain-HTTP admin and default Basic auth must never recur |
| PANEL-11 | Backup and restore | C | P1 | Yes | L | DB/files/secrets, encryption | Disaster recovery is production-critical (`#3 BLZ-08`, `#8 FL-14` unencrypted/destructive restores) |
| PANEL-12 | Updates, rollback and migrations | C | P1 | Yes | L | CORE-17, OPS-02 | Secure version lifecycle; unpinned updates T1; `#17`/`#13` positive patterns |
| PANEL-13 | Telegram integration | O | P3 | No | M | Notification channels | Optional convenience; `#6` 2FA bot is insecure and out of scope for auth |
| PANEL-14 | Webhooks and notifications | O | P2 | No | M | jobs, alerts, SSRF controls | Alerts are P1 via built-in channels (in-app/email/webhook?); generic webhook/notification routing is P2. See note |
| PANEL-15 | Scheduled jobs | C | P1 | Yes | M | durable job table | Expiry/quota/backup/health checks need a scheduler; P0 includes the built-in sweeps, generic jobs P1 |
| PANEL-16 | Automation API / OpenAPI / MCP / declarative deploy | C | P1 | Yes | L | API spec, API keys | REST API + OpenAPI P1; MCP and declarative GitOps are P3 sub-capabilities |
| PANEL-17 | Internationalization | A | P2 | No | M | UI | English baseline in P0; framework + additional locales after MCPR (`#2/#9/#11` show value) |
| PANEL-18 | Migration/compatibility (Marzban etc.) | F | P3 | No | L | PANEL-01/03 | Import tooling is convenience; avoid importing insecure legacy schemas; not a launch blocker |
| OPS-01 | Installers and bootstrap | C | P0 | Yes | L | signing, systemd, helper | First security boundary; T1 unpinned installs must be eliminated (`#13`/`#11` positive) |
| OPS-02 | Service supervision | C | P0 | Yes | M | systemd, instances | Core must run independently of panel/agent; `#11` nohup/cron anti-pattern; hardening from `#13` |
| OPS-03 | Firewall and network automation | C | P1 | Yes | L | nftables helper, CORE-07 | Needed for safe port hopping/firewall; `#15`/`#18` flush NAT, `#12` broad delete |
| OPS-04 | Monitoring, logs and diagnostics | C | P1 | Yes | L | metrics, jobs, audit | Production visibility; P0 has audit log + basic health, P1 full metrics/alerts/diagnostics |
| OPS-05 | Docker and packaging | A | P2 | No | M | build/release | Native systemd is baseline; containers are a convenience for CP/lab, not required for core host control |
| OPS-06 | Tests, CI and release engineering | C | P0 | Yes | M | every milestone | Must start with foundation; `#9` 221 tests/4 CI workflows and `#11` client validation/e2e are reference quality |
| OPS-07 | Host hardening and security operations | C | P0 | Yes | M | helper, installer | Security baseline from day one; not a post-launch hardening phase |
| OPS-08 | Client config generators in installers | C | P1 | Yes | M | CORE-03/15 | Installer output must match validated subscriptions; `#11` CI validates real clients |

### Priority notes and sub-capability splits

1. **AUTH-05:** online/IP-based concurrency limiting is implemented at P1 as part of quota enforcement; persistent hardware-ID binding is P2 because it requires a client-side identifier not provided by the core and has privacy implications. The feature overall is P2.
2. **PANEL-14:** P1 alerting requires at least in-panel alerts and one delivery channel (email or generic webhook with SSRF protection). Full channel catalogue, templates, retries and third-party integrations are P2. The feature is marked P2 as a whole; the minimal alert delivery needed by MCPR is a P1 acceptance criterion under OPS-04.
3. **PANEL-16:** REST + OpenAPI are P1; MCP server, declarative apply (`manifest → plan → apply`), and GitOps webhooks are P3 sub-capabilities.
4. **PANEL-04:** basic RBAC is P0 (single owner + read/write/operate separation, enforced server-side); multi-user administration, TOTP 2FA, scoped API keys and full permission catalogue are P1.
5. **OPS-04:** P0 includes append-only audit events and health/status checks. P1 includes metrics, alert rules, logs/diagnostics bundles and retention.
6. **CORE-17:** update *check* alone is low value and not a substitute for secure *update*. The P1 feature is signed manifest verification, staged install and rollback; online check is optional metadata.
7. **AUTH-01:** `auth.type: command` is **not** exposed for managed instances: it spawns a process per auth attempt (`analysis/core-vs-panel-capabilities.md` §1) and pushes identity into files/scripts. `password` and `userpass` are supported for legacy/static instances with explicit warnings; HTTP callback is the default.

## 4. Minimum Complete Production Release

The MCPR = all **P0 (21)** + **P1 (17)** features = 38 features, with the four platform foundations delivered first: secure install/privilege separation, typed config validation, durable accounting, and audit/RBAC. Everything in `product-scope.md` §4.1 and §4.2 must be complete and pass `acceptance-criteria.md`.

Deferred until after MCPR: CORE-08 (P2), CORE-09 (P3), CORE-13 (P3), CORE-14 (P2), AUTH-05 (P2), PANEL-07 (P2), PANEL-08 (P3), PANEL-13 (P3), PANEL-14 (P2), PANEL-17 (P2), PANEL-18 (P3), OPS-05 (P2).

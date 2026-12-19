# Phase 3 — Technology Evaluation

- Method: qualitative evaluation against Phase 3 requirements (one codebase for standalone/centralized, least privilege, offline agents, typed host operations, small operational footprint, strong testability, long-term maintainability) and Phase 2 evidence. No benchmarks, prototypes, installs or builds were performed; performance statements are qualitative and must be validated by later benchmarking.
- Evidence: `analysis/dependency-analysis.md` (stacks/pinning/licences), `analysis/architecture-comparison.md` (archetypes), `security-audit/initial-findings.md` (security patterns), per-repo reports.
- Scoring in tables: ● strong, ◐ moderate, ○ weak, relative to this product's constraints (not general language rankings).

## 1. Backend language and framework

| Option | Maintainability | Performance/concurrency | Ecosystem | Security | Deployment simplicity | Development cost | Fit with Hysteria core / Phase 2 evidence |
|---|---|---|---|---|---|---|---|
| **Go + standard `net/http`/`chi`-style router + `database/sql`/`sqlc` + embedded SPA** | ● static typing, simple deploy, one language for CP/Agent/CLI, easy review | ● strong for I/O, long-poll, many agents; compiled | ● mature HTTP/DB/crypto/stdlib; pinned modules via `go.sum` | ● memory-safe, small runtime, static binaries, easy sandboxing; no shell/runtime package surprises | ● single static binary per component; cross-compile | ◐ more verbose than TS/Python; generics/error handling discipline needed | Official core `#1` is Go (same ecosystem/tooling/understandability of config structs); `#9` shows a Go binary with 221 tests/4 workflows; `#4` Go monolith is small; avoids Node runtime/`npm` supply chain (`#2`) and Python GIL/dependency drift (`#3`, `#6`, `#7`) |
| TypeScript / Node (NestJS/Fastify) | ◐ good for JS teams; types erased at runtime; dependency churn | ◐ good async I/O; CPU-bound work/JSON heavy; single-threaded per process | ● huge npm ecosystem, but large transitive surface | ◐ frequent dependency CVEs; `eval`/prototype pitfalls; sandbox less natural | ◐ Node runtime + node_modules; container preferred | ● fast UI/API iteration; shared TS with frontend | `#2` Node/Express is feature-rich but complex (Mongo+Redis+Go agent+probe+updater); npm supply chain and `nodeSetup` shell strings contributed risk |
| Python / FastAPI | ● concise, readable; strong ecosystem | ○ GIL for CPU; async I/O decent; more memory/process overhead | ● mature web/DB libs | ◐ dynamic typing; dependency/venv drift; `pickle`/`eval` pitfalls; packaging harder | ◐ venv + interpreter + deps; container/uv common | ● fast for CRUD | `#3`/`#6`/`#7`/`#8` use Python; `#3`/`#6` exact-pin drift and missing Go modules show maintenance pain; `#8` monolith 4,546 lines and auth flaws show scale risk |
| Rust (Axum/Actix) | ◐ steep learning curve; strong correctness once written | ● excellent; low memory; ideal for Agent | ◐ smaller web/DB ecosystem than Go; more crate review | ● memory safe; small binaries; good for helper/agent | ◐ cross-compile/build times; async complexity | ○ slower delivery for CRUD-heavy platform | `#17` Rust A-Box has tiny dependency surface and strong supply-chain design (`Cargo.lock`, Ed25519 OTA, 9 test suites), but no web/API/DB—good reference for Agent/helper, not necessarily full CP |
| C#/.NET | ● strong tooling/typing | ● good | ● mature | ● good defaults | ◐ runtime/container; Windows-centric tooling perception | ◐ | `#5` ASP.NET Core + React 19 is clean (1 s accounting, SignalR) but archived; no reason to introduce .NET given Go alignment |

**Recommendation:** **Go** for `h2mp-server`, `h2mp-agent`, `h2mp-helper`, `h2mp-authd`, and `h2mp` CLI, using the standard library plus a small set of well-maintained, pinned dependencies (HTTP router, SQL driver/migrations, Argon2id/crypto packages, YAML parser, test libraries). Avoid a heavy framework and ORM; keep SQL explicit and reviewable. Rationale: single static binaries fit the install/least-privilege model, same language as official core, strong concurrency for Agent long-poll/streaming, and easier supply-chain pinning (`go.sum`) than npm/pip. Trade-off: more boilerplate than TypeScript/Python and the team must enforce error/context discipline.

## 2. Frontend framework

| Option | Maintainability | Performance | Ecosystem | Security | Build/deploy | Fit |
|---|---|---|---|---|---|---|
| **Vue 3 + TypeScript + Vite + Pinia + Vue Router + component library (e.g. Naive UI/Element Plus) + vue-i18n** | ● SFCs, clear composition API, TS; i18n mature | ● small runtime, fast build | ● mature; component libraries include accessible tables/forms | ● escapes by default; CSP-friendly; avoid `v-html` | ● embedded static build in Go binary | `#4`/`#9` use Vue 3; `#9` has rewritten Vue frontend + tests; `#11` i18n catalogs show multi-language demand |
| React 18/19 + TypeScript + Vite + React Query + MUI/Radix | ● largest ecosystem/hiring pool; hooks complexity | ● good | ● largest component ecosystem | ● escaping by default; dependency count higher | ● embed static build | `#2`, `#5`, `#7` use React; good alternative if team already React-heavy |
| Svelte/SvelteKit | ◐ smaller ecosystem | ● excellent runtime | ◐ fewer enterprise components | ● good | ● | Less proven in the inspected set; no compelling product advantage |
| Server-rendered templates (Go html/template + htmx) | ● simple, fewer deps | ● fast | ◐ fewer rich components | ● good XSS defaults | ● | Good for simple admin, but config editor/dashboard/i18n/RTL/rich interactions favor SPA; could be fallback for minimal UI |

**Recommendation:** **Vue 3 + TypeScript + Vite** with a maintained component library and `vue-i18n`, built to static assets and embedded via Go `embed` (no separate Node runtime in production). Rationale: good fit for data-heavy admin UI, strong TypeScript support, smaller runtime/dependency surface than many React enterprise stacks, and directly evidenced as workable in `#4`/`#9` (design pattern only; no code copied). Trade-off: smaller hiring pool than React; choose React instead if team expertise strongly favors it—the API contract keeps frontend replaceable.

## 3. Database

| Option | Standalone fit | Centralized fit | Consistency/concurrency | Ops complexity | Security | Verdict |
|---|---|---|---|---|---|---|
| **SQLite (WAL) for Mode A + PostgreSQL for Mode B behind repository interfaces** | ● zero-ops embedded file, WAL, single host | ● Postgres handles concurrency/scale/HA | ● SQLite single-writer fine for one host; Postgres row locks/`SKIP LOCKED`/partitioning | ● Mode A simple; Mode B standard Postgres | ● file 0600 / Postgres TLS+roles | **Recommended.** Same logical schema/migrations; test both in CI; dialect-specific SQL isolated in store adapters |
| PostgreSQL only | ○ heavy for single-server install; requires service/tuning/backups | ● | ● | ○ Mode A extra service (violates low-ops standalone) | ● | Rejected as sole DB; use for Mode B |
| MySQL/MariaDB | ◐ possible | ◐ | ◐ weaker JSON/partitioning/partial-index features vs Postgres | ◐ | ◐ | No advantage; less aligned with evidence (`#7` uses Postgres; SQLite panels `#4`/`#5`/`#9`) |
| MongoDB | ◐ | ◐ | ◐ transactions exist but multi-document invariants for quota/dedupe/audit harder | ◐ | ◐ `#3`/`#2`/`#6` run it unauthenticated or with weak ops; SSPL licence | Rejected: relational invariants (usage dedupe, quota rollup, task leases, RBAC) favor SQL; avoids SSPL |
| Embedded KV (BoltDB/Badger) | ◐ | ○ | ○ | ◐ | ◐ | No relational constraints/reporting; rejected |
| Time-series DB (ClickHouse/Timescale) for metrics | — | ◐ optional future | — | ○ extra service | ◐ | Not baseline; Postgres/SQLite rollups + retention sufficient initially; revisit at scale (`open-questions.md`) |

**Recommendation:** repository abstraction with **SQLite WAL (Mode A)** and **PostgreSQL (Mode B)**; explicit SQL, embedded versioned migrations, dual-dialect test suite. Data model deliberately avoids dialect-specific features where practical; Postgres-specific indexes/partitioning are optional optimizations. Do not finalize a time-series DB in baseline; metrics storage can be revisited after load characterization.

## 4. Job queue / operations scheduling

| Option | Durability | Standalone fit | Centralized fit | Complexity | Evidence |
|---|---|---|---|---|---|
| **DB-backed durable job/task tables** (leases, `FOR UPDATE SKIP LOCKED` on Postgres, atomic claim on SQLite) | ● survives restarts; auditable | ● no extra service | ● works; scales with DB; per-target locks | ◐ must implement lease/retry/visibility carefully; well-understood | `#2` cron catalog; `#9` in-process stats/tests; `#17` transactional plan/apply; avoids Redis dependency of `#2`/`#7` |
| Redis queue (BullMQ/arq/RQ) | ◐ persistence configurable | ○ extra service | ◐ extra service/HA | ◐ two datastores, dual-write consistency with DB | `#7` uses Redis+arq; `#2` Redis cache; adds ops/licence (RSALv2/SSPL for Redis versions) |
| Message broker (NATS/Kafka/RabbitMQ) | ● | ○ overkill | ● at scale | ○ high ops/security | No reference need; not justified |
| In-process goroutines/timers only | ○ lost on restart | ◐ simple | ○ | ● | `#3`/`#4`/`#5` cron/background loops lack durable task history; rejected for mutations |
| OS cron/systemd timers | ◐ | ● simple | ◐ per node fragmentation | ● | `#11`/`#12` cron/nohup patterns hard to audit/secure; rejected as primary |

**Recommendation:** DB-backed durable **Operations Engine** + job table in `h2mp-server`, with a worker pool; no Redis/broker in baseline. Agent executes typed operations and maintains local step journal. If scale later demands, an external queue can be introduced behind the operations interface without changing API/agent contracts.

## 5. Agent implementation language

| Option | Fit |
|---|---|
| **Go (same repo/module as CP, separate binary)** | ● shares protocol types/domain validation, static binary, cross-compile, easy systemd hardening, no runtime deps; small attack surface with careful dependency pinning |
| Rust | ● excellent safety/small binary; `#17` proves viable; but duplicates types/tooling or requires codegen, slower delivery, smaller team familiarity |
| Python/Node | ○ runtime + dependency/venv/node_modules on every node, larger install surface, weaker least-privilege packaging; Phase 2 Python/Node agents had notable auth/SSH flaws |
| Shell scripts | ○ brittle, injection-prone, no typed schema, poor testability; Phase 2 installers illustrate failure modes |

**Recommendation:** **Go**, sharing protocol/domain types via an internal package (not importing server-only code). Agent has its own minimal dependency set; helper is even smaller.

## 6. Agent communication protocol

See `agent-protocol.md` §1 for full comparison. Summary:
- **Chosen:** outbound **mTLS HTTPS long-poll** (JSON) + heartbeat/usage upload, with short-poll fallback; Mode A same contract over Unix socket.
- **Why:** NAT/firewall-friendly (outbound only), stateless enough for reliable reconnect/retry, no inbound port/SSH, near-real-time command delivery without WebSocket/gRPC connection-affinity complexity; TLS/mTLS standard, debuggable, proxies supported. Alternatives (short polling, WebSocket/gRPC, SSH push, broker, DNS tunneling) evaluated with trade-offs; SSH rejected due to Phase 2 credential/host-key failures (`#2`, `ANY-03`, `FL-04`).

## 7. Metrics storage

| Option | Pros | Cons | Verdict |
|---|---|---|---|
| **Rollup tables in existing DB (SQLite/Postgres)** with retention/downsampling | No extra service; simple standalone; transactional with metadata; good enough for single host and modest fleets | Query performance at large scale; retention deletes need batching; SQLite write volume bounded by aggregation | **Baseline** |
| Prometheus + remote read (or VictoriaMetrics) | Industry standard, PromQL, alerting | Extra stateful service, scrape config/firewall, cardinality risks, standalone complexity; not necessary to meet requirements | Optional future integration (export endpoint) |
| ClickHouse/Timescale | High-volume analytics | Ops heavy; extra service | Future scale option only |
| Logs-as-metrics / external SaaS | Simple | Privacy/egress, cost, dependency | Not baseline |

**Recommendation:** store aggregated metrics in DB tables with downsampling/retention; expose an optional authenticated Prometheus-format endpoint for external scraping (P2/optional) rather than operating Prometheus as part of the product. Agents batch samples; high-cardinality labels forbidden (user IDs as labels avoided; aggregate counters keyed by instance/user tables).

## 8. Logging and audit

| Option | Fit |
|---|---|
| **Structured JSON logs to stdout/journald + in-app bounded viewer + DB audit log** | ● systemd captures logs with rotation; no extra stack; audit separate append-only DB table with hash chain; diagnostic bundle redacted |
| Loki/ELK stack | ◐ powerful search/aggregation; extra stateful services and ops/security surface; not needed for baseline |
| File-only logs with custom rotation | ◐ reinvents journald; risk of disk fill/permission mistakes |
| Audit in plain logs only | ○ no tamper evidence/structured query; rejected |

**Recommendation:** structured JSON logs via stdout/journald; **audit events in DB** (append-only, tenant-scoped, hash-chained) with query API/UI; optional external log shipper (syslog/webhook) future. Never put secrets in logs.

## 9. Authentication technology

| Option | Fit |
|---|---|
| **Built-in: Argon2id + opaque server-side sessions + TOTP + scoped API keys** | ● meets requirements without external identity provider; secure defaults; standalone works offline; matches Phase 2 positive patterns (`#9`, `#2`) |
| OIDC/OAuth2 external IdP (Keycloak/Authentik) | ◐ valuable for enterprise SSO; extra service and config; could be optional future integration; not baseline |
| JWT stateless sessions | ○ revocation/session list hard (`ZP-02`, `#4`, `#5` findings); rejected for admin sessions |
| HTTP Basic / reverse-proxy auth | ○ poor UX/CSRF/MFA/logout; `GEO-02` finding; rejected |
| Passkeys/WebAuthn | ◐ strong phishing-resistant future addition; not required for MCPR; open question |
| Telegram/Mini App auth | ○ excluded (`ANY-01`, `FL-01`, `FL-02`) |

**Recommendation:** built-in auth using vetted Go libraries for Argon2id, TOTP (RFC 6238), and CSPRNG tokens; optional OIDC/WebAuthn as future extensions. TOTP secret encryption uses the platform secret store. API keys are keyed-hash verified.

## 10. Deployment, packaging and OS targets

| Option | Fit |
|---|---|
| **Native systemd packages/installer with static Go binaries + helper + embedded SPA** | ● matches node host control requirements, least privilege, offline install; supported Linux distros; no Docker socket |
| Docker/Compose for everything | ◐ convenient for CP/lab; host networking/privileged helper/core ports make node deployment awkward; privileged containers/ Docker socket risky (`#2` updater sidecar); optional packaging for CP (P2) |
| Kubernetes/Helm | ○ overkill for single host; Agent/helper on nodes still needs host integration; optional future CP deployment |
| Single binary with embedded agent/helper? | ○ helper must be separate root process; embedding agent in CP violates privilege separation; keep separate units |
| Distro packages (.deb/.rpm) vs signed install script | ● both can be supported: signed installer/bundle for portability; distro packages as P2; installer must verify signatures either way |

**Recommendation:** Linux + systemd native deployment as baseline (installer + units, signed artifacts); Docker packaging optional P2 for CP/lab only; no Kubernetes/Helm in baseline. Root helper is a separate binary/unit.

## 11. Automated testing stack

| Layer | Recommendation | Evidence/rationale |
|---|---|---|
| Backend unit/race | Go `testing` + `-race`, table/property tests, fuzz tests for parsers/validators | `#9` 221 tests; Go stdlib test tooling |
| DB/migrations | Dual-dialect tests (SQLite+Postgres via containers in CI), migration from every supported version | Phase 2 lacked migrations in several repos (`#2/#3/#4/#5`) |
| API contract | OpenAPI-generated/validated contract tests; authz matrix; idempotency tests | `api-specification.md` §10 |
| Agent protocol | In-process local adapter tests + mTLS integration tests + replay/tamper/offline tests | `agent-protocol.md` §13 |
| Host integration/e2e | Linux VM tests (systemd, helper, nftables, ACME staging, install/upgrade/rollback) | `#11` Debian 12 e2e; `#13` rollback; `#17` 9 suites |
| Frontend | Vitest component tests + Playwright browser e2e (auth/CSRF/CSP/flows) | `#9` frontend tests |
| Security | SAST, dependency/SBOM audit, secret scan, container scan, fuzzing, TLS scan | T1–T11 verification |
| Release | Reproducible builds, signed manifests/artifacts, install smoke tests on matrix of distros | `#17` signed OTA positive |

**Recommendation:** Go test + Vitest + Playwright + VM-based integration suite in CI, with security gates and signed release pipeline. No test claims in Phase 3; this is the planned stack.

## 12. Summary recommendation table

| Area | Recommendation | Main alternative considered | Decisive reason |
|---|---|---|---|
| Backend | Go modular monolith | TypeScript/NestJS, Python/FastAPI, Rust | One static binary, same ecosystem as core, concurrency, low runtime/supply-chain footprint |
| Frontend | Vue 3 + TS + Vite, embedded | React | Lean dependency/runtime, strong admin UI fit, evidenced in `#4`/`#9`; API keeps it replaceable |
| Database | SQLite WAL (A) / PostgreSQL (B) behind repositories | PostgreSQL only | Standalone zero-ops; centralized concurrency/scale; relational invariants |
| Jobs/operations | DB-backed durable engine | Redis queue / broker | No extra service; transactional with data; auditable |
| Agent | Go, separate binary | Rust / Python | Shared types, static binary, least-privilege packaging |
| Transport | mTLS HTTPS long-poll + Unix socket local | WebSocket/gRPC, SSH, broker | NAT-friendly, reliable, no inbound port; low complexity |
| Metrics | DB rollups + optional export | Prometheus/ClickHouse | Standalone simplicity; optional integration |
| Logging/audit | JSON/journald + DB audit | Loki/ELK | No extra stack; tamper-evident audit separate from logs |
| Auth | Built-in Argon2id/session/TOTP/API keys | OIDC, JWT, Basic | Meets security requirements offline; revocable; no external IdP dependency |
| Deployment | Native systemd Linux, signed installer | Docker/K8s | Host control/least privilege; containers optional for CP |
| Packaging | Static binaries + embedded SPA, signed bundles/packages | Containers only | Offline, reproducible, small surface |
| Testing | Go test, Vitest/Playwright, VM integration, security gates | Manual/e2e only | Production readiness; trace to `#9`/`#11`/`#17` quality evidence |

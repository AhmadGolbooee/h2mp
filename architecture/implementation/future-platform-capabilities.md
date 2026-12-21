# Future Platform Capabilities Backlog (Post-M9)

Status: documented only after M9. None of these capabilities are implemented or authorized by M9; M10–M13 require explicit owner approval. This document is the canonical backlog of capabilities consciously deferred from M9, with enough detail for a future preflight.

Each item records: **ID**, **description**, **user value**, **dependencies**, **target milestone**, **API surface**, **backend**, **security controls/risks**, **open decisions**, and **acceptance criteria**.

---

## F-01 — Operation approval workflow (four-eyes / approval queue)

- **Description:** Optional approval gate for high-impact bulk operations, scheduled jobs, restores and other sensitive actions. M9 implements preview/execute and structured services; approval is a clean wrapper around them.
- **User value:** Organizations can require a second administrator to approve destructive/large changes, with an auditable request/decision trail.
- **Dependencies:** M2 RBAC/audit/idempotency; M9 bulk/templates/jobs/backup services; a new permission `approval:decide` (and `approval:read`).
- **Target milestone:** Post-M10 (recommended M11 or M13 hardening), only after explicit approval.
- **API:** `POST /api/v1/approval-requests` (action, targets, payload_hash, reason, expires_at); `GET /api/v1/approval-requests?status`; `GET /api/v1/approval-requests/{id}`; `POST /api/v1/approval-requests/{id}/approve|reject` (reason); execution endpoints accept/require `approval_request_id`. Existing bulk/job/restore preview can be reused to produce the request.
- **Backend:** new tenant-scoped `approval_requests` table (requester, approver, action, payload hash/canonical payload, risk, status, expiry, decision reason, execution result/idempotency); policy configuration (which actions require approval, threshold); execution consumes approval atomically/idempotently; scheduled jobs check approval before running; audit on request/decision/execution/expiry.
- **Security:** deny self-approval (`approver_id != requester_id`); least-privilege permissions; fail closed on expiry/revocation; never store secrets in approval payload (store hash + redacted preview); CSRF/tenant/RBAC; audit metadata redacted; no arbitrary payloads.
- **Open decisions:** whether approval is per-action or per-role policy; quorum (1 vs N approvers); whether approvals can be delegated; retention period; UI queue placement.
- **Acceptance criteria:** unit/contract/API/Playwright tests prove self-approval rejected, approver permission required, expired/used approval rejected, single-use idempotent execution, cross-tenant 404, audit entries contain no secrets, preview hash mismatch blocks execution; docs/OpenAPI updated; regression gates pass.

---

## F-02 — External notification channels (email, Telegram, webhook, SMS)

- **Description:** Deliver alert notifications and system notifications outside the in-app notification center. M9 intentionally implements only in-app alerts and has no fake/mock delivery endpoints.
- **User value:** Operators can receive critical alerts when not logged in or integrate with chat/incident systems.
- **Dependencies:** M9 alerts/evaluator; outbound network policy; secret storage (envelope encryption under master key); SSRF-safe URL validation; retry/backoff/idempotency; rate limiting; M3/M12 deployment modes; G-B21.
- **Target milestone:** M10/M12 or later (G-B21 remains deferred).
- **API:** CRUD `/api/v1/notification-channels` (type-specific validated config); `/api/v1/notification-channels/{id}/test` (explicit, rate-limited); `/api/v1/alerts/{id}/notify` optional; delivery history read; channel secrets write-only/redacted.
- **Backend:** tenant-scoped channel config with encrypted secrets (SMTP credentials, bot token, webhook signing secret); bounded delivery worker/queue with retries, backoff, dedupe and dead-letter state; templates with no arbitrary code; egress allowlist/DNS pinning for webhooks; delivery results audited separately from mutable config.
- **Security:** secrets never returned/logged; webhook URL validation rejects loopback/link-local/private/metadata ranges unless explicitly allowlisted by operator; TLS verification required (no insecure flag); bounded response/body/timeouts; rate limits; no user-controlled templates with expression eval; explicit opt-in per channel; test endpoint audited.
- **Open decisions:** supported channel set and priority; SMTP relay vs direct; webhook signing scheme; retry window; whether to add a generic SIEM/OTLP exporter; data-residency constraints.
- **Acceptance criteria:** real local test SMTP/HTTP sink integration tests (no production credentials), retry/backoff/dedupe/lease tests, SSRF canary tests, secret redaction canary tests, channel disable/delete semantics, audit coverage, Playwright/API tests for config/test validation, docs/OpenAPI and gate G-B21 closure evidence.

---

## F-03 — PostgreSQL/centralized backup, live cutover and disaster recovery

- **Description:** M9 backup/restore covers local SQLite control-plane archives and isolated restore workspace verification only. Add PostgreSQL physical/logical backup (e.g. `pg_basebackup`/`pg_dump`/PITR), live cutover orchestration, restore into a stopped server, and Node/Agent backup.
- **User value:** A centralized PostgreSQL deployment can meet real RPO/RTO and recover without manual file swapping.
- **Dependencies:** M1/M2 PostgreSQL adapter and role model; M9 backup archive/key primitives; operator/systemd/helper integration; M11/M12 deployment modes; G-C15/G-C19/G-B16; storage/ops sizing.
- **Target milestone:** M11/M12 (DR hardening in M13).
- **API:** `POST /api/v1/backups` with `scope=control_plane_postgres|node|agent` validated by deployment mode; restore operations with staged state machine (`preview -> scheduled -> quiescing -> restoring -> verifying -> completed|failed|manual_action_required`); explicit confirmation tokens; status/history; maintenance window scheduling.
- **Backend:** PostgreSQL backup command orchestration through fixed allowlisted binaries (no shell/arbitrary paths), encryption at rest using the same archive/key model, checksum/manifest, restore to isolated target/DSN first, schema compatibility checks and migrations, atomic cutover after stopping writers, rollback plan, helper/systemd integration with privilege separation, disk-space checks.
- **Security:** no arbitrary command/DSN injection; DSN credentials from environment/secret store never logged; backup files owner-only; master/recovery key custody; restore requires privileged permission + typed confirmation; audit every state transition; fail closed on checksum/schema mismatch; denial of cross-tenant/path traversal.
- **Open decisions:** logical vs physical vs both; PITR retention; whether live cutover requires server restart/helper; maintenance-window UX; off-host storage target and at-rest encryption.
- **Acceptance criteria:** real PostgreSQL 16.2 integration tests creating/verifying/restoring backups in a disposable schema/cluster, schema-version upgrade path M8/M9→current, tamper/wrong-key tests, cutover/rollback drill evidence on Linux WSL/systemd, disk-full/failure-injection tests, no secret leakage, docs/runbook/OpenAPI, gates G-C15/G-C19/G-B16 evidence.

---

## F-04 — Remote monitoring collectors and multi-server metrics

- **Description:** Collect host/instance metrics from remote Agents/servers and aggregate across a fleet. M9 has a local-only non-root collector and reports unsupported platform metrics explicitly.
- **User value:** Operators can monitor CPU/memory/disk/network/health per server and compare servers in one dashboard.
- **Dependencies:** M4 Agent protocol/heartbeat, M12 remote Agent mTLS enrollment/multi-server control plane, M9 metrics store/UI, time-series retention/scale; G-D05/D08.
- **Target milestone:** M12.
- **API:** extend metrics ingest in Agent protocol/heartbeat or `POST /api/v1/agents/metrics` (mTLS auth); `GET /api/v1/servers/{id}/metrics`/existing query with real server_id; bounded retention/config; no remote command execution.
- **Backend:** Agent-side collector (read-only, non-root, bounded resource use) reusing platform collectors; signed/authenticated metric batches with sequence/dedupe; central storage partition/index/retention by tenant/server; stale/offline detection; backpressure handling.
- **Security:** Agent identity/mTLS and replay protection; no root; metric payload validation and bounds; server_id tenant scoping; redaction; no host filesystem/process access beyond documented metrics; rate limits and quota for metric volume.
- **Open decisions:** metric set and sampling interval; transport (heartbeat batch vs dedicated stream); retention tiers/aggregation granularity; push vs pull.
- **Acceptance criteria:** Linux Agent collector tests, real Agent→server mTLS integration test with two servers, tenant isolation, stale/offline and backpressure tests, storage sizing/retention boundary tests, dashboard UI tests with multi-server comparison, docs/OpenAPI, G-D05/D08 evidence.

---

## F-05 — ACME/certificate automation, firewall/nftables orchestration, port hopping

- **Description:** Automated TLS cert issuance/renewal (ACME), dynamic firewall/NAT rendering and port-hopping to reduce abuse/blocking. M9 only exposes approved static config templates and existing M5 cert/config behavior.
- **User value:** Lower manual TLS/firewall operations and better resistance to port blocking.
- **Dependencies:** M3 helper root systemd/nftables integration, M5 core config/cert model, M8 client config renderer, outbound network policy/DNS providers; security review; explicit M10 authorization.
- **Target milestone:** M10.
- **API:** certificate/ACME account/order endpoints; firewall rule preview/apply endpoints integrated with approved helper operations; port-hopping config schema validated by pinned Core version capabilities; audit and task history.
- **Backend:** ACME client/state machine (accounts, orders, challenges), DNS-01/HTTP-01 provider adapters, renewal scheduler, encrypted key storage, helper typed operations for nftables/systemd (no arbitrary commands/units), renderer updates for pinned Core port-hopping/config, idempotent operations/leases, certificate health alerts.
- **Security:** root helper remains fixed-command/allowlisted; no arbitrary nft/systemctl args; ACME account key/private keys envelope-encrypted; SSRF/DNS provider credential protection; no insecure TLS; rate limits; audit; fail closed on validation; rollback on failed apply; cross-tenant isolation.
- **Open decisions:** supported ACME CAs/DNS providers; DNS provider credential model; challenge types; whether firewall rules are generated per instance or global; port-hopping ranges/protocol support and client compatibility.
- **Acceptance criteria:** real ACME test fixture/CA or staging integration evidence, renewal/rollback tests, helper root tests, firewall renderer tests without arbitrary rules, pinned Core config validation, client config renderer tests, audit/redaction, docs/OpenAPI, M10 gates.

---

## F-06 — Remote Agent enrollment, mTLS, multi-server and HA control plane

- **Description:** Remote Agents over mTLS, multi-server enrollment, fleet scheduling and HA/centralized operation. M9 is single-server/local-agent.
- **User value:** Manage multiple servers/control planes from one panel with secure remote transport.
- **Dependencies:** M4 Agent protocol, M1/M2 identity/keys, M11/M12 deployment modes, PostgreSQL, distributed rate limits/jobs/cursors/alerts, certificate lifecycle, F-04/F-05.
- **Target milestone:** M12 (HA/final in M13).
- **API:** enrollment tokens (one-time/expiring), Agent mTLS endpoints, server registration/rotation/revocation, server health/capabilities, distributed job leasing APIs, multi-replica health/readiness.
- **Backend:** mTLS PKI/cert rotation via authd/helper; Agent enrollment/attestation state machine; server-scoped operations; distributed leases/idempotency; session/rate-limit store; cursor keys shared; job/alert workers with leader election or safe concurrent leases; PostgreSQL migrations/tests; load/HA behavior.
- **Security:** mutual TLS with pinned CA/rotation, replay protection, no shared static secrets, enrollment token one-time/hashed/expiring, per-server authorization and tenant scope, audit, secure key storage, no plaintext transport, fail-closed revoked Agents, DoS bounds.
- **Open decisions:** PKI enrollment/rotation mechanism; Agent identity attestation level; HA topology (active-active vs active-passive); session store sharing; clock skew tolerance; upgrade/version compatibility.
- **Acceptance criteria:** real multi-process/multi-server mTLS tests, enrollment/rotation/revocation tests, replay/tamper tests, failover/lease tests, load targets per G-D05, cross-server tenant isolation, docs/OpenAPI/runbooks, M12 gates.

---

## F-07 — Final hardening, performance, accessibility and release readiness

- **Description:** M13 final hardening: performance/scale benchmarks against defined targets, security assessment remediation, operational disk-full/retention validation, backup/DR drills, full accessibility audit, release packaging/versioning, dependency/SBOM review and final gate closure.
- **User value:** Production-ready, auditable, supportable platform with measured capacity and recovery guarantees.
- **Dependencies:** M10–M12 implementations, F-01..F-06 as applicable, G-D05/D08, G-C19, G-B19; defined capacity targets.
- **Target milestone:** M13.
- **API:** no feature API mandated; optional operational endpoints for health/diagnostics/limits finalized; API compatibility/freeze checks.
- **Backend:** benchmarks/fixes for heartbeat/usage ingest/auth/subscription delivery/metrics/reports; bounded resource resilience (disk full, memory, slow DB), retention job evidence, graceful degradation, final migration/upgrade matrix (all prior versions), release build/verification/manifest.
- **Security:** full threat-model/security test pass (secret canaries across all outputs, CSP/XSS/CSRF/cookie/rate-limit/RBAC/tenant matrix, dependency CVE/license review, SBOM, race detector if toolchain available, backup/restore drill, incident runbooks).
- **Open decisions:** final capacity targets (fleet size, events/s, latency SLOs); supported browser matrix; release distribution model (personal-use scope); whether to add external SIEM/OTLP.
- **Acceptance criteria:** documented benchmark report meeting or explicitly accepting limits, no open high/critical security findings, complete matrix/gate evidence, upgrade/rollback/DR drill logs, final acceptance report and signed release manifest.

---

## F-08 — Log persistence, streaming and external observability sink

- **Description:** Persist/forward structured logs beyond the bounded in-memory ring, stream logs to the UI in real time, and optionally export metrics/logs to standard observability systems (e.g., OTLP/Prometheus). M9 exposes only the bounded redacted in-process ring.
- **User value:** Retain diagnostics across restarts and integrate with existing monitoring/SIEM stacks.
- **Dependencies:** F-02 optional external sink controls, retention/disk policy, log redaction pipeline, M9 logging buffer/API, M12 deployment modes; G-C15/G-B19.
- **Target milestone:** Post-M10 (M11/M12 recommended).
- **API:** cursor-based log export/read with filters; optional SSE/WebSocket stream (authenticated, bounded); no filesystem path parameter; optional metrics scrape/export endpoint with allowlisted metrics and auth/network policy.
- **Backend:** structured log sink with rotation/retention/owner-only permissions, redaction before write, bounded queue/backpressure, tamper-aware access, request correlation IDs; optional metrics exporter; streaming fan-out with client bounds.
- **Security:** redaction canaries before persistence/stream; no raw secrets/tokens; auth/permission and tenant scoping on exports/streams; rate/length limits; no arbitrary file reads; stream auth expiry; exporter least privilege and network restriction.
- **Open decisions:** sink format/location; retention; whether to add OTLP or Prometheus compatibility; stream transport; inclusion of audit events (separate immutable chain already exists).
- **Acceptance criteria:** redaction canary tests across persisted/streamed/exported logs, rotation/retention/disk-full tests, reconnect/backpressure tests, auth/tenant isolation, real browser stream test if implemented, docs/OpenAPI, G-C15/G-C19 evidence.

---

## F-09 — Distributed scheduler and durable job retries/backoff

- **Description:** M9 scheduled jobs use bounded single-process ticks with DB leases. Add distributed workers, configurable retry/backoff policies, dead-letter/requeue UI and run-history retention.
- **User value:** Reliable maintenance jobs across HA replicas with transparent failure recovery.
- **Dependencies:** M4/M9 task/job models, M12 HA/multi-replica, PostgreSQL, F-01 approval for sensitive jobs, G-C19.
- **Target milestone:** M12/M13.
- **API:** job run history endpoint; retry policy fields on job definitions (bounded backoff max); requeue/cancel/ack (permission-gated); lease diagnostics; dry-run already exists.
- **Backend:** worker lease claim with graceful release/renew, bounded attempts/backoff/jitter, dead-letter state, idempotent execution keys per scheduled slot, audit, disk/queue bounds, clock skew handling.
- **Security:** same allowlisted kinds only; no arbitrary job code; requeue/cancel requires job:write + audit; backoff bounds prevent retry storms; tenant scoping; no secret leakage in job errors.
- **Open decisions:** schedule horizon/timezone DST policy; retry maxima; dead-letter retention; worker count/affinity.
- **Acceptance criteria:** multi-worker lease/contention tests on PostgreSQL, crash/restart/expired-lease recovery, retry/backoff/dead-letter tests, idempotency per slot, UI history/requeue tests, docs/OpenAPI, G-C19 evidence.

---

## F-10 — Billing, cost calculation and commercial plan management

- **Description:** Explicitly out of scope: H2MP subscription "plans" are configuration templates, not billing. If ever required, add billing/cost/payment integration.
- **User value:** Commercial operators could charge users and reconcile payments; not needed for personal-use scope.
- **Dependencies:** product/pricing decisions, payment provider integration, tax/legal review, subscriptions/analytics, webhooks/notifications, idempotency/audit, security review.
- **Target milestone:** Not scheduled / out of scope (requires explicit scope change; likely beyond M13).
- **API:** products/prices, billing accounts, invoices, payments/webhooks (signed, idempotent), entitlement sync; no card data stored in H2MP.
- **Backend:** payment provider adapter/tokenization, invoice ledger, idempotent webhook processing, reconciliation reports, dunning; strict separation from M8/M9 subscription delivery semantics.
- **Security:** PCI scope minimization (hosted payment fields), webhook signature verification/replay protection, secrets envelope encryption, audit, RBAC, tenant isolation, no card storage, fraud/rate limits.
- **Open decisions:** whether billing exists at all; provider; currency/tax; invoice numbering; grace/blocking policy; refunds.
- **Acceptance criteria:** explicit approved specification + legal/security review, provider sandbox E2E, webhook replay/tamper tests, invoice reconciliation, audit/redaction, docs/OpenAPI, no impact on existing subscription semantics without migration plan.

---

## F-11 — Shared/global dashboards and report subscriptions

- **Description:** M9 dashboard preferences and saved views are per administrator. Add shared dashboards, role-visible layouts, report snapshots and scheduled report delivery.
- **User value:** Teams can standardize operational views and receive periodic reports.
- **Dependencies:** M2 RBAC, M9 dashboard/saved views, F-02 delivery channels for report emails, F-04 multi-server metrics, export/redaction.
- **Target milestone:** Post-M10 backlog.
- **API:** dashboard templates CRUD with visibility scope (`private|role|tenant`), clone/assign, report schedule CRUD, export snapshot (CSV/JSON/PDF if approved) endpoints.
- **Backend:** template persistence/versioning, permission-filtered rendering per viewer, scheduled report snapshots via allowlisted job kind, bounded exports, audit.
- **Security:** server-side authorization filtering per viewer (never cache permission-dependent aggregate for wider scope); no secret leakage; tenant/RBAC scoping; report links authenticated; rate/export size limits.
- **Open decisions:** sharing model (permission-based vs group-based); PDF rendering dependency; report retention; whether global admins can broadcast layouts.
- **Acceptance criteria:** shared-template authorization tests (role changes affect visibility), clone/update/delete, scheduled snapshot redaction/bounds, export tests, Playwright, docs/OpenAPI, audit coverage.

---

## F-12 — RTL/localization and additional browser support

- **Description:** M9 ships English UI with vue-i18n and modern evergreen browser target (`es2022`). Add RTL layouts, additional locales, and documented legacy browser support if required.
- **User value:** Accessibility/international usability for non-English operators.
- **Dependencies:** M9 i18n/design system, translation/QA process, RTL CSS review, browser test matrix.
- **Target milestone:** Post-M10 backlog.
- **API:** no API change required; locale preferences may use existing admin preference endpoint.
- **Backend:** locale-aware formatting/timezones where applicable, validated locale allowlist.
- **Security:** translation strings are static bundles, no runtime HTML injection; CSP unchanged.
- **Open decisions:** supported locales, RTL layouts, browser matrix (e.g., Safari/Firefox minimum versions), translation governance.
- **Acceptance criteria:** all views localized with no hard-coded user-facing strings, RTL visual/a11y checks, Playwright projects for supported browsers, docs/design-system update, no CSP regressions.

---

## F-13 — Webhooks/outbound event subscriptions for platform events

- **Description:** User-configurable outbound webhooks for platform events (operations, alerts, audit, backup) with signed payloads and retries, distinct from alert notification channels.
- **User value:** Integrate H2MP events with external automation/ITSM without polling.
- **Dependencies:** F-02 outbound security/retry infrastructure, audit/event allowlist, SSRF protections, secrets storage, rate limits.
- **Target milestone:** Post-M10 backlog.
- **API:** webhook endpoint CRUD (URL, event allowlist, encrypted signing secret), test/rotate secret, delivery history/redeliver; events emitted with bounded redacted payloads.
- **Backend:** transactional outbox/queue with retries/backoff, HMAC signature/timestamp/replay headers, dedupe, bounded payload, egress allowlist, delivery retention.
- **Security:** SSRF/DNS pinning/private-IP rejection, TLS verification, signing secret write-only, redacted payload allowlist, no secrets in events, bounded response/timeouts, rate limits, auth/tenant scoping, audit.
- **Open decisions:** event catalog/schema versioning; signature scheme; delivery retry window; whether webhooks share F-02 channel config.
- **Acceptance criteria:** local test receiver integration tests, signature/replay/retry/dead-letter tests, SSRF canaries, tenant isolation/RBAC, redaction canary tests, docs/OpenAPI, audit.

---

## F-14 — API explorer hardening / generated SDKs and CLI parity for M9 features

- **Description:** M9 API explorer uses the live OpenAPI document and executes requests with session/CSRF. Future work could generate typed SDKs/clients and extend CLI coverage to M9 resources (dashboard, plans, jobs, alerts, backups, groups, etc.).
- **User value:** Easier automation/integration and consistent admin workflows outside the web UI.
- **Dependencies:** frozen OpenAPI 3.1 contract, codegen tool review/provenance, CLI session/auth flows, parity tests.
- **Target milestone:** Post-M10 backlog (SDK/codegen requires dependency review).
- **API:** OpenAPI remains single source of truth; no new server endpoints required beyond current M9 contract; possible pagination/ETag refinements.
- **Backend:** optional SDK generation pipeline; CLI commands call the same services/API and audit; redaction/secret-fd handling for one-time tokens/recovery keys.
- **Security:** generated code reviewed/pinned/allowed by dependency policy; no secrets in argv/output; CSRF/Origin; same RBAC/tenant checks; no admin bypass endpoints.
- **Open decisions:** which languages/targets to generate; whether to vendor generated code; CLI scope vs web-only operations (e.g., backup recovery key handling).
- **Acceptance criteria:** OpenAPI parity lint, generated client compile/tests for chosen language(s), CLI↔API parity tests for selected workflows with audit/task records, no dependency-policy violations, docs updated.

---

## Prioritization note

Recommended order if the project continues: (1) close M10 if authorized (F-05 + related hardening), (2) F-04/F-06 multi-server/Agent work with F-03 DR, (3) F-01 approval + F-02 external channels + F-09 scheduler hardening, (4) F-08/F-13 observability/events, (5) F-11/F-12/F-14 usability/ecosystem, with F-07 final hardening closing the release gate and F-10 billing remaining out of scope unless the product scope explicitly changes.
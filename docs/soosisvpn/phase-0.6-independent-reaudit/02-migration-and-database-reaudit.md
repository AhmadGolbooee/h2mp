# 02 — Migration and Database Re-Audit

**Area verdict: `NOT READY` (design-level partial)**  
**Evidence:** static inspection of Phase 0.5 doc 01 and actual migrations/runner; no migrations/tests executed. Runtime **NOT VERIFIED**.

## 1. What Phase 0.5 correctly resolved (verified statically)

- **FK-safe SQLite rebuild:** doc 01 §1 adds `-- h2mp:foreign_keys=off` runner extension with dedicated connection, `PRAGMA foreign_keys=OFF` outside transaction, `BEGIN IMMEDIATE`, `PRAGMA foreign_key_check` before commit, re-enable after; rebuild order/copy/drop/rename/child FKs specified. This addresses the actual `migrations/runner.go:161-176` single-transaction and `sqlite.go:103` `foreign_keys=1` constraint at design level. Requires code change to runner before migration is executable; no runtime evidence.
- **Canonical online schema:** doc 01 §2.1/§3.1 defines `online_sessions(tenant_id,instance_id,auth_id PK,user_id,subscription_id)` matching doc 02 §6.3; contradictory `subscription_key` removed.
- **Usage/retention SQL:** doc 01 §6 lists exact changes needed for `PruneUsageBefore`, `InsertEvent`, `InsertUsageEvent`, bucket/usage/quota queries, including `subscription_key` and new `ON CONFLICT`; this addresses MIG-03/DB-04 at design level.
- **Gaps/baselines:** `accounting_gaps.subscription_id` and `usage_retention_baselines.subscription_key` added/backfilled; gap scope defined in doc 02 §6.3.
- **Hard delete:** doc 01 §5 defines API path/permission/confirm/transaction/FK/outbox/audit (but see partial issue).
- **Paired DDL:** doc 01 §2/§3 provides explicit SQLite and PostgreSQL DDL for all changed/new tables, fixed `GLOB`/`X''`/JSONB/bytea/boolean/FK ordering, constraints/indexes/triggers. Static inspection found no obvious SQLite-only syntax in PG DDL; no PostgreSQL execution performed.
- **Financial constraints/triggers:** refund amount/active-order/reversal uniqueness/cap, order/payment/topup checks, wallet actor/owner checks, notification leases/attempts, outbox task FK/lease fields, sensitive-op nullable token hash/encrypted secrets, append-only ledger/audit roles specified.

## 2. Independent findings

### MIG-04 — HIGH — PARTIALLY RESOLVED: hard-delete API still contains unresolved state/error choices
- **Affected spec:** Phase 0.5 doc 01 §5 (line 970).
- **Evidence:** The section states the endpoint/transaction but error/conflict conditions are written as unresolved questions: “active operation? define allowed statuses all except none; ... active paid order pending maybe conflict require reconciliation? ... define reject if `order_fulfillments` non-terminal referencing subscription; else allowed.” There is no closed, deterministic mapping of subscription status/order fulfilment state to 200/409/404 and no exact audit result for conflict/idempotent replay.
- **Failure scenario:** Two implementations choose different conflict rules for active/refund-pending/paid-order subscriptions; a client/retry cannot know whether delete is allowed or idempotent; gift deletion vs admin deletion race differs.
- **Required next action:** Replace questions with exact preconditions/conflict code table (per subscription status, fulfilment status, pending operations/refunds), exact idempotency/replay response, and tests.

### MIG-08 — MEDIUM — PARTIALLY RESOLVED: implementation inventory still incomplete
- **Affected spec:** Phase 0.5 doc 01 §6, doc 02 §6.3, docs 03/04.
- **Evidence:** Phase 0.5 covers DB/accounting/online/authd paths, but does not enumerate all secondary user-ID/single-active code paths: `app/alerts.go`, `app/monitoring_live.go`, dashboard/analytics queries, `domain/subscription.go:9-19` status enum, UI views, and tests that encode one-active/user-scoped semantics (as identified in Phase 0.2 review 01 §1.1/§1.2). It also does not map each path to an acceptance test.
- **Failure scenario:** Implementation follows only authd/DB changes; monitoring/alerts/plans/UI still refer to one active subscription/user-level quota/status, producing cross-sub display/permission/quota behavior or broken tests.
- **Required next action:** Add complete file/function/UI/test change inventory with expected user-aggregate vs subscription-detail semantics and tests.

### NEW-01 — HIGH — Quota migration conflicts for user-subject + access-profile quotas with same period; new-subscription quota initialization unspecified
- **Affected spec:** Phase 0.5 doc 01 §4.3 (profile quota clone), doc 02 §4; Phase 0.3 doc 01 §5.3.
- **Source evidence:** Actual `0003_users_accounting.sql:100-117` (`traffic_quotas`) unique enabled index is `(tenant_id,subject_type,subject_id,period) WHERE enabled=1`; a user can have an enabled `subject_type='user'` quota for period P and an enabled `subject_type='access_profile'` quota for the same period P (different subject_type/subject_id). Existing evaluation loads both (`store/sqlite/accounting.go:149-156`; `app/accounting.go:336-363`). Phase 0.5 doc 01 §4.3 updates user-subject quota in place to `(subject_type='subscription', subject_id=S.id, period=P)` and then clones the profile quota `(subject_type='subscription', subject_id=S.id, period=P)`. No precedence/merge rule exists; preflight only blocks duplicate enabled quotas per subject/period, not this cross-subject conflict.
- **Failure scenario:** Migration backfill hits unique index violation on `traffic_quotas` for users with both quotas in the same period (real existing configuration); migration aborts/fails. If an implementer chooses arbitrary precedence, quota semantics change (e.g. drops one limit/action). Additionally, Phase 0.5 defines quota cloning only for migration; creating a second/new subscription after migration has no exact quota initialization rule (clone access-profile quotas? default quotas? no quotas?), so sibling subscription isolation/quota behavior is undefined.
- **Required next action:** Define exact precedence/combination for user+profile quotas same period (e.g. deterministic strictest/combined transformation with explicit semantics), include in preflight/mapping/post-checks; define new subscription quota initialization from access-profile/default/explicit admin quotas; add fixtures/tests.

### NEW-06 (related) — HIGH — Normative sections still contain unresolved questions/tentative decisions
- **Affected spec:** doc 01 line 970 (MIG-04); doc 03 line 66 (FIN-03 withdrawal version); doc 05 lines 26/40/41/100/104 (OPS-02/OPS-03); doc 06 line 50 (RET-01 token_consumed_at). Full details in `09-new-findings.md`.
- **Failure scenario:** Implementers must guess critical error/ciphertext/state/unit/retention behavior; specifications are not implementation-ready.
- **Required next action:** Replace all questions/alternatives with one normative choice and add tests; re-audit.

## 3. SQLite/PostgreSQL parity observations

- DDL static parity looks consistent for repaired fields: `sensitive_operation_requests.requested_by_admin_telegram_id` nullable + `requested_by_telegram_id`; `refunds.version`; support unique index with `(tenant_id,conversation_id,direction,telegram_message_id)`; notification/outbox retention indexes; triggers/functions paired.
- **Unverified:** No SQLite or PostgreSQL execution occurred. The `-- h2mp:foreign_keys=off` runner extension is not present in current source; implementation must add it and tests. PostgreSQL DDL execution/role/trigger tests not run; static inspection cannot certify no parser/constraint error.
- `authd/offline.go:152` state cap (NEW-05) is not a schema issue but is a migration/protocol data-store limit; see authd report.

## 4. Area conclusion

Most Phase 0.4 DB/migration findings are genuinely addressed in specification, but MIG-04/MIG-08 remain partial and NEW-01 is a concrete migration correctness failure; runtime execution is absent. **NOT READY** until corrected/re-audited.

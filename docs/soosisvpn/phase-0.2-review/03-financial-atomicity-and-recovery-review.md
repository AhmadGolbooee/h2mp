# 03 — Financial Transactions and External Effects Review

**Area statuses:**
- **Financial transaction boundaries: `READY WITH CONDITIONS`**
- **External-effect recovery: `NOT READY`**

## 1. Verified existing transaction, idempotency, and audit implementation

| Source | Verified behavior / limitation | Classification |
|---|---|---|
| `implementation/internal/store/sqlite/sqlite.go:93-106` | SQLite DSN sets `busy_timeout(15000)`, `journal_mode(WAL)`, `synchronous(FULL)`, `foreign_keys(1)`, `_txlock=immediate`. Write transactions serialize. | Verified existing capability |
| `implementation/internal/store/sqlite/sqlite.go:177-201` | `WithTx` begins transaction, reuses existing tx if already bound, rolls back on error, commits at end. | Verified existing capability |
| `implementation/internal/store/postgres/postgres.go:110-134` | PostgreSQL `WithTx` uses `db.BeginTx(ctx, nil)` default read committed; no automatic retry on serialization/deadlock; nested calls reuse tx. | Verified limitation |
| `implementation/internal/store/postgres/accounting.go:384-389` | Existing row-lock pattern `SELECT id FROM users ... FOR UPDATE` in `LockUser` (`sqlite/accounting.go:402` equivalent). | Verified existing capability (limited scope) |
| `implementation/internal/app/authd.go:316-419`; `app/accounting.go:176-292`; `app/subscriptions.go:184-277` | Existing public app methods each open their own `store.WithTx` and authorize independently; they cannot be composed into one transaction by calling multiple methods/HTTP APIs. | Verified limitation |
| `implementation/internal/api/handler.go:401-407` | Idempotency middleware runs only when `rt.Idempotent && rt.CacheResponse` and request has `Idempotency-Key`; routes with `CacheResponse: false` skip middleware replay (e.g. create user/subscription in `api/routes.go:223-224,311-312`). | Verified limitation |
| `implementation/internal/app/idempotency.go:10-15` | Stored idempotency response TTL is 24 hours; only successful (2xx) responses are stored by middleware (`api/idempotency.go:214-224`). | Verified limitation |
| `implementation/internal/store/migrations/sqlite/0001_identity_audit.sql:152-167` | `idempotency_keys` unique `(tenant_id, principal_id, endpoint_scope, key)`, request hash, response body/status; suitable for request replay only with 24h TTL, not permanent financial uniqueness. | Verified existing capability/limitation |
| `implementation/internal/api/idempotency.go:124-232` | Idempotency claims pending row, serializes per-process keyed mutex, waits bounded 2s, stores completed response, releases on error; scope binds tenant/principal/method/route/path/query/body. | Verified existing capability; not a substitute for durable commerce keys |
| `implementation/internal/store/migrations/sqlite/0001_identity_audit.sql:169-205`; `0005:8-60`; `0012` | Append-only hash-chained audit events, chain sequence, triggers/retention tombstones. | Verified existing capability |
| `implementation/internal/app/service.go:45-130` | Audit metadata sanitization/redaction; `prepareAudit` adds request ID/IP/UA. | Verified existing capability |
| `implementation/internal/app/accounting_ingest.go:605-1007` | Accounting sweep runs expiry/quota/reservations per tenant; updates user status/queues kick tasks; existing background ticker invokes it (`server/server.go:564-584`). | Verified existing capability/limitation (user-scoped) |
| `implementation/internal/app/accounting.go:814-853` | Kick tasks use existing operations engine (`s.opsEngine.EnqueueOn`) inside transaction; executed asynchronously by Agent; target `AuthIDs: []string{userID}`. | Verified existing capability (asynchronous external effect) |
| `implementation/internal/server/server.go:533-584` | Server ticker runs monitoring/jobs/remote lifecycle/accounting sweep; authd coordinator push runs separate goroutine (`server/authd_internal.go:416-449`); no commerce/external-effect outbox worker exists. | Verified limitation |
| `implementation/internal/app/notifications.go:348-428`; `0012_m13_hardening.sql:9-29` | Existing notification deliveries have status/attempts/backoff/dead_letter and retry worker for admin webhook alerts only; not customer commerce notifications. | Verified existing capability (separate domain) |
| `implementation/internal/app/backup.go`; `internal/backup/archive.go` | SQLite backup `VACUUM INTO` snapshot + encrypted archive; no live cutover in API restore; offline restore in `install/restore.go`. | Verified existing capability/limitation |

## 2. Assessment against required financial guarantees

### 2.1 Database-atomic operations (can be guaranteed inside one H2MP DB transaction)

The proposed design can achieve the following **if** new transaction-aware app helpers and concrete constraints/indexes/locks are implemented:

- Order/payment state transitions, `order_settlements` unique per order, `order_fulfillments` unique per order.
- Wallet ledger entries + wallet balance update in same transaction with wallet row lock/serialization; append-only ledger triggers.
- Commerce notification outbox and `external_effect_outbox` intent rows in same DB transaction.
- Audit event append in same DB transaction (using existing audit tx helper).
- Durable idempotency/unique keys in commerce tables (independent of 24h `idempotency_keys`).

Required conditions/corrections:
1. **Concrete transaction-aware service API:** existing public app methods each own their transaction; Phase 0.1 proposes transaction-aware helpers but does not define their exact signatures/repositories/locking scope. Must be designed/tested before settlement implementation.
2. **Exact constraints/indexes:** `order_settlements UNIQUE(order_id)`, `order_fulfillments UNIQUE(order_id)`, `payment_decisions UNIQUE(payment_id)`, ledger unique idempotency keys and semantic reward/commission uniqueness, withdrawal/refund unique keys; must exist as real DB constraints, not just prose.
3. **Locking/retry:** SQLite immediate transactions serialize writes; PostgreSQL read committed requires explicit row locks/advisory locks and retry policy for deadlocks/serialization. Phase 0.1 proposes per-customer advisory lock/lock ordering/retry but not exact repository SQL/retry helper; must be specified and tested.
4. **Exact split-payment settlement:** settlement/calculation occurs once per order (`order_settlements`), not per payment; reward/commission entries reference settlement ID with unique keys; no duplicate on concurrent approvals. This is sound in design but requires concrete DDL + concurrency tests.
5. **Floor rounding/debt/refunds:** policy is clear; exact ledger reversal keys/debt settlement application order and constraints must be specified in migration DDL/tests; no rewriting ledger.

### 2.2 External operations (cannot be guaranteed by DB transaction)

The following are external and **not** covered by a DB commit:

- Agent commands/tasks and Core `/kick` execution (operation engine/Agent polling; Core actions).
- Authd state updates (local coordinator push or remote Agent → authd control socket).
- Hysteria Core configuration/changes (Agent/Helper/Core).
- Telegram messages (including receipt forwarding and customer notifications).
- Manual representative withdrawal bank payout.

The Phase 0.1 docs correctly state DB transactions cannot be atomic across these in several places (e.g. `01-final-architecture.md`, `02-database-and-financial-design.md`, `03-multiple-subscriptions-design.md`). However, **external-effect recovery design is not implementation-ready**:

#### Blocking 1 — Outbox/operation state machine is only a table idea
- Phase 0.1 proposes `external_effect_outbox` columns/statuses (`pending|dispatched|succeeded|failed|dead_letter`) and `external_effect_outbox` intents, but does **not** define:
  - exact producer contracts (what writes rows for Authd sync vs Agent kick vs Core enforcement; aggregate types/IDs; dedupe keys; payload schema);
  - worker ownership/lease/claim semantics (SQLite single process vs PostgreSQL concurrent workers; `FOR UPDATE SKIP LOCKED`/lease column?);
  - retry/backoff/max attempts/dead-letter policy and alerting;
  - idempotent handler semantics for each effect kind (e.g. re-enqueue Agent kick task; Authd sync is full-state push; Core config/kick is per auth ID);
  - reconciliation jobs/queries comparing desired DB state (subscription status/expiry/quota/delete) with observed Authd/Agent/Core/online evidence and refreshing state;
  - compensating actions when external effect cannot be applied/permanently fails (e.g. need admin reconciliation, resync, or business compensation), and how failure is surfaced to customer/order/subscription UI.
- **Classification:** Blocking issue for external-effect recovery readiness.

#### Blocking 2 — "No paid-but-unfulfilled state" claim is inaccurate
- Phase 0.1 `02-database-and-financial-design.md` states `paid` and fulfillment/settlement are committed atomically and there is no externally visible paid-but-unfulfilled state. But actual service availability depends on external Authd/Agent/Core effects which are asynchronous and can fail/lag. DB records can be `paid`/subscription created while Core/Authd has not yet fetched/applied state or Core kick has not happened.
- Without explicit external fulfillment status/observability, customers could receive a paid status/delivery while service is not active, or admin UI could claim fulfilled when external effect is pending/failed.
- **Required correction:** separate:
  - DB commercial settlement (`paid`/`settled`, ledger/order/subscription rows committed) and
  - external fulfillment/propagation state per subscription/operation (`pending`, `applied`, `failed`, `reconciling`, `delivery_blocked`) or equivalent operation tracking + reconciliation evidence;
  - customer delivery eligibility should consider authoritative state and external readiness assumptions; do not claim full service fulfillment solely from DB commit. Define how pending/failed external effect is handled (retry, admin alert, reconciliation, compensating/refund path if permanently unable to fulfill).
- **Classification:** Blocking design correction.

#### Blocking 3 — Workflow risks for paid-but-unfulfilled / unearned service
Specific workflows needing explicit failure handling:
- **New/renewal/add-on settlement commits DB subscription/quota/expiry, then Authd/Agent sync fails:** DB says paid/active; clients may fail auth/use stale snapshot. Need durable sync outbox, reconciliation, status/alert.
- **Order fulfillment commits H2MP DB user/subscription under new mult-sub model, then external enforcement/prepare fails:** order `paid` with pending service; define retry/compensation/refund path.
- **Refund commits reversal/debt and DB subscription disable, then external Core still allows existing streams until kick/sync:** need reconcile/kick retry; customer may have brief service after refund; define acceptable bounds and enforcement.
- **Gift deletion commits DB subscription row removed, then Authd/Agent snapshot/kick lags:** existing gift auth could persist until next sync/kick; need explicit bounded staleness/revocation strategy and reconciliation.
- **Payment approval commits payment/order state, then notification/outbox fails:** financial state is safe, notification retry at-least-once; no duplicate financial effect — okay if separated.
- **Receipt approval atomically changes payment/order/settlement but Telegram receipt group message is later unavailable/deleted:** metadata record remains; no image availability guarantee; not a financial correctness problem but requires honest UX.
- **Manual withdrawal mark-paid is admin action with no automated bank payout:** explicit second confirmation + audit; no external bank integration.

#### Blocking 4 — Reconciliation/compensation not concrete
- Existing H2MP has strong convergence patterns for Authd state (periodic full push `server/authd_internal.go:416-449`; Agent sync `agent/authd_sync.go:48-61`), Agent operations leases/retries (`ops` engine/agent assignments), accounting gaps/reconciliation. Phase 0.1 mentions reconciliation generally but does not design how commerce/external-effect state integrates with these specific mechanisms, nor how a failed/permanently failed external effect is distinguished from transient lag and surfaced.
- Required correction: define exact integration with existing operation tasks/audit and new outbox; worker lease/claim (SQLite/PostgreSQL), retry/backoff/dead-letter, idempotent handlers, reconciliation queries/evidence, compensating actions, operator visibility/commands, and tests for crash after DB commit / after external apply / duplicate handler invocation / permanent failure.

### 2.3 Guarantee matrix (current Phase 0.1 design)

| Required guarantee | Design feasibility/status | Conditions/evidence |
|---|---|---|
| No duplicate settlement | Proposed design: `order_settlements UNIQUE(order_id)` and locked transaction. | Requires concrete DDL/transaction-aware helper/locking tests. **Unverified.** |
| No duplicate rewards/commissions on split payments | Proposed design: calculation once per settlement; ledger unique keys. | Requires exact constraints + split-payment concurrency tests. **Unverified.** |
| Correct floor rounding | Proposed central integer helper floor; owner approved. | Not implemented/tested. **Unverified.** |
| Correct negative balance/debt settlement | Proposed ledger debt entries, future credits settle debt first. | Exact entry rules/constraints/locking/tests missing. **Unverified.** |
| Correct refund reversal | Proposed full-order only; reversal entries/debt; ledger append-only. | Exact reversal/debt constraints and external compensation path not fully specified. **Unverified.** |
| No wallet divergence from ledger | Proposed balance update + ledger insert same DB tx; reconciliation job. | Requires concrete row locks/constraints and reconciliation tests. **Unverified.** |
| No duplicate payment approval | Proposed `payment_decisions UNIQUE(payment_id)`, state lock, idempotency, confirmation. | Requires exact schema/concurrency/confirmation tests. **Unverified.** |
| No unauthorized/duplicate withdrawal | Proposed admin auth + second confirmation + reserve ledger + state guards. | Requires exact schema/API/challenge/replay tests. **Unverified.** |
| No service fulfillment without valid settlement | Proposed authoritative subscription/create in settlement DB transaction, external effects outboxed. | **External fulfillment state/reconciliation missing; paid-vs-external-pending contradiction must be corrected.** Blocking. |

## 3. Required corrections and evidence before financial phases

1. Add normative transaction-aware H2MP service contract (methods accepting tx store; locking order; idempotency; no external calls inside DB tx; exact SQLite/PostgreSQL behavior/retry).
2. Add exact DDL constraints/indexes for settlements, fulfillments, payment decisions, settlement reward uniqueness, ledger idempotency/reversal/debt, withdrawals, confirmations, outbox.
3. Replace vague "no paid-but-unfulfilled state" with explicit commercial settlement vs external fulfillment/propagation states, customer/admin visibility, retry/reconciliation/compensation, and refund option if permanently unfulfillable.
4. Specify `external_effect_outbox` worker/lease/retry/reconciliation/compensating-action design and integration with existing `ops.Engine`/Agent assignments/Authd sync.
5. Define audit/event/notification semantics for external pending/failed/reconciled state; avoid customer false claims of active service.
6. Required tests: DB failure injection at each step; external failure/lag after commit; duplicate handler invocation; worker crash/lease expiry; reconciliation convergence; split payment/duplicate approval; refund/debt/negative wallet; withdrawal reserve/release; no paid-but-unfulfilled silent state; restore/backup replay prevention. **No tests executed in this review.**

## 4. Conclusion

**Financial transaction boundaries: `READY WITH CONDITIONS`** — the DB-atomic financial model is conceptually sound and matches existing transaction/audit primitives if the specified helper/constraint/locking work is completed and tested.

**External-effect recovery: `NOT READY`** — the external-effect outbox/operation/reconciliation/compensation model is not yet concrete enough, and the documentation contains an inaccurate paid-but-unfulfilled claim that must be corrected before implementation.

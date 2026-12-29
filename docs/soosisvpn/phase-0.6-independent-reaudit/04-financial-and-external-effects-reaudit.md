# 04 — Financial Correctness and External-Effect Re-Audit

**Area verdict: `NOT READY` (one HIGH partial + documentation ambiguity; financial DDL largely resolved)**  
**Evidence:** static inspection of Phase 0.5 doc 03/01 and existing financial/DB/ops primitives; no financial tests executed. **NOT VERIFIED**.

## 1. Verified design resolutions

- **FIN-01:** `refunds` partial unique active order (`uq_refunds_active_order`), full-order amount trigger/function (`refunds_validate_amount_ins/upd`), ledger unique reversal link (`uq_ledger_refund_reversal`), reversal cap trigger in doc 01 §2.3/§3.3; doc 03 §2 exact reversal/debt flow, no ledger rewrite.
- **FIN-02:** doc 03 §1.1 transaction-aware service method list; §1.2 lock order/advisory lock/`WithTxRetry` SQLSTATE/commit ambiguity; §1.3 split payment/order/payment/top-up state machines; doc 01 constraints `orders` paid amount/status checks, `payments` purpose/order checks, `wallet_topups` no duplicate status, exact settlement/reward rules.
- **FIN-03 (main flow):** doc 03 §3 coherent customer bot request (no reserve) → web challenge/confirm → `processing` + `withdrawal_reserve` ledger (-amount) → reject/release or mark-paid zero marker → payout-card restricted; doc 04 §4/§5 card encrypted/secret separated; doc 01 `reseller_withdrawals` status processing/paid/rejected, unique sensitive_operation_id, ledger `withdrawal_paid` zero check.
- **FIN-04:** overpayment resolution enum/default `no_credit_writeoff`, explicit manual adjustment only web-confirmed/no rewards/second settlement; owner OD-13 policy gate.
- **FIN-06/FIN-07/FIN-08/FIN-09:** exact notification dedupe keys/evaluation/worker; transaction service signatures; PostgreSQL retry/commit semantics; wallet owner/actor/ledger constraints.
- **EXT-01..06:** outbox lease token/fencing/generation retry/dispatched reconciler/terminal/dead-letter/operator API/compensation; notification lease/attempt/worker/API; exact effect payload/dedupe/producer map; startup/restore gate; all design-level specified.

## 2. Independent findings

### FIN-03 / API-03 / NEW-06 — HIGH — PARTIALLY RESOLVED: unresolved withdrawal resource-version/precondition question in normative text
- **Affected spec:** Phase 0.5 doc 03 §3 line 66 (“withdrawal.version? withdrawals no version column; use status + amount check; add `version` column? ... define ... Fine.”); doc 01 `reseller_withdrawals` DDL has no `version` column; doc 04 `SensitiveOperationView.resource_version?` nullable; `withdrawal_decision` request has no explicit precondition schema.
- **Failure scenario:** Two implementations disagree whether a confirm/decision checks withdrawal version/status/amount only; race between two admin decision requests (one mark-paid, one reject) depends solely on service implementation; resource-change detection during challenge is not reproducibly enforceable/auditable; `resource_version` omitted vs null semantics differ.
- **Required next action:** Choose deterministic design: either add `version INTEGER/BIGINT NOT NULL DEFAULT 1 CHECK(version>=1)` to `reseller_withdrawals` in both dialects and increment/check on every transition/challenge/confirm, or formally define `resource_version` absolute/status+amount precondition with exact SQL; remove tentative text; add concurrent decision/resource-change tests.

### Note on financial static reasoning (no new financial double-credit found)

- Refund/reversal unique indexes + triggers prevent duplicate reversal for same refund/original and cap sum; full-order amount checked against `orders.amount_irr`; ledger append-only triggers/role revoke; `payment_decisions.payment_id UNIQUE` + `order_settlements.order_id UNIQUE` + `order_fulfillments.order_id UNIQUE`; order `paid_amount_irr <= amount_irr` and paid→equality; wallet debit/ledger same tx with lock order; withdrawal reserve/release/paid ledger entries idempotency keys.
- **Residual risk/ambiguity:** Wallet `owner_id` polymorphic no FK (service invariant/reconciliation); DB cannot directly enforce cumulative refund/reversal across deleted? append-only prevents delete; triggers cover. `wallet_topups` status derived from payments but admin list filter query needs join contract (minor API detail). No implementation/runtime evidence.
- **Static check passed:** Doc 01 DDL `wallet_ledger_entries` created after `refunds`/`reseller_withdrawals`; `sensitive_operation_requests` created before referencing tables; `refunds.version` and `requested_by_*` corrected. No SQLite-only syntax observed in PG financial tables.

### External-effect static reasoning

- Outbox `dispatched` transitions owned by reconciler; lease claim ignores dispatched; task idempotency key generation/attempt; manual retry increments generation/task key while dedupe key preserved; no stuck state left for healthy reconciler. Still no failure-injection evidence; `ops.Engine` existing behavior and new task key scheme require implementation tests.
- Backup scrub clears outbox payload/attempts and restore reconciliation regenerates from desired state (doc 06); for `other_allowlisted` unresolved payload cleared -> manual/dead-letter; specified but requires tests.
- Notification backup scrub clears payload for pending/failed; doc 06 says restore marks empty payload notifications dead-letter/manual; this can cause lost/delayed customer notifications after restore (not financial), documented; test needed.

## 3. Area conclusion

Financial constraints and withdrawal lifecycle are strongly improved; only FIN-03/API-03 resource-version ambiguity and implementation/test evidence remain. External-effect design is consistent statically but untested. **NOT READY** due HIGH partial FIN-03/API-03 and overall new high issues.

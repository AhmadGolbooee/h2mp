# 09 — Cross-Document Consistency Review

**Status:** Review complete at documentation level; **no implementation/runtime verification**. Phase 0.7 is final normative authority for specified areas; historical audits preserved unchanged.

## 1. Authority rule

For any conflict: **Phase 0.7 (`phase-0.7-final-design-remediation/`) > Phase 0.5 > Phase 0.3 > Phase 0.2 > Phase 0.1**, except historical audit reports (`phase-0.4-independent-audit/`, `phase-0.6-independent-reaudit/`) which are preserved as historical evidence only and never normative. Where historical docs remain with old text, they carry explicit Phase 0.7 withdrawal/supersession notes or the index/authority note declares Phase 0.7 authoritative. Owner-approved business decisions are unchanged and not reopened.

## 2. Conflicts found and resolved

| # | Conflict/ambiguity | Resolution in Phase 0.7 | Documents updated |
|---|---|---|---|
| 1 | Seven-day retention claimed owner-approved and imposed in Phase 0.3/0.5; owner now confirms assistant misunderstanding | Withdrawn entirely; no period/deletion/scrub/purge; safe default retain; `OD-14`; receipts/support architecture unchanged | Blueprint, docs README, Phase 0.3 README/05/07/03/06/08/09, Phase 0.5 README/01-06/owner-decisions/gate/acceptance/traceability, Phase 0.7 doc 13/10/README/08 |
| 2 | `traffic_quotas` active unique index vs user+profile quotas same period | Add `origin_key`; unique key includes origin; migration preserves both via `legacy_user` and `access_profile:<Q.id>`; new sub clones profile quotas; no drop/double-count | Phase 0.7 doc 05 §1/§3; Phase 0.5 doc 01 note |
| 3 | Protocol v2 negotiation deadlock; old Agent/CP strict JSON decoders | v1-safe HTTP header advertisement/opt-in; v1 body always at bootstrap; no old component parses new JSON; explicit mixed-version matrix/rollback | Phase 0.7 doc 04 §1; Phase 0.5 doc 02 note |
| 4 | Endpoint path typo `/agent/v1/authd-state` vs actual route `/agent/v1/authd/state` | Canonical path `/agent/v1/authd/state`; v2 manifest same path + batch subpath; legacy v1 ≤64 KiB unchanged | Phase 0.7 doc 04 §2; Phase 0.5 doc 02 note |
| 5 | Remote 64 KiB transport cap vs 64 MiB v2 state; local 4 MiB/8 MiB caps; timeouts 3–5s | Exact route-specific constants/limits/timeouts; manifest ≤256 KiB + batch ≤4 MiB route cap (signed batch ≤2 MiB) + local 64 MiB/60s; sequential batches/overall 120s; no global `MaxBodyBytes` increase | Phase 0.7 doc 04 §2, doc 05 §2; Phase 0.5 doc 02 note |
| 6 | Offline 4 MiB cap/v1-only WAL 16 MiB vs v2 50k identities | 32-shard offline state ≤64 MiB total (≤2 MiB/shard) with caps/corruption fail-closed; split WAL v1 16 MiB + v2 32 MiB, total 48 MiB, explicit backpressure/limits | Phase 0.7 doc 04 §3; Phase 0.5 doc 02 note |
| 7 | Activation state `disabled` missing in DDL; token served in `pending_activation`; deactivate drain contradiction; rollback questions | DDL adds `disabled` to activation state, `activating` to token status, + report fields; `validated_pending_activation` never served; token served only `activating` token/active state/rolling_back; exact transition/drain/restart/rollback matrix; no token in pending/idle/failed/disabled | Phase 0.7 doc 05 §2, doc 06 §1; Phase 0.5 doc 01/04/05 notes |
| 8 | Token validation failure HTTP/ciphertext ambiguity | Exact 422/200/409; failed/revoked ciphertext zero-length; retry pending only; no plaintext | Phase 0.7 doc 06 §1; Phase 0.5 doc 05 note |
| 9 | Withdrawal `version` absent; resource_version tentative | Add `reseller_withdrawals.version` both dialects; decision request `expected_version`; confirm exact version binding; change → 409 `resource_changed`, op cancelled, no ledger | Phase 0.7 doc 05 §2, doc 06 §4; Phase 0.5 doc 03 note |
| 10 | Hard delete conflict/error/idempotency questions | Exact allowed/blocking matrix, 404/409 codes/reasons, idempotency, transaction order/FK/history/outbox/audit | Phase 0.7 doc 05 §4, doc 01 §1 |
| 11 | Admin/customer detail API shorthand/open objects | Complete typed DTOs/pages/filters/auth/errors/sensitive exclusion; `product_snapshot:ProductSnapshot`, `settings:ProductSettings {}`, `parameters` typed union | Phase 0.7 doc 06 §3; Phase 0.5 doc 04 note |
| 12 | systemd `StartLimit*` in `[Service]`; helper/tmpfiles/panel-only tentative | StartLimit in `[Unit]`; complete unit/ordering/restart/drain; exact PanelOnly component set; fixed helper `tmpfiles.create` op; no unresolved alternative | Phase 0.7 doc 07 §1–§2; Phase 0.5 doc 05 note |
| 13 | Health/doctor `disabled`/state enum mismatch; hardcoded schema version | Same 7-state enum incl disabled; exact `/api/v1/system/bot`, `/healthz`, doctor/installer schemas; schema derived from `store.SchemaVersion` | Phase 0.7 doc 06 §1.5, doc 07 §4 |
| 14 | Refunded subscription status tentative; product capacity settlement tentative | Full refund sets subscription `revoked` (row/history preserved) + outbox target; capacity checked at order creation and under product lock at payment approval, reject 409 no ledger/reward, order failed/manual review/no auto credit | Phase 0.7 doc 02 NEW-06, doc 05 §5; Phase 0.5 doc 03 note |
| 15 | `token_consumed_at` retention unresolved | Retained as security audit timestamp; token hash/encrypted secrets cleared terminal; no periodic deletion | Phase 0.7 doc 13, doc 05 §2.3, doc 06 §4 |
| 16 | Phase 0.5 doc 03 idempotency/notification/outbox expiry/scrub reintroduced age deletion | All age-based deletion/scrub removed; rows/payloads retained; lease/retry/status behavior unchanged | Phase 0.7 doc 13, doc 07 §3; Phase 0.5 doc 03/04/06 notes |

## 3. Database / SQLite–PostgreSQL consistency

- Corrected deltas specified identically for both dialects: `traffic_quotas.origin_key` + five-column unique index; `reseller_withdrawals.version`; `bot_activation_state.status` includes `disabled` + nullable report state/token fields; retention columns nullable/informational.
- All other Phase 0.5 doc 01 paired DDL/constraints/triggers/FKs/roles remain target; no SQLite-only syntax in PG; `foreign_key_check` SQLite / real PG role/trigger/constraint tests required (`MIG-T01/T08/T09/T10`, `DB-T01/T02/T03`). No SQL/migration executed; PG parser/runtime behavior remains **NOT VERIFIED**.

## 4. Authd / Agent / Core / Bot API consistency

- Protocol header negotiation matches strict decoder behavior; v2 never sent before selection; endpoint path matches actual source `/agent/v1/authd/state`; exact constants/timeouts reconciled with actual `agentremote/gateway.go`, `agent/remote_client.go`, `agent/authd_sync.go`, `server/authd_internal.go`, `authd/config.go` (implementation changes required, not present).
- Identity scopes consistent across snapshot/decision/usage/online/reservations/kick/gaps/sweeps/notifications/API (`03-user-subscription-identity-audit.md`).
- Bot API DTOs/filters/errors share common `Page`/`Problem`/cursor rules; sensitive fields excluded; card only encrypted_secrets; token only runtime-config peer; withdrawal version binding consistent with DDL.
- Activation/runtime-config/report/drain/restart/doctor enums consistent across doc 05/06/07.

## 5. Transaction boundaries (explicit)

DB transactions cover only H2MP DB state (state changes + ledger/audit/outbox/idempotency). No DB transaction claims atomicity over Authd/Agent/Core/Telegram. Every external workflow has:
- transactional outbox/desired-state/idempotency key or sensitive operation in same DB tx;
- external worker lease/token/fencing/retry/backoff/dead-letter/reconciliation (Phase 0.5 doc 03 retained; retention scrub removed);
- idempotent external handler/protocol (kick task idempotency, authd revision, notification result lease validation, no duplicate financial effects);
- explicit recovery after crash/failure: reclaim expired leases, reconciler for dispatched tasks, startup/restore maintenance reconciliation (no data deletion), Agent WAL/offline migration/replay, key rotation idempotent rewrap;
- compensating/manual-review paths where external effect fails (refund/fulfillment manual review/compensation, no ledger rewrite).
No hidden assumption of distributed atomicity remains.

## 6. Retention correction audit

- All statements claiming explicit owner approval of seven-day retention were removed/replaced with retraction: Blueprint §30.1 item 3; Phase 0.3 doc 07 line 9; Phase 0.3 README item 3; Phase 0.5 doc 06 line 7; Phase 0.5 README bullet; Phase 0.5 owner-decisions references.
- All normative deletion/scrub/post-restore-purge requirements are withdrawn or superseded; Phase 0.7 normative docs impose no retention period/automatic deletion.
- Historical audits (Phase 0.4/0.6) unchanged; their seven-day references are historical. Historical Phase 0.3/0.5 bodies preserved with explicit Phase 0.7 withdrawal/supersession notes; `docs/soosisvpn/README.md` and Blueprint §31 state Phase 0.7 authority.
- Financial/security/audit records retained; receipt/support attachment architecture unchanged; `OD-14`/OD-01/02/03/11/12 listed; no invented period.
- Residual old text is non-normative and clearly flagged; no current Phase 0.7 normative section relies on seven-day deletion.

## 7. Normative-language scan

All Phase 0.7 normative documents were reviewed for unresolved questions (`?`), tentative wording (`maybe`, `probably`, `Hmm`, `define`, `TBD`, `optional?`). Every Phase 0.6 identified question was replaced with a definitive rule; any remaining `?` in Phase 0.7 docs is only in field-optional notation `field?:` or error-code/runtime query parameter syntax, not an unresolved design question. Genuine owner decisions are explicitly in `10-owner-decisions-and-unresolved-items.md`, not disguised as design questions. Static scan result recorded in `12-phase-0.7-closure-report.md`.

## 8. Owner decisions preserved

Confirmed decisions in `10-owner-decisions-and-unresolved-items.md` match owner-approved business rules; no reinterpretation/expansion; retention correction applied without changing receipt/support architecture or existing financial rules.

## 9. Remaining contradictions

**No unresolved design contradiction remains in Phase 0.7 normative documents.** Remaining unresolved items are deliberate owner/legal decisions (`OD-01`, `OD-02`, `OD-03`, `OD-09`, `OD-10`, `OD-11`, `OD-12`, `OD-13`, `OD-14`) and historical audit references. Runtime/implementation contradictions cannot be assessed because no code/tests/migrations were executed; all runtime remains **NOT VERIFIED**.

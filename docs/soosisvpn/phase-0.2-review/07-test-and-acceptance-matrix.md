# 07 — Test and Acceptance Matrix

**Area status: `READY WITH CONDITIONS` (matrix defined; execution/evidence not available)**  
**No tests were executed in Phase 0.2.** Existing tests are cited only as static evidence of current coverage; none are claimed as PASS. Every scenario below requires recorded evidence before PASS.

## 1. Existing tests inspected (not executed)

| Area | Existing tests / static evidence | Limitation |
|---|---|---|
| Migrations | `implementation/internal/store/migrations/migrations_test.go:11-33` parity/checksum; migration-specific tests `m006`/`m0013`/`m0015` etc. | Expect 17 migrations; no v17→new migration tests |
| Store contracts | `internal/store/storetest/contract*.go` (SQLite/PostgreSQL shared contracts) | Encode one-active-subscription (`contract_m8.go:41-62`); no commerce |
| Subscriptions/API | `internal/api/subscriptions_test.go:107,135,384,445`; `app/subscriptions.go` tests | Single active assumption; no multi-sub |
| Connection limits | `internal/app/connection_limits_test.go:88,156,286,319`; `api/limits_live_api_test.go` | Per-subscription limit exists but user-auth-ID assumption |
| Accounting/quotas | `internal/app/accounting_test.go:165,353,406`; `api/accounting_test.go`; `app/accounting_ingest.go` tests | User-scoped quota/usage; no subscription subject |
| Idempotency | `internal/api/idempotency_regression_test.go:92,206`; `api/api_flows_test.go:188` | Middleware only; no permanent commerce idempotency |
| Authd/Agent | `authd/authd_test.go`, `offline_test.go`, `agent/authd_sync_test.go`, `agent/accounting_manager_test.go` | Snapshot format 1/one credential per user; no v2/multi-sub |
| Installer/backup | `install/install_test.go`, `agent_test.go`, `release/bundle_test.go`, `app/backup.go` tests, `app/m13_retention_test.go` | No bot/token/Telegram-unavailable/multi-sub migration tests |
| Notifications | `app/e2e_m8_m9_test.go:258`; `api/m13_hardening_test.go` | Admin webhook delivery only; no commerce outbox/Used+Reserved/UTC/reset |

## 2. Acceptance scenario matrix

Each scenario includes preconditions, operation, expected result, failure conditions, and required evidence. All start with clean disposable environment/signed test build and sanitized fixtures; no production data.

### MS-01 — One User with multiple independent subscriptions
- **Preconditions:** H2MP user exists with one legacy migrated subscription + credential; node authd/agent protocol v2 verified; user active.
- **Operation:** Create second independent subscription for same H2MP User via authorized path; render/deliver both; connect with each subscription credential.
- **Expected:** Same `user_id`; two distinct subscription IDs/links/tokens/credentials; both authenticate independently; no separate H2MP User created; both delivery outputs exact `mihomo`, `xray`, `singbox-full`, QR.
- **Failure conditions:** unique-active conflict; duplicate H2MP user; shared credential ambiguous; link/token collision; auth maps both to same AuthID; one link breaks other.
- **Evidence:** API/DB output, authd decision/audit logs, real Core client validation, renderer/QR tests, test report.

### MS-02 — Independent quota and expiration
- **Preconditions:** Same User with subscriptions A (volume quota) and B (time/volume quota) on same/different instances; quota/expiry states controlled via fixture.
- **Operation:** Consume usage/expire A; verify B unaffected; add volume/time to A; verify B unaffected; verify `Subscription-Userinfo`/usage endpoints per subscription.
- **Expected:** A's quota/usage/expiry/status changes only A; B remains eligible; quota windows/resets/reservations independent; DB/UI/API show per-sub values; user account not globally expired/quota-blocked due A.
- **Failure conditions:** shared quota row; user status changed by A; B denied/expired; usage attributed to B; totals wrong.
- **Evidence:** store/app/API tests, real/fixture usage ingest, `Subscription-Userinfo` headers, DB inspection.

### MS-03 — Independent connection limits
- **Preconditions:** Same User subscriptions A/B with distinct `max_concurrent_connections`; shared linked instances; live authd/CP.
- **Operation:** Open max allowed connections on A; attempt extra A; open connections on B; disconnect/revoke/expire A; verify B slots.
- **Expected:** A limit enforced per subscription; B has separate slot budget; A exhaustion does not block B; reservations/reconciliation keyed by correct subscription AuthID; revocation/expiry releases only A slots.
- **Failure conditions:** slots shared across subs; wrong AuthID; sibling denied; stale reservations affect B.
- **Evidence:** concurrency tests on SQLite/PostgreSQL, live Authd/Core session tests, reservation/audit logs.

### MS-04 — Independent revocation and deletion
- **Preconditions:** Same User with subscriptions A/B; A gift claim record; active connections/credentials/reservations for A/B.
- **Operation:** Revoke A; verify B; then delete A (gift/permanent-delete path); verify B and H2MP User/claim/usage history.
- **Expected:** A link/auth denied; B remains fully functional; A credentials/reservations removed only for A; A row deleted for permanent delete; H2MP User remains; gift claim remains permanent; historical usage preserved appropriately; external kick/Authd state reconciled; audit events recorded.
- **Failure conditions:** user deleted; B credential/link deleted; claim deleted; A still authenticates after sync window; FK failure/partial transaction; external lag not reconciled.
- **Evidence:** transaction/failure tests, real Core/Authd/Agent tests, DB/FK tests, outbox/reconciliation logs.

### MS-05 — Legacy migration preservation
- **Preconditions:** Seeded schema v17 DB with representative combinations: active user+active subscription (both credential kinds, user/profile quotas, usage events/buckets, reservations, resets, expiry, max connections, online session, connection reservations), revoked subscription, expired user, disabled/deleted user, quota_exceeded user, no-sub legacy user, legacy rows without token ciphertext, inconsistent status/expiry cases.
- **Operation:** Run preflight; pre-upgrade backup; migrate v17→latest; run post-checks; start H2MP/authd/agent; use existing client links/credentials; compare pre/post metrics.
- **Expected:** user IDs unchanged; subscription IDs/token hashes/ciphertext/formats/expiry/status/max connections preserved; existing credentials/lookup hashes still authenticate (same passwords/links); usage/reservations/resets/quota limits/expiry preserved per explicit mapping; legacy no-sub behavior preserved; disabled/deleted remain denied; no silent reactivation; audit/backup restored; preflight detects inconsistencies with explicit outcome.
- **Failure conditions:** link/password breaks; usage/quota lost or double-counted; user status changed; duplicate active subscriptions; orphan FKs; migration checksum/parity failure; rollback impossible.
- **Evidence:** SQLite/PostgreSQL migration fixtures and logs; pre/post SQL comparison; backup/restore drill; real Core client reconnect; rollback/restore evidence.

### MS-06 — Authd/Agent version compatibility
- **Preconditions:** Mixed-version matrix: old CP/authd/agent, new CP/old authd/agent, new CP/new authd/old agent, all-new, and rollback scenario; capability advertisement fixture.
- **Operation:** Deploy versions in planned order; attempt multi-sub enablement; auth/usage/online/kick; attempt rollback/restore.
- **Expected:** Old combinations do not silently enable multi-sub; format v2 never sent to old authd (rejected safely); old/new strict decode errors are explicit/observable; new CP accepts legacy single-sub path; capability gating prevents misattribution; rollback follows explicit restore/compatibility boundary; no data corruption.
- **Failure conditions:** old authd rejects snapshot and becomes unusable without alarm; usage misattributed; silent downgrade; mixed nodes accept unsafe state.
- **Evidence:** protocol compatibility test suite + real Agent/Authd/Core matrix logs; capability/status evidence; rollback runbook/results.

### MS-07 — Multi-node synchronization
- **Preconditions:** Control Plane + at least one Remote Node (disposable VM/WSL), signed update bundles, multiple subscriptions on nodes; network failure/latency injection.
- **Operation:** Create/expire/revoke/delete/renew/add-on subscriptions; sync authd state to nodes; disconnect CP/Agent/authd; reconnect; observe reconciliation.
- **Expected:** Node receives only its scoped signed state; per-sub identity/quota/limits correct; stale snapshot behavior per policy; offline limited sub fail-closed; recovery converges without duplicate/lost usage; sibling subscriptions unaffected.
- **Failure conditions:** wrong server state; stale state allows revoked sub indefinitely; reconciliation duplicate/lost bytes; node upgrade breaks CP.
- **Evidence:** VM integration logs, signed update/rollback evidence, network-failure/offline reconciliation logs.

### MS-08 — Concurrent purchases
- **Preconditions:** Customer with concurrent API/worker requests for same/different products; idempotency keys; capacity-limited product.
- **Operation:** Fire parallel order creation/payment/fulfillment requests (same key and different keys); concurrent product capacity exhaustion.
- **Expected:** Same idempotency key/request returns one order/result; different keys produce distinct valid orders respecting capacity; no duplicate subscription per order; settlement/fulfillment once per order; capacity never exceeded; audit complete.
- **Failure conditions:** duplicate orders/settlements/subscriptions; negative/over capacity; lost update/deadlock unhandled; idempotency replay wrong body accepted.
- **Evidence:** SQLite/PostgreSQL concurrency tests, API race tests, DB constraints/output.

### MS-09 — Split payments and duplicate settlement prevention
- **Preconditions:** Order with amount; multiple card/wallet payments; pending/approved/rejected states; concurrent approval requests.
- **Operation:** Approve partial payments until full; retry/duplicate approval concurrently; attempt approval above remaining amount; trigger settlement; verify rewards/commissions/fulfillment.
- **Expected:** Approval above remaining rejected; one `order_settlements`/`order_fulfillments` per order; rewards/commissions computed once from actual paid after discounts (zero discount v1) with floor; split components do not multiply rewards; no fulfillment before full settlement; duplicate approval idempotent/conflict no second effect.
- **Failure conditions:** multiple settlements/fulfillments; duplicate rewards/commission; wrong rounding; overpayment auto-credited/rewarded; paid without settlement or vice versa.
- **Evidence:** DB/transaction tests, concurrent API tests, ledger/reward reports, SQLite/PG logs.

### MS-10 — Refund and debt handling
- **Preconditions:** Paid/fulfilled order with settlement/rewards/referrals/commission; rewards partially spent so wallet balance low/zero; full-order refund request.
- **Operation:** Approve full-order refund (with second confirmation); verify ledger/debt/wallet/H2MP DB subscription deactivation/outbox; retry refund/duplicate; attempt partial refund; then post future credits (top-up/loyalty/commission).
- **Expected:** Partial refund rejected v1; full refund reverses all associated rewards/commissions via new append-only entries; spent rewards create negative balance/debt; future credits settle debt first before available balance; duplicate refund rejected/idempotent; ledger never rewritten; H2MP DB subscription deactivated/queued external effect reconciled; audit complete.
- **Failure conditions:** duplicate reversal; ledger rewritten; debt not settled first; partial refund accepted; external effect claimed atomic/failed silently; subscription remains active.
- **Evidence:** ledger/refund/debt tests, concurrency/replay tests, reconciliation evidence, SQLite/PG results.

### MS-11 — Overpayment review
- **Preconditions:** Order with remaining amount; attempt payment approval above remaining; simulate exceptional overpayment case.
- **Operation:** Reject over-approval; create/resolve overpayment case as admin (including replay/duplicate/concurrent attempts); check wallet/rewards.
- **Expected:** Over-approval rejected server-side; overpayment case requires explicit admin review/resolution; never auto-credits wallet; never generates rewards/commissions; no second settlement; audited/idempotent.
- **Failure conditions:** auto wallet credit/reward; overpayment silently accepted; duplicate resolution; unauthorized resolution.
- **Evidence:** API/DB tests, audit/wallet/ledger assertions.

### MS-12 — Concurrent receipt approval and replacement records
- **Preconditions:** Payment awaiting review; configured private admin group; receipt forwarded; replacement receipt scenario with original unavailable; multiple admins attempt simultaneous decision.
- **Operation:** Submit original + replacement receipt records; mark original unavailable; two admins concurrently approve/reject same payment; retry duplicate; attempt second final decision; verify Telegram group/message metadata and history.
- **Expected:** All previous receipt records preserved (new rows, no overwrite); only one final `payment_decisions` row per payment; concurrent decisions serialized one succeeds/others conflict/idempotent; no double fulfillment/credit/reward; no image stored in H2MP DB/filesystem; group/chat/message IDs/caption token recorded; unavailable replacement works; audit complete.
- **Failure conditions:** overwritten receipt; two final decisions; duplicate payment effect; image stored in H2MP; wrong group/config; race bypass.
- **Evidence:** API/DB concurrency tests, no-binary/file assertion, Telegram disposable-bot integration logs, audit assertions.

### MS-13 — Second-confirmation replay prevention
- **Preconditions:** Admin performing full-order refund and representative withdrawal finalization; confirmation endpoint available.
- **Operation:** Attempt finalization without confirmation; issue challenge; confirm with wrong admin/wrong payload/wrong resource/expired/replayed/concurrent duplicate; confirm correctly; retry finalization.
- **Expected:** No finalization without valid server-issued unexpired challenge bound to admin/action/resource/request hash; one-time consume atomically; concurrent confirms one succeeds; replay/expired/wrong attempts rejected/audited; final action idempotent and audited.
- **Failure conditions:** confirmation bypass/reuse; wrong admin/action accepted; race double finalization; missing audit.
- **Evidence:** API/DB concurrency/security tests, challenge table/audit logs.

### MS-14 — Notification deduplication and reset
- **Preconditions:** Subscription with quota windows/top-ups/renewals/expiry; fake clock; outbox worker; test Telegram sink.
- **Operation:** Trigger usage at 80/90/full (including reserved bytes), top-up, new quota period, renewal; expire/delete/revoke; retry worker failures/crash.
- **Expected:** Expiry notifications 3d/1d/at-expiry; traffic 80/90/quota exhaustion using authoritative `Used + Reserved`; UTC scheduling; one business notification per subscription/period; dedupe resets correctly on new period/top-up/renewal; no notifications for deleted/revoked; retry at-least-once may duplicate Telegram message but never financial effect; dead-letter/backoff observable.
- **Failure conditions:** duplicate/missing threshold; wrong boundary (reserved ignored); wrong timezone; notifications after delete/revoke; retry creates financial effect.
- **Evidence:** fake-clock/unit/integration/worker crash tests, outbox/audit logs, real/fixture Core usage evidence.

### MS-15 — Telegram unavailability during installation
- **Preconditions:** Disposable host; mock/blocked Telegram; signed bundle; installer/wizard; H2MP fresh install.
- **Operation:** Install with token but Telegram unreachable; install without token; retry provisioning; validate/activate/replace token via web panel when mock/real Telegram available; reboot.
- **Expected:** H2MP core installs/starts/healthy regardless of Telegram; bot remains unconfigured/unactivated/disabled as appropriate; unvalidated token never marked valid; provisioning retryable; web-panel validation/activation/token replacement works; no ambiguous active state; bot failure does not affect H2MP; reboot persistence correct.
- **Failure conditions:** core install fails/rolls back due Telegram; invalid token marked valid; bot starts active with unvalidated token; retry/activation impossible; H2MP health tied to bot.
- **Evidence:** installer/mock Telegram tests, service/unit/doctor output, web-panel API/UI tests, reboot log.

### MS-16 — Token rotation and master-key rotation
- **Preconditions:** Active bot with valid token; encrypted card/bot secrets; master key; admin session; mock Telegram.
- **Operation:** Replace token via web panel while bot active; verify old/new behavior; run master-key rotation; verify bot token/card secrets decrypt; backup/restore with rotated key; inspect logs/config/argv/state.
- **Expected:** Token replacement validated by `getMe`, stored encrypted, old token invalidated/refresh behavior deterministic, no ambiguous active state; master-key rotation rewraps all new secrets; old key fails; restore works with correct key; no secret leakage.
- **Failure conditions:** token plaintext/log/config/argv; old token remains accepted unexpectedly; rotation leaves old-key ciphertext/unreadable; restore fails.
- **Evidence:** rotation/rekey/backup tests, canary secret scans, mock Telegram logs, key custody output.

### MS-17 — Backup and restore
- **Preconditions:** Populated SQLite and PostgreSQL deployments with commerce/ledger/claims/receipt records/support metadata/outbox/confirmations/token ciphertext; pre-backup data; post-backup marker; master/recovery keys.
- **Operation:** Create encrypted backup/verify; restore isolated/offline (SQLite) and logical/PITR (PostgreSQL) per procedures; stop/start services; run reconciliation; test idempotent financial replay attempts; inspect unavailable receipt/support metadata.
- **Expected:** All commerce/financial/claim/receipt-record metadata restored with schema compatibility; master key required; no duplicate financial effects/rewards/refunds; ledger reconciles; pending outbox/external effects retried/reconciled; bot stopped during restore; H2MP healthy; image/file absence documented honestly; audit chain verification passes.
- **Failure conditions:** data loss; duplicate financial effect; schema/version failure; services not stopped; bot starts before H2MP; reconciliation mismatch; missing key.
- **Evidence:** SQLite backup/restore drill, PostgreSQL backup/restore/PITR drill, reconciliation output, logs.

### MS-18 — SQLite/PostgreSQL parity
- **Preconditions:** Identical fixture data and scenarios on SQLite and PostgreSQL 16+ (as applicable) with runtime role profile for PG.
- **Operation:** Run migration/contract/commerce/concurrency/failure suite on both; compare behavior/results; test role grants/append-only triggers.
- **Expected:** Same logical results, constraints/unique/FK/delete behavior, transaction rollback, locking/retry behavior, ledger/quota/idempotency semantics; migration parity/checksum; PG app role DML only/no ledger update-delete; SQLite immediate serialization documented.
- **Failure conditions:** dialect divergence in NULL/unique/PK/partial index/FK/JSON/booleans/grants/triggers; concurrency anomaly on one dialect; migration failure.
- **Evidence:** dual-dialect test logs, schema diff/contract suite, PG role evidence.

### MS-19 — External-effect failure/lag after DB commit
- **Preconditions:** Paid/renewed/refunded/deleted subscription DB transaction committed; fault injection for Authd sync/Agent kick/Core enforcement/Telegram; worker crash/lease expiry.
- **Operation:** Fail/block each external effect after commit; restart worker/CP/Agent; inspect order/subscription/admin/customer states; retry/reconcile; simulate permanent failure.
- **Expected:** DB financial state remains correct and not duplicated; external effect remains pending/failed with observable state; worker retries/idempotently handles; reconciliation converges when recovered; permanent failure has explicit alert/admin resolution/compensating action; customer/admin UI does not falsely claim fully enforced service while pending; no external call inside DB tx.
- **Failure conditions:** paid-but-unfulfilled silently claimed complete; lost external effect; duplicate financial effect from retry; unhandled dead-letter; service remains active after refund/delete indefinitely.
- **Evidence:** fault-injection/crash/restart/reconciliation tests on SQLite/PG/Linux Authd/Agent/Core, state/audit logs.

### MS-20 — Security boundary and second-confirmation replay (cross-check)
- **Preconditions:** Bot socket and internal API running; wrong UID/GID peer; forged Telegram IDs/callbacks; admin disable; sensitive refund/withdrawal.
- **Operation:** Attempt wrong-peer access; forged admin/customer IDs; cross-customer IDs; oversized/deep JSON/malformed/SQL injection payloads; rate-limit abuse; confirmation replay; secret canary scan.
- **Expected:** Wrong peer denied; unauthorized/cross-customer denied without oracle; admin disabled immediate; server-side price/auth checks; body bounds/strict validation; rate limits; second confirmation required/one-time; no secret leaks; audit recorded.
- **Failure conditions:** peer bypass; client-side-only auth; cross-customer leak; confirmation bypass; panic/secret leak.
- **Evidence:** socket/API/security tests, canary scans, audit/log evidence.

## 3. Execution and evidence policy

- Required commands/environment for future execution: record OS/distro, Go version, SQLite/PostgreSQL versions, exact command lines, full test output/logs, and limitations (e.g. WSL vs bare metal, gcc/race availability).
- A scenario is PASS only with recorded preconditions/operation/expected result/failure checks/evidence; otherwise `FAIL`, `NOT VERIFIED`, or `BLOCKED`.
- No destructive/production tests were run in Phase 0.2. All scenarios above are **NOT VERIFIED** at this time.

## 4. Conclusion

**Area status: `READY WITH CONDITIONS` for the test plan; runtime evidence is `NOT VERIFIED`.** The matrix covers the high-risk requirements and defines measurable acceptance criteria, but baseline H2MP tests and all new migration/protocol/commerce/security/operations tests remain to be executed.

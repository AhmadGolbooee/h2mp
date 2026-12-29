# 13 — Retention Policy Correction (Withdrawal of Seven-Day Policy)

**Status:** Design/documentation correction **RESOLVED**; underlying retention/deletion policy is **OWNER DECISION REQUIRED (`OD-14`)**. No code, migration, config, service or data changed. No tests executed.

## 1. Owner correction applied

The owner confirmed that the seven-day application-data retention policy was introduced through an assistant misunderstanding and was **never an owner-approved project requirement**.

Phase 0.7 therefore:

1. Audited all project documentation for the mistaken assumption and for statements claiming owner approval.
2. Removed/retracted every statement claiming the seven-day retention policy was explicitly approved by the owner.
3. Withdrew every normative seven-day deletion, sweep, backup-scrub, scratch-DB scrub, `--allow-unscrubbed`, and post-restore purge requirement.
4. Imposes **no retention period and no automatic deletion rule**.
5. Records retention/deletion for non-financial data as unresolved owner/legal decision **`OD-14`** with safe default **retain**.
6. Preserves essential financial, security and audit records; does not propose deleting them without an approved requirement.
7. Preserves the existing receipt/support attachment architecture unchanged: receipt images are never stored in H2MP; support attachments use Telegram File IDs only; receipt/support metadata retained per default.
8. Does not alter approved business decisions in `10-owner-decisions-and-unresolved-items.md`.

## 2. Documentation audit and edits performed

### 2.1 Blueprint

| Location | Original issue | Phase 0.7 change |
|---|---|---|
| `SoosisVpn-H2MP-Project-Blueprint.md` §30.1 item 3 | Claimed new owner decision "Seven-day temporary/support retention" | Replaced with explicit Phase 0.7 retention correction: never owner-approved, withdrawn, no period/deletion imposed, `OD-14` |
| Blueprint §30.2 `07-retention-data-erasure-policy.md` entry | Described normative seven-day policy | Marked historical/withdrawn, superseded by Phase 0.7 |
| Blueprint §31 (new) | Missing final authority/retention correction | Added Phase 0.7 authority, finding closure, retention correction, status, Phase 1 not authorized |

### 2.2 Main index

| Location | Change |
|---|---|
| `docs/soosisvpn/README.md` authority note | Added Phase 0.6/0.7 authority; Phase 0.7 final normative; retention withdrawn; Phase 1 not authorized |
| `docs/soosisvpn/README.md` index | Added Phase 0.6/0.7 rows; marked Phase 0.3/0.5 retention wording historical/withdrawn |

### 2.3 Phase 0.3 documents (historical/normative corrections)

| Location | Change |
|---|---|
| `phase-0.3-design-corrections/README.md` | Top Phase 0.7 correction; item 3 replaced with retraction; conflict map and doc index retention entries marked withdrawn |
| `phase-0.3-design-corrections/07-retention-data-erasure-policy.md` | Top Phase 0.7 WITHDRAWAL note; title/status historical; "Owner-approved policy" line replaced with explicit retraction/no period; rest preserved as historical body with no normative effect |
| `phase-0.3-design-corrections/05-installer-token-operations.md` | Removed seven-day owner-decision claim; noted withdrawn |
| `phase-0.3-design-corrections/03-external-effect-recovery.md` | Added Phase 0.7 correction: effect/attempt/notification payloads retained, no 7-day deletion |
| `phase-0.3-design-corrections/06-database-ddl-parity.md` | Added Phase 0.7 correction: DDL superseded by Phase 0.7 doc 05; retention columns not deletion drivers |
| `phase-0.3-design-corrections/08-acceptance-test-matrix.md` | Marked superseded; 7-day retention tests withdrawn; no execution |
| `phase-0.3-design-corrections/09-remaining-owner-decisions-and-risks.md` | Added Phase 0.7 correction; retention decision `OD-14` |

### 2.4 Phase 0.5 documents

| Location | Change |
|---|---|
| `phase-0.5-design-remediation/README.md` | Top Phase 0.7 authority; owner-decision retention bullet replaced with withdrawal/`OD-14`; authority table retention row marked withdrawn |
| `phase-0.5-design-remediation/06-retention-and-backup-remediation.md` | Title/status historical/withdrawn; top WITHDRAWAL note; "Seven-day maximum policy (owner-approved)" replaced with retraction; all 7-day deletion/scrub/purge clauses have no normative effect |
| `phase-0.5-design-remediation/owner-decisions.md` | Top supersession; OD-01/OD-03/OD-11/OD-12 updated to remove seven-day policy; no auto deletion; `OD-14` pointer |
| `phase-0.5-design-remediation/implementation-readiness-gate.md` | Top supersession; G-RETENTION rewritten: no seven-day policy, safe default retain, full-fidelity backups, `OD-14` |
| `phase-0.5-design-remediation/acceptance-test-matrix.md` | Marked superseded; 7-day test expectations withdrawn |
| `phase-0.5-design-remediation/finding-traceability-matrix.md` | Marked superseded; retention statuses under withdrawn policy superseded |
| `phase-0.5-design-remediation/01..05` | Added Phase 0.7 authority notes for amended contracts and retention; conflicting body text superseded by Phase 0.7 |

### 2.5 Historical audit reports preserved unchanged

`docs/soosisvpn/phase-0.4-independent-audit/` and `docs/soosisvpn/phase-0.6-independent-reaudit/` were **not modified**. They contain historical references to the seven-day policy as it existed at audit time; those references are historical evidence, not current requirements. The Phase 0.6 audit's retention findings are re-baselined in Phase 0.7 traceability (`11-finding-traceability-matrix.md`).

### 2.6 Residual historical mentions

Some historical Phase 0.3/0.5 body text still contains the original seven-day wording for preservation; each affected document/set carries an authoritative Phase 0.7 withdrawal/supersession note, and `docs/soosisvpn/README.md` declares Phase 0.7 final authority. No current normative Phase 0.7 document imposes a seven-day policy. Static scan in `09-cross-document-consistency-review.md` confirms no remaining owner-approval claim except explicit retractions.

## 3. New authoritative retention contract

1. **No approved retention period or automatic deletion rule exists.** H2MP must not run retention sweeps deleting support messages/conversations/attachment metadata/File IDs, processed Telegram updates, notification payloads/attempts, resolved outbox payloads/attempts, idempotency response rows, bot local state, or any other application data based on age/7-day/168h or any invented period.
2. **Safe default: retain all data.** `OD-14` must be approved by owner/legal before any such deletion policy is implemented. Financial, security and audit records remain retained and are excluded from any future deletion proposal without explicit approved requirement.
3. **Security cleanup (not retention schedule):** confirmation token hashes are cleared on terminal/expiry; encrypted card secrets in sensitive operations are cleared at terminal/expiry/reject/cancel and card is re-encrypted into withdrawal AAD at confirmation; failed/revoked bot token ciphertext zeroed per OPS-02; confirmation challenges cleared on key rotation. These are security controls, not age-based data-retention deletion; operation rows, audit and `token_consumed_at` remain retained.
4. **Retention timestamp columns:** Phase 0.5 `retention_expires_at`/`expires_at` columns on support/processed/idempotency tables are not used to delete rows; corrected DDL makes them nullable/informational (`05-database-and-migration-final-contract.md` §2.3). No sweep job is scheduled; startup maintenance performs no purge.
5. **Backups/restore:** backups are full consistent encrypted snapshots/dumps; no `ScrubSnapshot`, no scratch-DB scrub, no `--allow-unscrubbed`, no post-restore purge; restore preserves all data faithfully. Backup/WAL/PITR/archive retention is operator/owner policy `OD-03`; safe default retain; no invented archive deletion.
6. **Receipt/support architecture unchanged:** receipt images never in H2MP DB/filesystem/backup (bot forwards to configured Telegram admin group; H2MP stores metadata/chat IDs/message IDs/associations/submitter/review status); replacement receipts preserved; support messages text/metadata and Telegram File IDs stored, no permanent support-file storage; no guarantee of Telegram availability; customers may resend. Withdrawal of 7-day deletion does not change this architecture.
7. **No claim of seven-day retention across anything.** No documentation/API/UI may claim seven-day retention guarantee; `OD-14`/OD-01/02/03/11/12 are explicit unresolved decisions.

## 4. Impact on prior findings/contracts

| Prior item | Phase 0.7 re-baseline |
|---|---|
| RET-01 backup scrub contradiction | Policy withdrawn; contradiction eliminated by removing scrub requirement; backups full-fidelity; **RESOLVED** design |
| RET-02 unenforceable 7-day guarantee | Guarantee withdrawn; no period claimed; `OD-14`/OD-03 owner decisions; **RESOLVED** design |
| RET-03 token hash/parameters/purge fields | Token hash/encrypted secrets cleared at terminal security; `token_consumed_at` retained; no temp deletion; DDL nullable/corrected; **RESOLVED** design |
| RET-04 receipt metadata classification | Receipt metadata retained; no 7-day classification; `OD-12` privacy; architecture unchanged; **RESOLVED** design |
| RET-05 processed update purge/replay | No purge; processed updates retained; permanent idempotency retained; **RESOLVED** design |
| RET-06 support conversation atomic update/cascade guard | No auto deletion/cascade guard needed; support insert/update atomic consistency remains; **RESOLVED** design |
| RET-07 temp sweep fields/queries/job | Sweep withdrawn; no job; retention fields unused; **RESOLVED** design |
| RET-08 legal/owner decisions | Register updated with `OD-14`; **RESOLVED** design (owner decision required for policy) |
| API-07 idempotency 7d expiry | Automatic deletion withdrawn; idempotency rows retained; permanent business keys still prevent duplicate; **RESOLVED** design |
| FIN-06/EXT-02 notification/outbox scrub | No sent/resolved payload scrub/deletion; lease/retry/dedupe behavior unchanged; **RESOLVED** design |
| Phase 0.5 retention tests RET-T01..T12 | Superseded by Phase 0.7 `RET-CORR-T01`–`T04` proving no automatic deletion and full backup fidelity |

## 5. Required tests (specified only)

- `RET-CORR-T01`: long fake-clock/restart/worker run proves no automatic deletion/scrub of any support/temp/notification/outbox/idempotency rows absent owner approval; only terminal token/secret clearing.
- `RET-CORR-T02`: SQLite/PG full-fidelity backup decrypt inspect/restore/PITR proves no scrub/scratch DB/post-restore purge; all data and financial/ledger/audit preserved.
- `RET-CORR-T03`: documentation/config lint proves no owner-approved 7-day claim/normative deletion rule/job; historical docs marked withdrawn; `OD-14` listed.
- `RET-CORR-T04`: UI/config/architecture check proves no hidden deletion and receipt/support architecture unchanged.

All tests are **Specified / Not implemented / Not tested / Not runtime verified**.

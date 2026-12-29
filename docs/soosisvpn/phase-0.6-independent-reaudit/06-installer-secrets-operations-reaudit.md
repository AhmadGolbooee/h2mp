# 06 — Installer, Secrets and Operations Re-Audit

**Area verdict: `NOT READY` (multiple HIGH partials)**  
**Evidence:** static inspection of Phase 0.5 doc 05/04 and existing installer/helper/unit/keyrotation/restore code; no installer/systemd/Telegram tests executed. **NOT VERIFIED**.

## 1. Verified design resolutions

- **OPS-04:** doc 05 §3 defines exact restore/rollback/upgrade ordering, active-bot/socket refusal, stop order, startup maintenance gate (migration/retention/reconcile before readiness), bot start only after H2MP health/valid token, pre-upgrade snapshot includes bot, rollback compatibility, reinstall/uninstall preserve data. Actual existing `install.RestoreOffline`/`RollbackUpgrade` only SQLite/fixed services; implementation changes required, design contract clear.
- **OPS-05:** doc 05 §4 exact key-rotation fields/AAD/rewrap verification for bot tokens, sensitive-op encrypted secrets, withdrawal cards, v2 credentials; clears confirmation challenges on rotation; backup/restore tests.
- **OPS-07:** doc 05 §1.2 dedicated `getMe` client, fixed safe error codes, no URL/err logging, no redirects, no proxy default, redaction patterns/tests.
- **OPS-08:** doc 05 §1.2 exact web endpoints/auth/CSRF/Origin/step-up/idempotency/audit; token write-only.
- Bundle/service/dirs/tmpfiles/unit/server flags specified conceptually in doc 05 §2; `h2mp-bot` user/unit/tmpfiles/config/socket flags exact except findings below.

## 2. Independent findings

### OPS-01 / NEW-03 — HIGH — PARTIALLY RESOLVED: runtime-config serves validated token before activation; activation `disabled` state mismatch; deactivate drain contradiction
- **Affected spec:** Phase 0.5 doc 04 §1.1 (lines 22, 30), doc 05 §1.2 deactivate, §1.3 lines 40-41; doc 01 DDL `bot_activation_state.status` (lines 197/647).
- **Evidence:**
  - Doc 04 runtime-config response includes `activation_state: "idle|pending_activation|activating|active|rolling_back|failed|disabled"`; `bot_token` is non-null when token status `validated_pending_activation` AND activation_state in `pending_activation|activating|active|rolling_back` (line 30). Doc 05 §1.3 says after validation success set activation status `pending_activation` if no active/desired; therefore a validated-but-not-activated token is served to bot and bot loads/polls **before** activation requested, contradicting owner-approved “H2MP may be installed without activating bot” and doc 05 installer “bot remains idle/unconfigured” until activate.
  - DDL `bot_activation_state.status` CHECK is `idle|pending_activation|activating|active|rolling_back|failed` (doc 01 SQLite/PG) — **no `disabled`**, while doc 04 runtime-config/health lists `disabled` and doc 05 doctor bot_state includes `disabled`.
  - Doc 05 deactivate sets `desired_token_version_id=NULL`, active null, activation_state `idle`, and says runtime-config returns `drain_required=true`; doc 04 line 30 defines `drain_required=true` only when activation_state in `activating|rolling_back`; thus bot is not instructed to drain on deactivate and may continue polling with old token.
  - Doc 05 §1.3 lines 40-41 still contain questions (“pending_activation ...? ... failed token status ...? ... failed ...? ... or leave ...?”), leaving activation/rollback state outcomes ambiguous.
- **Failure scenario:** Install with validated token but operator never activates → bot starts polling Telegram/processing updates, violating owner decision; admin deactivates bot → bot continues polling because drain flag false; doctor/health schema references nonexistent `disabled` state; activation rollback failure status differs by implementation.
- **Required next action:** Define exact token-serving/activation/drain matrix: `pending_activation` must **not** serve token; serve only `activating` (desired validated candidate) / `active` / `rolling_back` (previous_valid) as explicitly specified; add `disabled` to DDL enum or remove from doc 04/05 consistently; make deactivate set state/drain flag that bot honors; resolve rollback/candidate status questions; add state-transition/token-visibility tests.

### OPS-02 / NEW-06 — HIGH — PARTIALLY RESOLVED: token validation failure/ciphertext handling still contains unresolved questions
- **Affected spec:** doc 05 §1.2 line 26, §1.1 table, §1.3.
- **Evidence:** line 26 asks “401/403/invalid token -> status failed ... response 422 validation? Define ... token ciphertext retained for audit? For invalid token purge ciphertext? ... may be zeroed and status failed; define ...”. State table says failed row; DDL `token_ciphertext NOT NULL`; no deterministic rule whether failed ciphertext is retained, zeroed, or purged; response HTTP code uncertain.
- **Failure scenario:** Implementations differ on storing invalid token plaintext/ciphertext, retry eligibility, HTTP error/response; failed token might remain decryptable in DB or retry endpoint behavior differs; unvalidated/invalid state audit not deterministic.
- **Required next action:** Replace with definitive rules: exact HTTP status/error code for invalid token/network/rate-limit, ciphertext zeroing/retention for failed/revoked, retry allowed statuses, response body schema; tests with mock Telegram 401/403/429/5xx/network.

### OPS-03 / NEW-06 / NEW-07 — HIGH — PARTIALLY RESOLVED: helper/tmpfiles/panel-only exact integration still tentative; systemd unit start-limit directives misplaced
- **Affected spec:** doc 05 §2.1/§2.2, lines 70-71, 101, 104.
- **Evidence:**
  - doc 05 line 104: “helper fixed command for `systemd-tmpfiles --create` maybe only installer uses direct fixed path; helper RPC...” — unresolved whether helper gets a new fixed op/CLI or installer calls directly; actual repo has no tmpfiles code and fixed helper protocol (`helper/protocol.go`, `helper/systemd_linux.go`), so exact changes missing.
  - doc 05 §2.2 says “panel-only still installs bot component optional/standalone? Define bot component installed on standalone and control-plane-only (PanelOnly) hosts” — sentence contains unresolved question.
  - `h2mp-bot.service` lines 70-71 place `StartLimitIntervalSec=300` and `StartLimitBurst=5` under `[Service]`; systemd `StartLimit*` directives belong in `[Unit]`; under `[Service]` they are ignored/warned, so crash-loop protection is not enforced.
- **Failure scenario:** Installer/helper implementation differs or fails on hosts without tmpfiles; panel-only bot install inconsistent; bot crash-loop bypasses intended start limit and repeatedly restarts.
- **Required next action:** Define exact helper/installer mechanism (fixed helper op/CLI or direct fixed `/usr/bin/systemd-tmpfiles` invocation with validation), exact panel-only behavior, move StartLimit directives to `[Unit]` and update unit validation/tests.

### OPS-06 / OPS-09 — MEDIUM — PARTIALLY RESOLVED: unit hardening/state enums and doctor/health contract mismatch
- **Affected spec:** doc 05 §2.2/§5, doc 04 §1.1, doc 01 DDL.
- **Evidence:** Same `disabled` vs DDL mismatch; `StartLimit` placement; doctor `bot_state` enum includes `disabled`, runtime-config includes `disabled`; DDL activation enum lacks; schema version derived correctly; doctor token status mapping to activation state not fully exact. Existing `install/doctor.go` fixed unit checks; new checks described but no exact schema/test.
- **Failure scenario:** Health/doctor report state not representable in DB or misclassify active/idle; unit validation accepts misplaced directives.
- **Required next action:** Align state enums and exact health/doctor JSON schemas/tests; fix unit.

## 3. Actual source compatibility observations

- Actual `install/install.go` fixed `requiredBinaries/requiredUnits`, `helper/systemd_linux.go` allowlist, `helper/install.go` fixed users, `helper/units/h2mp-server.service` `ReadWritePaths`; doc 05 changes are specified but not present; implementation must update all.
- Actual `app/keyrotation.go` lacks bot/sensitive/withdrawal fields; doc 05 §4 adds them (design).
- Actual `install/restore.go` `RestoreOffline` refuses only fixed runtimeServiceOrder/agent.sock and `RollbackUpgrade` doesn't stop bot; doc 05 requires changes (design).
- Actual `scripts/pg-backup.sh` has no scrub/scratch DB flow; doc 06 requires extension (design).
- No runtime/installer/systemd/Telegram tests executed; `h2mp-bot` unit not validated by systemd.

## 4. Area conclusion

Installer/operations design is much more concrete, but HIGH partials in activation/token-serving, token failure state machine, helper/tmpfiles/panel-only integration and systemd unit correctness remain. **NOT READY**.

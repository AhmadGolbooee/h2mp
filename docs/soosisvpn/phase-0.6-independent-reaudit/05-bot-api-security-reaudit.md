# 05 — Bot API and Security Re-Audit

**Area verdict: `NOT READY` (API-04 HIGH partial; API-01/02 design-resolved)**  
**Evidence:** static inspection of Phase 0.5 doc 04/01 and existing server/socket/API patterns; no API/security tests executed. **NOT VERIFIED**.

## 1. Verified design resolutions

- **API-02 (CRITICAL) VERIFIED RESOLVED design:** withdrawal `parameters` excludes full card; card stored in `sensitive_operation_requests.encrypted_secrets` envelope-encrypted with `SecretAAD(tenant, requestID, "sensitive_operation_secrets")`; `request_hash` over full request computed before stripping; response/audit/logs use `card_last4`; on confirm card re-encrypted into `reseller_withdrawals.card_number_ciphertext` with withdrawal AAD, `encrypted_secrets` cleared; payout-card endpoint restricted authorized web session/step-up/no-store; secret/card scan tests specified. This genuinely closes the Phase 0.4 CRITICAL failure scenario.
- **API-01 VERIFIED RESOLVED design:** sensitive op starts pending no token; web panel challenge endpoint (session+CSRF/Origin+RBAC+step-up) generates 32-byte token, stores HMAC hash only, returns token once to web session (`ConfirmationChallenge`, no-store/no log); confirm requires token+version, validates binding/resource/hash/expiry/admin/step-up, consumes token+domain tx atomically, clears token hash/encrypted secrets; reject/cancel/expire/rate limits/one-time/concurrent one-winner; bot socket cannot call web endpoints; independent channel optional with same model. Token is deliverable without reusable plaintext storage.
- **API-03 main flow resolved:** dependency on FIN-03 resource-version ambiguity remains; confirmation binds request_hash/resource version/operation/action/expiry/confirmer; all action types in DDL enum incl `admin_action`; withdrawal request/decision split.
- **API-06:** all mutating admin bot operations (including non-financial product/settings/texts/broadcast/block/reseller) create `admin_action` or specific sensitive op requiring web confirm; bot cannot mutate commerce state directly; residual customer impersonation/risk documented OD-10; controls/audit/rate limits.
- **API-07/08/09:** canonical JSON/idempotency row 7d/permanent business keys; exact global/per-op limits/timeouts/rate limits; receipt metadata Telegram-success attestation/max 20/group validation/residual risk.
- **Audit mapping:** `audit_events.actor_type` allows `system`, `actor_id` arbitrary, so `system`/`h2mp-bot` mapping remains compatible; web confirm uses admin actor; ledger actor enum matches.

## 2. Independent findings

### API-04 / NEW-04 — HIGH — PARTIALLY RESOLVED: several endpoint response contracts remain unspecified shorthand
- **Affected spec:** Phase 0.5 doc 04 §2/§3 (lines 127, 160-161, 182 etc.).
- **Evidence:** Exact DTOs exist for CustomerView, OrderView, PaymentView, WalletView, LedgerEntryView, ReceiptView, RefundView, WithdrawalView, SensitiveOperationView, SubscriptionSummary/Detail, DeliveryPackage, Support views, NotificationDue, ConfirmationChallenge, ProductInput/ProductView/Snapshot, WalletTopupView, ResellerApplicationView/ResellerView, CommerceSettings/SettingsView/TextTemplateView. However endpoints still return unspecified “detail/linked summary”:
  - `GET /customers/{telegram_id}` -> `CustomerView + linked user/subscriptions summary` (no DTO/fields/bounds);
  - `GET /admins/orders/{id}` -> `OrderView/detail+payments/settlement/fulfillment summary` (no DTO exact fields);
  - `GET /admins/customers/{id}` -> `CustomerView+user/subscriptions/wallet summary` (no DTO);
  - `GET /admins/subscriptions/{id}` -> “subscription detail/usage; read-only” (no exact response DTO except customer SubscriptionDetail; admin likely more fields);
  - `GET /admins/orders?status=` / `GET /admins/settings` etc filter enums/field bounds partially unspecified; `parameters:object`/`product_snapshot`/`settings` remain open objects for several views.
- **Failure scenario:** Two independent services (bot and H2MP) can implement incompatible response shapes for admin/customer detail endpoints; contract tests cannot be generated; client integration breaks; API-04 original requirement (“every endpoint request/response/authorization/validation/errors/idempotency”) not fully met.
- **Required next action:** Define exact DTO schemas (fields/types/required/nullable/bounds/nested enums) for every detail/list response and filter/cursor parameter, including admin order/customer/subscription detail and customer linked summary; map each endpoint to contract tests.

### API-03 / FIN-03 — HIGH partial

See `04-financial-and-external-effects-reaudit.md`: withdrawal `resource_version`/version column ambiguity; exact precondition/confirm validation for `withdrawal_decision` missing; doc 03 line 66 tentative text. Required next action: define version/status/amount precondition and remove questions.

### Note on new security checks (static)

- Card plaintext absent from parameters/views/audit in spec; `encrypted_secrets` is generic request-level encrypted blob, not exposed in Views; access to `GET /compliance`/payout-card restricted. Secret/card canary test required.
- `SensitiveOperationView.parameters` contains names/amount/last4 but not card; PII minimization/owner legal OD-12 remains.
- Confirmation HMAC pepper rotation clearing challenges specified (doc 05 §4); ensure token hash field nullable DDL both dialects verified.
- Bot peer trust: admin mutations web-confirmed; compromised bot can still impersonate customer IDs for orders/wallet/gift/support/withdrawal requests and read delivery data; owner OD-10 risk acceptance still genuinely required; no claim this is eliminated.
- `SensitiveOperationView` has `version:int`; DDL has version; good.

## 3. Area conclusion

API-01 and CRITICAL API-02 are genuinely resolved at design level; API-03/API-04 remain partial (API-04 HIGH). Owner OD-10 residual risk acceptance remains. **NOT READY** overall due API-04 and other new HIGH issues.

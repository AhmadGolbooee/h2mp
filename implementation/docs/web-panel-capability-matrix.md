# H2MP Web Panel Capability Matrix (1.0.0-m13.8)

The Web Panel is the primary management interface for routine operation. CLI
commands remain available as administrative/debugging alternatives. This
matrix audits every management capability in the repository and records
whether the backend API, the Web UI, persistence/runtime reflection and error
visibility are present.

Legend: **Yes** = implemented and covered by tests/build; **Partial** =
backend/API exists but UI exposes only part of it; **CLI** = privileged host
maintenance intentionally performed by the signed-bundle helper (not routine
panel operation); **Not implemented** = no backend support (never faked in UI).

| Capability | Backend API | Web Panel UI | Persisted / runtime reflected | Notes |
|---|---|---|---|---|
| Guided one-command installer (4 profiles) | `h2mp-wizard`/`h2mp-helper` | n/a (pre-panel) | `/var/lib/h2mp/install.json`, wizard state | `install.sh`; P1/P2/P3/P4, self-bootstrap, resume, nftables preflight, firewall rules (standalone/all-in-one; wizard rebases to the HTTPS listener after TLS restart), provider firewall warning |
| First-run setup wizard / onboarding | Existing instance/profile/user/subscription/cert/diagnostics APIs | **Yes** (`/onboarding`, dashboard banner) | Steps derived from live server state, not button clicks | Creates default HTTP-auth instance, applies/starts, verifies TLS/DNS/profile/user/subscription/diagnostics |
| Administrator login / password change | Yes | **Yes** | Yes | TOTP/step-up supported |
| Access profiles (create/edit/delete, link instances, template, formats, default) | Yes | **Yes** (`Access → Access profiles`) | Yes (optimistic version, audit) | Default profile auto-created and linked with new instance |
| Auth policies (create/edit/delete) | Yes | **Yes** (`Access → Auth policies`) | Yes | Users can select policy; built-in default fallback |
| Client users / credentials / tags / notes / expiry | Yes | **Yes** (`Access → Users`) | Yes | Generated secret shown once; profile dropdown populated; optional traffic quota (period, limit in GiB, enforcement action) can be configured at creation via `quotas`/`traffic_limit_bytes` and is created atomically with the user |
| Groups / membership | Yes | **Yes** (`Access → Groups`) | Yes | Organizational only |
| Subscriptions / rotate / revoke / render / QR | Yes | **Yes** (`Access -> Subscriptions`, detail page) | Yes | Legacy URI/Clash/sing-box/JSON fragments plus three complete native URLs (`xray`, `singbox-full`, `mihomo`) with curated variants and selector/auto/fallback; automatic pin management for self-signed; no stale pins with trusted cert; persistent encrypted links shown/copyable at all times; standard `Subscription-Userinfo` header and usage endpoint (`/sub/v1/{token}/usage` + admin usage API + detail-page usage card) report upload/download/used/total/remaining/expiry |
| Subscription plans | Yes | **Yes** (`Access → Subscription plans`) | Yes | Apply to user; quotas |
| Hysteria instances (create/list/delete/start/stop/restart/status) | Yes | **Yes** (`Infrastructure → Instances`) | Yes | Default template/auth HTTP callback; Apply required before start |
| Instance config editor / validate / diff / revisions / apply / rollback | Yes | **Yes** (instance detail) | Yes | Config is encrypted revision; apply via local Agent/Helper; operation history |
| Hysteria 2 obfs (Salamander / Gecko), congestion/BBR profile, Brutal bandwidth + ignoreClientBandwidth | Yes (`obfs`, `congestion`, `bandwidth`, `ignore_client_bandwidth`; obfs password redacted/preserved) | **Yes** (Config editor -> QUIC obfuscation, Gecko packet bounds, congestion/BBR profile, bandwidth limits, loss compensation, ignore client bandwidth; raw JSON create) | Yes (encrypted revision, Hysteria YAML blocks, desired state/Helper, subscription variant policy, diagnostics) | Use listen `:443` + Salamander/Gecko on ISP/DPI-filtered networks; all variants match server obfs; Gecko bounds 1..2048; Brutal variants only with explicit admin-provided template bandwidth and ignoreClientBandwidth=false; server limits apply only to Brutal |
| Auth-mode source of truth | Yes | **Yes** | **Fixed** | Apply persists actual auth mode; list/detail/API reconcile stale metadata from active config; regression test |
| Trusted TLS certificate selection | Yes | **Yes** | **Fixed** | New/re-saved config auto-selects newest valid non-self-signed covering cert; renewal reassigns; manual Assign/Preview/Unassign in Certificates |
| Certificate inventory / import / generate / ACME HTTP-01 / renewal | Yes | **Yes** (`Infrastructure → Certificates`) | Yes | DNS-01 automatic issuance via installer/wizard; provider/DNS-01 credential UI limited to wizard/API |
| Connectivity diagnostics (listener, auth, DNS, TLS, profiles, local firewall, provider firewall) | Yes (`GET /api/v1/instances/{id}/diagnostics`) | **Yes** (instance detail + onboarding) | Live checks | Provider/network firewall explicitly **unverified**; local listener never claimed as external reachability |
| Local H2MP firewall rules (create/edit/delete/observe/apply/rollback) | Yes | **Yes** (`Infrastructure → Firewall`) | Yes | Only `inet h2mp`; never touches unrelated tables/provider firewall |
| Port allocations / bind checks / history | Yes | **Yes** (`Infrastructure → Ports`) | Yes | Helper bind probes are queued operations |
| Port hopping profiles / apply / rollback | Yes | **Yes** (`Infrastructure → Port hopping`) | Yes | Firewall snapshot/rollback |
| Servers & Agents (add remote server, one-time enrollment token, revoke, decommission) | Yes | **Yes** (`Infrastructure → Servers & agents`) | Yes | Node-side install uses `install.sh` option 3 or agent-bundle wizard; auto-fetches CP CA; live node info shows connected users/connections, per-user upload/download speeds and total node upload/download from fresh online evidence + last-60s accepted traffic (5s auto-refresh, stale-evidence warning) |
| Monitoring / alerts / alert rules / security / audit / logs | Yes | **Yes** | Yes | Logs redacted; audit chain |
| Backups / verify / preview / isolated restore / restore history | Yes | **Yes** (`Reliability → Backups & restore`) | Yes | Step-up re-authentication; live cutover/offline restore remains documented operator procedure |
| Remote Agent signed updates (upload bundle / plans / abort) | Yes | **Yes** (`Infrastructure -> Updates`) | Yes | Web UI uploads signed Agent bundles with step-up, creates canary/percentage/rest wave plans, shows target status, and aborts plans; bundles are verified against manifest + pinned Core |
| Notification channels (webhook) | Yes | **Yes** (`Reliability -> Notification channels`) | Yes | Create/edit/delete/test webhook channels, write-only encrypted signing secret, severity/event filters, delivery history |
| Remote node backups / restore | Yes | **Yes** (`Infrastructure -> Servers & agents -> Node backups`) | Yes | Queue encrypted node backup through owning Agent, list node backups, queue node restore with typed confirmation and step-up re-authentication |
| Control-plane host self-upgrade via Web Panel | No privileged helper API | **Not implemented** | n/a | Privileged host maintenance uses signed-bundle `h2mp-helper upgrade`; not faked in UI |
| Uninstall via Web Panel | No privileged helper API | **Not implemented** | n/a | Privileged host maintenance uses `h2mp-helper uninstall`; not faked in UI |
| Scheduled jobs / operations / reconciliation / analytics | Yes | **Yes** | Yes | Operation history visible across actions |
| API explorer / API keys / roles & permissions / settings | Yes | **Yes** | Yes | OpenAPI explorer; API key secret shown once |

## Deliberate limitations reported in the panel

- **Provider/network firewall:** H2MP cannot inspect or modify the VPS
  provider firewall unless the provider exposes a supported API. Diagnostics
  always marks external UDP reachability as **unverified** and instructs the
  operator to allow the port in the provider panel and test from an external
  client. Local `inet h2mp` state is reported separately; an outbound-only table
  (for example `egress_guard`) is never treated as an inbound firewall.
- **Self-signed fallback:** when no trusted certificate covers the instance
  SANs, URI/JSON and native Xray/Mihomo subscriptions automatically pin the
  active certificate fingerprint; native sing-box pins the certificate public key
  derived from the instance certificate. Legacy Clash and sing-box fragments
  cannot carry a pin, so a trusted certificate (auto-selected when available or
  assigned on Certificates) is required for those fragments.
- **Control-plane host upgrade/uninstall** are privileged maintenance actions
  and remain outside the unprivileged panel process.
- **ISP/DPI filtering:** plain Hysteria 2 UDP traffic can be dropped even on
  UDP 443. Enable Salamander or Gecko obfs and listen `:443`; the panel manages the
  obfs password, redacts it in API reads, preserves it on UI save, and renders
  it into all subscription formats. Native subscriptions include curated variants that match the server obfs, congestion profile, and optional active hopping profile; see `../../research/client-subscription-capabilities.md`.

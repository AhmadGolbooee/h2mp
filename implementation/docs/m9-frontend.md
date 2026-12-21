# M9 Frontend Architecture and Browser Security

## 1. Stack and location

- Vue `3.5.48`, TypeScript `5.9.3`, Vite `7.3.8`, Pinia `3.0.4`, Vue Router `4.6.5`, vue-i18n `11.5.3`.
- Source and toolchain live under `implementation/web/`; production build output is emitted to `implementation/internal/web/dist/` and embedded into the Go server via `//go:embed all:dist`.
- No third-party UI runtime/component library is used: the design system is in-repo (`src/styles/main.css` + `src/components/ui/*`). This was the M9 decision for G-B20 because a strict CSP (`script-src 'self'`, `style-src 'self'`, no `unsafe-inline`) rules out runtime CSS-in-JS and reduces supply-chain/bundle risk. The Vue toolchain itself is MIT/BSD-style and recorded in `docs/provenance-and-dependencies.md`.
- Testing: Vitest + `@vue/test-utils` + jsdom for unit tests; Playwright `1.65.2` + `@axe-core/playwright` for real-browser E2E/accessibility tests.

## 2. Directory map

```
web/
  index.html                 no inline script/style; favicon link only
  vite.config.ts             outDir ../internal/web/dist, assetsInlineLimit: 0
  src/main.ts                createApp + Pinia + Router + i18n; awaits router.isReady()
  src/App.vue                shell only for authenticated routes; public routes render bare
  src/router/index.ts        lazy route chunks; auth guard + route permissions
  src/api/client.ts          fetch wrapper: /api/v1 prefix, credentials same-origin, CSRF header, problem parsing
  src/api/types.ts           typed API DTOs
  src/stores/auth.ts         session bootstrap, login/TOTP/change-password/logout, permission helper
  src/stores/ui.ts           sidebar preference, toasts, confirm dialog, drawers/palette
  src/stores/notifications.ts bounded alert polling + unread count
  src/components/ui/         AppTable, AppModal, AppDrawer, AppConfirm, AppToasts, AppBadge,
                             AppPagination, AppEmpty, AppSkeleton, AppLineChart, AppBarChart,
                             AppHeatmap, AppSavedViews, AppIcon
  src/components/layout/AppShell.vue  sidebar sections, topbar search, command palette,
                             notification drawer, user menu, breadcrumbs, mobile nav
  src/views/*.vue            all M9 pages (see below)
  src/utils/{format,csv}.ts  formatting/status tones, CSV parse/object/download helpers
  tests/unit/                Vitest unit tests
  tests/e2e/                 Playwright real-server browser tests
```

## 3. Routes and pages

Public: `/login`. Authenticated shell routes (lazy-loaded): `/` Dashboard, `/users`, `/users/:id`, `/groups`, `/subscriptions`, `/subscriptions/:id`, `/plans`, `/instances`, `/instances/:id`, `/monitoring`, `/analytics`, `/reconciliation`, `/operations`, `/jobs`, `/alerts`, `/alert-rules`, `/backups`, `/security`, `/roles`, `/api-keys`, `/audit`, `/api-explorer`, `/logs`, `/settings`; unknown routes redirect to `/`.

The router guard waits for `auth.fetchMe()` once, redirects unauthenticated users to `/login?redirect=...`, prevents authenticated users from returning to `/login`, and hides routes whose `meta.permission` the current principal lacks. `main.ts` awaits `router.isReady()` before mounting, so the authenticated shell (and its polling) is never mounted for a frame on public routes.

## 4. Session, CSRF and storage

- Authentication uses HttpOnly session cookies and a readable `h2mp_csrf` cookie; the API client sends `credentials: 'same-origin'` and echoes the CSRF cookie in `X-CSRF-Token` on unsafe methods.
- No tokens/secrets are stored in `localStorage`, `sessionStorage` or URLs. The only localStorage key is the non-sensitive sidebar-collapsed preference (`h2mp.sidebar.collapsed`), asserted by Playwright.
- Login supports password, TOTP challenge and forced bootstrap password change. Logout clears the session server-side and returns to `/login`.
- One-time user credentials and subscription tokens are shown only in a modal; after closing they are cleared from component state and never appear in URLs or storage.

## 5. CSP-compatible build and SPA embedding

`internal/web/embed.go` serves:

- `/` and extensionless application routes with `index.html` (`Cache-Control: no-store`);
- `/assets/*` hashed files with `Cache-Control: public, max-age=31536000, immutable`;
- other embedded files such as `/favicon.svg` with `no-cache`;
- API/protocol/health paths (`/api/*`, `/sub/*`, `/agent/*`, `/healthz`, `/readyz`) and non-GET requests pass through to the API handler unchanged (backend CSP is never overwritten).

Every SPA response carries:

```
Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self';
  img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-ancestors 'none';
  base-uri 'none'; form-action 'self'; object-src 'none'
X-Content-Type-Options: nosniff
X-Frame-Options: DENY
Referrer-Policy: no-referrer
Permissions-Policy: geolocation=(), microphone=(), camera=()
```

No inline `<script>`, no inline `style=` attributes, no `v-html`, no `innerHTML`, no `eval`/`new Function` in source. Charts are inline SVG generated by Vue bindings, not a third-party canvas/style-injecting library. The build uses `assetsInlineLimit: 0` so CSS is an external same-origin file and Vite does not inline assets requiring extra CSP allowances. ESLint enforces `vue/no-v-html` and zero warnings.

## 6. API client conventions

- Relative paths without a scheme; `/api/v1` prefix added unless the path already starts with `/api/` or `/sub/`.
- Query parameters skip `undefined`, `null` and empty strings.
- RFC 9457 problems are parsed into `ApiError` (`status`, `code`, `detail`, `errors[]`) and surfaced in accessible `role="alert"` banners or toasts; `unauthenticated` maps to a re-login prompt.
- `api.text`/`api.blob` support CSV/JSON export downloads; `api.openapiUrl` powers the API explorer.
- Mutating requests rely on the backend CSRF/Origin enforcement; no state-changing GET is used by the SPA.

## 7. Accessibility baseline

- Semantic landmarks: `<aside aria-label="Primary navigation">`, `<header>`, `<main>`, `<nav aria-label="Breadcrumbs">`.
- Modals/drawers use `role="dialog"`, `aria-modal="true"`, labelled titles, Escape-to-close, focus move on open and focus restoration on close, and Tab focus wrapping in `AppModal`.
- Inputs have explicit `<label for>` or `aria-label`; icon-only buttons have accessible names; tables use `<th scope="col">`; charts have `role="img"` + `aria-label`.
- Keyboard support includes global `Ctrl/Cmd+K` command palette, Escape closing palette/search/drawer/modal, and visible focus outlines in `main.css`.
- Mobile viewport (`390×844`) exposes a menu button and slide-in navigation; Playwright verifies it opens/closes after navigation.
- Axe WCAG 2.0 A/AA scans run in Playwright on Dashboard, Users and Scheduled jobs; no serious/critical violations are allowed.

## 8. Build and test commands

From `implementation/web`:

```
npm ci                # or npm install (node_modules is gitignored)
npm run typecheck     # vue-tsc --noEmit
npm run lint          # eslint . --max-warnings=0
npm test              # vitest run (unit)
npm run build         # typecheck + vite build -> ../internal/web/dist
npm run test:e2e      # Playwright; starts real e2e-server fixture on 127.0.0.1:18080
```

The Playwright `webServer` runs `go run ./scripts/e2e-server`, a test-only fixture that starts the real `server.New` with SQLite, embeds the built SPA, bootstraps a tenant, seeds an access profile + instance and exposes only the documented test login. It is not a production entrypoint.

For a manual local preview while the M9 work is being reviewed, the same fixture can be started with `H2MP_E2E_ADDR=127.0.0.1:18080 go run ./scripts/e2e-server`; login is `owner` / `e2e-owner-passphrase-123` (tenant `default`). Data is temporary and removed on process exit.

## 9. M9 browser evidence

`tests/e2e/m9-platform.spec.ts` covers strict CSP/cookie/storage hygiene, keyboard command palette, notification drawer, sidebar persistence, Axe scans, user/group/note/timeline/bulk/search flows, subscription token one-time create/public fetch/rotate/revoke, monitoring collection, alert rule creation/evaluation/acknowledgement, encrypted backup create/verify/restore preview/isolated restore, system settings save, logs viewer redaction, analytics/reconciliation pages, security/audit/API explorer, jobs page, mobile navigation and unauthenticated API/route protection. Results are archived in `research/m9-evidence/`.
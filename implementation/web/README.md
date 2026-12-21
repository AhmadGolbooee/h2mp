# H2MP Web Frontend (M9)

Embedded Vue 3 + TypeScript SPA for the H2MP control plane. The production build is emitted to `../internal/web/dist/` and served by the Go server with strict CSP, SPA history fallback and immutable hashed assets (`internal/web/embed.go`).

## Stack

- Vue `3.5.48`, TypeScript `5.9.3`, Vite `7.3.8`, Pinia `3.0.4`, Vue Router `4.6.5`, vue-i18n `11.5.3`.
- In-repo accessible design system (no third-party UI runtime) under `src/components/ui` + `src/styles/main.css`; decision recorded for G-B20 and strict CSP.
- Vitest + `@vue/test-utils` + jsdom for unit/component tests; Playwright `1.65.2` + `@axe-core/playwright` for real-browser E2E/a11y.

## Commands

```sh
npm ci                 # install exact lockfile versions (node_modules is gitignored)
npm run dev            # Vite dev server (API proxying is not configured; use embedded server for real API)
npm run typecheck      # vue-tsc --noEmit
npm run lint           # eslint . --max-warnings=0 (vue/no-v-html enforced)
npm test               # Vitest unit/component tests
npm run build          # typecheck + vite build -> ../internal/web/dist
npm run test:e2e       # Playwright; starts real e2e-server fixture on 127.0.0.1:18080
```

The Playwright config starts `go run ./scripts/e2e-server` from the implementation root. That fixture is **test/local-preview only**: it starts the real Go server with SQLite, bootstraps a tenant, seeds an access profile/instance and serves the embedded SPA. Login for manual preview: `owner` / `e2e-owner-passphrase-123`, tenant `default`. Data is temporary and removed when the process exits. Do not use it as production.

## Security/architecture notes

- Session auth is HttpOnly cookies + `h2mp_csrf`; the API client sends `X-CSRF-Token` on unsafe methods and never stores tokens in localStorage/sessionStorage/URLs.
- Strict SPA CSP: `default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'`.
- No inline scripts/styles or `v-html`; charts are Vue-bound inline SVG; `assetsInlineLimit: 0` keeps CSS external.
- `main.ts` waits for `router.isReady()` so the authenticated shell/polling never mounts on public routes.

See `../docs/m9-frontend.md`, `../docs/m9-design-system.md` and `../../research/m9-evidence/README.md` for architecture/evidence.

## M10 additions

M10 adds four permission-aware pages on the same design system and API client:
**Certificates** (`/certificates`), **Firewall** (`/firewall`), **Ports**
(`/ports`) and **Port hopping** (`/hopping`). They use the real M10 APIs
(certificate import/generate/verify/assign/ACME HTTP-01, managed `inet h2mp`
rule plan/observe/apply/rollback, port allocation/check/release, hopping
profile preview/apply/disable/rollback). There are no inert DNS-01/TLS/remote
controls. `tests/e2e/m10-network.spec.ts` exercises these real flows against
the local `scripts/e2e-server` fixture, including CSP/console hygiene and Axe
WCAG A/AA checks. See `../docs/m10-frontend.md`, `../docs/api-m10.md` and
`../../research/m10-evidence/README.md`.
# Web Frontend (M0 placeholder)

- No frontend code or Node/Vue toolchain is included in M0.
- The planned embedded SPA (Vue 3 + TypeScript + Vite + Pinia + Vue Router, ADR-005) begins in M9 after the M8 API/OpenAPI contract is frozen and gate G-B20 (component library, browser/accessibility baseline) is closed.
- Planned security requirements: session cookie + CSRF, no tokens in localStorage/URLs, CSP-compatible build, no `v-html` on untrusted data, escaped logs/config, accessibility and Playwright tests (G-C18).

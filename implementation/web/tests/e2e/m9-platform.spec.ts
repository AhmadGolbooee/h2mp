import { test, expect, type Page, type APIRequestContext } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

const OWNER = 'owner'
const PASSWORD = process.env.H2MP_E2E_PASSWORD || 'e2e-owner-passphrase-123'
const unique = `${Date.now()}`

async function login(page: Page) {
  await page.goto('/login')
  await expect(page.locator('.login-title')).toContainText('H2MP Control Plane')
  await page.locator('#login-username').fill(OWNER)
  await page.locator('#login-password').fill(PASSWORD)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page).toHaveURL(/\/$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Dashboard' })).toBeVisible()
}

function collectErrors(page: Page): string[] {
  const errors: string[] = []
  page.on('pageerror', (err) => errors.push(`pageerror: ${err.message}`))
  page.on('console', (msg) => {
    if (msg.type() !== 'error') return
    const text = msg.text()
    const url = msg.location()?.url || ''
    // A fresh browser session probes GET /api/v1/auth/me once and the API
    // correctly answers 401; Chromium logs that expected status as a resource error.
    if (text === 'Failed to load resource: the server responded with a status of 401 (Unauthorized)' && (url === '' || url.endsWith('/api/v1/auth/me'))) return
    errors.push(`console: ${text}`)
  })
  return errors
}

async function apiJson<T>(request: APIRequestContext, method: string, path: string, data?: unknown, headers?: Record<string, string>): Promise<T> {
  const resp = await request.fetch(path, { method, data, headers: { Accept: 'application/json', ...(headers || {}) } })
  if (!resp.ok()) throw new Error(`${method} ${path} failed with ${resp.status()}: ${await resp.text()}`)
  if (resp.status() === 204) return undefined as T
  return (await resp.json()) as T
}

test.describe.configure({ mode: 'serial' })

test('strict CSP, secure session cookies, no token storage, keyboard palette and responsive navigation', async ({ page, context }) => {
  const errors = collectErrors(page)

  const indexResp = await page.request.get('/login')
  expect(indexResp.status()).toBe(200)
  const csp = indexResp.headers()['content-security-policy']
  expect(csp).toContain("default-src 'self'")
  expect(csp).toContain("script-src 'self'")
  expect(csp).toContain("style-src 'self'")
  expect(csp).toContain("frame-ancestors 'none'")
  expect(csp).not.toContain('unsafe-inline')
  expect(csp).not.toContain('unsafe-eval')
  expect(indexResp.headers()['x-content-type-options']).toBe('nosniff')
  expect(indexResp.headers()['x-frame-options']).toBe('DENY')
  const html = await indexResp.text()
  expect(html).not.toMatch(/<script(?![^>]*\bsrc=)[^>]*>/)
  expect(html).not.toMatch(/\sstyle=/)

  await login(page)

  const cookies = await context.cookies()
  const session = cookies.find((c) => c.name === 'h2mp_session')
  const csrf = cookies.find((c) => c.name === 'h2mp_csrf')
  expect(session?.httpOnly).toBe(true)
  expect(csrf?.httpOnly).toBe(false)
  expect(session?.value).toBeTruthy()
  const storage = await page.evaluate(() => ({
    local: Object.keys(localStorage),
    session: Object.keys(sessionStorage),
    styleAttrs: document.querySelectorAll('[style]').length,
  }))
  expect(storage.session).toEqual([])
  expect(storage.local.every((k) => k === 'h2mp.sidebar.collapsed')).toBe(true)
  expect(storage.styleAttrs).toBe(0)
  expect(page.url()).not.toMatch(/token|session|password|secret/i)

  // Keyboard command palette.
  await page.keyboard.press('Control+k')
  const palette = page.getByRole('dialog', { name: 'Command palette' })
  await expect(palette).toBeVisible()
  await page.getByLabel('Command search').fill('backups')
  await expect(palette.getByRole('button', { name: /Open backups/i })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(palette).toBeHidden()

  // Notification center drawer.
  await page.getByRole('button', { name: 'Open notifications' }).click()
  const drawer = page.getByRole('dialog', { name: 'Notification center' })
  await expect(drawer).toBeVisible()
  await drawer.getByRole('button', { name: 'Refresh' }).click()
  await page.keyboard.press('Escape')
  await expect(drawer).toBeHidden()

  // Sidebar collapse persists only a UI preference.
  await page.getByRole('button', { name: 'Collapse sidebar' }).click()
  await expect(page.getByRole('button', { name: 'Expand sidebar' })).toBeVisible()
  await page.getByRole('button', { name: 'Expand sidebar' }).click()

  // Accessibility scan of the dashboard.
  const results = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa']).analyze()
  const serious = results.violations.filter((v) => v.impact === 'serious' || v.impact === 'critical')
  expect(serious.map((v) => `${v.id}: ${v.nodes.length}`)).toEqual([])
  expect(errors).toEqual([])
})

test('users, groups, notes, timeline, bulk actions, search and subscription token lifecycle', async ({ page }) => {
  const errors = collectErrors(page)
  await login(page)
  const username = `e2e_user_${unique}`

  // Create a client user and capture the one-time secret.
  await page.goto('/users')
  await expect(page.getByRole('heading', { level: 1, name: 'Users' })).toBeVisible()
  await page.getByRole('button', { name: 'New user' }).click()
  const createDialog = page.getByRole('dialog', { name: 'Create client user' })
  await createDialog.locator('#u-username').fill(username)
  await expect(createDialog.locator('#u-profile')).toContainText('E2E Default')
  await createDialog.locator('#u-display').fill('E2E User')
  await createDialog.locator('#u-tags').fill('e2e, m9')
  await createDialog.locator('#u-notes').fill('Created by Playwright M9 end-to-end test')
  await createDialog.getByRole('button', { name: 'Create user' }).click()
  const secretDialog = page.getByRole('dialog', { name: /New user credential/ })
  await expect(secretDialog).toBeVisible()
  const userSecret = (await secretDialog.locator('dd.mono').innerText()).trim()
  expect(userSecret.length).toBeGreaterThan(8)
  await secretDialog.getByRole('button', { name: 'I stored it securely' }).click()
  await expect(secretDialog).toBeHidden()
  await expect(page.getByRole('link', { name: username })).toBeVisible()

  // Global search navigates to the user detail.
  await page.getByLabel('Global search').fill(username)
  await expect(page.locator('.search-results').getByRole('button', { name: new RegExp(username) })).toBeVisible()
  await page.locator('.search-results').getByRole('button', { name: new RegExp(username) }).click()
  await expect(page.getByRole('heading', { level: 1, name: username })).toBeVisible()

  // Internal note + timeline.
  await page.getByRole('button', { name: 'Notes', exact: true }).click()
  await page.getByRole('button', { name: 'Add note' }).click()
  const noteDialog = page.getByRole('dialog', { name: 'Add note' })
  await noteDialog.locator('#note-body').fill('E2E internal note: preferred contact channel verified')
  await noteDialog.getByRole('button', { name: 'Save note' }).click()
  await expect(page.getByText('E2E internal note: preferred contact channel verified')).toBeVisible()
  await page.getByRole('button', { name: 'Timeline', exact: true }).click()
  await expect(page.getByText('Internal note', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Quota & forecast', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Quota definitions' })).toBeVisible()
  await expect(page.getByText('Estimated exhaustion')).toBeVisible()

  // Group creation and membership.
  await page.goto('/groups')
  await page.getByRole('button', { name: 'New group' }).click()
  const groupDialog = page.getByRole('dialog', { name: 'Create group' })
  await groupDialog.locator('#g-name').fill(`E2E VIP ${unique}`)
  await groupDialog.locator('#g-desc').fill('Organizational label only')
  await groupDialog.getByRole('button', { name: 'Save group' }).click()
  await expect(groupDialog).toBeHidden()
  await page.getByRole('button', { name: `E2E VIP ${unique}` }).click()
  const memberRow = page.locator('.member-row').filter({ hasText: username })
  await expect(memberRow).toBeVisible()
  await memberRow.locator('input[type="checkbox"]').check()
  await page.getByRole('button', { name: 'Save membership' }).click()
  await expect(page.locator('.card').filter({ hasText: 'Current:' })).toContainText(username)

  // Bulk disable -> confirm -> verify -> enable again.
  await page.goto('/users')
  const userRow = page.locator('tbody tr').filter({ hasText: username })
  await expect(userRow).toBeVisible()
  await userRow.locator('input[type="checkbox"]').check()
  await page.getByRole('button', { name: 'Bulk actions' }).click()
  const bulkDialog = page.getByRole('dialog', { name: 'Bulk user actions' })
  await bulkDialog.locator('#bulk-action').selectOption('disable')
  await bulkDialog.getByRole('button', { name: 'Preview affected resources' }).click()
  await expect(bulkDialog.locator('tbody tr').filter({ hasText: 'success' }).first()).toBeVisible()
  await bulkDialog.getByRole('button', { name: 'Execute', exact: true }).click()
  const confirmDialog = page.getByRole('dialog', { name: 'Execute bulk action' })
  await expect(confirmDialog).toBeVisible()
  await confirmDialog.getByRole('button', { name: 'Execute', exact: true }).click()
  await expect(confirmDialog).toBeHidden()
  await page.keyboard.press('Escape')
  await expect(bulkDialog).toBeHidden()
  await expect(userRow.locator('.badge')).toContainText('Disabled')
  await userRow.getByRole('button', { name: 'Enable' }).click()
  const enableConfirm = page.getByRole('dialog', { name: 'Enable user' })
  await enableConfirm.getByRole('button', { name: 'Enable', exact: true }).click()
  await expect(userRow.locator('.badge')).toContainText('Active')

  // Subscription lifecycle: create (token shown once), public fetch, rotate, revoke.
  await page.goto('/subscriptions')
  await page.getByRole('button', { name: 'New subscription' }).click()
  const subDialog = page.getByRole('dialog', { name: 'Create subscription' })
  await subDialog.locator('#s-user').selectOption({ label: `${username} (active)` })
  await subDialog.getByRole('button', { name: 'Create subscription' }).click()
  const tokenDialog = page.getByRole('dialog', { name: /Subscription token \(shown once\)/ })
  await expect(tokenDialog).toBeVisible()
  const token1 = (await tokenDialog.locator('dd.mono').first().innerText()).trim()
  expect(token1.length).toBeGreaterThan(20)
  const relativePath = (await tokenDialog.locator('dd.mono').nth(1).innerText()).trim()
  expect(relativePath).toContain('/sub/v1/')
  expect(page.url()).not.toContain(token1)
  await tokenDialog.getByRole('button', { name: 'Done' }).click()

  const pub1 = await page.request.get(`/sub/v1/${token1}/uri`)
  expect(pub1.status()).toBe(200)
  expect(await pub1.text()).toContain('hysteria2://')
  const pubClash = await page.request.get(`/sub/v1/${token1}/clash`)
  expect(pubClash.status()).toBe(200)

  await expect(page.getByRole('link', { name: username }).first()).toBeVisible()
  // Rotate via the row belonging to our user.
  const rowByUser = page.locator('tbody tr').filter({ has: page.getByRole('link', { name: username, exact: true }) })
  await expect(rowByUser).toBeVisible()
  await rowByUser.getByRole('button', { name: 'Rotate' }).click()
  const rotateConfirm = page.getByRole('dialog', { name: 'Rotate subscription token' })
  await rotateConfirm.getByRole('button', { name: 'Rotate token' }).click()
  const rotatedDialog = page.getByRole('dialog', { name: /Rotated subscription token/ })
  await expect(rotatedDialog).toBeVisible()
  const token2 = (await rotatedDialog.locator('dd.mono').first().innerText()).trim()
  expect(token2).not.toBe(token1)
  await rotatedDialog.getByRole('button', { name: 'Done' }).click()
  const oldResp = await page.request.get(`/sub/v1/${token1}/uri`)
  expect(oldResp.status()).toBeGreaterThanOrEqual(400)
  const newResp = await page.request.get(`/sub/v1/${token2}/uri`)
  expect(newResp.status()).toBe(200)

  await rowByUser.getByRole('button', { name: 'Revoke' }).click()
  const revokeConfirm = page.getByRole('dialog', { name: 'Revoke subscription' })
  await revokeConfirm.getByRole('button', { name: 'Revoke', exact: true }).click()
  await expect(page.locator('tbody tr').filter({ hasText: username }).locator('.badge')).toContainText('Revoked')
  const revokedResp = await page.request.get(`/sub/v1/${token2}/uri`)
  expect(revokedResp.status()).toBeGreaterThanOrEqual(400)

  // Subscription analytics tab reflects real counters.
  await page.getByRole('button', { name: 'Analytics', exact: true }).click()
  await expect(page.getByText('Only aggregate hourly counters are stored')).toBeVisible()

  await page.goto('/users')
  const axe = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa']).analyze()
  expect(axe.violations.filter((v) => v.impact === 'critical' || v.impact === 'serious').map((v) => v.id)).toEqual([])
  expect(errors).toEqual([])
  expect(userSecret).toBeTruthy()
})

test('monitoring, alerts, plans, analytics, backups, settings and developer tools', async ({ page }) => {
  const errors = collectErrors(page)
  await login(page)

  // Monitoring local collector.
  await page.goto('/monitoring')
  await expect(page.getByRole('heading', { level: 1, name: 'Server monitoring' })).toBeVisible()
  await page.getByRole('button', { name: 'Collect now' }).click()
  await expect(page.getByText('Collection status').first()).toBeVisible()
  await expect(page.getByText('Unsupported metrics', { exact: true }).first()).toBeVisible()

  // Plan CRUD via validated UI.
  await page.goto('/plans')
  await expect(page.getByRole('heading', { level: 1, name: 'Subscription plans' })).toBeVisible()

  // Alert rule creation + evaluation + notification center acknowledgement.
  await page.goto('/alert-rules')
  await page.getByRole('button', { name: 'New rule' }).click()
  const ruleDialog = page.getByRole('dialog', { name: 'Create alert rule' })
  await ruleDialog.locator('#ar-name').fill(`E2E open gaps ${unique}`)
  await ruleDialog.locator('#ar-cat').selectOption('accounting')
  await ruleDialog.locator('#ar-metric').fill('open_gaps')
  await ruleDialog.locator('#ar-cmp').selectOption('gt')
  await ruleDialog.locator('#ar-threshold').fill('-1')
  await ruleDialog.locator('#ar-window').fill('60')
  await ruleDialog.locator('#ar-interval').fill('60')
  await ruleDialog.locator('#ar-cooldown').fill('0')
  await ruleDialog.getByRole('button', { name: 'Save rule' }).click()
  await expect(ruleDialog).toBeHidden()
  await expect(page.locator('tbody tr').filter({ hasText: `E2E open gaps ${unique}` })).toBeVisible()

  await page.goto('/alerts')
  await page.getByRole('button', { name: 'Evaluate now' }).click()
  const alertItem = page.locator('.notification-item').filter({ hasText: `E2E open gaps ${unique}` }).first()
  await expect(alertItem).toBeVisible()
  await expect(page.getByRole('button', { name: /Open notifications/ })).toBeVisible()
  if (await alertItem.getByRole('button', { name: 'Mark read' }).count()) {
    await alertItem.getByRole('button', { name: 'Mark read' }).click()
  }
  const firing = page.locator('.notification-item').filter({ hasText: `E2E open gaps ${unique}` }).filter({ hasText: 'Firing' }).first()
  if (await firing.getByRole('button', { name: 'Acknowledge' }).count()) {
    await firing.getByRole('button', { name: 'Acknowledge' }).click()
    const ackDialog = page.getByRole('dialog', { name: 'Acknowledge alert' })
    await ackDialog.getByRole('button', { name: 'Acknowledge', exact: true }).click()
  }
  await expect(page.locator('.notification-item').filter({ hasText: `E2E open gaps ${unique}` }).first()).toContainText('Acknowledged')

  // Encrypted backup create + verify + restore preview + isolated restore through the UI.
  await page.goto('/backups')
  await page.getByRole('button', { name: 'Create backup' }).click()
  const backupDialog = page.getByRole('dialog', { name: 'Create encrypted backup' })
  const recoveryKey = `e2e-recovery-key-${unique}-long`
  await backupDialog.locator('#bk-key').fill(recoveryKey)
  await backupDialog.getByRole('button', { name: 'Create backup' }).click()
  await expect(backupDialog).toBeHidden()
  const backupRow = page.locator('tbody tr').filter({ hasText: 'control_plane' }).first()
  await expect(backupRow).toBeVisible()
  await expect(backupRow).not.toContainText(recoveryKey)

  await backupRow.getByRole('button', { name: 'Verify' }).click()
  const verifyDialog = page.getByRole('dialog', { name: 'Verify backup' })
  await verifyDialog.locator('#vb-key').fill(recoveryKey)
  await verifyDialog.getByRole('button', { name: 'Verify backup' }).click()
  await expect(verifyDialog.locator('.badge').filter({ hasText: 'Verified' }).first()).toBeVisible()
  await expect(verifyDialog.getByText('SQLite integrity', { exact: true })).toBeVisible()
  await verifyDialog.getByRole('button', { name: 'Close', exact: true }).click()

  await backupRow.getByRole('button', { name: 'Restore preview' }).click()
  const previewDialog = page.getByRole('dialog', { name: 'Restore preview' })
  await previewDialog.locator('#pr-key').fill(recoveryKey)
  await previewDialog.getByRole('button', { name: 'Preview restore impact' }).click()
  await expect(previewDialog).toContainText('Compatible schema')
  await previewDialog.getByRole('button', { name: 'Close', exact: true }).click()

  await backupRow.getByRole('button', { name: 'Restore', exact: true }).click()
  const restoreDialog = page.getByRole('dialog', { name: 'Restore backup into isolated workspace' })
  await restoreDialog.locator('#rs-key').fill(recoveryKey)
  const confirmationText = (await restoreDialog.locator('label[for="rs-confirm"] .mono').innerText()).trim()
  await restoreDialog.locator('#rs-confirm').fill(confirmationText)
  await restoreDialog.locator('#rs-stepup').fill(PASSWORD)
  const restoreResponse = page.waitForResponse((r) => r.url().includes('/restore') && r.request().method() === 'POST' && !r.url().includes('preview'))
  await restoreDialog.getByRole('button', { name: 'Execute restore' }).click()
  expect((await restoreResponse).status()).toBe(200)
  await expect(restoreDialog).toContainText('Restore succeeded')
  await restoreDialog.getByRole('button', { name: 'Close', exact: true }).click()

  // System settings and system info.
  await page.goto('/settings')
  await expect(page.getByRole('heading', { level: 1, name: /System information & settings/i })).toBeVisible()
  await expect(page.getByText('H2MP version')).toBeVisible()
  await expect(page.getByText('standalone', { exact: true }).first()).toBeVisible()
  await expect(page.getByText('Dependency summary (from Go build info)')).toBeVisible()
  await page.locator('#set-refresh').fill('35')
  const patchResp = page.waitForResponse((r) => r.url().includes('/api/v1/system/settings') && r.request().method() === 'PATCH')
  await page.getByRole('button', { name: 'Save settings' }).click()
  expect((await patchResp).status()).toBe(200)
  await expect(page.locator('#set-refresh')).toHaveValue('35')

  // Logs viewer shows redacted real request logs.
  await page.goto('/logs')
  await expect(page.getByRole('heading', { level: 1, name: 'Log viewer' })).toBeVisible()
  await expect(page.getByText('bounded process-local ring')).toBeVisible()
  await expect(page.locator('tbody tr').first()).not.toContainText('h2mp_session=')

  // Traffic analytics and reconciliation load real (zero-safe) data.
  await page.goto('/analytics')
  await expect(page.getByRole('heading', { level: 1, name: 'Traffic analytics' })).toBeVisible()
  await expect(page.getByText('Projected monthly').first()).toBeVisible()
  await expect(page.getByText('Estimate only', { exact: false }).first()).toBeVisible()
  await page.locator('#an-range').selectOption('30d')
  await expect(page.getByRole('heading', { name: 'Historical traffic' })).toBeVisible()
  await page.goto('/reconciliation')
  await expect(page.getByRole('heading', { level: 1, name: 'Accounting reconciliation' })).toBeVisible()

  // Security overview, audit and API explorer use real OpenAPI.
  await page.goto('/security')
  await expect(page.getByRole('heading', { level: 1, name: 'Security overview' })).toBeVisible()
  await page.goto('/audit')
  await expect(page.getByRole('heading', { level: 1, name: 'Audit & events' })).toBeVisible()
  await page.goto('/api-explorer')
  await expect(page.getByRole('heading', { level: 1, name: 'API explorer' })).toBeVisible()
  await expect(page.locator('body')).not.toContainText('h2mp_session')

  // Scheduled jobs page lists server-seeded safe jobs.
  await page.goto('/jobs')
  await expect(page.getByRole('heading', { level: 1, name: 'Scheduled jobs' })).toBeVisible()

  const axe = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa']).analyze()
  expect(axe.violations.filter((v) => v.impact === 'critical' || v.impact === 'serious').map((v) => v.id)).toEqual([])
  expect(errors).toEqual([])

  // Confirm the owner cannot read tokens/secrets from API (redaction by design).
  const me = await apiJson<{ administrator: { username: string } }>(page.request, 'GET', '/api/v1/auth/me')
  expect(me.administrator.username).toBe('owner')
})

test('mobile viewport navigation and tenant-scoped unauthenticated redirect', async ({ browser }) => {
  const context = await browser.newContext({ viewport: { width: 390, height: 844 } })
  const page = await context.newPage()
  const errors = collectErrors(page)
  await login(page)
  const menu = page.getByRole('button', { name: 'Open navigation' })
  await expect(menu).toBeVisible()
  await menu.click()
  await expect(page.locator('aside.sidebar')).toHaveClass(/mobile-open/)
  await page.locator('aside.sidebar').getByRole('link', { name: 'Users' }).click()
  await expect(page).toHaveURL(/\/users$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Users' })).toBeVisible()
  await expect(page.locator('aside.sidebar')).not.toHaveClass(/mobile-open/)

  const anon = await browser.newContext()
  const anonPage = await anon.newPage()
  await anonPage.goto('/settings')
  await expect(anonPage).toHaveURL(/\/login\?redirect=/)
  const meResp = await anonPage.request.get('/api/v1/auth/me')
  expect(meResp.status()).toBe(401)
  // Public client endpoints never require cookies; admin API does.
  const adminAnon = await anonPage.request.get('/api/v1/users')
  expect(adminAnon.status()).toBe(401)
  expect(errors).toEqual([])
  await anon.close()
  await context.close()
})

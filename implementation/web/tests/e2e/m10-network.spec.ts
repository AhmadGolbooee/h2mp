import { test, expect, type Page } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'

const PASSWORD = process.env.H2MP_E2E_PASSWORD || 'e2e-owner-passphrase-123'

async function login(page: Page) {
  await page.goto('/login')
  await page.locator('#login-username').fill('owner')
  await page.locator('#login-password').fill(PASSWORD)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page).toHaveURL(/\/$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Dashboard' })).toBeVisible()
}

test.describe.configure({ mode: 'serial' })

test('M10 certificates, firewall rules, ports and hopping pages use real APIs', async ({ page }) => {
  const errors: string[] = []
  page.on('pageerror', (err) => errors.push(`pageerror: ${err.message}`))
  page.on('console', (msg) => {
    if (msg.type() !== 'error') return
    const text = msg.text()
    if (text === 'Failed to load resource: the server responded with a status of 401 (Unauthorized)') return
    errors.push(`console: ${text}`)
  })
  await login(page)
  const unique = Date.now()

  // Certificates: generate, list and verify actual material.
  await page.getByRole('link', { name: 'Certificates' }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Certificates' })).toBeVisible()
  await page.getByRole('button', { name: 'Generate', exact: true }).click()
  const genDialog = page.getByRole('dialog', { name: 'Generate self-signed certificate' })
  await genDialog.locator('#cert-gen-name').fill(`E2E cert ${unique}`)
  await genDialog.locator('#cert-gen-sans').fill('vpn.example.com')
  await genDialog.getByRole('button', { name: 'Generate', exact: true }).click()
  await expect(genDialog).toBeHidden()
  const certRow = page.locator('tbody tr').filter({ hasText: `E2E cert ${unique}` })
  await expect(certRow).toBeVisible()
  await expect(certRow).toContainText('valid')
  await certRow.getByRole('button', { name: 'Verify' }).click()
  await expect(page.locator('.toast').filter({ hasText: 'Certificate verified' }).first()).toBeVisible()

  // Firewall: create a validated managed rule and inspect the typed plan.
  await page.getByRole('link', { name: 'Firewall' }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Firewall' })).toBeVisible()
  await page.getByRole('button', { name: 'New managed rule' }).click()
  const fwDialog = page.getByRole('dialog', { name: 'New managed firewall rule' })
  await fwDialog.locator('#fw-group').fill(`m10e2e${unique}`)
  await fwDialog.locator('#fw-desc').fill('E2E listener rule')
  await fwDialog.locator('#fw-start').fill('24443')
  await fwDialog.locator('#fw-end').fill('24443')
  await fwDialog.getByRole('button', { name: 'Save rule' }).click()
  await expect(fwDialog).toBeHidden()
  await expect(page.locator('tbody tr').filter({ hasText: `m10e2e${unique}` })).toContainText('24443')
  await expect(page.getByText('table inet h2mp').first()).toBeVisible()
  await expect(page.getByText('udp dport 24443 accept').first()).toBeVisible()
  const fwRuleRow = page.locator('tbody tr').filter({ hasText: `m10e2e${unique}` })
  await fwRuleRow.getByRole('button', { name: 'Delete', exact: true }).click()
  const delConfirm = page.getByRole('dialog', { name: 'Delete managed firewall rule' })
  await delConfirm.getByRole('button', { name: 'Delete rule' }).click()
  await expect(fwRuleRow).toHaveCount(0)

  // Ports: allocate a range, observe inventory, release with confirmation.
  await page.getByRole('link', { name: 'Ports', exact: true }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Port management' })).toBeVisible()
  await page.getByRole('button', { name: 'Allocate port' }).click()
  const portDialog = page.getByRole('dialog', { name: 'Allocate ports' })
  await portDialog.locator('#port-purpose').selectOption('core')
  await portDialog.locator('#port-start').fill('31000')
  await portDialog.locator('#port-end').fill('31002')
  await portDialog.getByRole('button', { name: 'Allocate', exact: true }).click()
  await expect(portDialog).toBeHidden()
  const portRow = page.locator('tbody tr').filter({ hasText: '31000–31002' }).first()
  await expect(portRow).toBeVisible()
  await expect(portRow).toContainText('unknown')
  await portRow.getByRole('button', { name: 'Release' }).click()
  const releaseConfirm = page.getByRole('dialog', { name: 'Release port allocation' })
  await releaseConfirm.getByRole('button', { name: 'Release', exact: true }).click()
  await expect(page.locator('tbody tr').filter({ hasText: '31000–31002' }).first()).toContainText('Released')

  // Hopping: create profile and preview official Core-compatible range/interval.
  await page.getByRole('link', { name: 'Port hopping' }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Port hopping' })).toBeVisible()
  await page.getByRole('button', { name: 'New hopping profile' }).click()
  const hopDialog = page.getByRole('dialog', { name: 'New hopping profile' })
  await hopDialog.locator('#hop-name').fill(`E2E hop ${unique}`)
  await hopDialog.locator('#hop-start').fill('22000')
  await hopDialog.locator('#hop-end').fill('22005')
  await hopDialog.locator('#hop-sec').fill('30')
  await hopDialog.getByRole('button', { name: 'Save profile' }).click()
  await expect(hopDialog).toBeHidden()
  const hopRow = page.locator('tbody tr').filter({ hasText: `E2E hop ${unique}` })
  await expect(hopRow).toBeVisible()
  await expect(hopRow).toContainText('22000–22005')
  await hopRow.getByRole('button', { name: 'Preview' }).click()
  const previewDialog = page.getByRole('dialog', { name: 'Hopping preview' })
  await expect(previewDialog).toContainText('Core base port 24443')
  await expect(previewDialog).toContainText('22000-22005')
  await expect(previewDialog).toContainText('cannot encode a hop interval')
  await previewDialog.getByRole('button', { name: 'Close', exact: true }).click()

  const axe = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa']).analyze()
  expect(axe.violations.filter((v) => v.impact === 'critical' || v.impact === 'serious').map((v) => v.id)).toEqual([])
  expect(errors).toEqual([])
})
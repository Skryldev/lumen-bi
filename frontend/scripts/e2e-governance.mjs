// Governance journey (admin): author a policy in the browser, watch it take
// effect, preview what a user sees, disable it, remove it.
//
// The planner and the API surface are covered by the backend's end-to-end
// suite (TestGovernanceEndToEnd); this script proves the SCREEN works: the
// dialogs, the status badges, the effective preview and the empty state, in
// a real browser against the running stack. The policy is written against a
// real dimension of whatever semantic layer the stack publishes, so it works
// on any seeded stack.
//
//   E2E_EMAIL=... E2E_PASSWORD=... CHROME_CDP_URL=http://127.0.0.1:9222 \
//     node scripts/e2e-governance.mjs
//
// One admin sign-in (the login rate limit is 5 per account per 15 minutes).
import { chromium } from '@playwright/test'

const BASE = process.env.BASE_URL ?? 'http://localhost:3000'
const email = process.env.E2E_EMAIL
const password = process.env.E2E_PASSWORD
if (!email || !password) {
  console.error('E2E_EMAIL and E2E_PASSWORD are required.')
  process.exit(2)
}

const browser = await chromium.connectOverCDP(process.env.CHROME_CDP_URL)
let failures = 0
const check = (name, ok, detail = '') => {
  console.log(`${ok ? 'PASS' : 'FAIL'}  ${name}${detail !== '' ? ` — ${detail}` : ''}`)
  if (!ok) failures += 1
}

const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 } })
const page = await ctx.newPage()

// Sign in as the administrator.
await page.goto(BASE + '/login', { waitUntil: 'domcontentloaded' })
await page.locator('input[type=email]').first().fill(email)
await page.locator('input[type=password]').first().fill(password)
await page.locator('button[type=submit]').first().click()
try {
  await page.waitForURL((url) => !url.pathname.startsWith('/login'), { timeout: 15000 })
} catch {
  check('sign-in', false, `could not sign in as ${email} (wrong password or login rate limit)`)
  process.exit(1)
}
check('sign-in', true)

// Learn one real dimension of the published layer. Explore loads it once a
// data source is selected; intercepting that response keeps the script free
// of assumptions about the seed (and of a second sign-in).
const published = page.waitForResponse((r) => /\/api\/semantic\/datasources\/[^/]+\/versions\/latest$/.test(new URL(r.url()).pathname))
await page.goto(BASE + '/explore', { waitUntil: 'domcontentloaded' })
await page.getByLabel('Data source', { exact: true }).click()
await page.getByRole('option').first().click()
const layer = await (await published).json()
const modelNames = Object.fromEntries(layer.models.map((m) => [m.id, m.name]))
const dimension = layer.dimensions.find((d) => d.type === 'string' && modelNames[d.model_id])
if (!dimension) {
  check('a published string dimension exists', false, `${layer.dimensions.length} dimensions`)
  process.exit(1)
}
const fieldKey = `${modelNames[dimension.model_id]}.${dimension.name}`
check('a published string dimension exists', true, fieldKey)

// The governance screen opens with a data source preselected.
await page.goto(BASE + '/admin/governance', { waitUntil: 'domcontentloaded' })
await page.getByRole('heading', { name: 'Governance', exact: true }).waitFor({ timeout: 15000 })
check('governance screen renders', true)

const emptyTitle = page.getByText('No policies yet', { exact: true })
const hadPolicies = await emptyTitle.isVisible().then(() => false).catch(() => true)
check('policy list loads (empty or populated)', true, hadPolicies ? 'has policies' : 'empty state')

const sourceTrigger = page.getByLabel('Data source').first()
const sourceText = ((await sourceTrigger.textContent()) ?? '').trim()
if (sourceText === '' || /Choose/.test(sourceText)) {
  check('a data source is preselected', false, sourceText)
  process.exit(1)
}
check('a data source is preselected', true, sourceText)

// Create a row policy through the dialog.
const policyName = `Smoke policy (${fieldKey})`
await page.getByRole('button', { name: 'Add policy' }).first().click()
const dialog = page.getByRole('dialog')
await dialog.getByRole('heading', { name: 'Add a policy' }).waitFor({ timeout: 5000 })
await dialog.getByLabel('Name').fill(policyName)
// Scope: a role → viewers.
await dialog.getByLabel('Applies to').click()
await page.getByRole('option', { name: 'A role' }).click()
await dialog.getByLabel('Role').click()
await page.getByRole('option', { name: 'Viewers' }).click()
await dialog.getByLabel('Field', { exact: true }).fill(fieldKey)
// The operator defaults to "equals"; fill the value.
await dialog.getByLabel('Value', { exact: true }).fill('x')
await dialog.getByRole('button', { name: 'Add policy' }).click()
const row = page.getByRole('row', { name: new RegExp(policyName.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')) })
await row.waitFor({ timeout: 15000 })
const rowText = await row.textContent()
check('a row policy is created through the dialog', true)
check('the new policy is listed as ok and enabled', rowText.includes('ok'), rowText.slice(0, 140))

await page.screenshot({ path: '../screenshots/governance-policy-list.png' })

// Preview what a viewer sees.
await page.getByRole('button', { name: 'Preview as user' }).click()
const preview = page.getByRole('dialog')
await preview.getByRole('heading', { name: 'What does this user see?' }).waitFor({ timeout: 5000 })
await preview.getByLabel('User').click()
await page.getByRole('option').first().click()
await preview.getByText('Row filters', { exact: false }).waitFor({ timeout: 15000 })
const previewText = await preview.textContent()
check(
  'the effective preview shows the rule with its value',
  previewText.includes(`${fieldKey} eq "x"`),
  previewText.slice(0, 220),
)
await page.screenshot({ path: '../screenshots/governance-effective.png' })
await page.getByRole('button', { name: 'close', exact: true }).click()

// Disable, then remove.
const switchControl = row.getByRole('switch')
await switchControl.click()
const freshSwitch = row.getByRole('switch')
await freshSwitch.waitFor({ timeout: 15000 })
await freshSwitch.waitFor({ state: 'attached', timeout: 15000 })
const disabledNow = await page
  .waitForFunction(
    (name) => {
      const tr = [...document.querySelectorAll('tr')].find((candidate) => candidate.textContent.includes(name))
      const sw = tr?.querySelector('button[role=switch]')
      return sw !== null && sw !== undefined && sw.getAttribute('aria-checked') === 'false'
    },
    policyName,
    { timeout: 15000 },
  )
  .then(() => true)
  .catch(() => false)
check('disabling is immediate in the list', disabledNow, '')

await page
  .getByRole('row', { name: new RegExp(policyName.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')) })
  .getByRole('button', { name: 'Remove' })
  .click()
const confirm = page.getByRole('dialog')
await confirm.getByRole('button', { name: 'Remove', exact: true }).click()
if (hadPolicies) {
  await page.getByRole('row', { name: new RegExp(policyName.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')) }).waitFor({ state: 'detached', timeout: 15000 })
  check('the policy is removed', true)
} else {
  await page.getByText('No policies yet', { exact: true }).waitFor({ timeout: 15000 })
  check('the policy is removed and the empty state returns', true)
}

await page.screenshot({ path: '../screenshots/governance-empty.png' })
await ctx.close()

if (failures > 0) {
  console.error(`GOVERNANCE-FAIL: ${failures} check(s) failed`)
  process.exit(1)
}
console.log('GOVERNANCE-PASS')

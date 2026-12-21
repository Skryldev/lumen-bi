// Role journey: an editor and a viewer use Explore end to end.
//
// Before ADR-0013, non-admins received 403 on the data-source list and on
// the published semantic layer, so the query builder was unusable for them
// and the UI fell back to blind text inputs. This script proves the fix in
// a real browser: both roles see the data-source picker and the field
// catalog, can build and run a query, and never see connection details.
//
//   E2E_EDITOR_EMAIL=... E2E_EDITOR_PASSWORD=... \
//   E2E_VIEWER_EMAIL=... E2E_VIEWER_PASSWORD=... \
//     CHROME_CDP_URL=http://127.0.0.1:9222 node scripts/e2e-roles.mjs
//
// Each sign-in counts against the login rate limit (5 per account per
// 15 minutes); the script signs in once per role.
import { chromium } from '@playwright/test'

const BASE = process.env.BASE_URL ?? 'http://localhost:3000'

const roles = [
  { name: 'editor', email: process.env.E2E_EDITOR_EMAIL, password: process.env.E2E_EDITOR_PASSWORD },
  { name: 'viewer', email: process.env.E2E_VIEWER_EMAIL, password: process.env.E2E_VIEWER_PASSWORD },
]
for (const role of roles) {
  if (!role.email || !role.password) {
    console.error(`E2E_${role.name.toUpperCase()}_EMAIL and E2E_${role.name.toUpperCase()}_PASSWORD are required.`)
    process.exit(2)
  }
}

const browser = await chromium.connectOverCDP(process.env.CHROME_CDP_URL)
let failures = 0

for (const role of roles) {
  const check = (name, ok, detail = '') => {
    console.log(`${ok ? 'PASS' : 'FAIL'}  ${role.name}: ${name}${detail !== '' ? ` — ${detail}` : ''}`)
    if (!ok) failures += 1
  }
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 } })
  const page = await ctx.newPage()
  const apiStatuses = []
  page.on('response', (response) => {
    const path = new URL(response.url()).pathname
    if (path.startsWith('/api/')) apiStatuses.push(`${response.request().method()} ${path.replace(/[0-9a-f-]{36}/g, '{id}')} ${response.status()}`)
  })

  // Sign in.
  await page.goto(BASE + '/login', { waitUntil: 'domcontentloaded' })
  await page.locator('input[type=email]').first().fill(role.email)
  await page.locator('input[type=password]').first().fill(role.password)
  await page.locator('button[type=submit]').first().click()
  try {
    await page.waitForURL((url) => !url.pathname.startsWith('/login'), { timeout: 15000 })
  } catch {
    check('sign-in', false, `could not sign in as ${role.email} (wrong password or login rate limit)`)
    await ctx.close()
    continue
  }
  check('sign-in', true)

  // Explore with the field catalog.
  const dataSources = page.waitForResponse((r) => new URL(r.url()).pathname === '/api/datasources')
  const latestVersion = page.waitForResponse((r) => /\/api\/semantic\/datasources\/[^/]+\/versions\/latest$/.test(new URL(r.url()).pathname))
  await page.goto(BASE + '/explore', { waitUntil: 'domcontentloaded' })
  const list = await dataSources
  check('data-source list is readable', list.status() === 200, `HTTP ${list.status()}`)
  const items = (await list.json()).items ?? []
  if (items.length === 0) {
    check('a published data source exists', false, 'no data sources on this stack')
    await ctx.close()
    continue
  }
  check('connection details are redacted', items.every((item) => item.config.host === '' && item.config.user === ''), JSON.stringify(items[0].config))

  await page.getByLabel('Data source', { exact: true }).click()
  await page.getByRole('option').first().click()
  const published = await latestVersion
  check('published semantic layer is readable', published.status() === 200, `HTTP ${published.status()}`)

  // The model picker is populated from the published layer.
  await page.getByLabel('Model', { exact: true }).click()
  const modelOptions = page.getByRole('option')
  await modelOptions.first().waitFor({ timeout: 15000 })
  const modelCount = await modelOptions.count()
  check('model picker lists published models', modelCount > 0, `${modelCount} models`)
  await modelOptions.first().click()

  // Field catalog: add the first measure and the first dimension of the
  // selected model (model-agnostic, so the script works on any stack).
  const measures = page.locator('section', { has: page.getByRole('heading', { name: 'Measures', exact: true }) }).locator('li > button')
  const dimensions = page.locator('section', { has: page.getByRole('heading', { name: 'Dimensions', exact: true }) }).locator('li > button')
  await measures.first().waitFor({ timeout: 15000 })
  const measureCount = await measures.count()
  const dimensionCount = await dimensions.count()
  check('field catalog lists measures and dimensions', measureCount > 0 && dimensionCount > 0, `${measureCount} measures, ${dimensionCount} dimensions`)
  await measures.first().click()
  await dimensions.first().click()

  const run = page.waitForResponse((r) => new URL(r.url()).pathname === '/api/query/run')
  await page.getByRole('button', { name: 'Run', exact: true }).click()
  const runResponse = await run
  check('query runs for a non-admin role', runResponse.status() === 200, `HTTP ${runResponse.status()}`)

  // No admin-only endpoint was reached successfully by this role.
  const forbidden = apiStatuses.filter((line) => line.endsWith(' 403'))
  check('no 403 on the builder journey', forbidden.length === 0, forbidden.join('; '))

  await page.screenshot({ path: `../screenshots/roles-${role.name}-explore.png` })
  await ctx.close()
}

await browser.close()
console.log(failures === 0 ? 'ROLES-PASS' : `ROLES-FAIL (${failures})`)
process.exit(failures === 0 ? 0 : 1)

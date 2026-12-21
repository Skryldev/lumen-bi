// Phase 9: axe-core checks on the main screens of the live stack.
//
// The sweep is only meaningful inside an authenticated session, so the
// script fails hard when sign-in does not succeed or when a screen bounces
// back to the login page. It used to scan the login screen seven times and
// print A11Y-PASS; it must never be able to do that again.
//
//   E2E_EMAIL=... E2E_PASSWORD=... CHROME_CDP_URL=http://127.0.0.1:9222 \
//     node scripts/a11y-check.mjs
import { chromium } from '@playwright/test'
import { createHash } from 'node:crypto'
import { mkdirSync, readFileSync } from 'node:fs'
import { requireCredentials } from './lib/credentials.mjs'

const BASE = process.env.BASE_URL ?? 'http://localhost:3000'
const credentials = requireCredentials()
const axeSource = readFileSync(new URL('../node_modules/axe-core/axe.min.js', import.meta.url), 'utf8')
mkdirSync('../screenshots', { recursive: true })

const screens = [
  { name: 'home', path: '/' },
  { name: 'dashboards', path: '/dashboards' },
  { name: 'charts', path: '/charts' },
  { name: 'data-sources', path: '/data-sources' },
  { name: 'explore', path: '/explore' },
  { name: 'admin-users', path: '/admin/users' },
  { name: 'admin-audit', path: '/admin/audit' },
  { name: 'admin-governance', path: '/admin/governance' },
  { name: 'lineage', path: '/lineage' },
  { name: 'metrics', path: '/metrics' },
]

const fail = (message) => {
  console.error(`A11Y-FAIL: ${message}`)
  process.exit(1)
}
const onLoginPage = (page) => new URL(page.url()).pathname.startsWith('/login')

const browser = await chromium.connectOverCDP(process.env.CHROME_CDP_URL)
const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 } })
const page = await ctx.newPage()

// Sign in.
await page.goto(BASE + '/login', { waitUntil: 'domcontentloaded' })
await page.locator('input[type=email]').first().fill(credentials.email)
await page.locator('input[type=password]').first().fill(credentials.password)
await page.locator('button[type=submit]').first().click()
try {
  await page.waitForURL((url) => !url.pathname.startsWith('/login'), { timeout: 15000 })
} catch {
  fail('sign-in did not succeed — check E2E_EMAIL / E2E_PASSWORD')
}

let failures = 0
const shots = []
for (const screen of screens) {
  await page.goto(BASE + screen.path, { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(1500)
  if (onLoginPage(page)) {
    fail(`${screen.name} redirected to the login page; it was not scanned`)
  }
  await page.addScriptTag({ content: axeSource })
  const results = await Promise.race([
    page.evaluate(() =>
      window.axe
        .run(document, { runOnly: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'] })
        .then((r) =>
          r.violations
            .filter((v) => v.impact === 'serious' || v.impact === 'critical')
            .map((v) => ({ id: v.id, impact: v.impact, nodes: v.nodes.length })),
        ),
    ),
    new Promise((resolve) => setTimeout(() => resolve([{ id: 'timeout', impact: 'serious', nodes: 1 }]), 20000)),
  ])
  const timedOut = results.length === 1 && results[0].id === 'timeout'
  console.log(`${screen.name}: ${timedOut ? 'TIMEOUT' : `${results.length} serious`}`, results.length > 0 ? JSON.stringify(results) : '')
  failures += results.length
  const shot = await page.screenshot({ path: `../screenshots/p9-${screen.name}.png` })
  shots.push(createHash('sha256').update(shot).digest('hex'))
}

// Seven different screens cannot produce seven identical images.
if (new Set(shots).size === 1) {
  fail('every screenshot is identical — the screens were not scanned')
}

await ctx.close()
console.log(failures === 0 ? 'A11Y-PASS' : `A11Y-FAIL (${failures} serious)`)
process.exit(failures === 0 ? 0 : 1)

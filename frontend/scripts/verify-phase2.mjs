// Phase 2 DoD visual check: login flow against the live stack.
import { chromium } from '@playwright/test'
import { requireCredentials } from './lib/credentials.mjs'
const credentials = requireCredentials()
import { mkdirSync } from 'node:fs'

const BASE = process.env.BASE_URL ?? 'http://localhost:3000'
mkdirSync('../screenshots', { recursive: true })

const cdp = process.env.CHROME_CDP_URL
const browser = cdp ? await chromium.connectOverCDP(cdp) : await chromium.launch()
const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 } })
const page = await ctx.newPage()

const results = []

// 1. Authenticated root redirects to /login (setup already completed).
await page.goto(BASE, { waitUntil: 'domcontentloaded' })
await page.waitForURL('**/login', { timeout: 15000 }).catch(() => {})
results.push({ check: 'anon redirected to /login', url: page.url(), pass: page.url().includes('/login') })
await page.screenshot({ path: '../screenshots/p2-login.png' })

// 2. Login with the live admin account.
await page.getByLabel(/email/i).or(page.getByPlaceholder(/@/)).first().fill(credentials.email)
await page.getByLabel(/password/i).or(page.locator('input[type=password]')).first().fill(credentials.password)
await page.screenshot({ path: '../screenshots/p2-login-filled.png' })
await page.getByRole('button', { name: /sign in|login/i }).click()
await page.waitForTimeout(2500)
const atHome = page.url().replace(/\/$/, '') === BASE || page.url() === BASE + '/'
results.push({ check: 'login lands on home', url: page.url(), pass: atHome })
await page.screenshot({ path: '../screenshots/p2-home-authed.png' })

// 3. Users admin page shows the owner + viewer.
await page.goto(BASE + '/admin/users', { waitUntil: 'domcontentloaded' })
await page.waitForTimeout(1500)
const hasOwner = await page.getByText(credentials.email).count()
const hasViewer = await page.getByText('viewer@lumen.local').count()
results.push({ check: 'users page lists both', owner: hasOwner > 0, viewer: hasViewer > 0, pass: hasOwner > 0 && hasViewer > 0 })
await page.screenshot({ path: '../screenshots/p2-users.png' })

// 4. Audit page shows events.
await page.goto(BASE + '/admin/audit', { waitUntil: 'domcontentloaded' })
await page.waitForTimeout(1500)
const hasAudit = await page.getByText('auth.setup').count()
results.push({ check: 'audit shows events', pass: hasAudit > 0 })
await page.screenshot({ path: '../screenshots/p2-audit.png' })

await ctx.close()
if (cdp) await browser.close() // shared container browser: close context only
else await browser.close()

console.log(JSON.stringify(results, null, 2))
console.log(results.every((r) => r.pass) ? 'PHASE-2-UI-DOD-PASS' : 'PHASE-2-UI-DOD-FAIL')
process.exit(results.every((r) => r.pass) ? 0 : 1)

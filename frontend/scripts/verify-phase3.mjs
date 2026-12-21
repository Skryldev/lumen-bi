// Phase 3 DoD visual check: data sources page against the live stack.
import { chromium } from '@playwright/test'
import { requireCredentials } from './lib/credentials.mjs'
const credentials = requireCredentials()
import { mkdirSync } from 'node:fs'

const BASE = process.env.BASE_URL ?? 'http://localhost:3000'
mkdirSync('../screenshots', { recursive: true })

const browser = await chromium.connectOverCDP(process.env.CHROME_CDP_URL)
const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 } })
const page = await ctx.newPage()
const results = []

// login
await page.goto(BASE, { waitUntil: 'domcontentloaded' })
await page.waitForURL('**/login', { timeout: 15000 }).catch(() => {})
await page.locator('input[type=email], input[name=email], input').first().fill(credentials.email)
await page.locator('input[type=password]').first().fill(credentials.password)
await page.getByRole('button', { name: /sign in|login/i }).click()
await page.waitForTimeout(2500)

// data sources page
await page.goto(BASE + '/data-sources', { waitUntil: 'domcontentloaded' })
await page.waitForTimeout(1500)
const hasDemoShop = await page.getByText('Demo Shop').count()
results.push({ check: 'list shows Demo Shop', pass: hasDemoShop > 0 })
await page.screenshot({ path: '../screenshots/p3-datasources.png' })

// open schema view (View schema button)
const schemaBtn = page.getByRole('button', { name: /schema|طرح/i }).first()
if (await schemaBtn.count()) {
  await schemaBtn.click()
  await page.waitForTimeout(1500)
  const hasTables = await page.getByText('order_items').count()
  results.push({ check: 'schema shows tables', pass: hasTables > 0 })
  await page.screenshot({ path: '../screenshots/p3-schema.png', fullPage: false })
}

await ctx.close()
await browser.close()
console.log(JSON.stringify(results, null, 2))
console.log(results.every((r) => r.pass) ? 'PHASE-3-UI-DOD-PASS' : 'PHASE-3-UI-DOD-FAIL')
process.exit(results.every((r) => r.pass) ? 0 : 1)

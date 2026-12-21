import { chromium } from '@playwright/test'
import { requireCredentials } from './lib/credentials.mjs'
const credentials = requireCredentials()
import { readFileSync } from 'node:fs'
const axeSource = readFileSync('/home/askari/lumen-bi/frontend/node_modules/axe-core/axe.min.js', 'utf8')
const browser = await chromium.connectOverCDP(process.env.CHROME_CDP_URL)
const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 } })
const page = await ctx.newPage()
await page.goto('http://localhost:3000/data-sources', { waitUntil: 'domcontentloaded' })
await page.waitForTimeout(1200)
await page.locator('input[type=email]').first().fill(credentials.email)
await page.locator('input[type=password]').first().fill(credentials.password)
await page.locator('button[type=submit]').first().click()
await page.waitForTimeout(3000)
await page.goto('http://localhost:3000/data-sources', { waitUntil: 'domcontentloaded' })
await page.waitForTimeout(1500)
await page.addScriptTag({ content: axeSource })
const violations = await page.evaluate(() =>
  window.axe.run(document, { runOnly: ['wcag2a','wcag2aa','wcag21a','wcag21aa'] }).then((r) =>
    r.violations.filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => ({
      id: v.id, impact: v.impact,
      nodes: v.nodes.slice(0, 3).map((n) => n.html.slice(0, 160)),
    }))
  ),
)
console.log(JSON.stringify(violations, null, 1))
await ctx.close()

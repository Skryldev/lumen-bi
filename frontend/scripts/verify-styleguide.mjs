// Phase 1 DoD visual verification: styleguide in LTR/RTL x light/dark,
// plus sidebar collapse persistence. Run: node scripts/verify-styleguide.mjs
import { chromium } from '@playwright/test'
import { mkdirSync } from 'node:fs'

const BASE = process.env.BASE_URL ?? 'http://localhost:5173'
const OUT = '../screenshots'
mkdirSync(OUT, { recursive: true })

const combos = [
  { name: 'en-light', locale: 'en', theme: 'light', dir: 'ltr' },
  { name: 'en-dark', locale: 'en', theme: 'dark', dir: 'ltr' },
  { name: 'fa-light', locale: 'fa', theme: 'light', dir: 'rtl' },
  { name: 'fa-dark', locale: 'fa', theme: 'dark', dir: 'rtl' },
]

// PLAYWRIGHT CDNs are blocked on some networks. Two escape hatches:
// - CHROME_CDP_URL: connect to a Dockerized headless Chromium (chromedp/headless-shell)
// - CHROME_PATH: launch any local Chromium binary
const cdpUrl = process.env.CHROME_CDP_URL
const exe = process.env.CHROME_PATH
const browser = cdpUrl
  ? await chromium.connectOverCDP(cdpUrl)
  : await chromium.launch(exe ? { executablePath: exe } : {})
const results = []

for (const combo of combos) {
  const context = await browser.newContext({ viewport: { width: 1280, height: 900 } })
  await context.addInitScript(([locale, theme]) => {
    localStorage.setItem('lumen-ui', JSON.stringify({ state: { locale, theme }, version: 0 }))
  }, [combo.locale, combo.theme])
  const page = await context.newPage()
  await page.goto(`${BASE}/styleguide`, { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(600) // fonts + hydration

  const root = page.locator('html')
  const htmlDir = await root.getAttribute('dir')
  const htmlLang = await root.getAttribute('lang')
  const hasDarkClass = await root.evaluate((el) => el.classList.contains('dark'))
  const canvas = page.getByTestId('styleguide-canvas')
  const canvasVisible = await canvas.isVisible()

  results.push({
    combo: combo.name,
    dir: htmlDir,
    lang: htmlLang,
    dark: hasDarkClass,
    canvasVisible,
    pass: htmlDir === combo.dir && htmlLang === combo.locale && hasDarkClass === (combo.theme === 'dark') && canvasVisible,
  })

  await page.screenshot({ path: `${OUT}/styleguide-${combo.name}.png`, fullPage: false })
  await context.close()
}

// Sidebar persistence: collapse, reload, still collapsed.
{
  const context = await browser.newContext({ viewport: { width: 1280, height: 900 } })
  const page = await context.newPage()
  await page.goto(BASE, { waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(400)
  const sidebar = page.getByTestId('sidebar')
  const before = await sidebar.getAttribute('class')
  await page.getByRole('button', { name: /collapse sidebar|جمع کردن/i }).click()
  await page.waitForTimeout(300)
  const afterClick = await sidebar.getAttribute('class')
  await page.reload({ waitUntil: 'domcontentloaded' })
  await page.waitForTimeout(400)
  const afterReload = await page.getByTestId('sidebar').getAttribute('class')
  results.push({
    combo: 'sidebar-persistence',
    pass: before !== afterClick && afterClick === afterReload,
    before: before?.includes('w-56'),
    afterClick: afterClick?.includes('w-14'),
    afterReload: afterReload?.includes('w-14'),
  })
  await page.screenshot({ path: `${OUT}/sidebar-collapsed.png` })
  await context.close()
}

await browser.close()
console.log(JSON.stringify(results, null, 2))
const allPass = results.every((r) => r.pass)
console.log(allPass ? 'PHASE-1-VISUAL-DOD-PASS' : 'PHASE-1-VISUAL-DOD-FAIL')
process.exit(allPass ? 0 : 1)

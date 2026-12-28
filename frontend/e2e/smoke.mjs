// Smoke test: open every page of the UI against a running backend (mock mode)
// and fail on anything a person would see broken — an uncaught error, a
// console error (picon and cover 404s apart), an /api answer of 5xx, or a page
// without a heading. Run:  npm run smoke   (backend on :8765, `npm run dev` on
// :5173, or SMOKE_URL=… for another address). Needs Playwright's Chromium
// (`npx playwright install chromium`).
import { chromium } from 'playwright'

const BASE = process.env.SMOKE_URL ?? 'http://localhost:5173'
const API = process.env.SMOKE_API ?? 'http://localhost:8765'

const nav = await (await fetch(`${API}/api/v1/navigation`)).json()
const fromNav = nav.sections.flatMap((s) => s.items.map((i) => i.path))
const SETTINGS = ['general', 'profiles', 'recordings', 'services', 'notifications', 'access', 'system']
const paths = [
  ...new Set([
    ...fromNav,
    '/control',
    '/search?q=zzqqxx', // finds nothing: the page used to stay blank
    '/search?q=a',
    '/onboarding',
    ...SETTINGS.map((t) => `/settings/${t}`),
    '/device?tab=diagnostics',
    '/device?tab=boxsettings',
    '/channels?tab=find',
    '/channels?tab=tools&section=logos',
    '/channels?tab=tools&section=history',
    '/channels?tab=tools&section=satellites',
    '/iptv?tab=bouquets',
    '/iptv?tab=netcast',
    '/apps?tab=docker',
    '/apps?tab=extensions',
  ]),
]

const SIZES = [
  ['desktop', { width: 1440, height: 900 }],
  ['phone', { width: 390, height: 800 }],
]
// Pictures the mock does not have.
const harmless = (url) => /picon|cover|poster|logo|backdrop|\.png|\.jpg|favicon/i.test(url)

const browser = await chromium.launch()
const problems = []
for (const [size, viewport] of SIZES) {
  const context = await browser.newContext({ viewport, locale: 'en-US' })
  // A fresh box sends every page to the setup wizard; the wizard is one of the paths below.
  await context.addInitScript(() => localStorage.setItem('dreamhub.onboardingComplete', '1'))
  const page = await context.newPage()
  let at = ''
  page.on('pageerror', (e) => problems.push(`${size} ${at}: uncaught ${e.message}`))
  page.on('console', (m) => {
    if (m.type() !== 'error') return
    const url = m.location()?.url ?? ''
    if (harmless(url) || /Failed to load resource/.test(m.text())) return
    problems.push(`${size} ${at}: console.error ${m.text().slice(0, 160)}`)
  })
  page.on('response', (r) => {
    if (r.url().includes('/api/') && r.status() >= 500) problems.push(`${size} ${at}: ${r.status()} ${r.url()}`)
  })
  for (const path of paths) {
    at = path
    // Not 'networkidle': the event stream keeps one request open for good.
    await page.goto(BASE + path, { waitUntil: 'load' }).catch((e) => problems.push(`${size} ${path}: ${e.message}`))
    await page.locator('h1').first().waitFor({ timeout: 5000 }).catch(() => {})
    await page.waitForTimeout(400)
    const headings = await page.locator('h1').count()
    if (headings === 0) problems.push(`${size} ${path}: no heading (blank page?)`)
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    if (overflow > 1) problems.push(`${size} ${path}: sideways scroll of ${overflow}px`)
  }
  // The channel list in edit mode: the document must not be taller than the window (a visually hidden label
  // without a positioned ancestor once stretched it to 2982 px, with a black area below the page).
  at = '/channels (edit mode)'
  // The mock's bouquets are short, and the bug only shows when the hidden label lies below the window: a long list.
  await page.route('**/api/v1/channels/bouquet?*', async (route) => {
    const res = await route.fetch()
    const body = await res.json()
    const long = []
    for (let i = 0; i < 40; i++) for (const e of body.entries) long.push({ ...e, name: `${e.name} ${i}` })
    await route.fulfill({ response: res, json: { ...body, entries: long } })
  })
  await page.goto(BASE + '/channels', { waitUntil: 'load' })
  await page.locator('[data-test="start-edit"]').click({ timeout: 8000 }).catch((e) => problems.push(`${size} ${at}: ${e.message.split('\n')[0]}`))
  await page.waitForTimeout(500)
  const tall = await page.evaluate(() => document.documentElement.scrollHeight - window.innerHeight)
  if (tall > 1) problems.push(`${size} ${at}: the document is ${tall}px taller than the window`)
  const barVisible = await page.locator('[data-test="action-bar"]').isVisible().catch(() => false)
  if (!barVisible) problems.push(`${size} ${at}: no action bar`)
  await page.unroute('**/api/v1/channels/bouquet?*')
  if (process.env.SMOKE_SHOTS) {
    for (const path of ['/', '/timers', '/settings/general', '/onboarding']) {
      await page.goto(BASE + path, { waitUntil: 'load' })
      await page.waitForTimeout(600)
      await page.screenshot({ path: `${process.env.SMOKE_SHOTS}/${size}_${path.replace(/\W+/g, '_')}.png` })
    }
  }
}
await browser.close()

if (problems.length) {
  console.error(`${problems.length} problem(s):\n` + problems.map((p) => ' - ' + p).join('\n'))
  process.exit(1)
}
console.log(`smoke: ${paths.length} pages × ${SIZES.length} sizes, no problems`)

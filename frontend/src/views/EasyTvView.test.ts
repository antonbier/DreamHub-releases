import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import EasyTvView from './EasyTvView.vue'

const zapped: string[] = []
const applied: string[] = []
const plans: unknown[] = []
let canPlan = true
let failZap = false
let internetFavs = 0
let gridCalls = 0
let nowNextCalls = 0
let planOver = false
let failBouquets = 0 // the first N bouquet requests fail (W01)

const ev = (title: string, start: number, duration = 5400, ref = '1:0:19:1:1:1:C00000:0:0:0:') => ({ id: start, start, duration, title, description: '', serviceReference: ref, serviceName: 'Das Erste HD' })
const nowSec = () => Math.floor(Date.now() / 1000)

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {
    code: string
    details?: unknown
    constructor(_status: number, code: string, message: string, _rid?: string, details?: unknown) {
      super(message)
      this.code = code
      this.details = details
    }
  },
  api: {
    guide: {
      bouquets: async () => {
        if (failBouquets-- > 0) throw new Error('503')
        return { bouquets: [{ serviceReference: 'bq1', serviceName: 'Favourites' }] }
      },
      nowNext: async () => (nowNextCalls++, { channels: [{ serviceReference: '1:0:19:1:1:1:C00000:0:0:0:', serviceName: 'Das Erste HD', now: ev('Tagesschau', nowSec() - 600, 900), next: ev('Tatort', nowSec() + 300) }] }),
      grid: async () => (gridCalls++, { channels: [{ serviceReference: 'x', serviceName: 'Das Erste HD', events: [ev('Tatort', nowSec() + 7200), ev('Wetter', nowSec() + 7200, 300)] }] }),
      picon: async () => new Blob(),
    },
    netcast: { library: async () => ({ favourites: Array.from({ length: internetFavs }, (_, i) => ({ provider: 'p:1', channel: String(i), name: 'F' + i, folderId: 0 })) }) },
    control: {
      zap: async (ref: string) => {
        if (failZap) throw new Error('boom')
        zapped.push(ref)
        return { zapped: ref }
      },
    },
    timerPlan: async (req: unknown) => {
      plans.push(req)
      if (planOver) {
        const { ApiError } = await import('@/api/client')
        throw new ApiError(400, 'validation_failed', 'x', undefined, { end: { code: 'timer.inPast' } })
      }
      return { plan: { id: 'p1', action: 'timer.create', createdAt: '', expiresAt: '', changes: [], warnings: [] } }
    },
    plans: {
      apply: async (id: string) => {
        applied.push(id)
        return { planId: id, action: 'timer.create' }
      },
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'Europe/Berlin' } }) }))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => canPlan }) }))

async function mountView() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(EasyTvView, { global: { plugins: [i18n, pinia], stubs: { Icon: true, ChannelLogo: true, IptvFavouriteTiles: { template: '<div data-test="internet-tiles" />' } } } })
  await flushPromises()
  return w
}
const btn = (w: Awaited<ReturnType<typeof mountView>>, text: string) => w.findAll('button').find((b) => b.text() === text)!

const PINNED = '2026-12-12T11:00:00Z' // 12:00 in Berlin

describe('Simple view: TV', () => {
  afterEach(() => vi.useRealTimers())
  beforeEach(() => {
    // The evening tab names today or tomorrow by the clock (W03): pin it, so the tests do not depend on the hour they run.
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date(PINNED))
    internetFavs = 0
    gridCalls = 0
    zapped.length = 0
    applied.length = 0
    plans.length = 0
    canPlan = true
    failZap = false
    nowNextCalls = 0
    planOver = false
    failBouquets = 0
  })

  // W02 / W03: the open tab follows the clock without a navigation.
  describe('with a moving clock', () => {
    beforeEach(() => vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] }))
    afterEach(() => vi.useRealTimers())
    const tonightTab = (w: Awaited<ReturnType<typeof mountView>>) => w.findAll('[data-test="mode"]')[1]

    it('offers "watch now" once the programme has started (W02)', async () => {
      vi.setSystemTime(new Date('2026-12-12T11:00:00Z')) // 12:00 in Berlin
      const w = await mountView()
      await tonightTab(w).trigger('click')
      await flushPromises()
      expect(w.text()).not.toContain('Watch now')
      await vi.advanceTimersByTimeAsync(2 * 3600 * 1000 + 60_000)
      await flushPromises()
      expect(w.text()).toContain('Watch now')
    })

    it('calls the evening tomorrow in the tab, the range and the empty message at once (W03)', async () => {
      vi.setSystemTime(new Date('2026-12-12T20:29:00Z')) // 21:29 in Berlin
      const w = await mountView()
      await tonightTab(w).trigger('click')
      await flushPromises()
      expect(tonightTab(w).text()).toBe('This evening')
      expect(w.text()).toContain('This evening, starting')
      await vi.advanceTimersByTimeAsync(2 * 60_000) // 21:31
      await flushPromises()
      expect(tonightTab(w).text()).toBe('Tomorrow evening')
      expect(w.text()).toContain('Tomorrow evening, starting')
    })
  })

  // W01: one click on "Try again" recovers a failed first list request.
  it('asks for the channel list again when the first request failed', async () => {
    failBouquets = 1
    const w = await mountView()
    expect(w.text()).toContain('Try again')
    await btn(w, 'Try again').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('Tagesschau')
    expect(w.text()).not.toContain('Try again')
  })

  it('says a programme is over instead of "invalid", reloads the list, and drops the sentence on the other tab (R2-9-02)', async () => {
    planOver = true
    const w = await mountView()
    const before = nowNextCalls
    await btn(w, 'Record the next programme').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('already over')
    expect(w.text()).not.toContain('The timer details are invalid')
    expect(nowNextCalls).toBe(before + 1)
    await w.findAll('[data-test="mode"]')[1].trigger('click')
    await flushPromises()
    expect(w.text()).not.toContain('already over')
  })

  it('shows what is on and switches the TV with a tap', async () => {
    const w = await mountView()
    expect(w.text()).toContain('Tagesschau')
    expect(w.text()).toContain('Tatort')
    await w.find('button[aria-label="Switch the TV to Das Erste HD"]').trigger('click')
    await flushPromises()
    expect(zapped).toEqual(['1:0:19:1:1:1:C00000:0:0:0:'])
    expect(w.text()).toContain('The TV is now on Das Erste HD.')
  })

  it('says in a sentence when the TV did not switch', async () => {
    failZap = true
    const w = await mountView()
    await w.find('button[aria-label="Switch the TV to Das Erste HD"]').trigger('click')
    await flushPromises()
    expect(w.find('[role="alert"]').text()).toContain('The TV did not switch')
  })

  it('records only after a preview and a confirm', async () => {
    const w = await mountView()
    await btn(w, 'Record the next programme').trigger('click')
    await flushPromises()
    expect(plans).toHaveLength(1)
    expect(applied).toEqual([]) // nothing yet
    expect(w.text()).toContain('Record this?')
    await btn(w, 'Yes, record').trigger('click')
    await flushPromises()
    expect(applied).toEqual(['p1'])
    expect(w.text()).toContain('“Tatort” will be recorded.')
  })

  it('lets a cancelled preview go without recording', async () => {
    const w = await mountView()
    await btn(w, 'Record the next programme').trigger('click')
    await flushPromises()
    await btn(w, 'Cancel').trigger('click')
    expect(applied).toEqual([])
    expect(w.text()).not.toContain('Record this?')
  })

  it('gives the focus back to the Record button when the preview closes (R2-9-06)', async () => {
    const w = await mountView()
    document.body.appendChild(w.element)
    for (const answer of ['Cancel', 'Yes, record']) {
      const record = btn(w, 'Record the next programme')
      ;(record.element as HTMLElement).focus()
      await record.trigger('click')
      await flushPromises()
      expect(document.activeElement?.textContent?.trim()).toBe('Yes, record') // the card takes it first
      await btn(w, answer).trigger('click')
      await flushPromises()
      expect(document.activeElement).toBe(btn(w, 'Record the next programme').element)
    }
    w.unmount()
  })

  it('offers no recording to a profile that may not plan one', async () => {
    canPlan = false
    const w = await mountView()
    expect(w.findAll('button').some((b) => b.text().startsWith('Record'))).toBe(false)
  })

  it('lists this evening without the news flashes', async () => {
    const w = await mountView()
    await btn(w, 'This evening').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('Tatort')
    expect(w.text()).not.toContain('Wetter')
  })

  it('has an Internet tab only for a profile with starred internet channels, with the same tiles', async () => {
    const without = await mountView()
    expect(without.findAll('[data-test="mode"]').map((t) => t.text())).toEqual(['On now', 'This evening'])
    internetFavs = 2
    const w = await mountView()
    expect(w.findAll('[data-test="mode"]').map((t) => t.text())).toEqual(['On now', 'This evening', 'Internet'])
    // Switch buttons (pressed or not), not tabs: there is no tab panel to point to.
    expect(w.findAll('[data-test="mode"]').map((t) => t.attributes('aria-pressed'))).toEqual(['true', 'false', 'false'])
    expect(w.find('[role="tab"]').exists()).toBe(false)
    const grids = gridCalls
    await w.findAll('[data-test="mode"]')[2].trigger('click')
    await flushPromises()
    expect(w.find('[data-test="internet-tiles"]').exists()).toBe(true)
    expect(gridCalls).toBe(grids) // the programme of the box is not asked for
  })
})

import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import TimerHubView from './TimerHubView.vue'
import type { Timer } from '@/api/types'

const DAY = 86400
const now = Math.floor(Date.now() / 1000)
const mk = (over: Partial<Timer>): Timer =>
  ({ serviceReference: '1:0:1:A:', serviceName: 'ZDF', name: 'Terra X', description: '', begin: now + 3600, end: now + 7200, state: 0, disabled: false, repeated: 0, justPlay: false, eventId: 0, tags: '', conflict: false, mayChange: true, ...over }) as Timer

let list: Timer[] = []
let timersFail = false
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  lastError: { value: null }, // read by ErrorText
  api: {
    health: async () => ({ time: new Date().toISOString() }),
    timers: async () => {
      if (timersFail) throw new Error('down')
      return { timers: list, tuners: 2, tunerStates: [{ name: 'A', rec: 'Tatort' }, { name: 'B' }] }
    },
    autoTimers: async () => ({ installed: true, autoTimers: [{ id: 1, name: 'News', match: 'news', enabled: true, services: [] }], editorPath: '/autotimer' }),
    autoTimerSimulate: async () => ({ timers: [] }),
    series: { markers: async () => ({ markers: [] }), upcoming: async () => ({ episodes: [] }) },
    library: { markerSearch: async () => ({ available: true, writable: true, hits: [], next: 0 }) },
  },
}))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/stores/enrich', () => ({ useEnrichStore: () => ({ enabled: false, info: () => undefined }) }))

async function mountAt(url: string, messages = { en, de, it: it_ }, locale = 'en') {
  setActivePinia(createPinia())
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/timers', component: TimerHubView }, { path: '/guide', component: { template: '<div/>' } }] })
  await router.push(url)
  await router.isReady()
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages })
  const w = mount(TimerHubView, { global: { plugins: [i18n, router] } })
  await flushPromises()
  return { w, router }
}

beforeEach(() => {
  timersFail = false
  list = [
    mk({ name: 'Today show', begin: now + 600, end: now + 1200 }),
    mk({ name: 'Tatort', state: 2, begin: now - 600, end: now + 600, source: 'serienrecorder', serviceName: 'Das Erste' }),
    mk({ name: 'Later show', begin: now + 4 * DAY, end: now + 4 * DAY + 3600, conflict: true }),
    mk({ name: 'Old', begin: now - 2 * DAY, end: now - 2 * DAY + 3600, state: 3 }),
  ]
})

describe('TimerHubView', () => {
  it('has the tabs Timers and Series, the address decides', async () => {
    const { w, router } = await mountAt('/timers')
    expect(w.findAll('[role=tab]').map((b) => b.text())).toEqual(['Timers', 'Series recordings'])
    expect(w.find('[data-test="tab-timers"]').attributes('aria-selected')).toBe('true')
    await w.find('[data-test="tab-series"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query.tab).toBe('series')
    expect(w.find('[data-test="tab-series"]').attributes('aria-selected')).toBe('true')
    expect(w.find('[data-testid="marker-make-q"]').exists()).toBe(true)
    expect(w.text()).not.toContain('Later show')
    const again = await mountAt('/timers?tab=series')
    expect(again.w.find('[data-testid="marker-make-q"]').exists()).toBe(true)
  })

  it('says it in one summary line', async () => {
    const { w } = await mountAt('/timers')
    expect(w.find('[data-test="summary"]').text()).toBe('3 timers · 1 recording now · 1 conflict · 2 tuners, 1 free')
  })

  it('folds the later days and opens them from the conflict banner', async () => {
    const { w } = await mountAt('/timers')
    expect(w.text()).toContain('Today show')
    expect(w.text()).not.toContain('Later show')
    expect(w.find('[data-test="later-toggle"]').text()).toBe('Later (1)')
    expect(w.find('[data-test="conflict-hint"]').exists()).toBe(true)
    await w.find('[data-test="conflict-jump"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('Later show')
  })

  it('filters to the timers from SerienRecorder', async () => {
    const { w } = await mountAt('/timers')
    await w.find('[data-test="filter-series"]').trigger('click')
    expect(w.text()).toContain('Tatort')
    expect(w.text()).not.toContain('Today show')
  })

  // W10: an empty filter is not an empty schedule.
  it('names the filter, not the schedule, when the series filter is empty, and offers all timers', async () => {
    list = [mk({ name: 'Plain one' }), mk({ name: 'Plain two', begin: now + 5000, end: now + 6000 })]
    const { w } = await mountAt('/timers')
    await w.find('[data-test="filter-series"]').trigger('click')
    expect(w.text()).toContain('No upcoming timers from SerienRecorder.')
    expect(w.text()).not.toContain('Plain one')
    expect(w.find('[data-test="show-all"]').text()).toBe('Show all 2 timers')
    await w.find('[data-test="show-all"]').trigger('click')
    expect(w.text()).toContain('Plain one')
  })

  it('says "no upcoming timers" and links the guide when the schedule really is empty', async () => {
    list = []
    const { w } = await mountAt('/timers')
    expect(w.text()).toContain('No upcoming timers.')
    expect(w.find('[data-test="show-all"]').exists()).toBe(false)
  })

  it('keeps a space between the empty sentence and the guide link', async () => {
    list = []
    const { w } = await mountAt('/timers')
    expect(w.text()).toMatch(/No upcoming timers\.\s+Record/)
  })

  // W11: a timer that ends while the page is open leaves the upcoming ones.
  it('moves a timer to the finished ones when its end passes, counts and groups together', async () => {
    vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] })
    try {
      vi.setSystemTime(now * 1000)
      const { w } = await mountAt('/timers')
      expect(w.find('[data-test="summary"]').text()).toContain('3 timers')
      expect(w.text()).toContain('Today show')
      await vi.advanceTimersByTimeAsync(1500_000) // past the end of both timers of today
      await flushPromises()
      expect(w.find('[data-test="summary"]').text()).toContain('1 timer')
      expect(w.find('[data-test="summary"]').text()).not.toContain('3 timers')
      expect(w.text()).not.toContain('Today show')
    } finally {
      vi.useRealTimers()
    }
  })

  // W12: a search result names its timer; the page opens its day and marks the row.
  it('reveals the timer a search hit names, even under "Later"', async () => {
    const later = list[2]
    const key = `${later.serviceReference}|${later.begin}|${later.end}`
    const { w } = await mountAt(`/timers?timer=${encodeURIComponent(key)}`)
    const row = w.find(`[id="timer-${key}"]`)
    expect(row.exists()).toBe(true)
    expect(row.classes()).toContain('ring-accent')
    expect(w.find('[data-test="timer-missing"]').exists()).toBe(false)
  })

  it('reveals a finished timer a search hit names, by opening the finished ones', async () => {
    const old = list[3]
    const key = `${old.serviceReference}|${old.begin}|${old.end}`
    const { w } = await mountAt(`/timers?timer=${encodeURIComponent(key)}`)
    const row = w.find(`[id="timer-${key}"]`)
    expect(row.exists()).toBe(true)
    expect(row.classes()).toContain('ring-accent')
  })

  it('says so when the named timer is gone', async () => {
    const { w } = await mountAt(`/timers?timer=${encodeURIComponent('1:0:1:A:|1|2')}`)
    expect(w.find('[data-test="timer-missing"]').text()).toBe('That timer no longer exists.')
  })

  it('folds finished timers and the AutoTimer, which shows its rules count', async () => {
    const { w } = await mountAt('/timers')
    expect(w.text()).not.toContain('Old')
    expect(w.find('[data-test="finished-toggle"]').text()).toBe('Show finished timers (1)')
    expect(w.find('[data-test="autotimer-toggle"]').text()).toContain('1 rule')
    expect(w.text()).not.toContain('Show what would be recorded')
    await w.find('[data-test="autotimer-toggle"]').trigger('click')
    expect(w.text()).toContain('Show what would be recorded')
  })

  for (const loc of ['de', 'it'] as const) {
    it(`${loc}: the tab names and the summary are translated`, async () => {
      const { w } = await mountAt('/timers', { en, de, it: it_ }, loc)
      expect(w.find('[data-test="tab-series"]').text()).not.toBe('Series')
      expect(w.find('[data-test="summary"]').text()).not.toMatch(/\{|timers/)
    })
  }

  // Review of 2026-12-06 (UX): after a failed read the person had to leave and come back.
  describe('when the timers cannot be read', () => {
    it('says so with a Retry button, and shows neither the old rows nor a summary or filter', async () => {
      timersFail = true
      const { w } = await mountAt('/timers')
      expect(w.find('[data-test="load-failed"]').exists()).toBe(true)
      expect(w.find('[data-test="retry"]').text()).toBe('Retry')
      expect(w.find('[data-test="summary"]').exists()).toBe(false)
      expect(w.find('[data-test="filter-all"]').exists()).toBe(false)
      expect(w.text()).not.toContain('Today show')
    })

    it('reads again on Retry and then shows the timers', async () => {
      timersFail = true
      const { w } = await mountAt('/timers')
      timersFail = false
      await w.find('[data-test="retry"]').trigger('click')
      await flushPromises()
      expect(w.find('[data-test="load-failed"]').exists()).toBe(false)
      expect(w.text()).toContain('Today show')
      expect(w.find('[data-test="summary"]').exists()).toBe(true)
    })
  })
})

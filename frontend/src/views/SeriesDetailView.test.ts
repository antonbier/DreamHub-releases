import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import { ApiError } from '@/api/client'
import SeriesDetailView from './SeriesDetailView.vue'

const detail = vi.fn()
const markerRules = vi.fn()
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {
    status: number
    constructor(status = 0, _code = '', message = '') {
      super(message)
      this.status = status
    }
  },
  api: {
    health: async () => ({ time: new Date().toISOString() }),
    series: { detail: (...a: unknown[]) => detail(...a) },
    library: { markerRules: (...a: unknown[]) => markerRules(...a), markerChannels: async () => ({ channels: [] }) },
    timerPlan: async () => ({ plan: { id: 'p1', changes: [] } }),
    plans: { apply: async () => ({}) },
  },
}))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/stores/enrich', () => ({ useEnrichStore: () => ({ enabled: false, info: () => undefined }) }))
vi.mock('@/composables/useEnrichExtras', async () => {
  const { ref } = await import('vue')
  return { useEnrichExtras: () => ({ logoSrc: ref(''), chips: ref([]), sources: ref([]) }) }
})

const ep = (number: number, status: string) => ({ season: 1, number, name: `Ep ${number}`, airdate: '2020-01-0' + number, status })
const body = (over: Record<string, unknown> = {}) => ({
  marker: { id: 7, name: 'Dark', fsid: 'dark', active: true, info: 'D', channels: '', seasons: '', numberOfRecords: 2, recordfolder: '/x' },
  cover: false,
  upcoming: [{ series: 'Dark', title: 'Next one', channel: 'ZDF', serviceReference: '1', season: '1', episode: '4', startTime: 1_900_000_000, fsID: 'dark' }],
  recordings: [{ path: '/a', title: 'Rec A', season: 1, episode: 1, time: 1_800_000_000, fileSize: 1000, serviceName: 'ZDF', description: '' }],
  broadcasts: [
    { serviceReference: '1:0', serviceName: 'ZDF', title: 'Dark', description: '', start: 1_900_100_000, duration: 3000, id: 5, season: 1, episode: 2, episodeStatus: 'missing', hasTimer: false },
    { serviceReference: '1:1', serviceName: 'Arte', title: 'Dark', description: '', start: 1_900_200_000, duration: 3000, id: 6, hasTimer: true },
  ],
  episodes: { state: 'ok', matchable: true, seasons: [{ season: 1, recorded: 1, planned: 0, missing: 2, upcoming: 0, episodes: [ep(1, 'recorded'), ep(2, 'missing'), ep(3, 'missing')] }] },
  unavailable: [],
  ...over,
})

async function mountAt(url: string, locale = 'en') {
  setActivePinia(createPinia())
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/timers/series/:id', component: SeriesDetailView, props: (r) => ({ id: Number(r.params.id) }) }, { path: '/timers', component: { template: '<div/>' } }] })
  await router.push(url)
  await router.isReady()
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const w = mount(SeriesDetailView, { props: { id: 7 }, global: { plugins: [i18n, router] } })
  await flushPromises()
  return { w, router }
}
// v-show hides with display:none; checked on the element itself (no document needed).
const visible = async (w: ReturnType<typeof mount>, panel: string) => (w.get(`[data-test="panel-${panel}"]`).element as HTMLElement).style.display !== 'none'

beforeEach(() => {
  detail.mockReset().mockResolvedValue(body())
  markerRules.mockReset().mockResolvedValue({ writable: true, marker: { id: 7, name: 'Dark', fsid: 'dark', active: true, info: 'D' }, settings: {}, seasons: { mode: 'all' }, channels: [] })
})

describe('SeriesDetailView tabs', () => {
  it('opens on the overview with the counts in the tabs', async () => {
    const { w } = await mountAt('/timers/series/7')
    const tabs = w.findAll('[role="tab"]').map((x) => x.text())
    expect(tabs).toEqual(['Overview (2)', 'Episodes', 'Recordings (1)', 'In the guide (2)', 'Recording rules'])
    expect(w.get('[role="tab"][aria-selected="true"]').text()).toContain('Overview')
    expect(await visible(w, 'overview')).toBe(true)
    expect(await visible(w, 'episodes')).toBe(false)
    expect(w.get('[data-test="panel-overview"]').text()).toContain('Next one')
    expect(w.get('[data-test="missing"]').text()).toContain('S01E02')
    // The rules are not even loaded until their tab is opened.
    expect(markerRules).not.toHaveBeenCalled()
  })

  it('switches by click, writes ?tab= and loads the rules on first visit', async () => {
    const { w, router } = await mountAt('/timers/series/7')
    await w.findAll('[role="tab"]')[4].trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query.tab).toBe('rules')
    expect(await visible(w, 'rules')).toBe(true)
    expect(await visible(w, 'overview')).toBe(false)
    expect(markerRules).toHaveBeenCalledTimes(1)
    await w.findAll('[role="tab"]')[0].trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.query.tab).toBeUndefined()
    expect(await visible(w, 'overview')).toBe(true)
  })

  it('takes the tab from the address, and falls back to the overview for a bad one', async () => {
    const a = await mountAt('/timers/series/7?tab=broadcasts')
    expect(await visible(a.w, 'broadcasts')).toBe(true)
    expect(a.w.get('[role="tab"][aria-selected="true"]').text()).toContain('In the guide')
    const b = await mountAt('/timers/series/7?tab=nonsense')
    expect(await visible(b.w, 'overview')).toBe(true)
  })

  it('has the recordings on their own tab, and the episode list is only the episodes', async () => {
    const { w } = await mountAt('/timers/series/7?tab=recordings')
    expect(await visible(w, 'recordings')).toBe(true)
    expect(w.get('[data-test="panel-recordings"]').text()).toContain('Recordings')
    expect(w.get('[data-test="panel-episodes"]').text()).not.toContain(en.series.detail.recordingsEmpty)
  })

  it('follows the address when it changes (back button)', async () => {
    const { w, router } = await mountAt('/timers/series/7?tab=episodes')
    expect(await visible(w, 'episodes')).toBe(true)
    await router.push('/timers/series/7')
    await flushPromises()
    expect(await visible(w, 'overview')).toBe(true)
  })

  it('links from the overview to the other tabs', async () => {
    const { w } = await mountAt('/timers/series/7')
    await w.get('[data-test="to-broadcasts"]').trigger('click')
    await flushPromises()
    expect(await visible(w, 'broadcasts')).toBe(true)
  })

  it('says briefly what is empty instead of an empty tab', async () => {
    detail.mockResolvedValue(body({ upcoming: [], recordings: [], broadcasts: [], episodes: { state: 'ok', matchable: true, seasons: [] } }))
    const { w } = await mountAt('/timers/series/7?tab=broadcasts')
    expect(w.findAll('[role="tab"]').map((x) => x.text())).toEqual(['Overview', 'Episodes', 'Recordings', 'In the guide', 'Recording rules'])
    expect(w.get('[data-test="broadcasts-empty"]').text()).toBe('No more broadcasts in the EPG.')
    expect(w.get('[data-test="missing"]').text()).toContain('No episode is missing.')
    expect(w.get('[data-test="panel-overview"]').text()).toContain('has no episodes scheduled')
  })

  it('cuts a long list of missing episodes and points to Episodes', async () => {
    const many = Array.from({ length: 11 }, (_, i) => ep(i + 1, 'missing'))
    detail.mockResolvedValue(body({ episodes: { state: 'ok', matchable: true, seasons: [{ season: 1, recorded: 0, planned: 0, missing: 11, upcoming: 0, episodes: many }] } }))
    const { w } = await mountAt('/timers/series/7')
    expect(w.get('[data-test="missing"]').findAll('li')).toHaveLength(8)
    await w.get('[data-test="missing-more"]').trigger('click')
    await flushPromises()
    expect(await visible(w, 'episodes')).toBe(true)
  })

  it('reads in German and Italian', async () => {
    const de_ = await mountAt('/timers/series/7', 'de')
    expect(de_.w.findAll('[role="tab"]').map((x) => x.text())).toEqual(['Überblick (2)', 'Folgen', 'Aufnahmen (1)', 'Im Programm (2)', 'Aufnahmeregeln'])
    expect(de_.w.get('[data-test="missing"]').text()).toContain('2 Folgen fehlen')
    const it2 = await mountAt('/timers/series/7', 'it')
    expect(it2.w.findAll('[role="tab"]').map((x) => x.text())[0]).toBe('Panoramica (2)')
  })
})

// W59: only the newest read may set details, loading and failure.
describe('SeriesDetailView out-of-order answers (W59)', () => {
  const named = (id: number, name: string) =>
    body({ marker: { id, name, fsid: name.toLowerCase(), active: true, info: 'D', channels: '', seasons: '', numberOfRecords: 0, recordfolder: '/x' }, upcoming: [{ series: name, title: `Next of ${name}`, channel: 'ZDF', serviceReference: '1', season: '1', episode: '4', startTime: 1_900_000_000, fsID: name }], recordings: [], broadcasts: [] })
  type Gate = { resolve: (v: unknown) => void; reject: (e: unknown) => void }
  const asked = new Map<number, Gate>()
  const hold = () =>
    detail.mockImplementation((id: number) => new Promise((resolve, reject) => asked.set(id, { resolve, reject })))
  beforeEach(() => asked.clear())

  async function switched() {
    hold()
    setActivePinia(createPinia())
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/timers/series/:id', component: SeriesDetailView }] })
    await router.push('/timers/series/11')
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en, de, it: it_ } })
    const w = mount(SeriesDetailView, { props: { id: 11 }, global: { plugins: [i18n, router] } })
    await flushPromises()
    await w.setProps({ id: 8 })
    await flushPromises()
    return w
  }

  it('a late success for the series left behind does not overwrite the one on screen', async () => {
    const w = await switched()
    asked.get(8)!.resolve(named(8, 'Eight'))
    await flushPromises()
    expect(w.text()).toContain('Eight')
    asked.get(11)!.resolve(named(11, 'Tatort'))
    await flushPromises()
    expect(w.text()).toContain('Eight')
    expect(w.text()).not.toContain('Tatort')
    expect(w.text()).toContain('Next of Eight')
  })

  it('a late 404 for the series left behind does not blank the one on screen', async () => {
    const w = await switched()
    asked.get(8)!.resolve(named(8, 'Eight'))
    await flushPromises()
    asked.get(11)!.reject(new ApiError(404, 'not_found', 'nf'))
    await flushPromises()
    expect(w.text()).toContain('Eight')
    expect(w.text()).not.toContain(en.series.detail.notFound)
  })

  it('an answer for the old series does not end the loading of the new one', async () => {
    const w = await switched()
    asked.get(11)!.resolve(named(11, 'Tatort'))
    await flushPromises()
    expect(w.text()).not.toContain('Tatort')
    expect(w.text()).toContain('Loading')
    asked.get(8)!.resolve(named(8, 'Eight'))
    await flushPromises()
    expect(w.text()).toContain('Eight')
  })
})

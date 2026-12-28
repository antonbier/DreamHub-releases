import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { reactive } from 'vue'
import SearchView from './SearchView.vue'
import en from '@/locales/en.json'

const replaced: unknown[] = []
const route: { query: Record<string, string> } = { query: { q: 'tat', area: 'tv' } as Record<string, string> }
const hits = (n: number) => Array.from({ length: n }, (_, i) => ({ hubId: i % 2 ? 'timer' : 'guide', hubLabel: i % 2 ? 'Timers' : 'Guide', title: `Tatort ${String(i).padStart(2, '0')}`, path: '/x' }))
let found: unknown[] = []
let exts: unknown[] = []
let timerList: unknown[] = []
let searchGate: Promise<void> | undefined // holds back the next answer (W35)

vi.mock('@/api/client', () => ({
  api: {
    search: async () => {
      await searchGate
      return { results: found }
    },
    timers: async () => ({ timers: timerList }),
    settings: { get: async () => ({ sections: [] }) },
    help: async () => null,
    apps: { installed: async () => ({ apps: [] }) },
    extensions: { list: async () => ({ extensions: exts }) },
    library: { discover: async () => ({ configured: false, items: [] }) },
  },
}))
vi.mock('vue-router', () => ({
  useRouter: () => ({ push: () => {}, replace: (r: unknown) => void replaced.push(r) }),
  useRoute: () => route,
  RouterLink: { props: ['to'], template: '<a><slot /></a>' },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))
vi.mock('@/composables/useHelp', () => ({ useHelp: () => ({ open: () => {} }) }))

async function open() {
  setActivePinia(createPinia())
  const i18n = createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false, messages: { en } })
  const w = mount(SearchView, { global: { plugins: [i18n] } })
  await flushPromises()
  return w
}

describe('SearchView (S3)', () => {
  beforeEach(() => {
    localStorage.clear()
    replaced.length = 0
    route.query = { q: 'tat', area: 'tv' }
  })

  // W05 / W06: a programme hit shows when it airs, and a covered one says "planned".
  describe('programme hits', () => {
    const begin = Math.floor(Date.UTC(2026, 11, 12, 20, 0) / 1000)
    const prog = (title: string, b: number) => ({
      hubId: 'guide', hubLabel: 'Guide', title, subtitle: 'zdf_neo HD', path: '/guide', kind: 'programme',
      actions: [{ id: 'record', params: { serviceReference: 'ref1', begin: b, end: b + 2700 } }],
    })
    it('shows the start and end next to the channel', async () => {
      found = [prog('The Rookie', begin)]
      timerList = []
      route.query = { q: 'rookie', area: 'tv' }
      const w = await open()
      expect(w.find('[data-test=results]').text()).toMatch(/\d{1,2}:\d{2}.*–.*\d{1,2}:\d{2}/)
      expect(w.find('[data-test=timer-planned]').exists()).toBe(false)
      expect(w.text()).toContain('Record')
    })
    it('offers "Recording planned" instead of Record when a timer covers it, and keeps a later airing eligible', async () => {
      found = [prog('The Rookie', begin), prog('The Rookie', begin + 86400)]
      timerList = [{ serviceReference: 'ref1', begin: begin - 60, end: begin + 2800, disabled: false, justPlay: false }]
      route.query = { q: 'rookie', area: 'tv' }
      const w = await open()
      const rows = w.findAll('[data-test=results] li')
      expect(rows[0].find('[data-test=timer-planned]').exists()).toBe(true)
      expect(rows[0].findAll('button').map((b) => b.text())).not.toContain('Record')
      expect(rows[1].find('[data-test=timer-planned]').exists()).toBe(false)
      expect(rows[1].findAll('button').map((b) => b.text())).toContain('Record')
    })
  })

  // W14: long episode titles are not cut off beside an action; the row may wrap.
  it('lets a long title wrap instead of clipping it, and the action move below', async () => {
    found = [{ hubId: 'guide', hubLabel: 'Guide', title: 'Küstenkommissar: Eine sehr lange Folge über den Nebel vor dem Hafen', path: '/x', kind: 'programme', actions: [{ id: 'record', params: { serviceReference: 'r', begin: 1, end: 2 } }] }]
    route.query = { q: 'küsten', area: 'tv' }
    const w = await open()
    expect(w.get('[data-test=result-title]').classes()).not.toContain('truncate')
    expect(w.get('[data-test=result-row]').classes()).toContain('flex-wrap')
  })

  // W35: while a new text is searched, the old hits and their actions are gone and no empty state shows early.
  it('removes the previous hits as soon as the text changes, and says nothing is found only after the reply', async () => {
    found = [{ hubId: 'guide', hubLabel: 'Guide', title: 'Tatort', subtitle: 'Das Erste', path: '/g', kind: 'programme', actions: [{ id: 'record', params: { serviceReference: 'r', begin: 1, end: 2 } }] }]
    route.query = { q: 'tatort', area: 'tv' }
    const w = await open()
    expect(w.findAll('[data-test=results] li')).toHaveLength(1)
    let release: () => void = () => {}
    searchGate = new Promise<void>((r) => (release = r))
    found = []
    vi.useFakeTimers()
    try {
      await w.find('input[type="search"]').setValue('xyzxyz')
      expect(w.find('[data-test=results]').exists()).toBe(false)
      expect(w.find('[data-test=none]').exists()).toBe(false)
      await vi.advanceTimersByTimeAsync(700)
      expect(w.find('[data-test=results]').exists()).toBe(false)
      expect(w.find('[data-test=none]').exists()).toBe(false)
      searchGate = undefined
      release()
      await vi.advanceTimersByTimeAsync(10)
    } finally {
      vi.useRealTimers()
    }
    await flushPromises()
    expect(w.find('[data-test=none]').exists()).toBe(true)
  })

  it('pages 20 at a time and counts per area', async () => {
    found = hits(45)
    const w = await open()
    expect(w.findAll('[data-test=results] li')).toHaveLength(20)
    expect(w.find('[data-area=tv] [data-test=area-count]').text()).toBe('45')
    await w.find('[data-test=next]').trigger('click')
    expect(w.find('[data-test=results] li').text()).toContain('Tatort 20')
    await w.find('[data-test=next]').trigger('click')
    expect(w.findAll('[data-test=results] li')).toHaveLength(5)
  })

  it('filters by source, sorts by title and remembers the choice per profile', async () => {
    found = hits(6)
    let w = await open()
    await w.findAll('[data-test=filters] input[type=checkbox]')[1].setValue(true) // Timers
    expect(w.findAll('[data-test=results] li')).toHaveLength(3)
    expect(w.find('[data-test=shown-count]').text()).toContain('3')
    // the next visit starts with the last filter
    w = await open()
    expect(w.findAll('[data-test=results] li')).toHaveLength(3)
    await w.find('[data-test=filter-reset]').trigger('click')
    expect(w.findAll('[data-test=results] li')).toHaveLength(6)
  })

  it('says once what a source cannot filter yet, in an expandable note', async () => {
    found = hits(2)
    const w = await open()
    // W07: one expandable explanation, the reason said once, and the usable filters stay visible.
    const off = w.findAll('[data-test=filter-disabled]')
    expect(off).toHaveLength(1)
    expect(off[0].element.tagName).toBe('DETAILS')
    expect(off[0].text()).toContain(en.search.filter.reason.tv)
    expect(off[0].text().split(en.search.filter.reason.tv)).toHaveLength(2)
    expect(w.findAll('[data-test=filters] input[type=checkbox]').length).toBeGreaterThan(0)
  })

  it('saves a filter and brings it back', async () => {
    found = hits(6)
    const w = await open()
    await w.findAll('[data-test=filters] input[type=checkbox]')[0].setValue(true)
    await w.find('[data-test=filter-save]').trigger('click')
    await w.find('[data-test=filter-reset]').trigger('click')
    expect(w.findAll('[data-test=results] li')).toHaveLength(6)
    await w.find('[data-test=filter-saved]').trigger('click')
    expect(w.findAll('[data-test=results] li')).toHaveLength(3)
  })
})

describe('SearchView kinds', () => {
  it('never shows a translation key for a kind it has no text for', async () => {
    route.query = { q: 'tat', area: 'tv' }
    found = [{ hubId: 'guide', hubLabel: 'Guide', title: 'A', path: '/x', kind: 'zzz' }, { hubId: 'guide', hubLabel: 'Guide', title: 'B', path: '/x', kind: 'recording' }]
    const w = await open()
    expect(w.find('[data-test=filters]').text()).not.toContain('search.kind')
    expect(w.find('[data-test=filters]').text()).toContain('zzz')
  })
})

describe('SearchView DreamHub order', () => {
  it("lists DreamHub's own parts before the change log entries of the Box admin hub", async () => {
    route.query = { q: 'tat', area: 'dreamhub' }
    found = [{ hubId: 'device', hubLabel: 'Box admin', title: 'Created timer: Tatort', path: '/device' }]
    exts = [{ id: 'tat', name: 'Tatort widget', admin: false }]
    const w = await open()
    exts = []
    const rows = w.findAll('[data-test=results] li')
    expect(rows[0].text()).toContain('Tatort widget')
    expect(rows[1].text()).toContain('Created timer')
  })
})

describe('SearchView address', () => {
  it('follows a changed ?area= (back / forward)', async () => {
    route.query = reactive({ q: 'tat', area: 'tv' }) as Record<string, string>
    found = hits(3)
    const w = await open()
    expect(w.find('[role=tab][aria-selected=true]').attributes('data-area')).toBe('tv')
    route.query.area = 'library'
    await flushPromises()
    expect(w.find('[role=tab][aria-selected=true]').attributes('data-area')).toBe('library')
    delete route.query.area
    await flushPromises()
    expect(w.find('[role=tab][aria-selected=true]').attributes('data-area')).toBe('all')
  })
})

describe('search kinds', () => {
  it('has a text in every language for each kind the hubs send', async () => {
    const de = (await import('@/locales/de.json')).default
    const it = (await import('@/locales/it.json')).default
    for (const k of ['recording', 'programme', 'channel', 'app', 'boxsetting', 'film', 'series', 'page', 'setting', 'help', 'other']) {
      for (const l of [en, de, it]) expect((l.search.kind as Record<string, string>)[k], k).toBeTruthy()
    }
  })
})

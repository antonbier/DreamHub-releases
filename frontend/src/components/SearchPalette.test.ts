import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import SearchPalette from './SearchPalette.vue'
import { useAuth } from '@/composables/useAuth'
import { useNavigationStore } from '@/stores/navigation'

type Hit = { hubId: string; hubLabel: string; title: string; path: string }
let sections: unknown[] = []
let messages: Record<string, Record<string, Record<string, string>>> = {}
let helpGuide: unknown = null
let installed: unknown[] = []
const applied: string[] = []
const planned: unknown[] = []
const pushed: string[] = []
const gridArgs: unknown[][] = []
const helpOpened: Array<string | undefined> = []
const pending: Array<{ q: string; opt?: { fast?: boolean; hubs?: string[] }; resolve: (r: { results: Hit[] | null; late?: string[] }) => void; reject: (e: Error) => void }> = []

vi.mock('@/api/client', () => ({
  api: {
    search: (q: string, _limit?: number, opt?: { fast?: boolean; hubs?: string[] }) => new Promise((resolve, reject) => pending.push({ q, opt, resolve, reject })),
    settings: { get: async () => ({ sections }) },
    help: async () => helpGuide,
    apps: { installed: async () => ({ apps: installed }) },
    extensions: { list: async () => ({ extensions: [] }) },
    guide: { bouquets: async () => ({ bouquets: [{ serviceReference: '1:7:1' }] }), grid: async (...a: unknown[]) => (gridArgs.push(a), { channels: [] }) },
    library: { continue: async () => ({ items: [] }), requestPlan: async (body: unknown) => (planned.push(body), { plan: { id: 'plan-1', warnings: [] } }) },
    plans: { apply: async (id: string) => void applied.push(id) },
    health: async () => ({ time: new Date().toISOString() }),
  },
}))
vi.mock('vue-router', () => ({ useRouter: () => ({ push: (p: string) => void pushed.push(p) }), useRoute: () => ({ path: '/' }) }))
vi.mock('@/composables/useHelp', () => ({ useHelp: () => ({ open: (id?: string) => void helpOpened.push(id) }) }))

const hit = (title: string): Hit => ({ hubId: 'recordings', hubLabel: 'Recordings', title, path: '/media' })

async function openPalette() {
  setActivePinia(createPinia())
  const i18n = createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false, messages: { en: messages } })
  const wrapper = mount(SearchPalette, { global: { plugins: [i18n] }, attachTo: document.body })
  document.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true }))
  await flushPromises()
  return wrapper
}

const type = async (wrapper: Awaited<ReturnType<typeof openPalette>>, text: string) => {
  await wrapper.find('input').setValue(text)
  await vi.advanceTimersByTimeAsync(200) // the debounce
}
const labels = (w: Awaited<ReturnType<typeof openPalette>>) => w.findAll('li button').map((b) => b.text())

describe('SearchPalette', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    pending.length = 0
    sections = []
    messages = {}
    helpGuide = null
    installed = []
    gridArgs.length = 0
    applied.length = planned.length = pushed.length = helpOpened.length = 0
  })
  afterEach(() => {
    vi.useRealTimers()
    document.body.innerHTML = ''
  })

  // R3-1-06: the empty palette listed four pages and said nothing about what
  // it can find.
  it('says what it can find before anything is typed, and not after', async () => {
    const w = await openPalette()
    expect(w.find('[data-test="what-it-finds"]').text()).toBe('search.empty')
    await type(w, 'bauer')
    expect(w.find('[data-test="what-it-finds"]').exists()).toBe(false)
  })

  // F-087: a failed quick search is not "no match".
  it('says the search failed, not "no quick match", when the request fails', async () => {
    const w = await openPalette()
    await type(w, 'bauer')
    pending[pending.length - 1].reject(new Error('502'))
    await flushPromises()
    expect(w.find('[data-test="quick-failed"]').exists()).toBe(true)
    expect(w.find('[data-test="no-quick-match"]').exists()).toBe(false)
    const before = pending.length
    await w.find('[data-test="quick-retry"]').trigger('click')
    await vi.advanceTimersByTimeAsync(200)
    expect(pending.length).toBeGreaterThan(before)
    expect(w.find('[data-test="quick-failed"]').exists()).toBe(false)
  })

  // F-072: Enter on a focused category selects it instead of acting on a result.
  it('selects a focused category on Enter and does not open the highlighted result', async () => {
    const w = await openPalette()
    await type(w, 'star')
    pending[pending.length - 1].resolve({ results: [hit('Star TV')], late: [] })
    await flushPromises()
    const tab = w.find('[data-area="library"]')
    await tab.trigger('keydown', { key: 'Enter' })
    expect(pushed).toEqual([])
    expect(w.find('input').exists()).toBe(true)
  })

  it('ignores a slow answer to an older query', async () => {
    const w = await openPalette()
    await type(w, 'bauer')
    await type(w, 'bazzzz')
    expect(pending.map((p) => p.q)).toEqual(['bauer', 'bazzzz'])
    pending[1].resolve({ results: [] }) // the newer query answers first: nothing found
    await flushPromises()
    pending[0].resolve({ results: [hit('Inselherz')] }) // the old one arrives late
    await flushPromises()
    expect(labels(w).join('|')).not.toContain('Inselherz')
  })

  it('copes with a null result list', async () => {
    const w = await openPalette()
    await type(w, 'zz')
    pending[0].resolve({ results: null })
    await flushPromises()
    expect(w.find('input').exists()).toBe(true)
  })

  it('starts at the first row again when the query changes', async () => {
    const w = await openPalette()
    await type(w, 'ba')
    pending[0].resolve({ results: [hit('A'), hit('B'), hit('C')] })
    await flushPromises()
    await w.find('[role="dialog"]').trigger('keydown', { key: 'ArrowDown' })
    await w.find('[role="dialog"]').trigger('keydown', { key: 'ArrowDown' })
    await type(w, 'baz')
    const first = w.findAll('li > div')[0]
    expect(first.classes()).toContain('bg-tile-2')
  })

  it('shows the quick hubs at once and adds a slow hub when it answers', async () => {
    const w = await openPalette()
    await type(w, 'tatort')
    expect(pending[0].opt).toEqual({ fast: true })
    pending[0].resolve({ results: [hit('Timer Tatort')], late: ['guide'] })
    await flushPromises()
    expect(labels(w).join('|')).toContain('Timer Tatort')
    expect(labels(w).join('|')).not.toContain('Tatort Köln')
    // The late hub is asked again on its own.
    expect(pending[1].opt).toEqual({ hubs: ['guide'] })
    pending[1].resolve({ results: [{ hubId: 'guide', hubLabel: 'Guide', title: 'Tatort Köln', path: '/guide' }] })
    await flushPromises()
    expect(labels(w).join('|')).toContain('Timer Tatort')
    expect(labels(w).join('|')).toContain('Tatort Köln')
  })

  it('does not ask again when no hub was late', async () => {
    const w = await openPalette()
    await type(w, 'tatort')
    pending[0].resolve({ results: [hit('A')], late: [] })
    await flushPromises()
    expect(pending).toHaveLength(1)
  })

  it('lists settings below the content of the hubs', async () => {
    sections = [{ id: 'margins', label: 'settings.margins', tab: 'general', fields: [{ key: 'margins.before', label: 'settings.margins.before', hidden: false }] }]
    const w = await openPalette()
    await type(w, 'margins')
    pending[0].resolve({ results: [hit('Margins of a show')], late: [] })
    await flushPromises()
    const rows = labels(w)
    const content = rows.findIndex((l) => l.includes('Margins of a show'))
    const setting = rows.findIndex((l) => l.includes('margins'))
    expect(content).toBeGreaterThanOrEqual(0)
    expect(setting).toBeGreaterThan(content)
  })

  it('says "no quick match" when only the all-results row is left, and not when something matched', async () => {
    const w = await openPalette()
    await type(w, 'zzzzqq')
    pending[0].resolve({ results: [] })
    await flushPromises()
    expect(w.find('[data-test="no-quick-match"]').exists()).toBe(true)
    await type(w, 'bauer')
    pending[pending.length - 1].resolve({ results: [hit('Inselherz')] })
    await flushPromises()
    expect(w.find('[data-test="no-quick-match"]').exists()).toBe(false)
  })

  it('gives the focus to the page content on Escape when opened from nowhere in particular', async () => {
    const main = document.createElement('main')
    main.id = 'main'
    main.tabIndex = -1
    document.body.appendChild(main)
    const w = await openPalette()
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }))
    await flushPromises()
    expect(w.find('input').exists()).toBe(false)
    expect(document.activeElement).toBe(main)
  })

  describe('areas', () => {
    const plex = (title: string): Hit => ({ hubId: 'plex', hubLabel: 'Plex', title, path: '/plex' })
    const counts = (w: Awaited<ReturnType<typeof openPalette>>) => Object.fromEntries(w.findAll('[role="tab"]').map((t) => [t.attributes('data-area'), t.find('[data-test="area-count"]').text()]))

    beforeEach(() => localStorage.clear())

    it('counts the hits per area and narrows the list to the chosen one, which is remembered', async () => {
      const w = await openPalette()
      await type(w, 'star')
      pending[0].resolve({ results: [hit('Star TV'), plex('Star Film'), plex('Star Serie')], late: [] })
      await flushPromises()
      expect(counts(w)).toMatchObject({ all: '3', tv: '1', library: '2', dreamhub: '0' })
      await w.find('[data-area="library"]').trigger('click')
      expect(labels(w).join('|')).toContain('Star Film')
      expect(labels(w).join('|')).not.toContain('Star TV')
      expect(localStorage.getItem('dreamhub.search.area')).toBe('library')
    })

    it('says so when an area is empty and offers All', async () => {
      localStorage.setItem('dreamhub.search.area', 'dreamhub')
      const w = await openPalette()
      await type(w, 'zzqq')
      pending[0].resolve({ results: [hit('zzqq')], late: [] })
      await flushPromises()
      expect(w.find('[data-test="no-quick-match"]').text()).toContain('search.noneInArea')
      await w.find('[data-test="search-in-all"]').trigger('click')
      expect(labels(w).join('|')).toContain('zzqq')
    })

    it('highlights the typed words in a hit', async () => {
      const w = await openPalette()
      await type(w, 'kanz')
      pending[0].resolve({ results: [hit('Die Kanzlei')], late: [] })
      await flushPromises()
      expect(w.find('mark').text()).toBe('Kanz')
    })

    it('suggests a known title for a typo', async () => {
      const w = await openPalette()
      await type(w, 'kanzlei')
      pending[0].resolve({ results: [hit('Die Kanzlei')], late: [] })
      await flushPromises()
      await type(w, 'kanzlej')
      pending[1].resolve({ results: [], late: [] })
      await flushPromises()
      expect(w.find('[data-test="did-you-mean"]').text()).toContain('Die Kanzlei')
    })

    it('offers the last searches with an empty field', async () => {
      localStorage.setItem('dreamhub.search.recent', JSON.stringify(['tatort']))
      const w = await openPalette()
      const chip = w.find('[data-test="start-recent"]')
      expect(chip.text()).toBe('tatort')
      await chip.trigger('click')
      expect((w.find('input').element as HTMLInputElement).value).toBe('tatort')
    })
  })

  it('puts a title that is the typed word before one that only holds it inside a word (Enter opens what was meant)', async () => {
    const w = await openPalette()
    await type(w, 'andor')
    pending[pending.length - 1].resolve({ results: [hit('Law & Order - S04E15 - Pandora'), hit('Andor')], late: [] })
    await flushPromises()
    const rows = labels(w)
    expect(rows.findIndex((r) => r.includes('Andor') && !r.includes('Pandora'))).toBeLessThan(rows.findIndex((r) => r.includes('Pandora')))
  })

  describe('DreamHub as a source', () => {
    beforeEach(() => localStorage.clear())
    const resolveHubs = async () => {
      pending[pending.length - 1].resolve({ results: [], late: [] })
      await flushPromises()
    }

    it('finds a setting with its path and opens it at the field', async () => {
      sections = [{ id: 'jellyseerr', label: 'settings.jellyseerr', tab: 'library', fields: [{ key: 'jellyseerr.url', label: 'settings.jellyseerr.url', hidden: false }] }]
      const w = await openPalette()
      await type(w, 'url')
      await resolveHubs()
      const row = w.find('[data-row="setting:jellyseerr.url"]')
      expect(row.exists()).toBe(true)
      expect(row.text()).toContain('search.path.settings › settings.group.media.title › jellyseerr')
      await row.trigger('click')
      expect(pushed).toEqual(['/settings/media#setting-jellyseerr.url'])
    })

    it('names the General group for a setting of the hubs section, as the settings page does', async () => {
      sections = [{ id: 'hubs', label: 'settings.hubs', tab: 'hubs', fields: [{ key: 'hubs.timer', label: 'settings.hubs.timer', hidden: false }] }]
      const w = await openPalette()
      await type(w, 'timer')
      await resolveHubs()
      const row = w.find('[data-row="setting:hubs.timer"]')
      expect(row.text()).toContain('settings.group.general.title')
      expect(row.text()).not.toContain('settings.group.hubs.title')
      await row.trigger('click')
      expect(pushed).toEqual(['/settings/general#setting-hubs.timer'])
    })

    it('asks the guide for tonight with whole seconds (the route refuses a fraction)', async () => {
      vi.setSystemTime(new Date('2026-11-20T18:30:00.500Z'))
      await openPalette()
      await flushPromises()
      expect(gridArgs.length).toBeGreaterThan(0)
      expect(Number.isInteger(gridArgs[0][1])).toBe(true)
      expect(gridArgs[0][2] as number).toBeGreaterThan(gridArgs[0][1] as number)
    })

    it('does not ask the guide for tonight once the evening slot is over (the route answered 400 for an end before the start)', async () => {
      vi.setSystemTime(new Date('2026-11-20T20:43:00Z'))
      await openPalette()
      await flushPromises()
      expect(gridArgs).toHaveLength(0)
    })

    it('finds a help topic and opens the Help panel at it, not a page', async () => {
      helpGuide = { lang: 'en', title: 'Guide', chapters: [{ id: 'c', title: 'Recordings', sections: [{ id: 'cut-recordings', title: 'Cutting a recording', body: 'Trim the start.' }] }] }
      const w = await openPalette()
      await type(w, 'cutting')
      await resolveHubs()
      await w.find('[data-row="help:cut-recordings"]').trigger('click')
      expect(helpOpened).toEqual(['cut-recordings'])
      expect(pushed).toEqual([])
    })

    it('finds an installed app by name, for an admin only', async () => {
      installed = [{ id: 'a1', appId: 'sonarr', name: 'Sonarr', image: 'x', state: 'running' }]
      useAuth().me.value = { username: 'a', role: 'viewer', permissions: [] } as never
      let w = await openPalette()
      await type(w, 'sonarr')
      await resolveHubs()
      expect(w.find('[data-row="app:a1"]').exists()).toBe(false)
      w.unmount()
      useAuth().me.value = { username: 'a', role: 'admin', permissions: ['system'] } as never
      w = await openPalette()
      await type(w, 'sonarr')
      await resolveHubs()
      expect(w.find('[data-row="app:a1"]').text()).toContain('Sonarr')
    })

    it('finds a page by one of its keywords and shows the word it was found by', async () => {
      messages = { search: { keywords: { timer: 'record schedule' } } }
      const w = await openPalette()
      useNavigationStore().navigation = { sections: [{ id: 'g', label: 'g', items: [{ id: 'timer', label: 'Timers', path: '/timers', icon: 'timers' }] }] } as never
      await type(w, 'schedule')
      await resolveHubs()
      expect(w.find('[data-row="page:/timers"]').exists()).toBe(true)
    })
  })

  describe('direct actions', () => {
    beforeEach(() => localStorage.clear())
    const dune = { hubId: 'library-discover', hubLabel: 'Library', title: 'Dune', path: '/library?q=Dune', actions: [{ id: 'request', params: { kind: 'film', tmdb: 438631, title: 'Dune' } }] }
    const asWho = (permissions: string[]) => {
      useAuth().me.value = { username: 'a', role: 'admin', permissions } as never
    }
    const search = async () => {
      const w = await openPalette()
      await type(w, 'dune')
      pending[0].resolve({ results: [dune as never], late: [] })
      await flushPromises()
      return w
    }

    it('a request opens its preview first and applies nothing until it is confirmed', async () => {
      asWho(['library.request'])
      const w = await search()
      await w.find('[data-action="request"]').trigger('click')
      await flushPromises()
      expect(planned).toEqual([{ kind: 'film', tmdb: 438631, title: 'Dune' }])
      expect(w.find('[data-test="action-preview"]').exists()).toBe(true)
      expect(applied).toEqual([])
      await w.find('[data-test="action-preview"] button:last-child').trigger('click')
      await flushPromises()
      expect(applied).toEqual(['plan-1'])
      expect(w.find('[data-test="action-message"]').text()).toBe('search.requested')
    })

    it('cancelling the preview applies nothing', async () => {
      asWho(['library.request'])
      const w = await search()
      await w.find('[data-action="request"]').trigger('click')
      await flushPromises()
      await w.find('[data-test="action-preview"] button:first-child').trigger('click')
      expect(w.find('[data-test="action-preview"]').exists()).toBe(false)
      expect(applied).toEqual([])
    })

    it('a profile without the permission is not offered the action', async () => {
      asWho([])
      const w = await search()
      expect(w.find('[data-action="request"]').exists()).toBe(false)
    })
  })
})

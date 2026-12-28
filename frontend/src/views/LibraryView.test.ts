import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import { axeViolations } from '@/test/axe'
import { resetLibrary } from '@/composables/useLibrary'
import { resetLibraryBoxes } from '@/composables/useLibraryBoxes'
import { useTour } from '@/composables/useTour'
import LibraryView from './LibraryView.vue'
import type { LibraryBoxSource, LibraryBoxView, LibraryInstance, LibraryPage, LibraryRow } from '@/api/types'

let instances: LibraryInstance[] = []
let fail = false
const noBox: LibraryBoxView = { instance: 'box-main', available: true, entries: 0, recordings: 0, unmatched: 0 }
let boxView: LibraryBoxView = noBox
// The boxes as sources: by default the selected box, built from boxView; a test sets its own list.
let boxList: LibraryBoxSource[] | null = null
let boxesFail = false
const sel = (o: Partial<LibraryBoxSource> = {}): LibraryBoxSource => ({ id: 'main', name: 'Living room', instance: 'box-main', full: true, selected: true, shown: true, online: true, entries: boxView.entries, recordings: boxView.recordings, unmatched: boxView.unmatched, ...o })
let seerrOn = false
const boxRow: LibraryRow = {
  instance: 'box-main', ref: 'rec-1', kind: 'film', title: 'Fabled', year: 2011,
  box: { certainty: 'probable', via: 'text', folder: '/media/hdd/movie/', files: 1 },
}

const fold = (v: string) => v.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase()
// A library of 100 000 titles behind a paged answer: the screen may only ever hold the pages it asked for.
const BIG = 100000
const itemCalls: Record<string, unknown>[] = []
const makeRow = (i: number): LibraryRow => ({ instance: 'plex-1', ref: String(i), kind: i % 3 ? 'film' : 'series', title: i === 7 ? 'Amélie' : `Title ${i}`, year: 2000 + (i % 20) })
const itemsMock = async (q: Record<string, unknown>): Promise<LibraryPage> => {
  itemCalls.push(q)
  if (typeof q.instance === 'string' && q.instance.startsWith('box-')) return { items: [boxRow], total: 1, meta: [] }
  const word = typeof q.q === 'string' ? fold(q.q) : ''
  if (word) {
    const hit = fold('Amélie').includes(word) ? [makeRow(7)] : []
    return { items: hit, total: hit.length, meta: [] }
  }
  const start = q.after ? Number(q.after) : 0
  const limit = Number(q.limit)
  const items = Array.from({ length: limit }, (_, k) => makeRow(start + k))
  return { items, next: String(start + limit), total: BIG, meta: [{ instance: 'plex-1', items: BIG }] }
}
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    library: {
      instances: async () => (fail ? Promise.reject(new Error('x')) : { instances }),
      items: (q: Record<string, unknown>) => itemsMock(q),
      box: async () => boxView,
      boxes: async () => (boxesFail ? Promise.reject(new Error('x')) : { boxes: boxList ?? [sel()] }),
      facets: async () => ({ instances: { 'plex-1': 1234 }, genres: [{ name: 'Drama', count: 7 }, { name: 'Krimi', count: 3 }], ages: { '0': 2 }, runtimes: {}, yearMin: 1950, yearMax: 2026 }),
      continue: async () => ({ items: [{ instance: 'plex-1', ref: 'c1', type: 'episode', title: 'Pilot', showTitle: 'Dark', parentIndex: 1, index: 1, duration: 1000, viewOffset: 500 }] }),
      image: async () => new Blob(),
      requests: async () => ({ configured: seerrOn, available: true, states: {} }),
      requestList: async () => ({ configured: seerrOn, available: true, stale: false, page: 1, totalPages: 1, total: 0, items: [] }),
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))

const plex: LibraryInstance = { id: 'plex-1', slot: 'plex', kind: 'plex', name: 'Plex Main', online: true, items: 1234 }
const emby: LibraryInstance = { id: 'jellyfin-2', slot: 'jellyfin', kind: 'emby', name: 'Emby Büro', online: false, items: 40, syncedAt: 1700000000 }

enableAutoUnmount(afterEach)

async function mountView(locale: 'en' | 'de' | 'it' = 'en', address = '/library') {
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/library', component: LibraryView }] })
  await router.push(address)
  const w = mount(LibraryView, { global: { plugins: [i18n, pinia, router], stubs: { Icon: true, RouterLink: { props: ['to'], template: '<a :href="typeof to === \'string\' ? to : to.path"><slot /></a>' } } } })
  await flushPromises()
  return Object.assign(w, { router })
}

beforeEach(() => {
  resetLibrary()
  instances = []
  fail = false
  seerrOn = false
  boxView = noBox
  boxList = null
  boxesFail = false
  localStorage.clear()
  resetLibraryBoxes()
  itemCalls.length = 0
  useTour().end()
})

describe('LibraryView', () => {
  it('shows the four cards and the tour link while no server is connected', async () => {
    const w = await mountView()
    const cards = w.findAll('[data-testid="library-cards"] > li')
    expect(cards.map((c) => c.find('h2').text())).toEqual(['Connect a server', 'Remember a title', 'Follow series', 'Play from the box'])
    expect(w.text()).toContain('Nothing is connected yet')
    await w.find('button').trigger('click')
    expect(useTour().state.active).toBe(true)
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
  })

  it('shows the servers as chips with their state, an offline one "as of", and keeps links to their own pages', async () => {
    instances = [plex, emby]
    const w = await mountView()
    expect(w.find('[data-testid="library-cards"]').exists()).toBe(false)
    const chips = w.findAll('[data-testid="library-chips"] button')
    expect(chips[0].text()).toBe('All sources')
    expect(chips).toHaveLength(3)
    expect(chips[1].text()).toContain('Plex Main')
    expect(chips[1].find('[role="img"]').attributes('aria-label')).toBe('reachable')
    expect(chips[2].text()).toMatch(/Emby Büro.*as of/)
    expect(chips[2].find('[role="img"]').attributes('aria-label')).toBe('not reachable')
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
  })

  it('opens a film on its page and a series on its page', async () => {
    instances = [plex]
    const w = await mountView()
    // makeRow: every third row (i % 3 === 0) is a series.
    const hrefs = w.findAll('[data-testid="library-card"] a').map((a) => a.attributes('href'))
    expect(hrefs[0]).toMatch(/^\/library\/series\/plex-1\//)
    expect(hrefs[1]).toBe('/library/film/plex-1/1')
    expect(w.findAll('[data-testid="library-continue"] a')).toHaveLength(1)
  })

  it('renders only the first page of a 100 000-title library and one more per "Show more"', async () => {
    instances = [plex]
    const w = await mountView()
    expect(w.findAll('[data-testid="library-card"]')).toHaveLength(60)
    expect(w.find('[data-testid="library-count"]').text()).toBe('60 of 100,000 shown')
    expect(itemCalls).toHaveLength(1)
    const more = w.findAll('button').find((b) => b.text() === 'Show more')!
    await more.trigger('click')
    await flushPromises()
    expect(w.findAll('[data-testid="library-card"]')).toHaveLength(120)
    expect(itemCalls[1]).toMatchObject({ after: '60', limit: 60 })
    expect(w.find('[data-testid="library-card"]').text()).toContain('Title 0')
  })

  it('offers the Requests tab only while a request manager is set up, and lands on All without one', async () => {
    instances = [plex]
    let w = await mountView()
    expect(w.findAll('[role="tab"]').map((x) => x.text())).toEqual(['All', 'Films', 'Series', 'Watchlist'])
    w = await mountView('en', '/library?tab=requests')
    expect(w.findAll('[role="tab"]')[0].attributes('aria-selected')).toBe('true')
    expect(w.find('[data-testid="requests"]').exists()).toBe(false)
    seerrOn = true
    w = await mountView()
    const tabs = w.findAll('[role="tab"]')
    expect(tabs.map((x) => x.text())).toEqual(['All', 'Films', 'Series', 'Watchlist', 'Requests'])
    const before = itemCalls.length
    await tabs[4].trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="requests"]').exists()).toBe(true)
    expect(itemCalls.length).toBe(before)
    w = await mountView('en', '/library?tab=requests')
    expect(w.find('[data-testid="requests"]').exists()).toBe(true)
  })

  it('shows the continue row, the source marks and asks per tab, server, sort and filter', async () => {
    instances = [plex, emby]
    const w = await mountView()
    expect(w.find('[data-testid="library-continue"]').text()).toContain('Dark')
    expect(w.find('[data-testid="library-card"]').text()).toContain('P')
    await w.findAll('[role="tab"]')[1].trigger('click')
    await flushPromises()
    expect(itemCalls.at(-1)).toMatchObject({ tab: 'films' })
    expect(w.find('[data-testid="library-continue"]').exists()).toBe(false)
    await w.findAll('[data-testid="library-chips"] button')[2].trigger('click')
    await flushPromises()
    expect(itemCalls.at(-1)).toMatchObject({ tab: 'films', instance: 'jellyfin-2' })
    const [sort, watched] = w.findAll('select')
    await sort.setValue('rating')
    await watched.setValue('unwatched')
    await flushPromises()
    expect(itemCalls.at(-1)).toMatchObject({ sort: 'rating', watched: 'unwatched' })
  })

  it('offers "On more than one source" only with more than one source, and asks for it', async () => {
    instances = [plex]
    let w = await mountView()
    expect(w.find('[data-testid="library-multi"]').exists()).toBe(false)
    resetLibrary()
    instances = [plex, emby]
    w = await mountView()
    expect(w.get('label').element).toBeTruthy()
    expect(itemCalls.at(-1)?.multi).toBeUndefined()
    await w.get('[data-testid="library-multi"]').setValue(true)
    await flushPromises()
    expect(itemCalls.at(-1)).toMatchObject({ multi: '1' })
    await w.get('[data-testid="library-multi"]').setValue(false)
    await flushPromises()
    expect(itemCalls.at(-1)?.multi).toBeUndefined()
  })

  // The filters: opened with the button, sent to the list, kept in the address.
  it('asks the list for the chosen genre and age, with a chip for each', async () => {
    instances = [plex]
    const w = await mountView()
    await w.get('[data-testid="library-filter-toggle"]').trigger('click')
    expect(w.get('[data-testid="library-filter-genre"]').text()).toBe('Drama7')
    await w.get('[data-testid="library-filter-genre"]').trigger('click')
    await flushPromises()
    expect(itemCalls.at(-1)).toMatchObject({ genres: 'Drama' })
    await w.findAll('[data-testid="library-filter-age"]')[0].trigger('click')
    await flushPromises()
    expect(itemCalls.at(-1)).toMatchObject({ genres: 'Drama', ages: '0' })
    expect(w.findAll('[data-testid="library-filter-chip"]')).toHaveLength(2)
    expect(w.get('[data-testid="library-filter-count"]').text()).toBe('2')
    await w.get('[data-testid="library-filter-clear"]').trigger('click')
    await flushPromises()
    expect(itemCalls.at(-1)?.genres).toBeUndefined()
  })

  it('finds a title without the accents typed, after a pause in the typing', async () => {
    vi.useFakeTimers()
    try {
      instances = [plex]
      const w = await mountView()
      const before = itemCalls.length
      const input = w.find('input[type="search"]')
      await input.setValue('amel')
      await input.setValue('amelie')
      expect(itemCalls).toHaveLength(before)
      await vi.advanceTimersByTimeAsync(300)
      await flushPromises()
      expect(itemCalls).toHaveLength(before + 1)
      expect(itemCalls.at(-1)).toMatchObject({ q: 'amelie' })
      const cards = w.findAll('[data-testid="library-card"]')
      expect(cards).toHaveLength(1)
      expect(cards[0].text()).toContain('Amélie')
    } finally {
      vi.useRealTimers()
    }
  })

  it('says it does not know, rather than "nothing connected", when the servers cannot be read', async () => {
    fail = true
    const w = await mountView()
    expect(w.find('[role="alert"]').text()).toContain('could not be read')
    expect(w.find('[data-testid="library-cards"]').exists()).toBe(false)
  })

  it.each(['de', 'it'] as const)('has the cards in %s too', async (loc) => {
    const w = await mountView(loc)
    expect(w.findAll('[data-testid="library-cards"] > li')).toHaveLength(4)
    expect(w.find('h2').text()).not.toMatch(/^library\./)
  })

  it('keeps the tab in the address: opens on it, writes it, follows the back button', async () => {
    instances = [plex]
    const w = await mountView('en', '/library?tab=series')
    expect(w.findAll('[role="tab"]')[2].attributes('aria-selected')).toBe('true')
    expect(itemCalls.at(-1)).toMatchObject({ tab: 'series' })
    await w.findAll('[role="tab"]')[1].trigger('click')
    await flushPromises()
    expect(w.router.currentRoute.value.query.tab).toBe('films')
    await w.router.back()
    await flushPromises()
    expect(w.findAll('[role="tab"]')[2].attributes('aria-selected')).toBe('true')
    expect(itemCalls.at(-1)).toMatchObject({ tab: 'series' })
  })

  it('keeps the source chip and the search in the address (a link or a reload keeps them)', async () => {
    instances = [plex, emby]
    const w = await mountView('en', '/library?source=jellyfin-2')
    expect(itemCalls.at(-1)).toMatchObject({ instance: 'jellyfin-2' })
    const chips = w.findAll('[data-testid="library-chips"] button')
    await chips[1].trigger('click')
    await flushPromises()
    expect(w.router.currentRoute.value.query.source).toBe('plex-1')
    await chips[0].trigger('click')
    await flushPromises()
    expect(w.router.currentRoute.value.query.source).toBeUndefined()
    vi.useFakeTimers()
    try {
      await w.find('input[type="search"]').setValue('amelie')
      await vi.advanceTimersByTimeAsync(300)
    } finally {
      vi.useRealTimers()
    }
    await flushPromises()
    expect(w.router.currentRoute.value.query.q).toBe('amelie')
  })

  it('puts the list back as it was after Back from a title (pages loaded), not from page one', async () => {
    instances = [plex]
    window.history.replaceState({ forward: '/library/film/plex-1/1' }, '')
    const w = await mountView()
    await w.findAll('button').find((b) => b.text() === 'Show more')!.trigger('click')
    await flushPromises()
    expect(w.findAll('[data-testid="library-card"]')).toHaveLength(120)
    w.unmount()
    itemCalls.length = 0
    const again = await mountView()
    expect(again.findAll('[data-testid="library-card"]')).toHaveLength(120)
    expect(itemCalls).toHaveLength(0)
    window.history.replaceState({}, '')
  })

  it('shows the continue row of the chosen chip only, none for the box', async () => {
    instances = [plex, emby]
    boxView = { ...noBox, entries: 7, recordings: 30, unmatched: 0 }
    const w = await mountView()
    expect(w.find('[data-testid="library-continue"]').exists()).toBe(true)
    await w.find('[data-testid="library-chip-box"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="library-continue"]').exists()).toBe(false)
  })

  // W39: the watched state sits behind the collapsed button; it counts there and resets from outside.
  it('counts the hidden watched filter on the Sort and filter button and resets it from there', async () => {
    instances = [plex]
    const w = await mountView()
    const sel = w.findAll('select').find((x) => x.findAll('option').some((o) => o.attributes('value') === 'unwatched'))!
    expect(w.find('[data-testid="library-filters-reset"]').exists()).toBe(false)
    await sel.setValue('unwatched')
    await flushPromises()
    expect(w.get('[data-testid="library-filters-count"]').text()).toBe('1')
    expect(itemCalls.at(-1)).toMatchObject({ watched: 'unwatched' })
    await w.get('[data-testid="library-filters-reset"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="library-filters-count"]').exists()).toBe(false)
    expect(w.find('[data-testid="library-filters-reset"]').exists()).toBe(false)
    expect(itemCalls.at(-1)?.watched).not.toBe('unwatched')
  })

  // W17: a search the library cannot answer points at the recordings that are not matched yet, before external setup.
  it('offers a search among the unmatched recordings when nothing matches and some exist', async () => {
    instances = [plex]
    boxView = { ...noBox, entries: 7, recordings: 30, unmatched: 2 }
    const w = await mountView('en', '/library?q=leuchtturm')
    const hint = w.find('[data-testid="library-local-hint"]')
    expect(hint.exists()).toBe(true)
    expect(hint.text()).toContain('2 recordings from the box are not matched yet')
    expect(w.get('[data-testid="library-local-search"]').attributes('href')).toBe('/library/unmatched?q=leuchtturm')
  })

  it('has no such hint when no recording is unmatched or the search finds something', async () => {
    instances = [plex]
    boxView = { ...noBox, entries: 7, recordings: 30, unmatched: 0 }
    let w = await mountView('en', '/library?q=leuchtturm')
    expect(w.find('[data-testid="library-local-hint"]').exists()).toBe(false)
    boxView = { ...noBox, entries: 7, recordings: 30, unmatched: 2 }
    w = await mountView('en', '/library?q=amelie')
    expect(w.find('[data-testid="library-local-hint"]').exists()).toBe(false)
  })

  it("offers the box's recordings as a chip, opens them under Recordings and says what stays out", async () => {
    instances = [plex]
    boxView = { ...noBox, entries: 7, recordings: 30, unmatched: 23 }
    const w = await mountView()
    const chip = w.find('[data-testid="library-chip-box"]')
    expect(chip.text()).toContain('Box: Living room')
    expect(chip.text()).toContain('7')
    // The hint is for the Box chip; the other chips do not carry it.
    expect(w.find('[data-testid="library-box-hint"]').exists()).toBe(false)
    await chip.trigger('click')
    await flushPromises()
    expect(itemCalls.at(-1)).toMatchObject({ instance: 'box-main' })
    expect(w.find('[data-testid="library-box-hint"]').text()).toContain('23 recordings could not be matched')
    const card = w.find('[data-testid="library-card"]')
    expect(card.find('[data-testid="library-marks"]').text()).toBe('B')
    expect(card.find('a').attributes('href')).toBe('/library/box/rec-1')
    // The card does not repeat "probable match" in every line: it is in the tooltip and the label.
    expect(card.text()).not.toContain('probable match')
    expect(card.find('a').attributes('title')).toBe('probable match')
    expect(card.find('a').attributes('aria-label')).toBe('Fabled (probable match)')
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
  })

  it('has no Box chip while no recording is matched, and counts one unmatched recording in the singular', async () => {
    instances = [plex]
    boxView = { ...noBox, entries: 0, recordings: 5, unmatched: 5 }
    const w = await mountView()
    expect(w.find('[data-testid="library-chip-box"]').exists()).toBe(false)
    expect(w.find('[data-testid="library-box-hint"]').text()).toContain('5 recordings could not be matched')
    boxView = { ...noBox, entries: 0, recordings: 1, unmatched: 1 }
    resetLibrary()
    resetLibraryBoxes()
    const one = await mountView()
    expect(one.find('[data-testid="library-box-hint"]').text()).toContain('1 recording could not be matched')
  })

  it('says what the unmatched recordings are, only the groups there are', async () => {
    instances = [plex]
    boxView = { ...noBox, entries: 0, recordings: 9, unmatched: 9, unmatchedBy: { unknown: 7, film_open: 1, stub: 1 } }
    const w = await mountView()
    const why = w.find('[data-testid="library-box-why"]').text()
    expect(why).toContain('7 recordings with no indication that')
    expect(why).toContain('1 film without a release year')
    expect(why).not.toContain('stub')
    boxView = { ...noBox, entries: 0, recordings: 2, unmatched: 2 }
    resetLibrary()
    resetLibraryBoxes()
    expect((await mountView()).find('[data-testid="library-box-why"]').exists()).toBe(false)
  })

  it('shows the library, not the four cards, when only the box has entries', async () => {
    instances = []
    boxView = { ...noBox, entries: 3, recordings: 3, unmatched: 0 }
    const w = await mountView('de')
    expect(w.find('[data-testid="library-cards"]').exists()).toBe(false)
    expect(w.find('[data-testid="library-chip-box"]').exists()).toBe(true)
  })

  describe('boxes as sources (UX 4, X3)', () => {
    const other = (o: Partial<LibraryBoxSource> = {}): LibraryBoxSource => ({ id: 'attic', name: 'Attic', instance: 'box-attic', full: false, selected: false, shown: true, online: true, entries: 4, recordings: 9, unmatched: 1, ...o })

    it('has a chip for each shown box, with its state, and leaves out a box that is switched off', async () => {
      instances = [plex]
      boxView = { ...noBox, entries: 7, recordings: 30, unmatched: 0 }
      boxList = [sel(), other(), other({ id: 'cellar', name: 'Cellar', instance: 'box-cellar', shown: false })]
      const w = await mountView()
      const chips = w.findAll('[data-testid="library-chip-box"]')
      expect(chips.map((c) => c.text())).toEqual([expect.stringContaining('Box: Living room'), expect.stringContaining('Box: Attic')])
      expect(chips[1].find('[role="img"]').attributes('aria-label')).toBe('reachable')
      expect(w.find('[data-testid="library-chip-selected"]').text()).toBe('Current box')
      expect(w.text()).not.toContain('Cellar')
      expect(await axeViolations(w.element as HTMLElement)).toEqual([])
    })

    it('says "not reachable, as of" on a stale box and asks for its own instance', async () => {
      instances = [plex]
      boxList = [sel({ entries: 3 }), other({ online: false, stale: true, syncedAt: 1700000000 })]
      const w = await mountView()
      const chip = w.findAll('[data-testid="library-chip-box"]')[1]
      expect(chip.find('[role="img"]').attributes('aria-label')).toBe('not reachable')
      expect(chip.find('[data-testid="library-chip-box-stale"]').text()).toMatch(/not reachable · as of/)
      await chip.trigger('click')
      await flushPromises()
      expect(itemCalls.at(-1)).toMatchObject({ instance: 'box-attic' })
    })

    it('opens a recording of another box with ?box= and of the selected box without it', async () => {
      instances = [plex]
      boxList = [sel({ entries: 2 }), other()]
      const w = await mountView('en', '/library?source=box-main')
      expect(w.find('[data-testid="library-card"] a').attributes('href')).toBe('/library/box/rec-1')
      // The row's box is not the selected one: its id goes into the address.
      boxList = [{ ...sel({ entries: 2 }), selected: false, id: 'living' }, { ...other(), selected: true }]
      resetLibraryBoxes()
      const w2 = await mountView('en', '/library?source=box-main')
      expect(w2.find('[data-testid="library-card"] a').attributes('href')).toBe('/library/box/rec-1?box=living')
    })

    it('has no extra preset chip: the selected box is marked on its own chip', async () => {
      instances = [plex]
      boxList = [sel({ entries: 3 }), other()]
      const w = await mountView()
      expect(w.find('[data-testid="library-preset-selected"]').exists()).toBe(false)
      expect(w.findAll('[data-testid="library-chips"] button')).toHaveLength(4)
      expect(w.find('[data-testid="library-chip-selected"]').text()).toBe('Current box')
    })

    it('folds the sort and filter controls behind one button (shown on a phone only)', async () => {
      instances = [plex]
      const w = await mountView()
      const more = w.get('[data-testid="library-more-filters"]')
      const toggle = w.get('[data-testid="library-filters-toggle"]')
      expect(toggle.attributes('aria-expanded')).toBe('false')
      expect(more.classes()).toContain('below-md:hidden')
      await toggle.trigger('click')
      expect(toggle.attributes('aria-expanded')).toBe('true')
      expect(more.classes()).not.toContain('below-md:hidden')
      expect(await axeViolations(w.element as HTMLElement)).toEqual([])
    })

    it('puts the reasons for unmatched recordings behind "Why?"', async () => {
      instances = [plex]
      boxView = { ...noBox, entries: 0, recordings: 9, unmatched: 9, unmatchedBy: { unknown: 7, film_open: 2 } }
      const w = await mountView()
      const d = w.get('[data-testid="library-box-hint"] details')
      expect(d.get('summary').text()).toBe('Why?')
      expect(d.attributes('open')).toBeUndefined()
      expect(w.get('[data-testid="library-box-why"]').text()).toContain('7 recordings with no indication')
    })

    it('leaves out a box that is switched on but past the limit', async () => {
      instances = [plex]
      boxList = [sel({ entries: 3 }), other({ capped: true })]
      const w = await mountView()
      expect(w.findAll('[data-testid="library-chip-box"]')).toHaveLength(1)
    })

    it('tells about another box whose recordings are all unmatched (no chip) and marks the selected box', async () => {
      instances = [plex]
      boxList = [sel({ entries: 3 }), other({ entries: 0, unmatched: 2 })]
      const w = await mountView()
      expect(w.findAll('[data-testid="library-chip-box"]')).toHaveLength(1)
      expect(w.find('[data-testid="library-box-left"]').text()).toContain('“Attic”, 2 recordings could not be matched')
    })

    it('says how many recordings of a chosen box stay unmatched, with its chip', async () => {
      instances = [plex]
      boxList = [sel({ entries: 3 }), other({ entries: 4, unmatched: 10 })]
      const w = await mountView('en', '/library?source=box-attic')
      expect(w.find('[data-testid="library-box-left"]').text()).toContain('“Attic”, 10 recordings could not be matched')
      await w.findAll('[data-testid="library-chips"] button')[0].trigger('click')
      await flushPromises()
      expect(w.find('[data-testid="library-box-left"]').exists()).toBe(false)
    })

    it('says when the boxes could not be read, and keeps chips and notes off the two own-list tabs', async () => {
      instances = [plex]
      boxesFail = true
      boxView = { ...noBox, entries: 7, recordings: 30, unmatched: 0 }
      const w = await mountView()
      expect(w.find('[data-testid="library-boxes-failed"]').exists()).toBe(true)
      expect(w.find('[data-testid="library-chips"]').exists()).toBe(true)
      await w.findAll('[role="tab"]').find((t) => t.text() === 'Watchlist')!.trigger('click')
      await flushPromises()
      expect(w.find('[data-testid="library-chips"]').exists()).toBe(false)
      expect(w.find('[data-testid="library-boxes-failed"]').exists()).toBe(false)
    })

    it('does not use the remembered chip for a link that brings a search', async () => {
      instances = [plex]
      boxList = [sel({ entries: 3 }), other()]
      localStorage.setItem('dreamhub.libraryChips.', JSON.stringify({ source: 'box-attic' }))
      itemCalls.length = 0
      const w = await mountView('en', '/library?q=Amelie')
      expect(itemCalls.at(-1)).toMatchObject({ instance: '' })
      expect(w.findAll('[data-testid="library-chip-box"]')[1].attributes('aria-pressed')).toBe('false')
    })

    it('remembers the chip per profile and brings it back, and drops one that is gone', async () => {
      instances = [plex]
      boxList = [sel({ entries: 3 }), other()]
      const w = await mountView()
      await w.findAll('[data-testid="library-chip-box"]')[1].trigger('click')
      await flushPromises()
      expect(localStorage.getItem('dreamhub.libraryChips.')).toContain('box-attic')
      resetLibraryBoxes()
      itemCalls.length = 0
      const again = await mountView()
      expect(itemCalls.at(-1)).toMatchObject({ instance: 'box-attic' })
      expect(again.findAll('[data-testid="library-chip-box"]')[1].attributes('aria-pressed')).toBe('true')
      // A remembered chip that is gone (the box was switched off) is not used.
      boxList = [sel({ entries: 3 })]
      resetLibraryBoxes()
      itemCalls.length = 0
      await mountView()
      expect(itemCalls.at(-1)?.instance).toBe('')
    }, 30000)
  })
})

import { beforeEach, describe, expect, it, vi } from 'vitest'
import { RouterLinkStub, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import LibraryDiscover from './LibraryDiscover.vue'
import { resetWatchlist } from '@/composables/useWatchlist'

const discover = vi.fn()
const watchlist = vi.fn()
const watchAdd = vi.fn()
const requestPlan = vi.fn()
const requestSeasons = vi.fn()
const requests = vi.fn()
const apply = vi.fn()
let mayRequest = true
let mayAdmin = true
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: (p: string) => (p === 'settings.global' ? mayAdmin : p !== 'library.request' || mayRequest) }) }))
vi.mock('@/components/PlanPreview.vue', () => ({
  default: {
    props: ['plan', 'confirmLabel'],
    emits: ['confirm', 'cancel'],
    template: '<div data-testid="plan-preview"><slot /><button data-testid="confirm" @click="$emit(\'confirm\')">{{ confirmLabel }}</button></div>',
  },
}))
vi.mock('@/api/client', () => ({
  api: {
    library: {
      discover: (...a: unknown[]) => discover(...a),
      watchlist: (...a: unknown[]) => watchlist(...a),
      watchAdd: (...a: unknown[]) => watchAdd(...a),
      watchRemove: vi.fn(),
      requestPlan: (...a: unknown[]) => requestPlan(...a),
      requestSeasons: (...a: unknown[]) => requestSeasons(...a),
      requests: (...a: unknown[]) => requests(...a),
    },
    plans: { apply: (...a: unknown[]) => apply(...a) },
  },
}))
vi.mock('@/components/enrich/PosterImage.vue', () => ({ default: { template: '<span />' } }))

const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
const item = (over: object = {}) => ({ kind: 'film', tmdb: 603, title: 'The Matrix', year: 1999, state: 'none', key: 'film:tmdb:603', ids: ['tmdb:603'], ...over })
const answer = (over: object = {}) => ({ configured: true, available: true, stale: false, page: 1, totalPages: 1, items: [item()], ...over })

async function mountIt(props: { q: string; kind?: 'film' | 'series' }) {
  const w = mount(LibraryDiscover, { props, global: { plugins: [i18n], stubs: { RouterLink: RouterLinkStub } } })
  await new Promise((r) => setTimeout(r, 350)) // the search waits for a pause in the typing
  await flushPromises()
  return w
}

describe('LibraryDiscover', () => {
  beforeEach(() => {
    resetWatchlist()
    vi.clearAllMocks()
    mayRequest = true
    mayAdmin = true
    watchlist.mockResolvedValue({ watchlist: [] })
  })

  it('shows the titles of the search with their state, and nothing for a short search', async () => {
    discover.mockResolvedValue(answer({ items: [item(), item({ tmdb: 604, title: 'Other', state: 'processing' })] }))
    const w = await mountIt({ q: 'mat' })
    expect(discover).toHaveBeenCalledWith('mat', 1)
    expect(w.findAll('[data-testid=discover-card]')).toHaveLength(2)
    expect(w.get('[data-testid=discover-state-603]').text()).toBe('Not requested')
    expect(w.get('[data-testid=discover-state-604]').text()).toContain('being fetched')
    discover.mockClear()
    const short = await mountIt({ q: 'm' })
    expect(discover).not.toHaveBeenCalled()
    expect(short.find('[data-testid=library-discover]').exists()).toBe(false)
  })

  it('is absent without a request manager and says so when it does not answer', async () => {
    discover.mockResolvedValue(answer({ configured: false, items: [] }))
    expect((await mountIt({ q: 'matrix' })).find('[data-testid=library-discover]').exists()).toBe(false)
    discover.mockResolvedValue(answer({ available: false, items: [] }))
    expect((await mountIt({ q: 'matrix' })).find('[data-testid=discover-off]').exists()).toBe(true)
    discover.mockResolvedValue(answer({ available: false, stale: true }))
    const w = await mountIt({ q: 'matrix' })
    expect(w.find('[data-testid=discover-stale]').exists()).toBe(true)
    expect(w.findAll('[data-testid=discover-card]')).toHaveLength(1)
  })

  it('tells an administrator why the group is missing, and nobody else', async () => {
    discover.mockResolvedValue(answer({ configured: false, items: [] }))
    const admin = await mountIt({ q: 'matrix' })
    expect(admin.get('[data-testid=discover-not-set-up]').text()).toContain('Set up Jellyseerr')
    expect(admin.getComponent(RouterLinkStub).props('to')).toBe('/settings/library#jellyseerr')
    mayAdmin = false
    expect((await mountIt({ q: 'matrix' })).find('[data-testid=discover-not-set-up]').exists()).toBe(false)
    mayAdmin = true
    expect((await mountIt({ q: 'm' })).find('[data-testid=discover-not-set-up]').exists()).toBe(false)
  })

  it('keeps to films or series, and the heart remembers with the ids', async () => {
    discover.mockResolvedValue(answer({ items: [item(), item({ kind: 'series', tmdb: 1399, title: 'Thrones', ids: ['tmdb:1399'] })] }))
    watchAdd.mockResolvedValue({ entry: { titleKey: 'film:tmdb:603', kind: 'film', title: 'The Matrix', ids: ['tmdb:603'], sources: [], onBox: false } })
    const w = await mountIt({ q: 'matrix', kind: 'film' })
    expect(w.findAll('[data-testid=discover-card]')).toHaveLength(1)
    await w.get('[data-testid=remember-button]').trigger('click')
    await flushPromises()
    expect(watchAdd).toHaveBeenCalledWith({ kind: 'film', title: 'The Matrix', year: 1999, ids: ['tmdb:603'], source: 'search' })
  })

  it('asks for the next page and appends it', async () => {
    discover.mockResolvedValueOnce(answer({ totalPages: 2 })).mockResolvedValueOnce(answer({ page: 2, totalPages: 2, items: [item({ tmdb: 700, title: 'Page two' })] }))
    const w = await mountIt({ q: 'matrix' })
    await w.get('[data-testid=discover-more]').trigger('click')
    await flushPromises()
    expect(discover).toHaveBeenLastCalledWith('matrix', 2)
    expect(w.findAll('[data-testid=discover-card]')).toHaveLength(2)
    expect(w.find('[data-testid=discover-more]').exists()).toBe(false)
  })

  it('requests a film through the preview and reads the state back', async () => {
    discover.mockResolvedValue(answer())
    requestPlan.mockResolvedValue({ plan: { id: 'p1' } })
    requests.mockResolvedValue({ configured: true, available: true, states: { 'film:603': 'pending' } })
    const w = await mountIt({ q: 'mat' })
    await w.get('[data-testid=discover-request-603]').trigger('click')
    await flushPromises()
    expect(requestSeasons).not.toHaveBeenCalled()
    expect(requestPlan).toHaveBeenCalledWith({ kind: 'film', tmdb: 603, title: 'The Matrix' })
    expect(apply).not.toHaveBeenCalled() // a preview changes nothing
    await w.get('[data-testid=confirm]').trigger('click')
    await flushPromises()
    expect(apply).toHaveBeenCalledWith('p1')
    expect(w.get('[data-testid=discover-state-603]').text()).toContain('waiting')
    expect(w.find('[data-testid=discover-request-603]').exists()).toBe(false)
  })

  it('lets the seasons of a series be chosen and previews again', async () => {
    discover.mockResolvedValue(answer({ items: [item({ kind: 'series', tmdb: 1399, title: 'GoT', key: 'series:tmdb:1399', ids: ['tmdb:1399'] })] }))
    requestSeasons.mockResolvedValue({ seasons: [{ number: 1, episodes: 10 }, { number: 2, episodes: 10 }] })
    requestPlan.mockResolvedValue({ plan: { id: 'p2' } })
    const w = await mountIt({ q: 'got' })
    await w.get('[data-testid=discover-request-1399]').trigger('click')
    await flushPromises()
    expect(requestPlan).toHaveBeenLastCalledWith({ kind: 'series', tmdb: 1399, title: 'GoT' }) // all seasons
    await w.get('[data-testid=discover-season-2]').trigger('change')
    await flushPromises()
    expect(requestPlan).toHaveBeenLastCalledWith({ kind: 'series', tmdb: 1399, title: 'GoT', seasons: [1] })
    expect((w.get('[data-testid=discover-season-1]').element as HTMLInputElement).disabled).toBe(true) // the last one stays
  })

  it('offers no request without the right, or for a title that is requested already', async () => {
    discover.mockResolvedValue(answer({ items: [item(), item({ tmdb: 604, state: 'pending' })] }))
    mayRequest = false
    const none = await mountIt({ q: 'mat' })
    expect(none.find('[data-testid=discover-request-603]').exists()).toBe(false)
    mayRequest = true
    const w = await mountIt({ q: 'mat' })
    expect(w.find('[data-testid=discover-request-603]').exists()).toBe(true)
    expect(w.find('[data-testid=discover-request-604]').exists()).toBe(false)
  })
})

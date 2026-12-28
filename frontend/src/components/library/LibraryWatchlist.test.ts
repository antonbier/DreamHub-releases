import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createRouter, createMemoryHistory } from 'vue-router'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import { axeViolations } from '@/test/axe'
import { resetWatchlist } from '@/composables/useWatchlist'
import LibraryWatchButton from './LibraryWatchButton.vue'
import LibraryWatchlist from './LibraryWatchlist.vue'
import type { LibraryWatchBody, LibraryWatchEntry } from '@/api/types'

let mayRequest = true
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: (p: string) => p !== 'library.request' || mayRequest }) }))
let list: LibraryWatchEntry[] = []
let failWrite = false
let seerr: { configured: boolean; available: boolean; states: Record<string, string> } = { configured: false, available: true, states: {} }
const writes: string[] = []
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    library: {
      watchlist: async () => ({ watchlist: list }),
      boxes: async () => ({ boxes: [] }),
      watchAdd: async (body: LibraryWatchBody) => {
        writes.push(`add:${JSON.stringify(body)}`)
        if (failWrite) throw new Error('x')
        const e: LibraryWatchEntry = { titleKey: 'film:tmdb:603', kind: 'film', title: 'Matrix', createdAt: 1, sources: [{ instance: 'plex-1', ref: 'r1' }], where: { instance: 'plex-1', ref: 'r1' } }
        return { entry: e }
      },
      requests: async () => seerr,
      requestPlan: async (body: unknown) => {
        writes.push(`plan:${JSON.stringify(body)}`)
        return { plan: { id: 'p1', action: 'library.request', changes: [], warnings: [], summary: 's', createdAt: '', expiresAt: '' } }
      },
      watchRemove: async (key: string) => {
        writes.push(`remove:${key}`)
        if (failWrite) throw new Error('x')
        return { removed: key }
      },
    },
    plans: {
      apply: async (id: string) => {
        writes.push(`apply:${id}`)
        seerr = { ...seerr, states: { 'film:603': 'pending' } }
        return {}
      },
    },
  },
}))

vi.mock('@/components/PlanPreview.vue', () => ({
  default: {
    props: ['confirmLabel'],
    emits: ['confirm', 'cancel'],
    template: '<div data-testid="plan-preview"><slot /><button data-testid="confirm" @click="$emit(\'confirm\')">{{ confirmLabel }}</button><button data-testid="cancel" @click="$emit(\'cancel\')">no</button></div>',
  },
}))

const entry = (o: Partial<LibraryWatchEntry>): LibraryWatchEntry => ({ titleKey: 'k', kind: 'film', title: 'T', createdAt: 1, sources: [], ...o })
const instances = [{ id: 'plex-1', name: 'Plex Main', kind: 'plex' }] as never

function i18nFor(locale: 'en' | 'de' | 'it') {
  return createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
}
const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<i/>' } }] })

beforeEach(() => {
  resetWatchlist()
  list = []
  failWrite = false
  seerr = { configured: false, available: true, states: {} }
  writes.length = 0
})

describe('LibraryWatchlist', () => {
  it('says where each title is now, and nowhere when no server has it', async () => {
    list = [
      entry({ titleKey: 'film:tmdb:1', title: 'Matrix', year: 1999, sources: [{ instance: 'plex-1', ref: 'r1' }, { instance: 'plex-1', ref: 'r1b' }], where: { instance: 'plex-1', ref: 'r1' }, onBox: true }),
      entry({ titleKey: 'local:x', title: 'Unknown', kind: 'series' }),
    ]
    const w = mount(LibraryWatchlist, { props: { instances }, global: { plugins: [i18nFor('en'), router] } })
    await flushPromises()
    // Two copies on one server name it once ("On Plex Main and Plex Main" would be wrong).
    expect(w.get('[data-testid="watch-where-film:tmdb:1"]').text()).toBe('On Plex Main and Box')
    expect(w.get('[data-testid="watch-where-local:x"]').text()).toBe('Not on any server yet')
    expect(w.find('a').text()).toContain('Matrix')
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
  })

  // W38: a title only the box has still leads somewhere, and the match-correction hint appears only where it applies.
  it('opens a box-only title on the box and shows the correction hint only when a server has a title', async () => {
    list = [entry({ titleKey: 'film:tmdb:5', title: 'Nebel', onBox: true, box: { instance: 'box-main', ref: 'rec-5' } })]
    let w = mount(LibraryWatchlist, { props: { instances }, global: { plugins: [i18nFor('en'), router] } })
    await flushPromises()
    expect(w.get('[data-testid="watch-open-box-film:tmdb:5"]').attributes('href')).toContain('/library/box/rec-5')
    expect(w.find('[data-testid="watch-hint"]').exists()).toBe(false)
    w.unmount()
    resetWatchlist()
    list = [entry({ titleKey: 'film:tmdb:1', title: 'Matrix', sources: [{ instance: 'plex-1', ref: 'r1' }], where: { instance: 'plex-1', ref: 'r1' } })]
    w = mount(LibraryWatchlist, { props: { instances }, global: { plugins: [i18nFor('en'), router] } })
    await flushPromises()
    expect(w.find('[data-testid="watch-open-box-film:tmdb:1"]').exists()).toBe(false)
    expect(w.find('[data-testid="watch-hint"]').exists()).toBe(true)
  })

  it('forgets a title and changes nothing else', async () => {
    list = [entry({ titleKey: 'k1', title: 'A' }), entry({ titleKey: 'k2', title: 'B' })]
    const w = mount(LibraryWatchlist, { props: { instances }, global: { plugins: [i18nFor('de'), router] } })
    await flushPromises()
    await w.get('[data-testid="watch-forget-k1"]').trigger('click')
    await flushPromises()
    expect(writes).toEqual(['remove:k1'])
    expect(w.find('[data-testid="watch-k1"]').exists()).toBe(false)
    expect(w.find('[data-testid="watch-k2"]').exists()).toBe(true)
    expect(w.get('[data-testid="watch-forget-k2"]').attributes('aria-label')).toBe('B vergessen')
  })

  it('shows an empty list in Italian', async () => {
    const w = mount(LibraryWatchlist, { props: { instances }, global: { plugins: [i18nFor('it'), router] } })
    await flushPromises()
    expect(w.text()).toContain('Ancora nulla')
  })
})

describe('LibraryWatchButton', () => {
  it('remembers a library entry, then forgets it by the same press', async () => {
    const w = mount(LibraryWatchButton, { props: { instance: 'plex-1', itemRef: 'r1' }, global: { plugins: [i18nFor('en')] } })
    await flushPromises()
    const b = w.get('[data-testid="watch-button"]')
    expect(b.attributes('aria-pressed')).toBe('false')
    await b.trigger('click')
    await flushPromises()
    expect(writes).toEqual([`add:${JSON.stringify({ instance: 'plex-1', ref: 'r1', source: 'library' })}`])
    expect(b.attributes('aria-pressed')).toBe('true')
    await b.trigger('click')
    await flushPromises()
    expect(writes[1]).toBe('remove:film:tmdb:603')
    expect(b.attributes('aria-pressed')).toBe('false')
  })

  it('knows a title is on the list by any entry it is shown on', async () => {
    list = [entry({ titleKey: 'film:tmdb:5', sources: [{ instance: 'jf-1', ref: 'z' }] })]
    const w = mount(LibraryWatchButton, { props: { instance: 'plex-1', itemRef: 'r1', also: [{ instance: 'jf-1', ref: 'z' }], bare: true }, global: { plugins: [i18nFor('en')] } })
    await flushPromises()
    expect(w.get('button').attributes('aria-pressed')).toBe('true')
    expect(w.get('button').attributes('aria-label')).toBe('Forget')
  })

  it('says so and stays as it was when the list cannot be saved', async () => {
    failWrite = true
    const w = mount(LibraryWatchButton, { props: { instance: 'plex-1', itemRef: 'r1' }, global: { plugins: [i18nFor('en')] } })
    await flushPromises()
    await w.get('button').trigger('click')
    await flushPromises()
    expect(w.get('[role="alert"]').text()).toContain('Nothing was changed')
    expect(w.get('button').attributes('aria-pressed')).toBe('false')
  })

  it('offers a request only for a title no server has, with a preview that says a download starts elsewhere', async () => {
    seerr = { configured: true, available: true, states: { 'film:603': 'none', 'series:1399': 'processing' } }
    list = [
      entry({ titleKey: 'film:603', title: 'Matrix', ids: ['tmdb:603'] }),
      entry({ titleKey: 'series:1399', title: 'GoT', kind: 'series', ids: ['tmdb:1399'] }),
      entry({ titleKey: 'local:x', title: 'No id' }),
      entry({ titleKey: 'film:7', title: 'On server', ids: ['tmdb:7'], where: { instance: 'plex-1', ref: 'r' }, sources: [{ instance: 'plex-1', ref: 'r' }] }),
    ]
    const w = mount(LibraryWatchlist, { props: { instances }, global: { plugins: [i18nFor('en'), router] } })
    await flushPromises()
    expect(w.find('[data-testid="watch-request-film:603"]').exists()).toBe(true)
    expect(w.find('[data-testid="watch-request-series:1399"]').exists()).toBe(false)
    expect(w.find('[data-testid="watch-request-local:x"]').exists()).toBe(false)
    expect(w.find('[data-testid="watch-request-film:7"]').exists()).toBe(false)
    expect(w.get('[data-testid="watch-request-state-series:1399"]').text()).toBe('Requested, being fetched')

    await w.get('[data-testid="watch-request-film:603"]').trigger('click')
    await flushPromises()
    expect(writes).toEqual([expect.stringContaining('plan:')])
    expect(w.get('[data-testid="request-plan"]').text()).toContain('a download may start on another computer')
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])

    await w.get('[data-testid="confirm"]').trigger('click')
    await flushPromises()
    expect(writes).toContain('apply:p1')
    expect(w.get('[data-testid="request-notice"]').text()).toContain('Requested')
    expect(w.get('[data-testid="watch-request-state-film:603"]').text()).toBe('Requested, waiting for approval')
  })

  it('shows nothing of requests when no manager is set up', async () => {
    list = [entry({ titleKey: 'film:603', title: 'Matrix', ids: ['tmdb:603'] })]
    const w = mount(LibraryWatchlist, { props: { instances }, global: { plugins: [i18nFor('de'), router] } })
    await flushPromises()
    expect(w.find('[data-testid="watch-request-film:603"]').exists()).toBe(false)
    expect(w.find('[data-testid="watch-request-state-film:603"]').exists()).toBe(false)
  })
})

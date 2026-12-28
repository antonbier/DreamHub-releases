import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import { axeViolations } from '@/test/axe'
import LibraryRequests from './LibraryRequests.vue'
import type { LibraryRequestList, LibraryRequestRow } from '@/api/types'

const calls: string[] = []
let answer: LibraryRequestList
let failNext = false
let gate: Promise<void> | null = null
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    library: {
      requestList: async (page: number, filter: string) => {
        calls.push(`${page}:${filter}`)
        if (gate) await gate
        if (failNext) throw new Error('x')
        return answer
      },
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))

const row = (o: Partial<LibraryRequestRow>): LibraryRequestRow => ({ id: 1, kind: 'film', tmdb: 603, title: 'The Matrix', year: 1999, state: 'processing', at: 1700000000, ids: ['tmdb:603'], ...o })
const list = (items: LibraryRequestRow[], o: Partial<LibraryRequestList> = {}): LibraryRequestList => ({ configured: true, available: true, stale: false, page: 1, totalPages: 1, total: items.length, items, ...o })

function mountIt(locale: 'en' | 'de' | 'it' = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  return mount(LibraryRequests, { global: { plugins: [i18n], stubs: { PosterImage: true, RouterLink: { props: ['to'], template: '<a :href="typeof to === \'string\' ? to : to.path"><slot /></a>' } } } })
}

beforeEach(() => {
  calls.length = 0
  failNext = false
})

describe('LibraryRequests', () => {
  it('says in one sentence where each request stands, and links an arrived one', async () => {
    answer = list([
      row({ id: 1, state: 'available', library: { instance: 'plex-1', ref: 'm1' } }),
      row({ id: 2, kind: 'series', tmdb: 1399, title: 'Game of Thrones', state: 'declined', reason: 'Not now', seasons: [2, 3] }),
      row({ id: 3, tmdb: 77, title: undefined, state: 'waiting', viaDreamHub: true }),
    ])
    const w = mountIt()
    await flushPromises()
    expect(w.get('[data-testid="request-state-1"]').text()).toBe('Available now.')
    expect(w.get('[data-testid="request-state-2"]').text()).toBe('Declined: Not now')
    expect(w.get('[data-testid="request-2"]').text()).toContain('Seasons')
    expect(w.get('[data-testid="request-title-3"]').text()).toBe('Film no. 77')
    // A long title wraps to two lines instead of being cut (as the library's cards do).
    expect(w.get('[data-testid="request-title-3"]').classes()).toContain('line-clamp-2')
    expect(w.get('[data-testid="request-3"]').text()).toContain('through DreamHub')
    expect(w.get('[data-testid="request-open-1"]').attributes('href')).toBe('/library/film/plex-1/m1')
    expect(w.find('[data-testid="request-open-2"]').exists()).toBe(false)
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
  })

  it('asks for the DreamHub filter and for the next page', async () => {
    answer = list([row({})], { totalPages: 2 })
    const w = mountIt()
    await flushPromises()
    await w.get('[data-testid="requests-more"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="requests-filter"]').setValue(true)
    await flushPromises()
    expect(calls).toEqual(['1:all', '2:all', '1:dreamhub'])
  })

  // W36: a failed first page of a new filter must not leave the old position for "more".
  it('offers no next page after the first page of a changed filter failed', async () => {
    answer = list([row({})], { page: 1, totalPages: 3 })
    const w = mountIt()
    await flushPromises()
    answer = list([row({ id: 2 })], { page: 2, totalPages: 3 })
    await w.get('[data-testid="requests-more"]').trigger('click')
    await flushPromises()
    failNext = true
    await w.get('[data-testid="requests-filter"]').setValue(true)
    await flushPromises()
    expect(w.find('[data-testid="requests-failed"]').exists()).toBe(true)
    expect(w.find('[data-testid="requests-more"]').exists()).toBe(false)
    failNext = false
    answer = list([row({ id: 3 })], { page: 1, totalPages: 2 })
    await w.get('[data-testid="requests-refresh"]').trigger('click')
    await flushPromises()
    expect(calls.at(-1)).toBe('1:dreamhub')
    expect(w.find('[data-testid="requests-more"]').exists()).toBe(true)
  })

  it('keeps the last list and says so when the manager does not answer', async () => {
    answer = list([row({})], { available: false, stale: true })
    const w = mountIt()
    await flushPromises()
    expect(w.find('[data-testid="requests-stale"]').exists()).toBe(true)
    expect(w.findAll('[data-testid^="request-state-"]')).toHaveLength(1)
  })

  it('says so when the manager does not answer and nothing is kept, and when the load fails', async () => {
    answer = list([], { available: false })
    const w = mountIt()
    await flushPromises()
    expect(w.get('[data-testid="requests-off"]').text()).toContain('does not answer')
    failNext = true
    await w.get('[data-testid="requests-refresh"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="requests-failed"]').exists()).toBe(true)
  })

  it('is worded in German and Italian', async () => {
    answer = list([row({ state: 'available' })])
    for (const [loc, text] of [['de', 'Jetzt verfügbar.'], ['it', 'Ora disponibile.']] as const) {
      const w = mountIt(loc)
      await flushPromises()
      expect(w.get('[data-testid="request-state-1"]').text()).toBe(text)
    }
  })
})

describe('LibraryRequests filter change', () => {
  it('hides the old cards and shows a loading status until the new filter answers', async () => {
    answer = list([row({ id: 1 })])
    const w = mountIt()
    await flushPromises()
    expect(w.find('[data-testid="request-1"]').exists()).toBe(true)
    answer = list([])
    let open!: () => void
    gate = new Promise<void>((r) => (open = r))
    const input = w.get('[data-testid="requests-filter"]')
    await input.setValue(true)
    expect(w.find('[data-testid="request-1"]').exists()).toBe(false)
    expect(w.find('[data-testid="requests-loading"]').exists()).toBe(true)
    expect(w.find('[data-testid="requests-none"]').exists()).toBe(false)
    gate = null
    open()
    await flushPromises()
    expect(w.find('[data-testid="requests-loading"]').exists()).toBe(false)
    expect(w.find('[data-testid="requests-none"]').exists()).toBe(true)
  })
})

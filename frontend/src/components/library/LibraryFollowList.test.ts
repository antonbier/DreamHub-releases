import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import { axeViolations } from '@/test/axe'
import LibraryFollowList from './LibraryFollowList.vue'
import type { LibraryFollowView } from '@/api/types'

let follows: LibraryFollowView[] = []
let fail = false
let programme: { available: boolean; events: { timer?: string }[] } = { available: true, events: [] }
const asked: string[] = []
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    library: {
      follows: async () => (fail ? Promise.reject(new Error('x')) : { follows }),
      programme: async (_i: string, ref: string) => {
        asked.push(ref)
        return programme
      },
    },
  },
}))

const f = (over: Partial<LibraryFollowView> = {}): LibraryFollowView => ({
  titleKey: 'tvdb:1', instance: 'plex-1', ref: 's1', title: 'Dark', level: 'tell', createdAt: 1, updatedAt: 1, sources: [], notes: [], ...over,
})

async function mountList(props: Record<string, unknown> = {}, locale: 'en' | 'de' | 'it' = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)', component: { template: '<i/>' } }] })
  const w = mount(LibraryFollowList, { props, global: { plugins: [i18n, router], stubs: { Icon: true } } })
  await flushPromises()
  return w
}

describe('LibraryFollowList', () => {
  it('shows nothing on the Series page while nothing is followed', async () => {
    follows = []
    expect((await mountList()).find('[data-testid="follow-list"]').exists()).toBe(false)
  })

  it('lists a follow with its level, the daily mark and the notes, linking to the series page', async () => {
    follows = [f({ daily: true, notes: [{ code: 'unwatched', n: 3 }, { code: 'box_quiet', n: 4 }] }), f({ ref: 's2', titleKey: 'x', title: 'Soap', paused: true })]
    const w = await mountList()
    const a = w.get('[data-testid="follow-s1"]')
    expect(a.text()).toContain('Dark')
    expect(a.text()).toContain('Tell me · daily')
    expect(a.get('[data-testid="note-unwatched"]').text()).toBe('3 episodes not watched yet')
    expect(a.get('[data-testid="note-box_quiet"]').text()).toContain('No recording for 4 days')
    expect(a.get('a').attributes('href')).toBe('/library/series/plex-1/s1')
    expect(w.get('[data-testid="follow-s2"]').text()).toContain('Paused')
    expect(w.get('[data-testid="follow-s2"]').find('[data-testid^="note-"]').exists()).toBe(false)
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
  })

  it('says it follows nothing in the tile, and speaks German and Italian', async () => {
    follows = []
    expect((await mountList({ compact: true, showEmpty: true })).text()).toContain('You follow no series yet')
    follows = [f({ notes: [{ code: 'unwatched', n: 1 }] })]
    expect((await mountList({}, 'de')).get('[data-testid="note-unwatched"]').text()).toBe('1 Folge noch nicht gesehen')
    expect((await mountList({}, 'it')).get('[data-testid="note-unwatched"]').text()).toBe('1 episodio non ancora visto')
  })

  it('stays quiet when it cannot read, except in the tile', async () => {
    follows = []
    fail = true
    expect((await mountList()).text()).toBe('')
    expect((await mountList({ showEmpty: true })).text()).toContain('can’t be read')
    fail = false
  })

  it('at level Suggest says how many coming broadcasts have no timer; other levels are not asked', async () => {
    asked.length = 0
    programme = { available: true, events: [{}, { timer: 'planned' }, {}] }
    follows = [f({ level: 'suggest' }), f({ ref: 's2', titleKey: 'b', title: 'Soap', level: 'tell' }), f({ ref: 's3', titleKey: 'c', title: 'Old', level: 'suggest', paused: true })]
    const w = await mountList()
    expect(asked).toEqual(['s1'])
    expect(w.get('[data-testid="suggest-s1"]').text()).toContain('2 coming broadcasts without a timer')
    expect(w.find('[data-testid="suggest-s2"]').exists()).toBe(false)
    expect((await mountList({}, 'de')).get('[data-testid="suggest-s1"]').text()).toContain('2 kommende Sendungen ohne Timer')
    // The tile does not ask the box; a box that cannot be asked, or nothing coming, leaves the line out.
    asked.length = 0
    await mountList({ compact: true })
    expect(asked).toEqual([])
    programme = { available: false, events: [{}] }
    expect((await mountList()).find('[data-testid="suggest-s1"]').exists()).toBe(false)
    programme = { available: true, events: [{ timer: 'planned' }] }
    expect((await mountList()).find('[data-testid="suggest-s1"]').exists()).toBe(false)
  })
})

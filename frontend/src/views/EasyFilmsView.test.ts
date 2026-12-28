import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import EasyFilmsView from './EasyFilmsView.vue'
import { resetLibrary } from '@/composables/useLibrary'

const played: string[][] = []
const starred: unknown[][] = []
const asked: Record<string, unknown>[] = []
let online = true
let failLoad = false
let instances: { id: string; kind: string; online: boolean; name: string; slot: string; items: number }[] = []
let stored: { kind: string; key: string; title: string }[] = []

const row = (ref: string, title: string, extra: Record<string, unknown> = {}) => ({ instance: 'p1', ref, kind: 'film', title, ...extra })
const ALL = [row('1', 'Heat'), row('3', 'Zodiac', { year: 2007 }), row('4', 'Ätna')]
const fold = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    favourites: {
      list: async () => ({ favourites: [] }),
      set: async (...args: unknown[]) => void starred.push(args),
    },
    library: {
      instances: async () => ({ instances }),
      favourites: async () => ({ favourites: stored }),
      continue: async () => {
        if (failLoad) throw new Error('down')
        return {
          items: [
            { instance: 'p1', ref: '1', type: 'movie', title: 'Heat', viewOffset: 3600000, duration: 7200000 },
            { instance: 'p1', ref: 'e2', type: 'episode', title: 'Pilot', showRef: '77', showTitle: 'Dark', parentIndex: 1, index: 1 },
          ],
        }
      },
      items: async (q: Record<string, unknown>) => {
        asked.push(q)
        if (failLoad) throw new Error('down')
        const needle = fold(String(q.q ?? ''))
        const list = ALL.filter((r) => fold(r.title).includes(needle)).sort((a, b) => fold(a.title).localeCompare(fold(b.title)))
        return { items: list, total: list.length, meta: [] }
      },
      item: async (instance: string, ref: string) => ({ item: { instance, ref, type: ref === '99' ? 'show' : 'movie', title: 'Old film' }, meta: { online } }),
      play: async (instance: string, ref: string) => {
        played.push([instance, ref])
        return { playing: ref }
      },
    },
  },
}))

async function mountView() {
  resetLibrary()
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(EasyFilmsView, { global: { plugins: [i18n, pinia], stubs: { Icon: true, PosterImage: true } } })
  await flushPromises()
  return w
}

describe('Simple view: films (library hub)', () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    played.length = 0
    starred.length = 0
    asked.length = 0
    online = true
    failLoad = false
    stored = []
    instances = [{ id: 'p1', kind: 'plex', online: true, name: 'Plex', slot: 'plex', items: 3 }]
  })
  afterEach(() => vi.useRealTimers())

  it('shows what was left half-way and the next episode, then the films sorted', async () => {
    const w = await mountView()
    expect(w.text()).toContain('50% watched')
    expect(w.text()).toContain('Dark · S1E1')
    const titles = w.findAll('section')[1].findAll('li').map((l) => l.text())
    expect(titles[0]).toContain('Ätna')
    expect(titles.at(-1)).toContain('Zodiac')
  })

  it('plays a film on the TV with one tap, through the library hub', async () => {
    const w = await mountView()
    await w.find('button[aria-label="Play Zodiac on the TV"]').trigger('click')
    await flushPromises()
    expect(played).toEqual([['p1', '3']])
    expect(w.text()).toContain('“Zodiac” is starting on the TV.')
  })

  it('searches without regard to accents (the server folds them) and says when nothing matches', async () => {
    const w = await mountView()
    await w.find('input[type="search"]').setValue('atna')
    await vi.advanceTimersByTimeAsync(300)
    await flushPromises()
    expect(asked.at(-1)).toMatchObject({ tab: 'films', q: 'atna' })
    expect(w.text()).toContain('Ätna')
    expect(w.text()).not.toContain('Zodiac')
    await w.find('input[type="search"]').setValue('qqq')
    await vi.advanceTimersByTimeAsync(300)
    await flushPromises()
    expect(w.text()).toContain('No film matches “qqq”.')
  })

  it('says which kind of server is off, and when nothing could be loaded', async () => {
    instances = [{ id: 'p1', kind: 'plex', online: false, name: 'Plex', slot: 'plex', items: 3 }]
    expect((await mountView()).text()).toContain('The Plex server is off.')
    instances = [{ id: 'j1', kind: 'emby', online: false, name: 'Emby', slot: 'jellyfin', items: 3 }]
    expect((await mountView()).text()).toContain('The Jellyfin / Emby server is off.')
    failLoad = true
    expect((await mountView()).text()).toContain('The films could not be loaded.')
  })

  it('stars a film by "<instance>/<ref>" and a series by its show', async () => {
    const w = await mountView()
    await w.find('button[aria-label="Add Zodiac to the favourites"]').trigger('click')
    await flushPromises()
    await w.find('button[aria-label="Add Dark to the favourites"]').trigger('click')
    await flushPromises()
    expect(starred).toEqual([['library', 'p1/3', 'Zodiac', true], ['library', 'p1/77', 'Dark', true]])
  })

  it('puts a favourite film and the next episode of a favourite series on top', async () => {
    stored = [
      { kind: 'library', key: 'p1/3', title: 'Zodiac' },
      { kind: 'library', key: 'p1/77', title: 'Dark' },
      { kind: 'library', key: 'p1/99', title: 'Gone' },
    ]
    const w = await mountView()
    const section = w.find('section[aria-label="My favourites"]')
    expect(section.text()).toContain('Zodiac')
    expect(section.text()).toContain('Next: Dark · S1E1')
    expect(section.text()).toContain('No new episode right now.') // "Gone" is not a film and not a show in Continue
  })

  it('finds a favourite film that is not on the first page by reading it itself', async () => {
    stored = [{ kind: 'library', key: 'p1/900', title: 'Old film' }]
    const w = await mountView()
    expect(w.find('section[aria-label="My favourites"]').find('button[aria-label="Play Old film on the TV"]').exists()).toBe(true)
  })

  it('says no server is set up instead of offering a retry', async () => {
    instances = []
    const w = await mountView()
    expect(w.text()).toContain(en.easy.films.notSetUp)
    expect(w.text()).not.toContain(en.easy.films.failed)
    expect(w.find('button.btn-secondary').exists()).toBe(false)
  })
})

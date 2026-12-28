import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import { axeViolations } from '@/test/axe'
import { resetLibrary } from '@/composables/useLibrary'
import { resetWatchlist } from '@/composables/useWatchlist'
import LibraryBoxView from './LibraryBoxView.vue'
import type { LibraryBoxPage } from '@/api/types'

let data: LibraryBoxPage
let missing = false
const calls: string[] = []
let otherBoxes = true
let otherBoxList: unknown[] | null = null
const pageBoxes: string[] = []

// Held-back and failing answers by recording ref (W32).
const boxGates: Record<string, Promise<void> | undefined> = {}
const boxFails = new Set<string>()

vi.mock('@/api/client', () => {
  class ApiError extends Error {
    status = 404
  }
  return {
    ApiError,
    api: {
      library: {
        boxes: async () => ({ boxes: otherBoxList ?? (otherBoxes ? [{ id: 'attic', name: 'Attic', instance: 'box-attic', shown: true, selected: false, online: true, full: false, entries: 1, recordings: 1, unmatched: 0 }] : []) }),
        boxSeen: async (path: string, seen: boolean, box?: string) => {
          calls.push(`seen:${path}:${seen}:${box ?? ''}`)
          return { path, seen }
        },
        boxPage: async (ref: string, box?: string) => {
          pageBoxes.push(box ?? '')
          await boxGates[ref]
          if (boxFails.has(ref)) throw new Error('503')
          if (ref === 'a') return { ...data, item: { ...data.item, ref: 'a', title: 'Winterhafen' } }
          if (ref === 'b') return { ...data, item: { ...data.item, ref: 'b', title: 'Sommerhafen' }, also: [] }
          if (missing) throw new ApiError('x')
          return data
        },
        watchlist: async () => ({ watchlist: [] }),
        image: async () => new Blob(),
        favourites: async () => ({ favourites: [] }),
      },
      media: {
        playOnTv: async (path: string) => {
          calls.push(`play:${path}`)
          return { playing: 'x' }
        },
      },
    },
  }
})
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))

async function mountView(locale: 'en' | 'de' | 'it' = 'en', address = '/library/box/rec-1') {
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/library', component: { template: '<i/>' } }, { path: '/media', component: { template: '<i/>' } }, { path: '/library/box/:ref', component: LibraryBoxView }] })
  await router.push(address)
  const w = mount(LibraryBoxView, { global: { plugins: [i18n, pinia, router], stubs: { Icon: true } } })
  await flushPromises()
  ;(w as unknown as { router: typeof router }).router = router
  return w
}

beforeEach(() => {
  for (const k of Object.keys(boxGates)) delete boxGates[k]
  boxFails.clear()
  resetLibrary()
  resetWatchlist()
  missing = false
  otherBoxList = null
  calls.length = 0
  data = {
    box: 'main',
    item: { instance: 'box-main', ref: 'rec-1', kind: 'series', title: 'Tatort', box: { certainty: 'probable', folder: '/media/hdd/movie/', files: 3 } } as LibraryBoxPage['item'],
    also: [{ instance: 'plex-1', ref: '9', kind: 'series', name: 'Plex Main' }],
    recordings: [
      { path: '/m/a.ts', title: 'Tatort: A', time: 1700000000, size: 1 << 30, season: 2, episode: 3, text: 'Staffel 2, Folge 3' },
      { path: '/m/b.ts', title: 'Tatort: B', time: 1690000000, size: 1 << 30, season: 1, episode: 1, started: 1200 },
      { path: '/m/c.ts', title: 'Tatort: C', time: 1680000000, size: 1 << 30 },
    ],
  }
})

describe('LibraryBoxView', () => {
  // W32: a late answer for the recording that was left must not replace, redirect or fail the current page.
  it('keeps the current recording page when the answer for the previous one arrives late', async () => {
    for (const fails of [false, true]) {
      let release: () => void = () => {}
      boxGates.a = new Promise<void>((r) => (release = r))
      if (fails) boxFails.add('a')
      const w = await mountView('en', '/library/box/a')
      const router = (w as unknown as { router: { push: (p: string) => Promise<unknown>; currentRoute: { value: { path: string } } } }).router
      await router.push('/library/box/b')
      await flushPromises()
      expect(w.text()).toContain('Sommerhafen')
      release()
      await flushPromises()
      expect(w.text()).toContain('Sommerhafen')
      expect(w.text()).not.toContain('Winterhafen')
      expect(router.currentRoute.value.path).toBe('/library/box/b') // no redirect for the old page's server link
      w.unmount()
    }
  })

  it('opens on the series: seasons in order, loose recordings last, folded', async () => {
    const w = await mountView()
    const seasons = w.findAll('[data-testid^="box-season-"]').map((s) => s.attributes('data-testid'))
    expect(seasons).toEqual(['box-season-1', 'box-season-2', 'box-season-0'])
    expect(w.get('[data-testid="box-season-1"]').attributes('open')).toBeUndefined()
    expect(w.text()).toContain('S02E03')
    expect(w.get('[data-testid="box-started"]').text()).toContain('20')
    expect(w.text()).toContain('Recordings without an episode number')
  })

  it('links to the recordings folder and to the server that has the title', async () => {
    const w = await mountView()
    expect(w.get('[data-testid="box-show-recordings"]').attributes('href')).toBe('/media?dir=/media/hdd/movie/')
    expect(w.get('[data-testid="box-also"]').find('a').attributes('href')).toBe('/library/series/plex-1/9')
  })

  it('opens the server page instead when a server has the same title', async () => {
    const pinia = createPinia()
    setActivePinia(pinia)
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en, de, it: it_ } })
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/library', component: { template: '<i/>' } }, { path: '/library/series/:i/:r', component: { template: '<i/>' } }, { path: '/library/box/:ref', component: LibraryBoxView }],
    })
    await router.push('/library/box/rec-1')
    mount(LibraryBoxView, { global: { plugins: [i18n, pinia, router], stubs: { Icon: true } } })
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/library/series/plex-1/9')
  })

  it('plays a recording on the TV', async () => {
    const w = await mountView()
    await w.get('[data-testid="box-play"]').trigger('click')
    await flushPromises()
    expect(calls).toEqual(['play:/m/b.ts'])
    expect(w.text()).toContain('is playing on the TV')
  })

  it('marks a recording as seen', async () => {
    const w = await mountView()
    await w.get('[data-testid="box-seen-toggle"]').trigger('click')
    await flushPromises()
    expect(calls).toEqual(['seen:/m/b.ts:true:'])
    expect(w.find('[data-testid="box-seen"]').exists()).toBe(true)
  })

  it('shows a film with its copies', async () => {
    data.item = { ...data.item, kind: 'film', title: 'Fabled' }
    data.recordings = [{ path: '/m/f.ts', title: 'Fabled', time: 1700000000, size: 2 << 30, duration: 5400 }]
    const w = await mountView()
    expect(w.find('[data-testid="box-copies"]').exists()).toBe(true)
    expect(w.find('[data-testid="box-seasons"]').exists()).toBe(false)
  })

  it('says so when the title is gone, in de and it too', async () => {
    missing = true
    for (const l of ['en', 'de', 'it'] as const) {
      const w = await mountView(l)
      expect(w.find('[role="alert"]').exists()).toBe(true)
    }
  })

  it('has no accessibility violations', async () => {
    const w = await mountView('de')
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
  })

  it('asks the other box for its recording (?box=), keeps the mark on that box and offers no play on this box’s TV', async () => {
    calls.length = 0
    pageBoxes.length = 0
    data.also = []
    const w = await mountView('en', '/library/box/rec-1?box=attic')
    expect(pageBoxes).toEqual(['attic'])
    expect(w.find('[data-testid="box-other-note"]').text()).toContain('Attic')
    expect(w.find('[data-testid="box-play"]').exists()).toBe(false)
    expect(w.find('[data-testid="box-play-web"]').exists()).toBe(false)
    expect(w.find('[data-testid="box-open-on-box"]').attributes('href')).toBe('/b/attic/media')
    await w.find('[data-testid="box-seen-toggle"]').trigger('click')
    await flushPromises()
    expect(calls.some((c) => c.startsWith('seen:') && c.endsWith(':attic'))).toBe(true)
  })

  it('does not name a box for a recording of the selected box', async () => {
    pageBoxes.length = 0
    data.also = []
    const w = await mountView()
    expect(pageBoxes).toEqual([''])
    expect(w.find('[data-testid="box-other-note"]').exists()).toBe(false)
    expect(w.find('[data-testid="box-play"]').exists()).toBe(true)
  })

  it('treats the selected box named in the address as no other box (a copied link keeps play)', async () => {
    otherBoxList = [{ id: 'main', name: 'Living room', instance: 'box-main', shown: true, selected: true, online: true, full: true, entries: 1, recordings: 1, unmatched: 0 }]
    pageBoxes.length = 0
    data.also = []
    const w = await mountView('en', '/library/box/rec-1?box=main')
    expect(pageBoxes).toEqual([''])
    expect(w.find('[data-testid="box-other-note"]').exists()).toBe(false)
    expect(w.find('[data-testid="box-play"]').exists()).toBe(true)
  })

  it('shows no date for a recording whose time the box does not know (0 or -1)', async () => {
    data.also = []
    data.recordings = data.recordings.map((r) => ({ ...r, time: -1 }))
    const w = await mountView()
    expect(w.text()).not.toMatch(/1970|1969|Jan/)
  })
})

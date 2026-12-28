import { resetWatchlist } from '@/composables/useWatchlist'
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
import LibraryFilmView from './LibraryFilmView.vue'
import type { LibraryFilm, LibraryInstance, Plan } from '@/api/types'

let film: LibraryFilm
let online = true
let preference = 'auto'
let members: unknown[] = []
let watched: unknown[] = []
let favourites: { kind: string; key: string; title: string }[] = []
const calls: string[] = []
// Titles by ref and held-back answers, for the late-response cases (W32).
const titles: Record<string, string> = {}
const itemGates: Record<string, Promise<void> | undefined> = {}
const itemFails = new Set<string>()

const plan: Plan = { id: 'p1', action: 'library.watched', createdAt: '', expiresAt: '', warnings: [], changes: [{ type: 'library.watched', before: { watched: false }, after: { title: 'Heat', server: 'Plex Main', watched: true } }] }

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    library: {
      link: async () => ({ url: 'http://plex.local:32400', machineId: 'abc' }),
      instances: async () => ({ instances: [plex] }),
      item: async (_i: string, ref: string) => {
        await itemGates[ref]
        if (itemFails.has(ref)) throw new Error('503')
        return { item: titles[ref] ? { ...film, ref, title: titles[ref] } : film, meta: { online, syncedAt: online ? undefined : 1700000000 } }
      },
      watchedPlan: async (_i: string, _r: string, w: boolean) => {
        calls.push(`plan:${w}`)
        return { plan }
      },
      play: async (_i: string, _r: string, c: unknown) => {
        calls.push(`play:${JSON.stringify(c)}`)
        return { playing: 'Heat' }
      },
      sources: async () => ({ sources: members, corrected: false }),
      watchedAllPlan: async (_i: string, _r: string, w: boolean) => {
        calls.push(`planAll:${w}`)
        return {
          plan: {
            ...plan,
            changes: [
              { type: 'library.watched', before: {}, after: { title: 'Heat', server: 'Plex Main', watched: w } },
              { type: 'library.watched', before: {}, after: { title: 'Heat', server: 'Jelly', watched: w } },
              { type: 'library.watched.skipped', before: { server: 'Emby Cellar', reason: 'offline' } },
            ],
          },
        }
      },
      favourites: async () => ({ favourites }),
      watchlist: async () => ({ watchlist: watched }),
      watchAdd: async (b: { instance?: string; ref?: string }) => {
        calls.push(`watch:${b.instance}/${b.ref}`)
        const entry = { titleKey: 'film:tmdb:1', kind: 'film', title: 'x', createdAt: 1, sources: [{ instance: b.instance, ref: b.ref }] }
        watched = [entry]
        return { entry }
      },
      watchRemove: async () => {
        watched = []
        return { removed: 'k' }
      },
      image: async () => new Blob(),
    },
    plans: {
      apply: async (id: string) => {
        calls.push(`apply:${id}`)
        film = { ...film, watched: true, viewCount: 1 }
        return { planId: id, action: 'library.watched' }
      },
    },
    settings: { get: async () => ({ sections: [{ id: 'library', label: '', tab: 'library', fields: [{ key: 'library.sourcePreference', value: preference }] }] }) },
    favourites: {
      set: async (_k: string, key: string, _t: string, on: boolean) => {
        calls.push(`fav:${key}:${on}`)
      },
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))

const plex: LibraryInstance = { id: 'plex-1', slot: 'plex', kind: 'plex', name: 'Plex Main', online: true, playOnBox: true, items: 10 }

async function mountView(locale: 'en' | 'de' | 'it' = 'en', url = '/library/film/plex-1/42') {
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/library', component: { template: '<i/>' } }, { path: '/library/film/:instance/:ref', component: LibraryFilmView }] })
  await router.push(url)
  const w = mount(LibraryFilmView, { global: { plugins: [i18n, pinia, router], stubs: { Icon: true } } })
  await flushPromises()
  ;(w as unknown as { router: typeof router }).router = router
  return w
}

beforeEach(() => {
  for (const k of Object.keys(titles)) delete titles[k]
  for (const k of Object.keys(itemGates)) delete itemGates[k]
  itemFails.clear()
  resetLibrary()
  online = true
  preference = 'auto'
  favourites = []
  watched = []
  resetWatchlist()
  members = []
  calls.length = 0
  film = {
    instance: 'plex-1', ref: '42', type: 'movie', title: 'Heat', year: 1995, summary: 'A crew and a cop.', genres: ['Crime', 'Thriller'], rating: 8.3, duration: 170 * 60000,
    versions: [{ ID: 'v1', Container: 'mkv', VideoCodec: 'h264', AudioCodec: 'ac3', AudioChannels: 6, Resolution: '1080', Parts: [{ Ref: 'p1', Size: 8_000_000_000 }] }],
    backdrop: { Kind: 'backdrop', Ref: 'b' }, poster: { Kind: 'poster', Ref: 'p' },
  }
})

describe('LibraryFilmView — several servers', () => {
  // W32: a late answer for the film that was left must not replace the film on screen.
  it('keeps the current film when the answer for the previous one arrives late', async () => {
    titles.a = 'Winterhafen'
    titles.b = 'Sommerhafen'
    let release: () => void = () => {}
    itemGates.a = new Promise<void>((r) => (release = r))
    const w = await mountView('en', '/library/film/plex-1/a')
    const router = (w as unknown as { router: { push: (p: string) => Promise<unknown> } }).router
    await router.push('/library/film/plex-1/b')
    await flushPromises()
    expect(w.text()).toContain('Sommerhafen')
    release()
    await flushPromises()
    expect(w.text()).toContain('Sommerhafen')
    expect(w.text()).not.toContain('Winterhafen')
  })

  it('does not show the failure of the previous film on the current one', async () => {
    titles.a = 'Winterhafen'
    titles.b = 'Sommerhafen'
    let release: () => void = () => {}
    itemGates.a = new Promise<void>((r) => (release = r))
    itemFails.add('a')
    const w = await mountView('en', '/library/film/plex-1/a')
    const router = (w as unknown as { router: { push: (p: string) => Promise<unknown> } }).router
    await router.push('/library/film/plex-1/b')
    await flushPromises()
    release()
    await flushPromises()
    expect(w.text()).toContain('Sommerhafen')
    expect(w.find('[role="alert"]').exists()).toBe(false)
  })

  const two = () => [
    { instance: 'plex-1', ref: '42', kind: 'film', title: 'Heat', viewOffset: 0 },
    { instance: 'jf-1', ref: 'x', kind: 'film', title: 'Heat', viewOffset: 40 * 60000 },
  ]

  it('offers watched on all only with another server, names every server and the skipped one, and writes nothing before the confirm', async () => {
    let w = await mountView()
    expect(w.find('[data-testid="film-watched-all"]').exists()).toBe(false)
    members = two()
    w = await mountView()
    expect(w.get('[data-testid="film-watched-all"]').text()).toBe('Mark as watched on all 2 servers')
    await w.get('[data-testid="film-watched-all"]').trigger('click')
    await flushPromises()
    expect(calls).toEqual(['planAll:true'])
    const prev = w.get('[data-testid="film-plan"]').text()
    expect(prev).toContain('Plex Main')
    expect(prev).toContain('Jelly')
    expect(w.get('[data-testid="film-plan-skipped"]').text()).toBe('Emby Cellar – skipped: not reachable, nothing is queued')
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
  })

  it('offers the position another server has, never jumping silently', async () => {
    members = two()
    const w = await mountView()
    expect(w.get('[data-testid="film-offer"]').text()).toContain('stopped at minute 40')
    expect(calls).toEqual([])
    await w.get('[data-testid="film-offer-there"]').trigger('click')
    await flushPromises()
    expect(calls).toContain(`play:${JSON.stringify({ media: 0, part: 0, start: 40 * 60000 })}`)
    await w.get('[data-testid="film-offer-start"]').trigger('click')
    await flushPromises()
    expect(calls).toContain('play:{"media":0,"part":0,"start":0}')
  })

  it('makes no offer when this copy is not behind', async () => {
    members = [{ instance: 'plex-1', ref: '42', kind: 'film', title: 'Heat', viewOffset: 0 }, { instance: 'jf-1', ref: 'x', kind: 'film', title: 'Heat', viewOffset: 60000 }]
    const w = await mountView()
    expect(w.find('[data-testid="film-offer"]').exists()).toBe(false)
  })
})

describe('LibraryFilmView', () => {
  it('shows the header facts and, under it, Available on with quality and size', async () => {
    const w = await mountView()
    expect(w.find('h1').text()).toBe('Heat')
    expect(w.get('[data-testid="film-facts"]').text()).toContain('1995')
    expect(w.get('[data-testid="film-facts"]').text()).toContain('170 min')
    expect(w.get('[data-testid="film-facts"]').text()).toContain('8.3')
    const row = w.get('[data-testid="film-available"]').text()
    expect(row).toContain('Plex Main')
    expect(row).toContain('MKV · H.264 1080p · AC3 5.1')
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
  })

  it('puts the TV first by default and the server page first when the preference says so', async () => {
    let w = await mountView()
    const order = () => w.findAll('[data-testid^="film-play-"]').filter((b) => b.attributes('data-testid') !== 'film-play-web').map((b) => b.attributes('data-testid'))
    expect(order()).toEqual(['film-play-tv', 'film-play-server'])
    expect(w.get('[data-testid="film-play-tv"]').classes()).toContain('btn-primary')
    preference = 'server_first'
    w = await mountView()
    expect(order()).toEqual(['film-play-server', 'film-play-tv'])
    expect(w.get('[data-testid="film-play-server"]').classes()).toContain('btn-primary')
  })

  it('explains which way comes first only when there are two ways', async () => {
    let w = await mountView()
    expect(w.find('[data-testid="source-hint"]').exists()).toBe(true)
    w.unmount()
    plex.playOnBox = false
    try {
      w = await mountView()
      expect(w.find('[data-testid="film-play-tv"]').exists()).toBe(false)
      expect(w.find('[data-testid="source-hint"]').exists()).toBe(false)
      w.unmount()
    } finally {
      plex.playOnBox = true
    }
  })

  it('plays on the box with the chosen version and part', async () => {
    const w = await mountView()
    await w.get('[data-testid="film-play-tv"]').trigger('click')
    await flushPromises()
    expect(calls).toContain('play:{"media":0,"part":0}')
    expect(w.text()).toContain('Now playing on the TV: Heat')
  })

  it('writes nothing before the preview is confirmed, names the server, then applies', async () => {
    const w = await mountView()
    await w.get('[data-testid="film-watched"]').trigger('click')
    await flushPromises()
    expect(calls).toEqual(['plan:true'])
    const prev = w.get('[data-testid="film-plan"]').text()
    expect(prev).toContain('marked as watched on Plex Main')
    expect(prev).toContain('nothing changed yet')
    const confirm = w.findAll('[data-testid="film-plan"] button').find((b) => b.text() === 'Mark it')!
    await confirm.trigger('click')
    await flushPromises()
    expect(calls).toEqual(['plan:true', 'apply:p1'])
    expect(w.find('[data-testid="film-plan"]').exists()).toBe(false)
    expect(w.text()).toContain('Watched')
    expect(w.get('[data-testid="film-watched"]').text()).toBe('Mark as not watched')
  })

  it('cancelling the preview changes nothing', async () => {
    const w = await mountView()
    await w.get('[data-testid="film-watched"]').trigger('click')
    await flushPromises()
    await w.findAll('[data-testid="film-plan"] button').find((b) => b.text() === 'Cancel')!.trigger('click')
    expect(calls).toEqual(['plan:true'])
    expect(w.find('[data-testid="film-plan"]').exists()).toBe(false)
  })

  it('has one heart: it remembers the title and keeps the favourite in step', async () => {
    const w = await mountView()
    expect(w.find('[data-testid="film-favourite"]').exists()).toBe(false)
    expect(w.get('[data-testid="watch-button"]').attributes('aria-pressed')).toBe('false')
    await w.get('[data-testid="watch-button"]').trigger('click')
    await flushPromises()
    expect(calls).toContain('fav:plex-1/42:true')
    expect(w.get('[data-testid="watch-button"]').attributes('aria-pressed')).toBe('true')
  })

  it('puts a favourite that was never remembered on the list when the page opens', async () => {
    favourites = [{ kind: 'library', key: 'plex-1/42', title: 'Heat' }]
    const w = await mountView()
    await flushPromises()
    expect(calls).toContain('watch:plex-1/42')
    expect(w.get('[data-testid="watch-button"]').attributes('aria-pressed')).toBe('true')
  })

  it('says the server is off, shows the copy as of its time and turns play and mark off', async () => {
    online = false
    const w = await mountView()
    expect(w.get('[data-testid="film-offline"]').text()).toContain('Plex Main is unavailable')
    expect(w.get('[data-testid="film-offline"]').text()).toContain('information from')
    expect((w.get('[data-testid="film-play-tv"]').element as HTMLButtonElement).disabled).toBe(true)
    expect((w.get('[data-testid="film-watched"]').element as HTMLButtonElement).disabled).toBe(true)
    expect(w.get('[data-testid="film-play-server"]').attributes('aria-disabled')).toBe('true')
  })

  it.each(['de', 'it'] as const)('reads in %s', async (l) => {
    const w = await mountView(l)
    expect(w.get('[data-testid="film-available"]').text()).toContain(l === 'de' ? 'Verfügbar auf' : 'Disponibile su')
  })
})

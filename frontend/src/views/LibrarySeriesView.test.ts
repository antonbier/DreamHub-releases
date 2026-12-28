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
import LibrarySeriesView from './LibrarySeriesView.vue'
import type { LibraryEpisodePresence, LibraryFollow, LibraryFilm, LibraryInstance, Plan } from '@/api/types'

let online = true
let preference = 'auto'
let watched: unknown[] = []
let favourites: { kind: string; key: string; title: string }[] = []
let seasons: LibraryFilm[]
let episodes: Record<string, LibraryFilm[]>
let presence: LibraryEpisodePresence
let followed: LibraryFollow | null = null
let onDeck: { instance: string; ref: string; type: string; title: string; showRef?: string; seasonRef?: string }[] = []
const calls: string[] = []

const base = { instance: 'plex-1' }
const show: LibraryFilm = { ...base, ref: 'show1', type: 'show', title: 'Dark', year: 2017, summary: 'A town and its time.', genres: ['Drama'], leafCount: 4, viewedLeafCount: 2, poster: { Kind: 'poster', Ref: 'p' } }
const ep = (ref: string, season: number, index: number, extra: Partial<LibraryFilm> = {}): LibraryFilm => ({ ...base, ref, type: 'episode', title: `Episode ${ref}`, seasonRef: `s${season}`, showRef: 'show1', parentIndex: season, index, duration: 50 * 60000, aired: '2017-12-01', ...extra })
const plan: Plan = { id: 'p1', action: 'library.watched', createdAt: '', expiresAt: '', warnings: [], changes: [{ type: 'library.watched', before: { watched: false }, after: { watched: true } }] }

// Held-back and failing answers, other shows by ref (W32).
const showGates: Record<string, Promise<void> | undefined> = {}
const showFails = new Set<string>()
const otherShows: Record<string, string> = {}
const childFails = new Set<string>() // seasons whose episode read fails (W37)

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    library: {
      episodePresence: async () => presence,
      sources: async (_i: string, r: string) => {
        calls.push(`sources:${r}`)
        return { corrected: false, sources: [] }
      },
      continue: async () => ({ items: onDeck }),
      follow: async () => ({ follow: followed, levels: ['remember', 'tell', 'suggest'] }),
      setFollow: async (_i: string, _r: string, body: { level: string; daily: boolean; paused: boolean }) => {
        calls.push(`follow:${body.level}:${body.daily}:${body.paused}`)
        followed = { titleKey: 'tvdb:1', instance: 'plex-1', ref: 'show1', title: 'Dark', createdAt: 1, updatedAt: 1, recordBox: 'main', ...body } as LibraryFollow
        return { follow: followed }
      },
      stopFollow: async () => {
        calls.push('unfollow')
        followed = null
        return { follow: null }
      },
      link: async () => ({ url: 'http://plex.local:32400', machineId: 'abc' }),
      instances: async () => ({ instances: [plex] }),
      item: async (_i: string, ref: string) => {
        await showGates[ref]
        if (showFails.has(ref)) throw new Error('503')
        if (otherShows[ref]) return { item: { ...show, ref, title: otherShows[ref] }, meta: { online: true } }
        const e = Object.values(episodes).flat().find((x) => x.ref === ref)
        if (e) return { item: e, meta: { online: true } }
        if (ref === 'show1') return { item: show, meta: { online, syncedAt: online ? undefined : 1700000000 } }
        throw Object.assign(new Error('nope'), { status: 404 })
      },
      children: async (_i: string, ref: string) => {
        calls.push(`children:${ref}`)
        if (childFails.has(ref)) throw new Error('503')
        return { items: ref === 'show1' ? seasons : (episodes[ref] ?? []), meta: { online } }
      },
      boxSeen: async (path: string, seen: boolean) => {
        calls.push(`boxSeen:${path}:${seen}`)
        return { path, seen }
      },
      watchedPlan: async (_i: string, r: string, w: boolean) => {
        calls.push(`plan:${r}:${w}`)
        return { plan }
      },
      play: async (_i: string, r: string) => {
        calls.push(`play:${r}`)
        return { playing: 'Episode' }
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

async function mountView(ref = 'show1', locale: 'en' | 'de' | 'it' = 'en') {
  return mountAt(ref, locale)
}
async function mountAt(ref: string, locale: 'en' | 'de' | 'it') {
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/library', component: { template: '<i/>' } }, { path: '/library/series/:instance/:ref', component: LibrarySeriesView }] })
  await router.push(`/library/series/plex-1/${ref}`)
  const w = mount(LibrarySeriesView, { global: { plugins: [i18n, pinia, router], stubs: { Icon: true } } })
  await flushPromises()
  ;(w as unknown as { router: typeof router }).router = router
  return w
}

beforeEach(() => {
  for (const k of Object.keys(showGates)) delete showGates[k]
  for (const k of Object.keys(otherShows)) delete otherShows[k]
  showFails.clear()
  childFails.clear()
  resetLibrary()
  online = true
  preference = 'auto'
  favourites = []
  watched = []
  resetWatchlist()
  calls.length = 0
  followed = null
  onDeck = []
  presence = { servers: [{ instance: 'plex-1', name: 'Plex Main', kind: 'plex', status: 'ok' }], box: false, episodes: [] }
  seasons = [
    { ...base, ref: 's1', type: 'season', title: 'Season 1', index: 1, leafCount: 2, viewedLeafCount: 2, watched: true },
    { ...base, ref: 's2', type: 'season', title: 'Season 2', index: 2, leafCount: 2, viewedLeafCount: 0 },
  ]
  episodes = {
    s1: [ep('e11', 1, 1, { watched: true, viewCount: 1 }), ep('e12', 1, 2, { watched: true, viewCount: 1 })],
    s2: [ep('e21', 2, 1, { viewOffset: 20 * 60000 }), ep('e22', 2, 2)],
  }
})

describe('LibrarySeriesView', () => {
  // W40: the series overview does not talk about one episode.
  it('says the series has no description in neutral words, and the episode keeps its own text', async () => {
    const kept = show.summary
    show.summary = ''
    const w = await mountView()
    show.summary = kept
    expect(w.text()).toContain('No description available.')
    expect(w.text()).not.toContain('for this episode')
  })

  // W37: a failed episode read is not an empty season, and can be tried again.
  it('says the episodes could not be loaded, and loads them on retry', async () => {
    childFails.add('s2')
    const w = await mountView()
    expect(w.find('[data-testid="series-episodes-failed"]').exists()).toBe(true)
    expect(w.text()).not.toContain('Episode e21')
    childFails.clear()
    await w.get('[data-testid="series-episodes-retry"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="series-episodes-failed"]').exists()).toBe(false)
    expect(w.text()).toContain('Episode e21')
  })

  it('keeps the known episodes and says they are incomplete when the server read fails but the inventory has them', async () => {
    childFails.add('s2')
    presence = { ...presence, episodes: [{ season: 2, index: 1, title: 'Known', on: [{ instance: 'plex-1', ref: 'e21' }] }] } as typeof presence
    const w = await mountView()
    expect(w.find('[data-testid="series-episodes-failed"]').exists()).toBe(false)
    expect(w.find('[data-testid="series-episodes-incomplete"]').exists()).toBe(true)
    expect(w.text()).toContain('Known')
  })

  // W32: a late answer for the series that was left must not replace the series on screen.
  it('keeps the current series when the answer for the previous one arrives late, success or failure', async () => {
    for (const fails of [false, true]) {
      otherShows.a = 'Winterhafen'
      otherShows.b = 'Sommerhafen'
      let release: () => void = () => {}
      showGates.a = new Promise<void>((r) => (release = r))
      if (fails) showFails.add('a')
      const w = await mountView('a')
      const router = (w as unknown as { router: { push: (p: string) => Promise<unknown> } }).router
      await router.push('/library/series/plex-1/b')
      await flushPromises()
      expect(w.text()).toContain('Sommerhafen')
      release()
      await flushPromises()
      expect(w.text()).toContain('Sommerhafen')
      expect(w.text()).not.toContain('Winterhafen')
      expect(w.find('[role="alert"]').exists()).toBe(false)
      w.unmount()
    }
  })

  it('shows the facts, the season grid and opens on the first season with something to watch', async () => {
    const w = await mountView()
    expect(w.find('h1').text()).toBe('Dark')
    expect(w.get('[data-testid="series-facts"]').text()).toContain('2017')
    expect(w.get('[data-testid="series-facts"]').text()).toContain('2 seasons')
    expect(w.get('[data-testid="series-progress"]').text()).toBe('2 of 4 episodes watched')
    expect(w.get('[data-testid="season-1"]').text()).toContain('2 / 2')
    expect(w.get('[data-testid="season-2"]').attributes('aria-pressed')).toBe('true')
    expect(w.findAll('[data-testid^="episode-"]').filter((e) => /^episode-\d+$/.test(e.attributes('data-testid')!))).toHaveLength(2)
    expect(w.get('[data-testid="series-available"]').text()).toContain('Plex Main')
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
  })

  it('shows which server has each episode when the series is on two servers', async () => {
    presence = {
      servers: [
        { instance: 'plex-1', name: 'Plex Main', kind: 'plex', status: 'ok' },
        { instance: 'jf-1', name: 'Jelly', kind: 'jellyfin', status: 'ok' },
        { instance: 'emby-1', name: 'Emby', kind: 'emby', status: 'offline' },
      ],
      box: true,
      boxLoose: 2,
      episodes: [
        { season: 2, index: 1, on: [{ instance: 'plex-1', ref: 'e21' }, { instance: 'jf-1', ref: 'x1' }] },
        { season: 2, index: 2, on: [{ instance: 'plex-1', ref: 'e22' }] },
      ],
    }
    const w = await mountView()
    const states = (i: number) => w.get(`[data-testid="episode-boxes-${i}"]`).findAll('[data-state]').map((b) => b.attributes('data-state'))
    expect(states(1)).toEqual(['has', 'has', 'unknown'])
    expect(states(2)).toEqual(['has', 'missing', 'unknown'])
    expect(w.get('[data-testid="episode-boxes-2"]').text()).toContain('Jelly doesn’t have this episode')
    expect(w.get('[data-testid="episode-boxes-1"]').text()).toContain('Emby is currently unavailable')
    expect(w.get('[data-testid="series-box-loose"]').text()).toContain('2 recordings of the box have no episode number')
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
  })

  it('shows the box\'s episodes and seasons next to the server\'s: a season only the box has is a tile, and its episodes are listed', async () => {
    presence = {
      servers: [
        { instance: 'plex-1', name: 'Plex Main', kind: 'plex', status: 'ok' },
        { instance: 'box-main', name: '', kind: 'box', status: 'ok' },
      ],
      box: true,
      episodes: [
        { season: 2, index: 1, on: [{ instance: 'plex-1', ref: 'e21' }, { instance: 'box-main', ref: '/m/a.ts' }] },
        { season: 2, index: 5, title: 'Only on the box', on: [{ instance: 'box-main', ref: '/m/b.ts' }] },
        { season: 3, index: 1, title: 'Season three', on: [{ instance: 'box-main', ref: '/m/c.ts' }] },
      ],
    }
    const w = await mountView()
    // The header counts the tiles shown, the box's season three included (found on the box: "21 seasons" over 26 tiles).
    expect(w.get('[data-testid="series-facts"]').text()).toContain('3 seasons')
    // The progress line counts the episodes of the list (the box's included), not the server's total alone.
    expect(w.get('[data-testid="series-progress"]').text()).toMatch(/of 4 episodes watched/)
    expect(w.get('[data-testid="season-2"]').text()).toContain('B 2 episodes')
    expect(w.get('[data-testid="season-3"]').text()).toContain('B 1 episode')
    expect(w.get('[data-testid="season-3"]').text()).not.toContain('/')
    // The server's two episodes plus the one only the box has: the same row, the box's buttons.
    expect(w.find('[data-testid="episode-5"]').exists()).toBe(true)
    expect(w.get('[data-testid="episode-5"]').text()).toContain('Only on the box')
    expect(w.find('[data-testid="episode-play-5"]').exists()).toBe(true)
    expect(w.find('[data-testid="episode-mark-5"]').exists()).toBe(true)
    await w.get('[data-testid="season-3"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-testid="episode-1"]').text()).toContain('Season three')
    expect(w.find('[data-testid="series-mark-season"]').exists()).toBe(false)
  })

  it('plays the box\'s own recording on the TV even where the server has "play on the box" off, and hides the server\'s button then', async () => {
    plex.playOnBox = false
    try {
      presence = {
        servers: [
          { instance: 'plex-1', name: 'Plex Main', kind: 'plex', status: 'ok' },
          { instance: 'box-main', name: '', kind: 'box', status: 'ok' },
        ],
        box: true,
        episodes: [
          { season: 2, index: 1, on: [{ instance: 'plex-1', ref: 'e21' }] },
          { season: 2, index: 5, title: 'Only on the box', on: [{ instance: 'box-main', ref: '/m/b.ts' }] },
        ],
      }
      const w = await mountView()
      // The box's recording: offered and usable.
      const boxPlay = w.find('[data-testid="episode-play-5"]')
      expect(boxPlay.exists()).toBe(true)
      expect((boxPlay.element as HTMLButtonElement).disabled).toBe(false)
      // The server's copy: not offered at all (as on the film page), not a greyed-out button without a reason.
      expect(w.find('[data-testid="episode-play-1"]').exists()).toBe(false)
    } finally {
      plex.playOnBox = true
    }
  })

  it('filters the series from above the season tiles: the numbers count every season, the tiles and the list follow', async () => {
    presence = {
      servers: [
        { instance: 'plex-1', name: 'Plex Main', kind: 'plex', status: 'ok' },
        { instance: 'box-main', name: '', kind: 'box', status: 'ok' },
      ],
      box: true,
      episodes: [
        { season: 1, index: 1, title: 'One', on: [{ instance: 'plex-1', ref: 'e11', watched: true }, { instance: 'box-main', ref: '/m/1.ts' }] },
        { season: 1, index: 2, title: 'Two', on: [{ instance: 'plex-1', ref: 'e12', watched: true }] },
        { season: 2, index: 1, title: 'Three', on: [{ instance: 'plex-1', ref: 'e21' }, { instance: 'box-main', ref: '/m/3.ts' }] },
        { season: 2, index: 4, title: 'Four', on: [{ instance: 'box-main', ref: '/m/4.ts', watched: true }] },
        { season: 2, index: 5, title: 'Five', on: [{ instance: 'box-main', ref: '/m/5.ts' }] },
        { season: 3, index: 1, title: 'Six', on: [], missing: true, airDate: '2020-01-01' },
      ],
    }
    const w = await mountView()
    const count = (f: string) => Number(w.get(`[data-testid="episode-filter-${f}"]`).text().replace(/\D+/g, ''))
    const listed = () => w.findAll('[data-testid^="episode-"]').filter((e) => /^episode-\d+$/.test(e.attributes('data-testid')!)).map((e) => `${e.attributes('data-season')}/${e.attributes('data-testid')!.replace('episode-', '')}`)
    // The numbers count the whole series, whichever season is open (2: the first with something to watch).
    expect(count('all')).toBe(7) // the six above and the server's second episode of season 2
    expect(listed().join('|')).toBe('2/1|2/2|2/4|2/5')
    await w.get('[data-testid="episode-filter-unseen"]').trigger('click')
    expect(count('unseen')).toBe(3) // Three, Five and the server's second episode of season 2
    // The list stays in the chosen season; the tiles say how many of each season match.
    expect(listed().join('|')).toBe('2/1|2/2|2/5')
    expect(w.get('[data-testid="season-match-2"]').text()).toContain('3')
    expect(w.get('[data-testid="season-match-1"]').text()).toContain('0')
    expect(w.findAll('[data-testid="episode-scope"]')).toHaveLength(0)
    // On neither: season 2 has none, so the list moves to the season that has (3).
    await w.get('[data-testid="episode-filter-missing"]').trigger('click')
    await flushPromises()
    expect(listed().join('|')).toBe('3/1')
    // Picking another tile keeps the filter: season 1 has nothing that is on neither.
    await w.get('[data-testid="season-1"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="episode-none"]').exists()).toBe(true)
    // Only on the server: season 1 has Two, season 2 the server's second episode.
    await w.get('[data-testid="episode-filter-serverOnly"]').trigger('click')
    await flushPromises()
    expect(listed().join('|')).toBe('1/2')
    await w.get('[data-testid="season-2"]').trigger('click')
    await flushPromises()
    expect(listed().join('|')).toBe('2/2')
    await w.get('[data-testid="episode-filter-boxOnly"]').trigger('click')
    await flushPromises()
    expect(listed().join('|')).toBe('2/4|2/5')
    await w.get('[data-testid="episode-filter-all"]').trigger('click')
    await flushPromises()
    expect(listed().join('|')).toBe('2/1|2/2|2/4|2/5')
  })

  it('takes over what the box\'s own player kept: seen counts as seen, a stop part-way shows where', async () => {
    presence = {
      servers: [
        { instance: 'plex-1', name: 'Plex Main', kind: 'plex', status: 'ok' },
        { instance: 'box-main', name: '', kind: 'box', status: 'ok' },
      ],
      box: true,
      episodes: [
        { season: 2, index: 5, title: 'Five', on: [{ instance: 'box-main', ref: '/m/5.ts', watched: true }] },
        { season: 2, index: 6, title: 'Six', on: [{ instance: 'box-main', ref: '/m/6.ts', viewOffset: 20 * 60000 }] },
        { season: 2, index: 7, title: 'Seven', on: [{ instance: 'box-main', ref: '/m/7.ts' }] },
      ],
    }
    const w = await mountView()
    expect(w.get('[data-testid="episode-5"]').text()).toContain('Watched')
    expect(w.get('[data-testid="episode-6"]').text()).toContain('20')
    expect(w.get('[data-testid="episode-6"]').text()).not.toContain('Watched')
    expect(w.get('[data-testid="episode-7"]').text()).not.toContain('Watched')
    // Unseen anywhere: the two server episodes of season 2 that exist, Six and Seven.
    expect(w.get('[data-testid="season-unseen-2"]').text()).toContain('4 unseen')
  })

  it('marks a box recording as seen at once, and a server episode through the preview', async () => {
    presence = {
      servers: [
        { instance: 'plex-1', name: 'Plex Main', kind: 'plex', status: 'ok' },
        { instance: 'box-main', name: '', kind: 'box', status: 'ok' },
      ],
      box: true,
      episodes: [{ season: 2, index: 5, title: 'Five', on: [{ instance: 'box-main', ref: '/m/5.ts' }] }],
    }
    const w = await mountView()
    await w.get('[data-testid="episode-mark-5"]').trigger('click')
    await flushPromises()
    expect(calls).toContain('boxSeen:/m/5.ts:true')
    expect(w.get('[data-testid="episode-5"]').text()).toContain('Watched')
    // The details list every copy with its own buttons.
    await w.get('[data-testid="episode-open-5"]').trigger('click')
    expect(w.findAll('[data-testid="episode-copy"]')).toHaveLength(1)
  })

  it('shows the guide\'s episodes no server has, the gaps per season and where the list comes from', async () => {
    presence = {
      servers: [{ instance: 'plex-1', name: 'Plex Main', kind: 'plex', status: 'ok' }],
      box: false,
      episodes: [
        { season: 2, index: 1, on: [{ instance: 'plex-1', ref: 'e21' }], airDate: '2019-09-29' },
        { season: 2, index: 2, on: [{ instance: 'plex-1', ref: 'e22' }], airDate: '2019-10-06' },
        { season: 2, index: 3, on: [], title: 'Lost one', airDate: '2019-10-13', missing: true },
        { season: 2, index: 4, on: [], title: 'To come', airDate: '2099-01-01' },
        { season: 1, index: 9, on: [], title: 'Elsewhere', airDate: '2018-01-01', missing: true },
      ],
      chain: [
        { name: 'serienrecorder', status: 'no_list' },
        { name: 'tmdb', status: 'used' },
        { name: 'tvmaze', status: 'skipped' },
        { name: 'omdb', status: 'no_list' },
        { name: 'servers', status: 'used' },
      ],
      guide: 'tmdb',
      missing: 2,
      fresh: 1,
    }
    const w = await mountView()
    const rows = w.get('[data-testid="series-episode-list"]')
    expect(rows.text()).toContain('Lost one')
    expect(rows.get('[data-testid="guide-episode-3"]').text()).toContain('Aired but missing from all servers')
    expect(rows.get('[data-testid="guide-episode-4"]').text()).toContain('Not aired yet')
    expect(rows.text()).not.toContain('Elsewhere') // another season
    expect(w.get('[data-testid="season-gaps-2"]').text()).toBe('1 missing')
    expect(w.get('[data-testid="season-gaps-1"]').text()).toBe('1 missing')
    expect(w.get('[data-testid="series-gap-note"]').text()).toBe('2 episodes have aired but are missing from all servers and the box. One new episode from the past week is still missing from all servers and the box.')
    expect(w.get('[data-testid="series-chain"]').text()).toBe('Episode list from TMDB; the servers show which of them they have.')
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
  })

  it('says what a connection would add when no source gave a list, and is quiet for a daily series', async () => {
    presence = {
      servers: [{ instance: 'plex-1', name: 'Plex Main', kind: 'plex', status: 'ok' }],
      box: false,
      episodes: [],
      chain: [
        { name: 'serienrecorder', status: 'no_list' },
        { name: 'tmdb', status: 'not_connected' },
        { name: 'tvmaze', status: 'not_connected' },
        { name: 'omdb', status: 'no_list' },
        { name: 'servers', status: 'used' },
      ],
      guide: '',
    }
    let w = await mountView()
    expect(w.get('[data-testid="series-chain"]').text()).toContain('A TMDB key')
    expect(w.find('[data-testid="series-gap-note"]').exists()).toBe(false)
    expect(w.find('[data-testid="guide-episode-3"]').exists()).toBe(false)
    w.unmount()
    presence = { ...presence, daily: true }
    w = await mountView()
    expect(w.get('[data-testid="series-chain"]').text()).toContain('daily series has no season list')
  })

  it('follows a series, changes the level, and stops — saved at once, nothing else is called', async () => {
    const w = await mountView()
    expect(w.find('[data-testid="follow-level-tell"]').exists()).toBe(false)
    await w.get('[data-testid="follow-start"]').trigger('click')
    await flushPromises()
    expect(calls).toContain('follow:tell:false:false')
    expect((w.get('[data-testid="follow-level-tell"]').element as HTMLInputElement).checked).toBe(true)
    expect(w.get('[data-testid="follow-explain"]').text()).toContain('makes no changes')
    expect(w.find('[data-testid="follow-level-auto"]').exists()).toBe(false)
    await w.get('[data-testid="follow-level-suggest"]').setValue(true)
    await flushPromises()
    expect(calls).toContain('follow:suggest:false:false')
    await w.get('[data-testid="follow-daily"]').setValue(true)
    await flushPromises()
    expect(calls).toContain('follow:suggest:true:false')
    expect(calls.some((c) => c.startsWith('apply:') || c.startsWith('plan:'))).toBe(false)
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
    await w.get('[data-testid="follow-stop"]').trigger('click')
    await flushPromises()
    expect(calls).toContain('unfollow')
    expect(w.find('[data-testid="follow-start"]').exists()).toBe(true)
  })

  it('shows no boxes while the series is on one server only', async () => {
    const w = await mountView()
    expect(w.find('[data-testid="episode-boxes-1"]').exists()).toBe(false)
  })

  it('Continue plays the episode that was stopped halfway', async () => {
    const w = await mountView()
    const b = w.get('[data-testid="series-continue"]')
    expect(b.text()).toBe('Continue S02E01')
    await b.trigger('click')
    await flushPromises()
    expect(calls).toContain('play:e21')
    expect(w.text()).toContain('Now playing on the TV')
  })

  it("opens on the season of the series's Continue-watching episode, also a second viewing", async () => {
    // Season 1 has an unseen episode, but the server's on-deck episode is in season 2
    // and was seen once before (a second viewing stopped halfway).
    episodes.s1 = [ep('e11', 1, 1), ep('e12', 1, 2)]
    seasons[0] = { ...seasons[0], watched: false, viewedLeafCount: 0 }
    episodes.s2 = [ep('e21', 2, 1, { watched: true, viewCount: 1, viewOffset: 12 * 60000 }), ep('e22', 2, 2)]
    onDeck = [
      { instance: 'other', ref: 'e11', type: 'episode', title: 'x', showRef: 'show1', seasonRef: 's1' },
      { instance: 'plex-1', ref: 'e21', type: 'episode', title: 'Episode e21', showRef: 'show1', seasonRef: 's2' },
    ]
    const w = await mountView()
    expect(calls).toContain('children:s2')
    expect(w.get('[data-testid="series-continue"]').text()).toBe('Continue S02E01')
  })

  it('switching the season reads its episodes', async () => {
    const w = await mountView()
    await w.get('[data-testid="season-1"]').trigger('click')
    await flushPromises()
    expect(calls).toContain('children:s1')
    expect(w.get('[data-testid="episode-1"]').text()).toContain('Episode e11')
  })

  it('an episode address opens its series on that episode\'s season', async () => {
    const w = await mountView('e12')
    expect(w.get('h1').text()).toBe('Dark')
    expect(w.get('[data-testid="season-1"]').attributes('aria-pressed')).toBe('true')
    expect(w.get('[data-testid="episode-2"]').classes()).toContain('border-accent')
    // The servers of the series are asked for the series, not for the episode in the address.
    expect(calls.filter((c) => c.startsWith('sources:'))).toEqual(['sources:show1'])
  })

  it('marks a season only after the preview, naming the server', async () => {
    const w = await mountView()
    await w.get('[data-testid="series-mark-season"]').trigger('click')
    await flushPromises()
    expect(calls.filter((c) => c.startsWith('plan') || c.startsWith('apply'))).toEqual(['plan:s2:true'])
    const prev = w.get('[data-testid="series-plan"]').text()
    expect(prev).toContain('All 2 episodes of “Dark – Season 2” will be marked as watched on Plex Main')
    expect(prev).toContain('nothing changed yet')
    await w.findAll('[data-testid="series-plan"] button').find((b) => b.text() === 'Mark it')!.trigger('click')
    await flushPromises()
    expect(calls.filter((c) => c.startsWith('plan') || c.startsWith('apply'))).toEqual(['plan:s2:true', 'apply:p1'])
    expect(w.find('[data-testid="series-plan"]').exists()).toBe(false)
  })

  it('previews the whole series and one episode; cancel writes nothing', async () => {
    const w = await mountView()
    await w.get('[data-testid="series-mark-series"]').trigger('click')
    await flushPromises()
    expect(calls).toContain('plan:show1:true')
    await w.findAll('[data-testid="series-plan"] button').find((b) => b.text() === 'Cancel')!.trigger('click')
    await w.get('[data-testid="episode-mark-2"]').trigger('click')
    await flushPromises()
    expect(calls).toContain('plan:e22:true')
    expect(calls.some((c) => c.startsWith('apply'))).toBe(false)
  })

  it('has one heart: it remembers the series and keeps the favourite in step', async () => {
    const w = await mountView()
    expect(w.find('[data-testid="series-favourite"]').exists()).toBe(false)
    await w.get('[data-testid="watch-button"]').trigger('click')
    await flushPromises()
    expect(calls).toContain('fav:plex-1/show1:true')
    expect(w.get('[data-testid="watch-button"]').attributes('aria-pressed')).toBe('true')
  })

  it('says the server is off and turns play and mark off', async () => {
    online = false
    const w = await mountView()
    expect(w.get('[data-testid="series-offline"]').text()).toContain('information from')
    expect((w.get('[data-testid="series-continue"]').element as HTMLButtonElement).disabled).toBe(true)
    expect((w.get('[data-testid="series-mark-series"]').element as HTMLButtonElement).disabled).toBe(true)
    expect((w.get('[data-testid="episode-play-1"]').element as HTMLButtonElement).disabled).toBe(true)
  })

  it('a ref that is not a series is "missing"', async () => {
    const w = await mountView('nope')
    expect(w.text()).toContain('not in the library any more')
  })

  it.each(['de', 'it'] as const)('reads in %s', async (l) => {
    const w = await mountView('show1', l)
    expect(w.get('[data-testid="series-glance"]').text()).toContain(l === 'de' ? 'Auf einen Blick' : 'A colpo d’occhio')
  })
})

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import IptvFavouriteTiles from './IptvFavouriteTiles.vue'

let canControl = true
let favourites: { provider: string; channel: string; name: string; folderId: number }[] = []
let hidden: { kind: string; provider: string; key: string; name: string }[] = []
let failRead = false
// Holds the source list back until a test lets it go.
let readGate: Promise<void> | null = null
const play = vi.fn(async (..._a: unknown[]) => ({ played: 'x' }))
const guide = vi.fn(async (_t: string, ids: number[]) => ({ programmes: Object.fromEntries(ids.map((id) => [String(id), { now: { title: `Show ${id}`, start: Date.now() / 1000 - 60, end: Date.now() / 1000 + 600 } }])), loading: false, sources: 1 }))
const radioTitles = vi.fn(async (_t: string, ids: number[]) => ({ titles: ids.map((id) => ({ id, title: 'A song' })) }))

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    health: async () => ({}),
    netcast: {
      library: async () => ({ folders: [], favourites, recent: [], hidden, adultAllowed: false }),
      sources: async () => ({ available: true, installed: true, sources: [{ id: 's1', name: 'Pluto', state: 'ready', ref: 'netcast:s1', kind: 'netcast' }] }),
      read: async () => {
        if (readGate) await readGate
        if (failRead) throw new Error('no')
        return {
          token: 'tok',
          channels: [
            { id: 0, name: 'Erste', ref: 't:erste', host: 'h', scheme: 'http' },
            { id: 1, name: 'Radio Eins', ref: 't:radio', host: 'h', scheme: 'http', radio: true },
            { id: 2, name: 'Night', ref: 't:night', host: 'h', scheme: 'http', adult: true },
          ],
        }
      },
      guide: (t: string, ids: number[]) => guide(t, ids),
      radioTitles: (t: string, ids: number[]) => radioTitles(t, ids),
      play: (...a: unknown[]) => play(...a),
      logo: async () => new Blob(),
    },
  },
}))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => canControl }) }))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))
vi.mock('@/composables/usePlanError', () => ({ usePlanError: () => ({ planErrorMessage: () => 'E' }) }))

async function mountTiles() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(IptvFavouriteTiles, { global: { plugins: [i18n, createPinia()], stubs: { Icon: true, NetcastLogo: true, RouterLink: { props: ['to'], template: '<a :data-to="JSON.stringify(to)"><slot /></a>' } } } })
  await flushPromises()
  return w
}

describe('IptvFavouriteTiles', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    canControl = true
    failRead = false
    readGate = null
    hidden = []
    favourites = [
      { provider: 'netcast:s1', channel: 't:erste', name: 'Erste', folderId: 0 },
      { provider: 'netcast:s1', channel: 't:radio', name: 'Radio Eins', folderId: 0 },
      { provider: 'netcast:s1', channel: 't:night', name: 'Night', folderId: 0 },
    ]
  })

  it('shows the favourites as tiles with what is on and the song of a station, and leaves out adult channels', async () => {
    const w = await mountTiles()
    const tiles = w.findAll('[data-test="favourite-tiles"] > div')
    expect(tiles).toHaveLength(2)
    expect(w.text()).toContain('Show 0')
    expect(w.get('[data-test="radio-title"]').text()).toContain('A song')
    expect(guide).toHaveBeenCalledWith('tok', [0]) // the station has no programme line
    expect(radioTitles).toHaveBeenCalledWith('tok', [1])
  })

  it('plays on the TV with a tap, and says so', async () => {
    const w = await mountTiles()
    await w.get('button[aria-label="Play Erste on the TV"]').trigger('click')
    await flushPromises()
    expect(play).toHaveBeenCalledWith('tok', 0)
    expect(w.get('[role="status"]').text()).toContain('Playing “Erste” on the TV.')
  })

  it('only browses for a profile without the remote permission', async () => {
    canControl = false
    const w = await mountTiles()
    expect(w.find('button[aria-label="Play Erste on the TV"]').exists()).toBe(false)
    expect(w.text()).toContain('permission to use the remote control')
  })

  it('falls back to the plain links when no source can be opened, and leaves a hidden channel out', async () => {
    failRead = true
    const w = await mountTiles()
    expect(w.find('[data-test="favourite-tiles"]').exists()).toBe(false)
    expect(w.findAll('a').map((a) => a.attributes('data-to'))[0]).toBe('{"path":"/iptv","query":{"tab":"channels","q":"Erste"}}')
    failRead = false
    hidden = [{ kind: 'channel', provider: 'netcast:s1', key: 't:erste', name: 'Erste' }]
    const w2 = await mountTiles()
    expect(w2.findAll('[data-test="favourite-tiles"] > div')).toHaveLength(1)
  })

  it('says when there are no favourites, and has no accessibility violations', async () => {
    expect((await mountTiles()).find('[data-test="favourite-tiles"]').exists()).toBe(true)
    expect(await axeViolations((await mountTiles()).element)).toEqual([])
    favourites = []
    expect((await mountTiles()).text()).toContain('No favourites yet')
  })

  describe('background work', () => {
    afterEach(() => {
      vi.useRealTimers()
    })

    function mountPlain() {
      const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
      return mount(IptvFavouriteTiles, { global: { plugins: [i18n, createPinia()], stubs: { Icon: true, NetcastLogo: true, RouterLink: true } } })
    }

    // Report L01: leaving before the source list arrives must leave no timer
    // and no read behind, in whichever order the answer comes.
    it('starts no reads once it has been left, even when the source list answers late', async () => {
      vi.useFakeTimers()
      for (let i = 0; i < 3; i++) {
        let release!: () => void
        readGate = new Promise<void>((r) => (release = r))
        const w = mountPlain()
        await vi.advanceTimersByTimeAsync(0)
        w.unmount()
        release()
        await vi.advanceTimersByTimeAsync(0)
      }
      await vi.advanceTimersByTimeAsync(3 * 60_000)
      expect(guide).not.toHaveBeenCalled()
      expect(radioTitles).not.toHaveBeenCalled()
    })

    it('stops reading after it has been left, and reads once a minute while shown', async () => {
      vi.useFakeTimers()
      const w = mountPlain()
      await vi.advanceTimersByTimeAsync(0)
      expect(guide).toHaveBeenCalledTimes(1)
      await vi.advanceTimersByTimeAsync(3 * 60_000)
      expect(guide).toHaveBeenCalledTimes(4)
      w.unmount()
      await vi.advanceTimersByTimeAsync(3 * 60_000)
      expect(guide).toHaveBeenCalledTimes(4)
    })

    it('does not start a second refresh while one is still out', async () => {
      vi.useFakeTimers()
      let release!: () => void
      guide.mockImplementationOnce(() => new Promise((r) => (release = () => r({ programmes: {}, loading: false, sources: 1 }))))
      const w = mountPlain()
      await vi.advanceTimersByTimeAsync(3 * 60_000)
      expect(guide).toHaveBeenCalledTimes(1)
      release()
      await vi.advanceTimersByTimeAsync(60_000)
      expect(guide).toHaveBeenCalledTimes(2)
      w.unmount()
    })

    // Report L03
    it('does not keep a finished programme as the current one', async () => {
      vi.useFakeTimers()
      const t0 = Date.now() / 1000
      guide.mockImplementationOnce(async () => ({ programmes: { '0': { now: { title: 'Old show', start: t0 - 60, end: t0 + 600 } } }, loading: false, sources: 1 }))
      guide.mockImplementation(async () => ({ programmes: {}, loading: false, sources: 1 }))
      const w = mountPlain()
      await vi.advanceTimersByTimeAsync(0)
      expect(w.text()).toContain('Old show')
      await vi.advanceTimersByTimeAsync(11 * 60_000)
      expect(w.text()).not.toContain('Old show')
      w.unmount()
    })

    it('keeps the current programme when the guide answers that it is still loading', async () => {
      vi.useFakeTimers()
      const t0 = Date.now() / 1000
      guide.mockImplementationOnce(async () => ({ programmes: { '0': { now: { title: 'Old show', start: t0 - 60, end: t0 + 6000 } } }, loading: false, sources: 1 }))
      guide.mockImplementation(async () => ({ programmes: {}, loading: true, sources: 1 }))
      const w = mountPlain()
      await vi.advanceTimersByTimeAsync(0)
      await vi.advanceTimersByTimeAsync(2 * 60_000)
      expect(w.text()).toContain('Old show')
      w.unmount()
    })
  })
})

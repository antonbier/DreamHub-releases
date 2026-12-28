import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createPinia, setActivePinia } from 'pinia'
import { createRouter, createMemoryHistory } from 'vue-router'
import en from '@/locales/en.json'
import { useBoxesStore } from '@/stores/boxes'
import FeedsSheet from './FeedsSheet.vue'

const KEY = 'abcdefghijklmnopqrstuv'
let feeds: Record<string, unknown>[]
let ready: boolean
const calls: string[] = []
let lastInput: Record<string, unknown> = {}
let lanAddr = ''
let radioCount = 0
let boxWake = true
let refuseChange = false
let tunerPort: { port: number; listening: boolean; failed: boolean } | undefined
const RADIO_FAV = '1:7:2:0:0:0:0:0:0:0:FROM BOUQUET "userbouquet.favourites.radio" ORDER BY bouquet'
const RADIO_ALL = '1:7:2:0:0:0:0:0:0:0:(type == 2) || (type == 10) ORDER BY name'

vi.mock('@/api/client', () => {
  class ApiError extends Error {
    constructor(public status: number, public code: string, message: string) {
      super(message)
    }
  }
  return {
    ApiError,
    api: {
      boxes: { list: async () => ({ boxes: [], default: 'main' }) },
      health: async () => ({ address: '192.168.1.50:8765', lanAddress: lanAddr }),
      settings: { get: async () => ({ sections: [{ id: 'network', fields: [{ key: 'network.allowedHosts', value: '' }] }] }) },
      stream: {
        feeds: {
          list: async () => ({ feeds }),
          bouquetsOf: async () => ({ bouquets: [{ serviceReference: 'b1', serviceName: 'Favourites' }] }),
          radioBouquetsOf: async () => {
            calls.push('radio bouquets')
            return { bouquets: [{ serviceReference: RADIO_FAV, serviceName: 'Favourites (Radio)' }, { serviceReference: RADIO_ALL, serviceName: '' }], all: RADIO_ALL }
          },
          create: async (input: { name: string; boxes: unknown[] }) => {
            lastInput = input
            calls.push('create ' + JSON.stringify(input.boxes))
            const f = { id: 1, key: KEY, addressMode: 'auto', address: '', guideDays: 3, maxStreams: 0, enrich: false, createdAt: '', lastFetch: { playlist: {}, epg: {} }, ...input }
            feeds = [f]
            return f
          },
          change: async (_id: number, input: Record<string, unknown>) => {
            lastInput = input
            if (refuseChange) throw new ApiError(400, 'invalid_feed', 'another feed already has the tuner on its own port')
            return { ...feeds[0], ...input }
          },
          remove: async () => void calls.push('remove'),
          status: async () => ({ ready, channels: 212, radio: radioCount, withoutGuide: 9, skipped: 3, recordings: 37, series: 4, boxes: [{ box: 'main', name: 'Dreambox', ready, online: true, wake: boxWake }], tunerPort }),
        },
      },
    },
  }
})

function mountSheet(quick: { kind: 'here' | 'tv'; name: string; url: string }[] = []) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<i/>' } }] })
  return mount(FeedsSheet, { props: { quick }, global: { plugins: [i18n, router] } })
}

beforeEach(() => {
  lanAddr = ''
  setActivePinia(createPinia())
  const boxes = useBoxesStore()
  boxes.boxes = [{ id: 'main', name: 'Dreambox', color: '', full: true, online: true, allowed: true }]
  boxes.loaded = true
  feeds = []
  ready = true
  radioCount = 0
  boxWake = true
  refuseChange = false
  tunerPort = { port: 8767, listening: false, failed: false }
  calls.length = 0
})

describe('FeedsSheet', () => {
  it('sends how the streams go and says the relay signs in to the box', async () => {
    const w = mountSheet()
    await flushPromises()
    await w.find('[data-test="feeds-first"]').trigger('click')
    await w.find('[data-test="feeds-name"]').setValue('Shield')
    expect(w.text()).toContain('port 8001')
    await w.find('[data-test="feeds-via"]').setValue('relay')
    expect(w.text()).toContain('passes through DreamHub')
    await w.find('[data-test="feeds-form"]').trigger('submit')
    await flushPromises()
    expect(lastInput.streamVia).toBe('relay')
    expect(w.text()).toContain('also when the box asks for a login')
  })

  it('offers waking the box only for streams through DreamHub and says when a box cannot be woken', async () => {
    boxWake = false
    const w = mountSheet()
    await flushPromises()
    await w.find('[data-test="feeds-first"]').trigger('click')
    await w.find('[data-test="feeds-name"]').setValue('Shield')
    expect(w.find('[data-test="feeds-wake"]').exists()).toBe(false)
    await w.find('[data-test="feeds-via"]').setValue('relay')
    await w.find('[data-test="feeds-wake"]').setValue(true)
    expect(w.text()).toContain('Wake-on-LAN packet')
    await w.find('[data-test="feeds-form"]').trigger('submit')
    await flushPromises()
    expect(lastInput.wake).toBe(true)
    expect(w.find('[data-test="feeds-nowake"]').text()).toContain('Dreambox cannot be switched on')
  })

  it('offers the recordings for the Xtream login and counts them', async () => {
    const w = mountSheet()
    await flushPromises()
    await w.find('[data-test="feeds-first"]').trigger('click')
    await w.find('[data-test="feeds-name"]').setValue('Shield')
    await w.find('[data-test="feeds-recordings"]').setValue(true)
    expect(w.text()).toContain('Only for the Xtream login')
    await w.find('[data-test="feeds-form"]').trigger('submit')
    await flushPromises()
    expect(lastInput.recordings).toBe(true)
    // The count belongs to the Xtream login only: TiviMate (the default tab) does not show it.
    expect(w.find('[data-test="feeds-recordings-count"]').exists()).toBe(false)
    await w.find('[data-test="feeds-player-xtream"]').trigger('click')
    expect(w.find('[data-test="feeds-recordings-count"]').text()).toContain('37 recordings as films or episodes')
    expect(w.find('[data-test="feeds-recordings-count"]').text()).toContain('4 series')
  })

  it('adds radio only when asked, with the radio bouquets to choose from', async () => {
    radioCount = 4
    const w = mountSheet()
    await flushPromises()
    await w.find('[data-test="feeds-first"]').trigger('click')
    await w.find('[data-test="feeds-name"]').setValue('Shield')
    await w.find('[data-test="feeds-all-main"]').setValue(false)
    await flushPromises()
    expect(calls).not.toContain('radio bouquets')
    expect(w.find('[data-test="feeds-radio-main"]').exists()).toBe(false)
    await w.find('[data-test="feeds-radio"]').setValue(true)
    await flushPromises()
    const chips = w.findAll('[data-test="feeds-radio-main"]')
    expect(chips.map((c) => c.text())).toEqual(['Favourites (Radio)', 'All radio stations'])
    await chips[1].trigger('click')
    await w.find('[data-test="feeds-form"]').trigger('submit')
    await flushPromises()
    expect(lastInput.radio).toBe(true)
    expect(calls).toContain('create ' + JSON.stringify([{ box: 'main', bouquets: [RADIO_ALL] }]))
    expect(w.find('[data-test="feeds-preview"]').text()).toContain('including 4 radio stations')
  })

  // Kept, not dropped: an empty choice would mean every bouquet. The backend
  // ignores radio bouquets of a feed without radio.
  it('keeps a chosen radio bouquet when radio is switched off again', async () => {
    const w = mountSheet()
    await flushPromises()
    await w.find('[data-test="feeds-first"]').trigger('click')
    await w.find('[data-test="feeds-name"]').setValue('Shield')
    await w.find('[data-test="feeds-all-main"]').setValue(false)
    await w.find('[data-test="feeds-radio"]').setValue(true)
    await flushPromises()
    await w.find('[data-test="feeds-radio-main"]').trigger('click')
    await w.find('[data-test="feeds-radio"]').setValue(false)
    await w.find('[data-test="feeds-form"]').trigger('submit')
    await flushPromises()
    expect(lastInput.radio).toBe(false)
    expect(calls).toContain('create ' + JSON.stringify([{ box: 'main', bouquets: [RADIO_FAV] }]))
  })

  it('offers to create the first feed and shows the preview and the addresses after saving', async () => {
    const w = mountSheet()
    await flushPromises()
    expect(w.find('[data-test="feeds-empty"]').exists()).toBe(true)
    await w.find('[data-test="feeds-first"]').trigger('click')
    await w.find('[data-test="feeds-name"]').setValue('Shield')
    await w.find('[data-test="feeds-form"]').trigger('submit')
    await flushPromises()
    expect(calls[0]).toBe('create [{"box":"main","bouquets":[]}]')
    expect(w.find('[data-test="feeds-preview"]').text()).toContain('212 channels')
    // The key is shortened on screen but the full address is what gets copied.
    const url = w.find('[data-test="feeds-url-playlist.m3u"]').text()
    expect(url).toContain('/feeds/abcd…/playlist.m3u')
    expect(url).not.toContain(KEY)
    expect(w.find('[data-test="feeds-guide"]').text()).toContain('M3U')
    await w.find('[data-test="feeds-player-vlc"]').trigger('click')
    expect(w.findAll('[data-test="feeds-guide"] li')).toHaveLength(2)
  })

  it('shows the Xtream login with the key shortened and copies it in full', async () => {
    feeds = [{ id: 4, key: KEY, name: 'Shield', addressMode: 'auto', address: '', boxes: [{ box: 'main', bouquets: [] }], guideDays: 3, maxStreams: 0, enrich: false, createdAt: '', lastFetch: { playlist: {}, epg: {} } }]
    const writeText = vi.fn(async () => {})
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    Object.defineProperty(window, 'isSecureContext', { value: true, configurable: true })
    const w = mountSheet()
    await flushPromises()
    await w.find('[data-test="feeds-player-xtream"]').trigger('click')
    expect(w.find('[data-test="feeds-url-server"]').text()).toBe(window.location.origin)
    expect(w.find('[data-test="feeds-url-user"]').text()).toBe('4')
    const pass = w.find('[data-test="feeds-url-password"]').text()
    expect(pass).toBe('abcd…')
    expect(w.find('[data-test="feeds-url-playlist.m3u"]').exists()).toBe(false)
    expect(w.find('[data-test="feeds-xtream-note"]').exists()).toBe(true)
    expect(w.find('[data-test="feeds-guide"]').text()).toContain('Xtream Codes')
    await w.find('[data-test="feeds-copy-password"]').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith(KEY)
    w.unmount()
  })

  it('gives Plex the tuner address and the guide, and the own port once it is on', async () => {
    const w = mountSheet()
    await flushPromises()
    await w.find('[data-test="feeds-first"]').trigger('click')
    await w.find('[data-test="feeds-name"]').setValue('Plex')
    // The open port is said plainly before it is switched on.
    expect(w.find('[data-test="feeds-tunerport-hint"]').text()).toContain('Anyone in your home network')
    await w.find('[data-test="feeds-tunerport"]').setValue(true)
    tunerPort = { port: 8767, listening: true, failed: false }
    await w.find('[data-test="feeds-form"]').trigger('submit')
    await flushPromises()
    expect(lastInput.tunerPort).toBe(true)
    await w.find('[data-test="feeds-player-plex"]').trigger('click')
    // On its own port the tuner has the one address, without the key, and the open network is said once.
    expect(w.find('[data-test="feeds-url-tuner"]').exists()).toBe(false)
    expect(w.find('[data-test="feeds-url-tunerPort"]').text()).toBe(`http://${window.location.hostname}:8767`)
    expect(w.find('[data-test="feeds-port-warn"]').exists()).toBe(true)
    expect(w.find('[data-test="feeds-useport"]').exists()).toBe(false)
    expect(w.find('[data-test="feeds-url-epg.xml"]').exists()).toBe(true)
    expect(w.find('[data-test="feeds-url-playlist.m3u"]').exists()).toBe(false)
    expect(w.findAll('[data-test="feeds-guide"] li')).toHaveLength(2)
    expect(w.find('[data-test="feeds-tuner-note"]').text()).toContain('2 tuners')
    // Tvheadend goes through the playlist.
    await w.find('[data-test="feeds-player-tvheadend"]').trigger('click')
    expect(w.find('[data-test="feeds-url-playlist.m3u"]').exists()).toBe(true)
    expect(w.find('[data-test="feeds-url-tuner"]').exists()).toBe(false)
    expect(w.find('[data-test="feeds-guide"]').text()).toContain('IPTV Automatic Network')
  })

  it('says when the tuner port could not be opened or is off', async () => {
    feeds = [{ id: 4, key: KEY, name: 'Plex', addressMode: 'auto', address: '', boxes: [{ box: 'main', bouquets: [] }], guideDays: 3, maxStreams: 0, enrich: false, tunerPort: true, createdAt: '', lastFetch: { playlist: {}, epg: {} } }]
    tunerPort = { port: 8767, listening: false, failed: true }
    let w = mountSheet()
    await flushPromises()
    expect(w.find('[data-test="feeds-tunerport-problem"]').text()).toContain('Port 8767 could not be opened')
    await w.find('[data-test="feeds-player-plex"]').trigger('click')
    expect(w.find('[data-test="feeds-url-tunerPort"]').exists()).toBe(false)
    w.unmount()
    tunerPort = undefined
    w = mountSheet()
    await flushPromises()
    expect(w.find('[data-test="feeds-tunerport-problem"]').text()).toContain('DREAMHUB_TUNER_ADDR')
    w.unmount()
  })

  it('disables the copy buttons while the feed is being prepared', async () => {
    ready = false
    feeds = [{ id: 1, key: KEY, name: 'Shield', addressMode: 'auto', address: '', boxes: [{ box: 'main', bouquets: [] }], guideDays: 3, maxStreams: 0, enrich: false, createdAt: '', lastFetch: { playlist: {}, epg: {} } }]
    const w = mountSheet()
    await flushPromises()
    expect(w.find('[data-test="feeds-preparing"]').exists()).toBe(true)
    expect((w.find('[data-test="feeds-copy-epg.xml"]').element as HTMLButtonElement).disabled).toBe(true)
    w.unmount()
  })

  it('warns when an own address is not in the allowed hosts', async () => {
    feeds = [{ id: 1, key: KEY, name: 'Shield', addressMode: 'auto', address: '', boxes: [{ box: 'main', bouquets: [] }], guideDays: 3, maxStreams: 0, enrich: false, createdAt: '', lastFetch: { playlist: {}, epg: {} } }]
    const w = mountSheet()
    await flushPromises()
    await w.find('[data-test="feeds-mode"]').setValue('own')
    await w.find('[data-test="feeds-own"]').setValue('tv.example.org')
    expect(w.find('[data-test="feeds-hostwarn"]').text()).toContain('tv.example.org')
    await w.find('[data-test="feeds-own"]').setValue('tv.local')
    expect(w.find('[data-test="feeds-hostwarn"]').exists()).toBe(false)
    w.unmount()
  })

  it('starts a new feed with the machine\'s own address when the page came through a proxy', async () => {
    lanAddr = '192.168.1.50:8765'
    feeds = []
    const w = mountSheet()
    await flushPromises()
    await w.find('[data-test="feeds-first"]').trigger('click')
    expect((w.find('[data-test="feeds-mode"]').element as HTMLSelectElement).value).toBe('lan')
    w.unmount()
  })

  // F-080: a player button drafts the feed; only Create saves it.
  it('drafts the first feed on a player and makes it only when Create is pressed', async () => {
    feeds = []
    lastInput = {}
    const w = mountSheet()
    await flushPromises()
    await w.find('[data-test="feeds-quick-kodi"]').trigger('click')
    await flushPromises()
    expect(lastInput).toEqual({})
    expect((w.find('[data-test="feeds-name"]').element as HTMLInputElement).value).toBe('Kodi')
    await w.find('[data-test="feeds-form"]').trigger('submit')
    await flushPromises()
    expect(lastInput.name).toBe('Kodi')
    expect(w.find('[data-test="feeds-empty"]').exists()).toBe(false)
    w.unmount()
  })

  it('asks before deleting', async () => {
    feeds = [{ id: 1, key: KEY, name: 'Shield', addressMode: 'auto', address: '', boxes: [{ box: 'main', bouquets: [] }], guideDays: 3, maxStreams: 0, enrich: false, createdAt: '', lastFetch: { playlist: {}, epg: {} } }]
    const w = mountSheet()
    await flushPromises()
    await w.find('[data-test="feeds-delete"]').trigger('click')
    expect(calls).toEqual([])
    await w.find('[data-test="feeds-delete-confirm"]').trigger('click')
    await flushPromises()
    expect(calls).toEqual(['remove'])
    w.unmount()
  })

  it('gives the focus back to what opened it', async () => {
    feeds = []
    document.body.innerHTML = '<button id="opener">Other devices</button>'
    const opener = document.getElementById('opener') as HTMLElement
    opener.focus()
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<i/>' } }] })
    const w = mount(FeedsSheet, { global: { plugins: [i18n, router] }, attachTo: document.body })
    await flushPromises()
    expect(document.activeElement).not.toBe(opener) // the sheet took the focus
    w.unmount()
    await new Promise((r) => setTimeout(r, 5))
    expect(document.activeElement).toBe(opener)
  })

  it('offers the playing channel and the TV channel as an address to copy, and none without them', async () => {
    const q = [
      { kind: 'here' as const, name: 'ZDF HD', url: 'http://192.168.1.50:8001/1:0:19:2B66:3F3:1:C00000:0:0:0:' },
      { kind: 'tv' as const, name: 'Das Erste HD', url: 'http://192.168.1.50:8001/1:0:19:283D:3FB:1:C00000:0:0:0:' },
    ]
    const w = mountSheet(q)
    await flushPromises()
    expect(w.find('[data-test=feeds-quick-url-here]').text()).toBe(q[0].url)
    expect(w.find('[data-test=feeds-quick-url-tv]').text()).toBe(q[1].url)
    expect(w.find('[data-test=feeds-quick-m3u-here]').exists()).toBe(true)
    const none = mountSheet()
    await flushPromises()
    expect(none.find('[data-test=feeds-quick]').exists()).toBe(false)
  })

  it('drafts Plex on its own port, shown before it is saved', async () => {
    const w = mountSheet()
    await flushPromises()
    await w.find('[data-test="feeds-quick-plex"]').trigger('click')
    await flushPromises()
    expect((w.find('[data-test="feeds-tunerport"]').element as HTMLInputElement).checked).toBe(true)
    await w.find('[data-test="feeds-form"]').trigger('submit')
    await flushPromises()
    expect(lastInput.tunerPort).toBe(true)
    await w.find('[data-test="feeds-player-plex"]').trigger('click')
    expect(w.find('[data-test="feeds-lastfetch"]').text()).toContain('Waiting for Plex')
    w.unmount()
  })

  it('turns the wait into "found" once the server has read the channels, not for an older read', async () => {
    feeds = [{ id: 4, key: KEY, name: 'Plex', addressMode: 'auto', address: '', boxes: [{ box: 'main', bouquets: [] }], guideDays: 3, maxStreams: 0, enrich: false, tunerPort: true, createdAt: '', lastFetch: { playlist: { at: '2026-11-12T10:00:00Z', agent: 'Old/1' }, epg: {} } }]
    vi.useFakeTimers({ toFake: ['setTimeout'] })
    const w = mountSheet()
    await flushPromises()
    await w.find('[data-test="feeds-player-plex"]').trigger('click')
    const line = () => w.find('[data-test="feeds-lastfetch"]').text()
    expect(line()).toContain('Waiting for Plex')
    expect(line()).toContain('Old/1') // the earlier read is shown, but it does not count
    feeds = [{ ...feeds[0], lastFetch: { playlist: { at: '2026-11-21T10:00:00Z', agent: 'PlexMediaServer/1.43' }, epg: {} } }]
    await vi.advanceTimersByTimeAsync(5100)
    await flushPromises()
    expect(line()).toContain('PlexMediaServer fetched the channels (212)')
    vi.useRealTimers()
    w.unmount()
  })

  it('offers a feed without the own port a button for it, and the fold for what to do when it fails', async () => {
    feeds = [{ id: 4, key: KEY, name: 'Plex', addressMode: 'auto', address: '', boxes: [{ box: 'main', bouquets: [] }], guideDays: 3, maxStreams: 0, enrich: false, tunerPort: false, createdAt: '', lastFetch: { playlist: {}, epg: {} } }]
    const w = mountSheet()
    await flushPromises()
    await w.find('[data-test="feeds-player-plex"]').trigger('click')
    expect(w.find('[data-test="feeds-url-tuner"]').text()).toMatch(/\/feeds\/abcd…$/)
    expect(w.find('[data-test="feeds-trouble"]').text()).toContain('Threadfin')
    await w.find('[data-test="feeds-useport-btn"]').trigger('click')
    await flushPromises()
    expect(lastInput.tunerPort).toBe(true)
    w.unmount()
  })

  it('says why the own port was refused and does not keep the tick in the form', async () => {
    feeds = [{ id: 4, key: KEY, name: 'Plex', addressMode: 'auto', address: '', boxes: [{ box: 'main', bouquets: [] }], guideDays: 3, maxStreams: 0, enrich: false, tunerPort: false, createdAt: '', lastFetch: { playlist: {}, epg: {} } }]
    refuseChange = true
    const w = mountSheet()
    await flushPromises()
    await w.find('[data-test="feeds-player-plex"]').trigger('click')
    await w.find('[data-test="feeds-useport-btn"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('another feed already has the tuner on its own port')
    expect((w.find('[data-test="feeds-tunerport"]').element as HTMLInputElement).checked).toBe(false)
    w.unmount()
  })

  it('opens a feed in another browser on the player it is named after or that read it last', async () => {
    localStorage.clear()
    feeds = [{ id: 11, key: KEY, name: 'Kodi living room', addressMode: 'auto', address: '', boxes: [{ box: 'main', bouquets: [] }], guideDays: 3, maxStreams: 0, enrich: false, tunerPort: false, createdAt: '', lastFetch: { playlist: {}, epg: {} } }]
    let w = mountSheet()
    await flushPromises()
    expect(w.find('[data-test="feeds-setup-title"]').text()).toContain('Kodi')
    w.unmount()
    feeds = [{ ...feeds[0], id: 12, name: 'Shield', lastFetch: { playlist: { at: '2026-11-20T10:00:00Z', agent: 'PlexMediaServer/1.43' }, epg: {} } }]
    w = mountSheet()
    await flushPromises()
    expect(w.find('[data-test="feeds-setup-title"]').text()).toContain('Plex')
    w.unmount()
  })

  it('puts the focus on the set-up after the one-tap feed, not on the page', async () => {
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<i/>' } }] })
    const w = mount(FeedsSheet, { props: { quick: [] }, global: { plugins: [i18n, router] }, attachTo: document.body })
    await flushPromises()
    await w.find('[data-test="feeds-quick-kodi"]').trigger('click')
    await flushPromises()
    expect(document.activeElement).toBe(w.find('[data-test="feeds-name"]').element)
    await w.find('[data-test="feeds-form"]').trigger('submit')
    await flushPromises()
    expect(document.activeElement).toBe(w.find('[data-test="feeds-setup-title"]').element)
    w.unmount()
  })
})

import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { routerKey } from 'vue-router'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import IptvAddSource from './IptvAddSource.vue'

const addFile = vi.fn(async (f: File, name: string) => ({ name, channels: 3, size: f.size }))
const addProvider = vi.fn(async (b: { name: string }) => ({ name: b.name || 'List', channels: 7 }))
const addStream = vi.fn(async (b: { name: string; url: string; type?: number; guide?: string }) => ({
  provider: { name: 'My streams', kind: 'streams', ref: 'p:9', address: '' },
  reference: `4097:0:1:0:0:0:0:0:0:0:x:${b.name}`,
  check: 'ok',
  streams: 1,
  created: true,
}))
const searchTwins = vi.fn(async (_q: string) => ({ results: [{ ref: '1:0:19:283D:3FB:1:C00000:0:0:0:', name: 'Das Erste HD', now: null }] }))
const push = vi.fn()
const planNetcast = vi.fn(async (..._a: unknown[]) => ({ plan: { id: 'pl1', changes: [], warnings: [] }, file: 'f.json' }))
const apply = vi.fn(async (..._a: unknown[]) => ({}))
const save = vi.fn(async (..._a: unknown[]) => undefined)
let writable = true

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    netcast: {
      sourceSettings: async () => ({
        sources: [
          { id: 'kodi', ref: 'netcast:kodi', name: 'Kodi IPTV', kind: 'netcast', state: 'ready', hidden: true },
          { id: 'p:1', ref: 'p:1', name: 'Mine', kind: 'playlist', state: 'ready' },
        ],
        profiles: [],
      }),
      saveSourceSettings: (...a: unknown[]) => save(...a),
    },
    channels: {
      addIptvProvider: (b: { name: string }) => addProvider(b),
      addIptvStream: (b: { name: string; url: string; type?: number; guide?: string }) => addStream(b),
      searchIptvTwins: (q: string) => searchTwins(q),
      addIptvFileProvider: (f: File, n: string) => addFile(f, n),
      netcastSources: async () => ({ writable, available: true, installed: true, listed: true, unreadable: [], files: [] }),
      planNetcast: (...a: unknown[]) => planNetcast(...a),
      listGithub: async () => ({ repo: 'a/b', ref: 'main', dir: '', files: [], dirs: [] }),
    },
    plans: { apply: (...a: unknown[]) => apply(...a) },
  },
}))
vi.mock('@/composables/usePlanError', () => ({ usePlanError: () => ({ planErrorMessage: () => 'E' }) }))

async function mountAdd(netcastInstalled = true) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(IptvAddSource, { props: { netcastInstalled }, attachTo: document.body, global: { plugins: [i18n, createPinia()], provide: { [routerKey as symbol]: { push } } } })
  await flushPromises()
  return w
}

describe('IptvAddSource', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    writable = true
  })

  it('asks what the person has: a list, an account, a device, something from Netcast', async () => {
    const w = await mountAdd()
    expect(w.findAll('[data-test^="intent-"]').map((b) => b.find('span').text())).toEqual(['A list', 'An account', 'A device on my network', 'Something from Netcast', 'A single stream'])
    w.unmount()
    const plain = await mountAdd(false)
    expect(plain.findAll('[data-test^="intent-"]')).toHaveLength(4)
    plain.unmount()
  })

  it('reads a list once and says how many channels it has', async () => {
    const w = await mountAdd()
    await w.find('[data-test="intent-list"]').trigger('click')
    expect(w.find('[data-test="add-confirm"]').attributes('disabled')).toBeDefined()
    expect(w.text()).toContain('The address or a file is needed.')
    await w.find('input[type="url"]').setValue('http://x/l.m3u')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(addProvider).toHaveBeenCalledWith({ kind: 'playlist', name: '', url: 'http://x/l.m3u' })
    expect(w.text()).toContain('7 channels')
    expect(w.emitted('added')).toHaveLength(1)
    expect(planNetcast).not.toHaveBeenCalled()
    w.unmount()
  })

  it('keeps a file as a source of its own, without an address and without offering Netcast', async () => {
    const w = await mountAdd()
    await w.find('[data-test="intent-list"]').trigger('click')
    const input = w.find('input[type="file"]')
    const file = new File(['#EXTM3U\n'], 'family.m3u8', { type: 'audio/x-mpegurl' })
    Object.defineProperty(input.element, 'files', { value: [file], configurable: true })
    await input.trigger('change')
    expect(w.find('[data-test="file-name"]').text()).toBe('family.m3u8')
    expect(w.find('[data-test="also-netcast"]').exists()).toBe(false)
    expect(w.find('[data-test="add-confirm"]').attributes('disabled')).toBeUndefined()
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(addFile).toHaveBeenCalledWith(file, 'family')
    expect(addProvider).not.toHaveBeenCalled()
    expect(w.text()).toContain('3 channels')
    expect(planNetcast).not.toHaveBeenCalled()
    w.unmount()
  })

  it('adds an account without showing the login anywhere afterwards', async () => {
    const w = await mountAdd()
    await w.find('[data-test="intent-account"]').trigger('click')
    const inputs = w.findAll('input')
    await inputs.find((i) => i.attributes('type') === 'url')!.setValue('http://host')
    await inputs.find((i) => i.attributes('autocomplete') === 'off' && i.attributes('type') === 'text' && i.attributes('maxlength') === undefined)!.setValue('me')
    await inputs.find((i) => i.attributes('type') === 'password')!.setValue('s3cret')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(addProvider).toHaveBeenCalledWith(expect.objectContaining({ kind: 'xtream', host: 'http://host', username: 'me', password: 's3cret' }))
    expect(w.html()).not.toContain('s3cret')
    w.unmount()
  })

  it('fills the address of a device from its host', async () => {
    const w = await mountAdd()
    await w.find('[data-test="intent-device"]').trigger('click')
    await w.find('select').setValue('tvheadend')
    await w.find('input[autocomplete="off"][spellcheck="false"]').setValue('box.local')
    expect((w.find('input[type="url"]').element as HTMLInputElement).value).toBe('http://box.local:9981/playlist/channels.m3u')
    w.unmount()
  })

  it('writes Netcast\'s file only after a preview of its own, once the source is kept', async () => {
    const w = await mountAdd()
    await w.find('[data-test="intent-list"]').trigger('click')
    await w.find('input[type="url"]').setValue('http://x/l.m3u')
    await w.find('[data-test="also-netcast"]').setValue(true)
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(planNetcast).toHaveBeenCalledWith({ action: 'add', kind: 'server', name: 'List', address: 'http://x/l.m3u', mediaType: 'playlist_live' })
    expect(apply).not.toHaveBeenCalled()
    expect(w.text()).toContain('nothing changed yet')
    await w.findAll('button').find((b) => b.text() === 'Add to Netcast')!.trigger('click')
    await flushPromises()
    expect(apply).toHaveBeenCalledWith('pl1')
    expect(w.text()).toContain("It is in Netcast's file now.")
    w.unmount()
  })

  it('does not offer "also in Netcast" where the box cannot write the file', async () => {
    writable = false
    const w = await mountAdd()
    await w.find('[data-test="intent-list"]').trigger('click')
    expect(w.find('[data-test="also-netcast"]').exists()).toBe(false)
    w.unmount()
  })

  it('shows a Netcast source that is switched off here again', async () => {
    const w = await mountAdd()
    await w.find('[data-test="intent-netcast"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('Kodi IPTV')
    expect(w.text()).not.toContain('Mine')
    await w.findAll('button').find((b) => b.text() === 'Show again')!.trigger('click')
    await flushPromises()
    expect(save).toHaveBeenCalledWith([{ ref: 'netcast:kodi' }, { ref: 'p:1' }])
    w.unmount()
  })

  it('keeps a single stream, shows the reference that will be stored and ends with a link to the channel list', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const w = await mountAdd()
    await w.find('[data-test="intent-stream"]').trigger('click')
    expect(w.find('[data-test="stream-save"]').attributes('disabled')).toBeDefined()
    await w.find('[data-test="stream-name"]').setValue('Teststream')
    await w.find('[data-test="stream-url"]').setValue('rtsp://192.0.2.80/stream1')
    await w.find('[data-test="stream-group"]').setValue('Home')
    // no guide: the plain identity
    expect(w.find('[data-test="stream-reference"]').text()).toBe('4097:0:1:0:0:0:0:0:0:0:rtsp%3a//192.0.2.80/stream1:Teststream')
    // the guide of a channel of the box: its DVB identity, exactly as in the mock
    await w.find('[data-test="stream-guide-search"]').setValue('Erste')
    await vi.advanceTimersByTimeAsync(300)
    await flushPromises()
    await w.find('[data-test="stream-guide-hit"]').trigger('click')
    expect(w.find('[data-test="stream-reference"]').text()).toBe('4097:0:19:283D:3FB:1:C00000:0:0:0:rtsp%3a//192.0.2.80/stream1:Teststream')
    await w.find('[data-test="stream-type"]').setValue('1')
    expect(w.find('[data-test="stream-reference"]').text()).toMatch(/^1:0:19:283D:3FB:1:C00000:0:0:0:rtsp%3a/)
    await w.find('[data-test="stream-type"]').setValue('4097')
    // the address goes to the backend once, on Save
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(addStream).toHaveBeenCalledTimes(1)
    expect(addStream).toHaveBeenCalledWith({ source: 'My streams', name: 'Teststream', url: 'rtsp://192.0.2.80/stream1', group: 'Home', type: 4097, guide: '1:0:19:283D:3FB:1:C00000:0:0:0:' })
    expect(w.text()).toContain('saved in My streams')
    expect(w.emitted('added')).toHaveLength(1)
    await w.find('[data-test="stream-to-list"]').trigger('click')
    expect(push).toHaveBeenCalledWith('/channels')
    expect(w.emitted('close')).toHaveLength(1)
    w.unmount()
    vi.useRealTimers()
  })

  it('does not offer Netcast types', async () => {
    const w = await mountAdd()
    await w.find('[data-test="intent-stream"]').trigger('click')
    expect(w.findAll('[data-test="stream-type"] option').map((o) => o.attributes('value'))).toEqual(['4097', '1'])
    w.unmount()
  })

  it('steps back with Escape, then closes', async () => {
    const w = await mountAdd()
    await w.find('[data-test="intent-list"]').trigger('click')
    await w.find('[role="dialog"]').trigger('keydown', { key: 'Escape' })
    expect(w.find('[data-test="intent-list"]').exists()).toBe(true)
    await w.find('[role="dialog"]').trigger('keydown', { key: 'Escape' })
    expect(w.emitted('close')).toHaveLength(1)
    w.unmount()
  })

  it('has no accessibility violations', async () => {
    const w = await mountAdd()
    expect(await axeViolations(w.element)).toEqual([])
    await w.find('[data-test="intent-list"]').trigger('click')
    expect(await axeViolations(w.element)).toEqual([])
    await w.find('[role="dialog"]').trigger('keydown', { key: 'Escape' })
    await w.find('[data-test="intent-stream"]').trigger('click')
    expect(await axeViolations(w.element)).toEqual([])
    w.unmount()
  })
})

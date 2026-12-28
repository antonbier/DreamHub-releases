import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import IptvManageSources from './IptvManageSources.vue'

type S = { id: string; ref: string; name: string; kind: string; state: string; mediaType?: string; hidden?: boolean; profiles?: number[] }
let sources: S[]
const save = vi.fn(async (..._a: unknown[]) => undefined)
const replaceFile = vi.fn(async (_id: number, _f: File) => ({ name: 'Notes', channels: 9 }))
const removeProvider = vi.fn(async (..._a: unknown[]) => undefined)
const planNetcast = vi.fn(async (..._a: unknown[]) => ({ plan: { id: 'pl1', changes: [], warnings: [] }, file: 'netcastserver_x.json' }))
const apply = vi.fn(async (..._a: unknown[]) => ({}))

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    netcast: {
      sourceSettings: async () => ({ sources, profiles: [{ id: 1, name: 'Anna' }, { id: 2, name: 'Ben' }] }),
      saveSourceSettings: (...a: unknown[]) => save(...a),
      guide: async () => ({ programmes: {}, loading: false, sources: 0 }),
    },
    channels: {
      iptvProviders: async () => ({ providers: [{ id: 3, ref: 'p:3', kind: 'playlist', name: 'Mine', address: 'http://x/l.m3u' }, { id: 4, ref: 'p:4', kind: 'file', name: 'Notes', address: '' }] }),
      replaceIptvFile: (id: number, f: File) => replaceFile(id, f),
      editIptvProvider: async (_id: number, b: { name: string }) => ({ name: b.name }),
      checkIptvProvider: async () => ({ ok: true, channels: 5 }),
      removeIptvProvider: (...a: unknown[]) => removeProvider(...a),
      netcastSources: async () => ({ writable: true, available: true, installed: true, listed: true, unreadable: [], files: [{ name: 'netcastserver_x.json', kind: 'server', sources: [{ id: 'kodi', name: 'Kodi IPTV', mediaType: 'playlist_live', address: 'http://k' }] }] }),
      planNetcast: (...a: unknown[]) => planNetcast(...a),
    },
    plans: { apply: (...a: unknown[]) => apply(...a) },
  },
}))
vi.mock('@/composables/usePlanError', () => ({ usePlanError: () => ({ planErrorMessage: () => 'E' }) }))

async function mountManage(props: Record<string, unknown> = {}) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(IptvManageSources, {
    props: { counts: { 'p:3': 40 }, problems: {}, readList: async () => ({ token: 't', channels: [{ id: 1, name: 'Alpha' }] }), ...props } as never,
    attachTo: document.body,
    global: { plugins: [i18n, createPinia()] },
  })
  await flushPromises()
  return w
}
const row = (w: Awaited<ReturnType<typeof mountManage>>, name: string) => w.findAll('[data-test="manage-row"]').find((r) => r.text().startsWith(name))!

describe('IptvManageSources', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    sources = [
      { id: 'p:3', ref: 'p:3', name: 'Mine', kind: 'playlist', state: 'ready' },
      { id: 'kodi', ref: 'netcast:kodi', name: 'Kodi IPTV', kind: 'netcast', state: 'ready', mediaType: 'playlist_live' },
      { id: 'kodir', ref: 'netcast:kodir', name: 'Kodi Radio', kind: 'netcast', state: 'ready', mediaType: 'playlist_radio', hidden: true },
      { id: 'vavoo', ref: 'netcast:vavoo', name: 'Vavoo', kind: 'netcast', state: 'waiting' },
    ]
  })

  it('lists Live TV and Radio apart, marks hidden ones and says why a source is not available', async () => {
    const w = await mountManage()
    expect(w.findAll('h3').map((h) => h.text()).slice(0, 2)).toEqual(['Live TV', 'Radio'])
    expect(row(w, 'Kodi Radio').text()).toContain('hidden here')
    expect(row(w, 'Mine').text()).toContain('40 channels')
    expect(w.text()).toContain('Not available here (1)')
    w.unmount()
  })

  it('has no address for a source from a file, but a newer file replaces the list', async () => {
    sources.push({ id: 'p:4', ref: 'p:4', name: 'Notes', kind: 'file', state: 'ready' })
    const w = await mountManage()
    expect(row(w, 'Notes').text()).toContain('File')
    await row(w, 'Notes').trigger('click')
    expect(w.find('input[type="url"]').exists()).toBe(false)
    const input = w.find('[data-test="file-replace"] input[type="file"]')
    const file = new File(['#EXTM3U\n'], 'new.m3u')
    Object.defineProperty(input.element, 'files', { value: [file], configurable: true })
    await input.trigger('change')
    await flushPromises()
    expect(replaceFile).toHaveBeenCalledWith(4, file)
    expect(w.text()).toContain('The list was replaced: 9 channels.')
    expect(w.emitted('changed')).toBeTruthy()
    w.unmount()
  })

  it('marks a source with a problem in red and shows the answer in its settings', async () => {
    const w = await mountManage({ problems: { 'p:3': 'the server said no' } })
    expect(row(w, 'Mine').find('.text-onair').exists()).toBe(true)
    await row(w, 'Mine').trigger('click')
    expect(w.find('[role="alert"]').text()).toContain('the server said no')
    w.unmount()
  })

  it('moves a source and keeps the whole order at once', async () => {
    const w = await mountManage()
    await row(w, 'Kodi IPTV').trigger('click')
    await w.find('[data-test="place-up"]').trigger('click')
    await flushPromises()
    expect(save).toHaveBeenCalledWith([{ ref: 'netcast:kodi' }, { ref: 'p:3' }, { ref: 'netcast:kodir', hidden: true }, { ref: 'netcast:vavoo' }])
    expect(w.emitted('changed')).toHaveLength(1)
    w.unmount()
  })

  it('hides a source from the navigation and limits it to some profiles', async () => {
    const w = await mountManage()
    await row(w, 'Mine').trigger('click')
    await w.find('[data-test="show-nav"]').setValue(false)
    await flushPromises()
    expect(save).toHaveBeenLastCalledWith(expect.arrayContaining([{ ref: 'p:3', hidden: true }]))
    await w.find('[data-test="show-nav"]').setValue(true)
    await flushPromises()
    await w.findAll('input[type="radio"]')[1].setValue(true)
    await flushPromises()
    expect(save).toHaveBeenLastCalledWith(expect.arrayContaining([{ ref: 'p:3', profiles: [1] }]))
    w.unmount()
  })

  it('puts the old order back when the settings are refused', async () => {
    save.mockRejectedValueOnce(new Error('no'))
    const w = await mountManage()
    await row(w, 'Kodi IPTV').trigger('click')
    await w.find('[data-test="place-up"]').trigger('click')
    await flushPromises()
    expect(w.findAll('[data-test="manage-row"]').map((r) => r.text().split('\n')[0].slice(0, 4))[0]).toBe('Mine')
    expect(w.text()).toContain('E')
    w.unmount()
  })

  it('asks before removing a source and says what goes', async () => {
    const w = await mountManage()
    await row(w, 'Mine').trigger('click')
    await w.find('[data-test="remove"]').trigger('click')
    expect(w.text()).toContain('Remove “Mine”?')
    expect(w.text()).toContain('Bouquets made from it stay on the box')
    expect(removeProvider).not.toHaveBeenCalled()
    await w.find('[data-test="remove-confirm"]').trigger('click')
    await flushPromises()
    expect(removeProvider).toHaveBeenCalledWith(3)
    w.unmount()
  })

  it('changes a Netcast source only through a plan with a preview', async () => {
    const w = await mountManage()
    await row(w, 'Kodi IPTV').trigger('click')
    await flushPromises()
    await w.find('input[placeholder="https://"]').setValue('http://new/l.m3u')
    await w.find('[data-test="netcast-review"]').trigger('submit')
    await flushPromises()
    expect(planNetcast).toHaveBeenCalledWith(expect.objectContaining({ action: 'update', file: 'netcastserver_x.json', id: 'kodi', address: 'http://new/l.m3u' }))
    expect(apply).not.toHaveBeenCalled()
    expect(w.text()).toContain('nothing changed yet')
    w.unmount()
  })

  it('opens at the source it was asked for and opens all of its channels in Channels', async () => {
    const w = await mountManage({ initial: 'p:3' })
    expect(w.find('section h3').text()).toBe('Mine')
    await w.findAll('[role="tab"]')[2].trigger('click')
    await flushPromises()
    expect(w.text()).toContain('Alpha')
    await w.find('[data-test="open-all"]').trigger('click')
    expect(w.emitted('open')).toEqual([['p:3']])
    w.unmount()
  })

  it('has no accessibility violations', async () => {
    const w = await mountManage({ initial: 'p:3' })
    expect(await axeViolations(w.element)).toEqual([])
    w.unmount()
  })
})

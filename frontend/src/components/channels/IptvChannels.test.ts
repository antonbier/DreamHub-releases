import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import IptvChannels from './IptvChannels.vue'
import { axeViolations } from '@/test/axe'

const N = 300
const channels = Array.from({ length: N }, (_, i) => ({ id: i, name: `${i % 2 ? 'Beta' : 'Alpha'} ${String(i).padStart(3, '0')}`, group: i % 3 ? 'News' : 'Sport', host: 'h', scheme: 'http' }))
const channels2 = channels.slice(0, 5)
type Fav = { provider: string; channel: string; name: string; folderId: number }
type Rec = { provider: string; channel: string; name: string; playedAt: string; variant?: number }
let library: { folders: { id: number; name: string }[]; favourites: Fav[]; recent: Rec[]; hidden: { kind: 'channel' | 'group'; provider: string; key: string; name: string }[]; adultAllowed: boolean }
const guideCalls: number[][] = []
const star = vi.fn(async (..._a: unknown[]) => undefined)
const moveToFolder = vi.fn(async (..._a: unknown[]) => undefined)
const hide = vi.fn(async (..._a: unknown[]) => undefined)
const createFolder = vi.fn(async (name: string) => ({ id: 9, name }))
const rekey = vi.fn(async (..._a: unknown[]) => undefined)
const folderList = vi.fn(async (_id: number): Promise<Record<string, unknown>> => ({}))
const pickList = vi.fn(async (_b: unknown): Promise<Record<string, unknown>> => ({}))
const play = vi.fn(async () => ({ played: 'x' }))
let failRead = ''
const readCalls: string[] = []
let adultInS2 = false
let radioInS2 = false
let sameGroups: { provider: string; channel: string }[][] = []
let sourceLink: Record<string, unknown> = { linked: false, new: 0, removed: 0, changed: 0 }
const radioTitles = vi.fn(async (_t: string, ids: number[]) => ({ titles: ids.map((id) => ({ id, title: `Song ${id}` })) }))
const sourceBouquet = vi.fn(async (..._a: unknown[]) => sourceLink)
const guideState = vi.fn(async (items: { provider: string; channel: string }[]) => ({
  channels: items.map((c, i) => ({ ...c, state: i % 2 ? 'none' : 'ok' })),
  guideLoading: false,
}))
const lookAt = vi.fn(async (..._a: unknown[]) => ({ channels: [] as unknown[], missing: 0, guideLoading: false }))
const channelGuide = vi.fn(async (..._a: unknown[]) => ({ programmes: [{ title: 'Shown in the panel', start: Date.now() / 1000 - 60, end: Date.now() / 1000 + 3600 }], source: { id: 'g1', name: 'Rytec', updatedAt: Date.now() / 1000 }, canMatch: true, loading: false, sources: 1, now: Date.now() / 1000 }))
const ref = (i: number) => `t:c${i}`
const withRefs = (list: typeof channels) => list.map((c) => ({ ...c, ref: ref(c.id) }))

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    channels: { bouquets: async () => ({ bouquets: [{ ref: 'b1', name: 'News (TV)', kind: 'tv', count: 3 }], editor: true }) },
    netcast: {
      lookAt: (...a: unknown[]) => lookAt(...a),
      guideState: (items: { provider: string; channel: string }[]) => guideState(items),
      sources: async () => ({
        available: true,
        installed: true,
        sources: [
          { id: 's1', name: 'Pluto', state: 'ready', ref: 'netcast:s1', kind: 'netcast' },
          { id: 's2', name: 'Samsung', state: 'ready', ref: 'netcast:s2', kind: 'netcast' },
        ],
      }),
      read: async (id: string) => {
        readCalls.push(id)
        if (failRead === id) throw new Error('the server said no')
        return {
        token: `tok-${id}`,
        name: id,
        source: '',
        fromFile: false,
        channels: withRefs(id === 's1' ? channels : channels2.map((c, i) => ({ ...c, ...(adultInS2 && i < 2 ? { adult: true } : {}), ...(radioInS2 && i === 4 ? { radio: true } : {}) }))),
        groups: [{ name: 'DE | News', count: 200 }, { name: 'Sport', count: 100 }, { name: 'XXX | Night', count: 3, adult: true }],
        skipped: [],
        truncated: false,
        limit: 5000,
      }
      },
      library: async () => library,
      star: (...a: unknown[]) => star(...a),
      moveToFolder: (...a: unknown[]) => moveToFolder(...a),
      hide: (...a: unknown[]) => hide(...a),
      createFolder: (n: string) => createFolder(n),
      rekey: (...a: unknown[]) => rekey(...a),
      folderList: (id: number) => folderList(id),
      pickList: (b: unknown) => pickList(b),
      folderBouquet: async () => ({ linked: false, new: 0, removed: 0, changed: 0 }),
      sourceBouquet: (...a: unknown[]) => sourceBouquet(...a),
      radioTitles: (t: string, ids: number[]) => radioTitles(t, ids),
      sameChannels: async () => ({ groups: sameGroups }),
      play: (...a: unknown[]) => play(...(a as [])),
      channelGuide: (...a: unknown[]) => channelGuide(...a),
      guide: async (_t: string, ids: number[]) => {
        guideCalls.push(ids)
        return { programmes: {}, loading: false, sources: 1 }
      },
    },
  },
}))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))

Object.defineProperty(HTMLElement.prototype, 'clientHeight', { configurable: true, get: () => 560 })
Object.defineProperty(HTMLElement.prototype, 'clientWidth', { configurable: true, get: () => 900 })

let routerRef: ReturnType<typeof createRouter>
async function mountAt(url: string) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/iptv', component: IptvChannels }] })
  routerRef = router
  await router.push(url)
  const w = mount(IptvChannels, { attachTo: document.body, global: { plugins: [i18n, pinia, router], stubs: { Icon: true, NetcastLogo: true, ErrorText: true, IptvAddSource: { template: '<div data-test="add-dialog" />' }, IptvManageSources: { props: ['initial'], template: '<div data-test="manage" :data-initial="initial" />' }, IptvSourcesSheet: { props: ['focus', 'problems'], template: '<div data-test="sheet" :data-focus="focus" />' } } } })
  await flushPromises()
  await new Promise((r) => setTimeout(r, 350))
  await flushPromises()
  return w
}

describe('IPTV Channels', () => {
  beforeEach(() => {
    library = { folders: [], favourites: [], recent: [], hidden: [], adultAllowed: false }
    guideCalls.length = 0
    for (const m of [star, moveToFolder, hide, createFolder, rekey, folderList, pickList]) m.mockClear()
    play.mockClear()
    failRead = ''
    adultInS2 = false
    radioInS2 = false
    sameGroups = []
    sourceLink = { linked: false, new: 0, removed: 0, changed: 0 }
    radioTitles.mockClear()
    sourceBouquet.mockClear()
    channelGuide.mockClear()
    localStorage.clear()
    document.body.innerHTML = ''
  })

  it('starts on "For you" and points to the whole catalogue when it is empty', async () => {
    const w = await mountAt('/iptv')
    expect(w.text()).toContain('Nothing here yet')
    await w.findAll('button').find((b) => b.text() === 'Browse all channels')!.trigger('click')
    await flushPromises()
    expect(w.text()).toContain('305 channels')
  })

  it('heads its navigation with h2 under the page\'s h1, not a skipped level (R2-9-01)', async () => {
    const w = await mountAt('/iptv')
    const levels = w.findAll('h1, h2, h3, h4').map((h) => Number(h.element.tagName[1]))
    // The page's own h1 stands above this component, so the first heading here is an h2.
    expect(levels[0]).toBe(2)
    levels.forEach((l, i) => expect(l - (levels[i - 1] ?? 1)).toBeLessThanOrEqual(1))
  })

  it('shows favourites and the last played on the start view', async () => {
    library.favourites = [{ provider: 'netcast:s1', channel: ref(0), name: 'Alpha 000', folderId: 0 }]
    library.recent = [{ provider: 'netcast:s1', channel: ref(1), name: 'Beta 001', playedAt: '2026-10-27T10:00:00Z' }]
    const w = await mountAt('/iptv')
    expect(w.text()).toContain('Favourites')
    expect(w.text()).toContain('Last played')
    expect(w.text()).toContain('Alpha 000')
    expect(w.text()).toContain('Beta 001')
    // what was watched last comes first; the favourites follow
    const shelves = w.findAll('h2').map((h) => h.text())
    expect(shelves.indexOf('Last played')).toBeGreaterThanOrEqual(0)
    expect(shelves.indexOf('Last played')).toBeLessThan(shelves.indexOf('Favourites'))
  })

  it('renders only the lines in view of a long list, as tiles unless the person chose a list', async () => {
    const w = await mountAt('/iptv?scope=all')
    expect(w.findAll('[data-idx]').length).toBeLessThan(40)
    expect(w.findAll('[data-idx]').length).toBeGreaterThan(5)
    expect(w.find('[data-idx="0"]').classes()).toContain('h-[180px]')
    await w.find('button[aria-label="List"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-idx="0"]').classes()).toContain('h-[52px]')
  })

  it('asks for now/next only for the channels in view', async () => {
    await mountAt('/iptv?source=s1')
    const asked = guideCalls.flat()
    expect(asked.length).toBeGreaterThan(0)
    expect(asked.length).toBeLessThan(60) // of 300; tiles are taller than lines, so fewer fit in view
  })

  it('remembers the chosen view on the device', async () => {
    const w = await mountAt('/iptv?scope=all')
    await w.find('button[aria-label="List"]').trigger('click')
    expect(localStorage.getItem('dreamhub.iptv.viewMode')).toBe('list')
    await flushPromises()
    expect(w.find('[data-idx="0"]').classes()).toContain('h-[52px]')
    const again = await mountAt('/iptv?scope=all')
    expect(again.find('[data-idx="0"]').classes()).toContain('h-[52px]')
    expect(again.find('button[aria-label="List"]').attributes('aria-pressed')).toBe('true')
  })

  it('searches by name, best match first, across providers', async () => {
    const w = await mountAt('/iptv?scope=all')
    await w.find('input[type="search"]').setValue('beta 29')
    await flushPromises()
    const names = w.findAll('[data-idx] button[aria-label^="Play"]').map((b) => b.attributes('aria-label'))
    expect(names[0]).toContain('Beta 29')
    expect(w.text()).toContain('5 channels')
  })

  it('jumps with the A–Z strip', async () => {
    const w = await mountAt('/iptv?source=s1')
    const all = w.findAll('nav[aria-label="Jump to a letter"] button')
    const letters = all.filter((b) => b.attributes('disabled') === undefined).map((b) => b.text())
    expect(letters).toEqual(['A', 'B']) // the letters the list has nothing for are greyed, not left out
    expect(all.length).toBe(27)
    await all.find((b) => b.text() === 'B')!.trigger('click', { detail: 0 })
    await flushPromises()
    expect(w.find('[data-idx="150"]').exists()).toBe(true)
  })

  it('moves with the arrow keys and plays with Enter\'s click', async () => {
    localStorage.setItem('dreamhub.iptv.viewMode', 'list') // one channel per line: Down is the next one
    const w = await mountAt('/iptv?source=s1')
    const group = w.find('[role="group"][aria-label="Pluto"]')
    await group.trigger('keydown', { key: 'ArrowDown' })
    await flushPromises()
    expect(w.find('[data-idx="1"] button').attributes('tabindex')).toBe('0')
    expect(w.find('[data-idx="0"] button').attributes('tabindex')).toBe('-1')
    await w.find('[data-idx="1"] button[aria-label^="Play"]').trigger('click')
    await flushPromises()
    expect(play).toHaveBeenCalledOnce()
  })

  it('opens the detail panel of a channel from its button and from the key i', async () => {
    const w = await mountAt('/iptv?source=s1')
    expect(w.find('[role="dialog"]').exists()).toBe(false)
    await w.find('[data-idx="0"] button[aria-label="Details of Alpha 000"]').trigger('click')
    await flushPromises()
    expect(w.find('[role="dialog"]').text()).toContain('Alpha 000')
    expect(w.find('[role="dialog"]').text()).toContain('Shown in the panel')
    await w.find('[role="dialog"]').trigger('keydown', { key: 'Escape' })
    expect(w.find('[role="dialog"]').exists()).toBe(false)
    await w.find('[data-idx="0"] button').trigger('keydown', { key: 'i' })
    await flushPromises()
    expect(w.find('[role="dialog"]').exists()).toBe(true)
  })

  it('keeps a favourite through the star', async () => {
    const w = await mountAt('/iptv?source=s1')
    await w.find('[data-idx="0"] button[aria-pressed]').trigger('click')
    await flushPromises()
    expect(star).toHaveBeenCalledWith('netcast:s1', ref(0), 'Alpha 000', true)
  })

  it('shows the groups under the chosen provider only', async () => {
    const w = await mountAt('/iptv?source=s1')
    expect(w.find('[data-test="group-chips"]').text()).toContain('DE | News')
    const w2 = await mountAt('/iptv?source=s2')
    expect(w2.findAll('[data-test="group-chips"] button').length).toBe(3) // All and two groups: the adult group is not offered
    expect(w2.find('[data-test="source-groups"]').exists()).toBe(false) // the navigation lists sources only
  })

  it('files a channel into a folder from its menu, which also stars it', async () => {
    library.folders = [{ id: 4, name: 'News' }]
    const w = await mountAt('/iptv?source=s1')
    await w.find('[data-idx="0"] button[aria-haspopup="menu"]').trigger('click')
    await flushPromises()
    const items = w.findAll('[role="menuitemradio"]').map((b) => b.text())
    expect(items).toEqual(['Just add to favourites', 'News'])
    await w.findAll('[role="menuitemradio"]')[1].trigger('click')
    await flushPromises()
    expect(star).toHaveBeenCalledWith('netcast:s1', ref(0), 'Alpha 000', true, 4)
  })

  it('makes a new folder from the menu and files the channel into it', async () => {
    const w = await mountAt('/iptv?source=s1')
    await w.find('[data-idx="0"] button[aria-haspopup="menu"]').trigger('click')
    await flushPromises()
    await w.findAll('[role="menu"] button').find((b) => b.text() === 'New folder…')!.trigger('click')
    await flushPromises()
    await w.find('[role="menu"] input').setValue('Kids')
    await w.find('[role="menu"] form').trigger('submit')
    await flushPromises()
    expect(createFolder).toHaveBeenCalledWith('Kids')
    expect(star).toHaveBeenCalledWith('netcast:s1', ref(0), 'Alpha 000', true, 9)
  })

  it('moves a favourite with a drop on a folder of the navigation', async () => {
    library.folders = [{ id: 4, name: 'News' }]
    library.favourites = [{ provider: 'netcast:s1', channel: ref(0), name: 'Alpha 000', folderId: 0 }]
    const w = await mountAt('/iptv?scope=fav')
    const dt = { setData: () => undefined, effectAllowed: '' }
    await w.find('button[aria-label^="Play Alpha 000"]').element.closest('div[draggable="true"]')!.dispatchEvent(Object.assign(new Event('dragstart', { bubbles: true }), { dataTransfer: dt }))
    await flushPromises()
    const folder = w.findAll('nav ul ul li button').find((b) => b.text().startsWith('News'))!
    await folder.trigger('dragover')
    await folder.trigger('drop')
    await flushPromises()
    expect(moveToFolder).toHaveBeenCalledWith('netcast:s1', ref(0), 4)
  })

  it('shows the favourites by folder, with "No folder" first and empty folders as drop targets', async () => {
    library.folders = [{ id: 4, name: 'News' }, { id: 5, name: 'Kids' }]
    library.favourites = [
      { provider: 'netcast:s1', channel: ref(0), name: 'Alpha 000', folderId: 4 },
      { provider: 'netcast:s1', channel: ref(1), name: 'Beta 001', folderId: 0 },
    ]
    const w = await mountAt('/iptv?scope=fav')
    const heads = w.findAll('section h3').map((h) => h.text())
    expect(heads).toEqual(['No folder', 'News', 'Kids'])
    expect(w.text()).toContain('Drop a channel here.')
  })

  it('hides a channel and a group with a way back', async () => {
    const w = await mountAt('/iptv?source=s1')
    await w.find('[data-idx="0"] button[aria-haspopup="menu"]').trigger('click')
    await flushPromises()
    await w.findAll('[role="menuitem"]').find((b) => b.text() === 'Hide this channel')!.trigger('click')
    await flushPromises()
    expect(hide).toHaveBeenCalledWith('channel', 'netcast:s1', ref(0), 'Alpha 000', true)
    expect(w.text()).not.toContain('Alpha 000')
    expect(w.text()).toContain('Hidden (1)')
    await w.findAll('nav button').find((b) => b.text().startsWith('Hidden'))!.trigger('click')
    await flushPromises()
    await w.findAll('button').find((b) => b.text() === 'Show again')!.trigger('click')
    await flushPromises()
    expect(hide).toHaveBeenLastCalledWith('channel', 'netcast:s1', ref(0), 'Alpha 000', false)
  })

  it('leaves a hidden group out of the navigation', async () => {
    library.hidden = [{ kind: 'group', provider: 'netcast:s2', key: 'Sport', name: 'Sport' }]
    const w = await mountAt('/iptv?source=s2')
    const groups = w.findAll('[data-test="group-chips"] button').map((l) => l.text())
    expect(groups.some((g) => g.startsWith('Sport'))).toBe(false)
    expect(groups.some((g) => g.startsWith('DE | News'))).toBe(true)
  })

  it('keeps adult channels out of sight until asked for, and only offers that to a profile that may', async () => {
    const adult = { id: 999, name: 'Night 1', group: 'XXX | Night', host: 'h', scheme: 'http', adult: true }
    const orig = channels.length
    channels.push(adult)
    try {
      const w = await mountAt('/iptv?scope=all')
      expect(w.find('input[type="checkbox"]').exists()).toBe(false) // the profile may not see them
      library.adultAllowed = true
      const w2 = await mountAt('/iptv?scope=all')
      await w2.find('input[type="search"]').setValue('night')
      await flushPromises()
      expect(w2.text()).toContain('No channel matches')
      await w2.find('input[type="checkbox"]').setValue(true)
      await flushPromises()
      expect(w2.text()).toContain('Night 1')
      expect(localStorage.getItem('dreamhub.iptv.showAdult')).toBe('1')
    } finally {
      channels.length = orig
    }
  })

  it('gives a favourite migrated by name its channel\'s identity', async () => {
    library.favourites = [{ provider: 'netcast:s1', channel: 'name:Alpha 000', name: 'Alpha 000', folderId: 0 }]
    await mountAt('/iptv?scope=fav')
    expect(rekey).toHaveBeenCalledWith('netcast:s1', 'Alpha 000', ref(0))
  })

  it('says so when a favourite is gone from its provider and offers the same name from another', async () => {
    library.favourites = [{ provider: 'netcast:s1', channel: 't:gone', name: 'Alpha 000', folderId: 0 }]
    const w = await mountAt('/iptv?scope=fav')
    expect(w.text()).toContain('No longer available')
    await w.findAll('button').find((b) => b.text().startsWith('Use the one from'))?.trigger('click')
    await flushPromises()
    expect(star).toHaveBeenCalledWith('netcast:s2', ref(0), 'Alpha 000', true, 0)
    expect(star).toHaveBeenCalledWith('netcast:s1', 't:gone', 'Alpha 000', false)
  })

  it('opens a folder\'s missing providers again and asks a second time before handing the folder over', async () => {
    library.folders = [{ id: 5, name: 'Mine' }]
    library.favourites = [{ provider: 'netcast:s1', channel: ref(0), name: 'Alpha 000', folderId: 5 }]
    const listed = { token: 't', name: 'Mine', source: '', fromFile: false, folderId: 5, groups: [], skipped: [], truncated: false, limit: 5000 }
    folderList
      .mockResolvedValueOnce({ ...listed, channels: [], missing: ['Alpha 000'], missingProviders: ['netcast:s1'] })
      .mockResolvedValueOnce({ ...listed, channels: [{ id: 0, name: 'Alpha 000', host: 'h', scheme: 'http' }], missing: [] })
    const w = await mountAt('/iptv?scope=fav')
    await w.findAll('button').find((b) => b.text() === 'To bouquet…')!.trigger('click')
    await flushPromises()
    expect(folderList).toHaveBeenCalledTimes(2)
    // the bouquet is made on this page, in a panel, with the channels ticked
    expect(routerRef.currentRoute.value.path).toBe('/iptv')
    expect(w.find('[data-test="bouquet-panel"]').text()).toContain('Make a bouquet from “Mine”')
    expect(w.find('[data-test="bouquet-panel"]').text()).toContain('1 of 1 ticked')
  })

  it('does not open the folder guide of "No folder" by itself', async () => {
    library.favourites = [{ provider: 'netcast:s1', channel: ref(0), name: 'Alpha 000', folderId: 0 }]
    const w = await mountAt('/iptv?scope=fav')
    expect(folderList).not.toHaveBeenCalled()
    expect(w.text()).not.toContain('Guide of the folder')
  })

  it('says which provider could not be opened, with the answer and a retry', async () => {
    failRead = 's2'
    const w = await mountAt('/iptv')
    const banner = w.find('[data-test="provider-failed"]')
    expect(banner.text()).toContain('“Samsung” could not be opened.')
    failRead = ''
    await banner.find('button').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="provider-failed"]').exists()).toBe(false)
  })

  it('opens Settings for the provider that failed, from the banner', async () => {
    failRead = 's2'
    const w = await mountAt('/iptv')
    await w.find('[data-test="banner-settings"]').trigger('click')
    expect(w.find('[data-test="manage"]').attributes('data-initial')).toBe('s2')
    failRead = ''
  })

  it('opens the sheet or dialog an old link asked for (?open=) and drops the word from the address', async () => {
    const sheet = await mountAt('/iptv?open=sources')
    expect(sheet.find('[data-test="sheet"]').exists()).toBe(true)
    expect(routerRef.currentRoute.value.query.open).toBeUndefined()
    const manage = await mountAt('/iptv?open=manage')
    expect(manage.find('[data-test="manage"]').exists()).toBe(true)
    const add = await mountAt('/iptv?open=add')
    expect(add.find('[data-test="add-dialog"]').exists()).toBe(true)
    const nothing = await mountAt('/iptv?open=nonsense')
    expect(nothing.find('[data-test="sheet"]').exists()).toBe(false)
    expect(nothing.find('[data-test="manage"]').exists()).toBe(false)
  })

  it('shows a badge with the number of problems on Sources & programme and opens the sheet at a source', async () => {
    failRead = 's2'
    const w = await mountAt('/iptv')
    expect(w.find('[data-test="sources-sheet"]').text()).toContain('Sources & programme')
    expect(w.find('[data-test="sources-sheet"] span').text()).toBe('1')
    await w.findAll('[data-test="source-menu"]')[1].trigger('click')
    await w.find('[data-test="source-programme"]').trigger('click')
    expect(w.find('[data-test="sheet"]').attributes('data-focus')).toBe('s2')
    failRead = ''
  })

  it('refreshes one source from its menu by reading it again', async () => {
    const w = await mountAt('/iptv?source=s1')
    readCalls.length = 0
    await w.findAll('[data-test="source-menu"]')[0].trigger('click')
    await w.find('[data-test="source-refresh"]').trigger('click')
    await flushPromises()
    expect(readCalls).toEqual(['s1'])
  })

  it('opens Add source from the navigation', async () => {
    const w = await mountAt('/iptv')
    await w.find('[data-test="add-source"]').trigger('click')
    expect(w.find('[data-test="add-dialog"]').exists()).toBe(true)
  })

  it('filters the sources by TV and Radio', async () => {
    const w = await mountAt('/iptv')
    expect(w.text()).toContain('Pluto')
    await w.find('[data-test="kind-radio"]').trigger('click')
    expect(w.find('[data-test="netcast-row"]').exists()).toBe(false)
    await w.find('[data-test="kind-tv"]').trigger('click')
    expect(w.find('[data-test="netcast-row"]').exists()).toBe(true)
  })

  it('counts in the navigation what the list shows, not the adult channels', async () => {
    adultInS2 = true
    const w = await mountAt('/iptv?source=s2')
    const item = w.findAll('nav li button').find((b) => b.text().startsWith('Samsung'))!
    expect(item.text()).toBe('Samsung3')
  })

  it('offers the folders at the first star of a visit, once', async () => {
    library.folders = [{ id: 4, name: 'News' }]
    const w = await mountAt('/iptv?source=s1')
    await w.find('[data-idx="0"] button[aria-pressed]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="star-note"]').text()).toContain('Put it in a folder:')
    await w.find('[data-test="star-note"] button').trigger('click')
    await flushPromises()
    expect(moveToFolder).toHaveBeenCalledWith('netcast:s1', ref(0), 4)
    expect(w.find('[data-test="star-note"]').exists()).toBe(false)
    await w.find('[data-idx="1"] button[aria-pressed]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="star-note"]').exists()).toBe(false)
  })

  it('keeps "Make a bouquet…" as the folder\'s main button and the rest in a menu', async () => {
    library.folders = [{ id: 5, name: 'Mine' }]
    library.favourites = [{ provider: 'netcast:s1', channel: ref(0), name: 'Alpha 000', folderId: 5 }]
    const w = await mountAt('/iptv?scope=fav')
    expect(w.find('[data-test="folder-bouquet"]').classes()).toContain('btn-primary')
    expect(w.findAll('button').some((b) => b.text() === 'Rename')).toBe(false)
    await w.find('[data-test="folder-menu"]').trigger('click')
    expect(w.findAll('[role="menuitem"]').map((b) => b.text())).toEqual(['Rename', 'Change order', 'Move the folder Mine up', 'Move the folder Mine down', 'Delete'])
    await w.findAll('[role="menuitem"]').find((b) => b.text() === 'Delete')!.trigger('click')
    expect(w.text()).toContain('Delete')
    expect(w.find('[role="menu"]').exists()).toBe(false)
    expect(w.findAll('button').some((b) => b.text() === 'Yes, delete' || b.text().toLowerCase().includes('delete'))).toBe(true)
  })

  it('ticks several channels and files them all in a folder in one go', async () => {
    library.folders = [{ id: 4, name: 'News' }]
    const w = await mountAt('/iptv?source=s1')
    await w.find('[data-test="select-mode"]').trigger('click')
    expect(w.find('[data-test="selection-bar"]').text()).toContain('0 channels selected')
    await w.find('[data-idx="0"] button[aria-pressed]').trigger('click')
    await w.find('[data-idx="1"] button[aria-pressed]').trigger('click')
    expect(play).not.toHaveBeenCalled() // a click ticks, it does not play
    expect(w.find('[data-test="selection-bar"]').text()).toContain('2 channels selected')
    await w.find('[data-test="file-into"]').trigger('click')
    await w.findAll('[data-test="selection-bar"] button').find((b) => b.text() === 'News')!.trigger('click')
    await flushPromises()
    expect(star).toHaveBeenCalledWith('netcast:s1', ref(0), 'Alpha 000', true, 4)
    expect(star).toHaveBeenCalledWith('netcast:s1', ref(2), 'Alpha 002', true, 4)
    expect(w.find('[data-test="selection-bar"]').text()).toContain('0 channels selected')
  })

  const picked = (over: Record<string, unknown> = {}) => ({
    token: 'tk',
    name: 'x',
    source: '',
    fromFile: false,
    folderId: 0,
    groups: [],
    skipped: [],
    truncated: false,
    limit: 5000,
    missing: [],
    channels: [{ id: 0, name: 'Alpha 000', host: 'h', scheme: 'http' }],
    ...over,
  })

  it('makes a bouquet of the ticked channels, in the same panel as a folder', async () => {
    pickList.mockResolvedValueOnce(picked({ channels: [{ id: 0, name: 'Alpha 000', host: 'h', scheme: 'http' }, { id: 1, name: 'Alpha 002', host: 'h', scheme: 'http' }] }))
    const w = await mountAt('/iptv?source=s1')
    await w.find('[data-test="select-mode"]').trigger('click')
    await w.find('[data-idx="0"] button[aria-pressed]').trigger('click')
    await w.find('[data-idx="2"] button[aria-pressed]').trigger('click')
    await w.find('[data-test="select-bouquet"]').trigger('click')
    await flushPromises()
    expect(pickList).toHaveBeenCalledWith({ items: [{ provider: 'netcast:s1', channel: ref(0), name: 'Alpha 000' }, { provider: 'netcast:s1', channel: ref(4), name: 'Alpha 004' }] })
    const panel = w.find('[data-test="bouquet-panel"]')
    expect(panel.text()).toContain('Make a bouquet from “Selection”')
    expect(panel.find('[data-test="panel-link-note"]').exists()).toBe(false) // only a folder stays linked
  })

  it('opens "Let the assistant look" for the ticked channels, and looks at nothing without a tick', async () => {
    lookAt.mockResolvedValue({ channels: [], missing: 0, guideLoading: false })
    const w = await mountAt('/iptv?source=s1')
    await w.find('[data-test="select-mode"]').trigger('click')
    expect(w.find('[data-test="select-look"]').attributes('disabled')).toBeDefined()
    await w.find('[data-idx="0"] button[aria-pressed]').trigger('click')
    await w.find('[data-idx="2"] button[aria-pressed]').trigger('click')
    await w.find('[data-test="select-look"]').trigger('click')
    await flushPromises()
    expect(lookAt).toHaveBeenCalledWith([{ provider: 'netcast:s1', channel: ref(0) }, { provider: 'netcast:s1', channel: ref(4) }])
    expect(w.find('[data-test="look-sheet"]').exists()).toBe(true)
  })

  it('marks which channels have a programme, and can show only those without (K2)', async () => {
    const w = await mountAt('/iptv?source=s2')
    expect(w.find('[data-test="guide-mark"]').exists()).toBe(false) // nothing is asked until a person asks
    expect(guideState).not.toHaveBeenCalled()
    await w.find('[data-test="guide-check"]').trigger('click')
    await flushPromises()
    const asked = guideState.mock.calls[0][0].map((c) => c.channel).sort()
    expect(asked).toEqual(channels2.map((c) => ref(c.id)).sort())
    expect(w.find('[data-test="guide-summary"]').text()).toContain('3 of 5 channels have a programme · 2 without')
    expect(w.findAll('[data-test="guide-mark"]')).toHaveLength(5)
    expect(await axeViolations(w.element)).toEqual([])
    await w.find('[data-test="guide-only-missing"]').setValue(true)
    await flushPromises()
    expect(w.findAll('[data-test="guide-mark"]')).toHaveLength(2)
    await w.find('[data-test="guide-hide"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="guide-summary"]').exists()).toBe(false)
    expect(w.findAll('[data-test="guide-mark"]')).toHaveLength(0)
  })

  it('makes a bouquet of one channel from its menu, and of a whole source from its header', async () => {
    pickList.mockResolvedValue(picked())
    const w = await mountAt('/iptv?source=s1')
    await w.find('[data-idx="0"] button[aria-haspopup]').trigger('click')
    await flushPromises()
    await w.find('[data-test="menu-bouquet"]').trigger('click')
    await flushPromises()
    expect(pickList).toHaveBeenLastCalledWith({ items: [{ provider: 'netcast:s1', channel: ref(0), name: 'Alpha 000' }] })
    expect(w.find('[data-test="bouquet-panel"]').text()).toContain('Make a bouquet from “Alpha 000”')
    await w.find('button[aria-label="Close"]').trigger('click')
    await w.find('[data-test="source-bouquet"]').trigger('click')
    await flushPromises()
    expect(pickList).toHaveBeenLastCalledWith({ provider: 'netcast:s1', group: undefined, name: 'Pluto' })
    expect(w.find('[data-test="bouquet-panel"]').text()).toContain('Make a bouquet from “Pluto”')
  })

  it('lists what could not be taken into a bouquet, with the reason', async () => {
    pickList.mockResolvedValueOnce(picked({ leftOut: [{ name: 'Night', reason: 'adult' }, { name: 'Far', reason: 'not_open' }] }))
    const w = await mountAt('/iptv?source=s1')
    await w.find('[data-test="select-mode"]').trigger('click')
    await w.find('[data-idx="0"] button[aria-pressed]').trigger('click')
    await w.find('[data-test="select-bouquet"]').trigger('click')
    await flushPromises()
    const left = w.find('[data-test="panel-left-out"]').text()
    expect(left).toContain('2 channels excluded')
    expect(left).toContain('Night · adult group, not for this profile')
    expect(left).toContain('Far · its source is not open')
  })

  it('orders a folder from its menu and ends with Done', async () => {
    library.folders = [{ id: 5, name: 'Mine' }]
    library.favourites = [
      { provider: 'netcast:s1', channel: ref(0), name: 'Alpha 000', folderId: 5 },
      { provider: 'netcast:s1', channel: ref(1), name: 'Alpha 001', folderId: 5 },
    ]
    const w = await mountAt('/iptv?scope=fav')
    await w.find('[data-test="folder-menu"]').trigger('click')
    await w.find('[data-test="folder-order-open"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="folder-order"]').exists()).toBe(true)
    await w.find('[data-test="order-done"]').trigger('click')
    expect(w.find('[data-test="folder-order"]').exists()).toBe(false)
  })

  it('shows the song a radio station plays on its tile, and no programme line', async () => {
    radioInS2 = true
    const w = await mountAt('/iptv?source=s2')
    expect(radioTitles).toHaveBeenCalledWith('tok-s2', [4])
    const tile = w.find('[data-idx="2"]') // Alpha 004, the station (names sort)
    expect(tile.find('[data-test="radio-title"]').text()).toContain('Song 4')
    expect(tile.find('[role="progressbar"]').exists()).toBe(false)
    // the guide is not asked for a station
    expect(guideCalls.flat().includes(4)).toBe(false)
    // a television channel next to it has no title
    expect(w.find('[data-idx="0"] [data-test="radio-title"]').exists()).toBe(false)
  })

  it('lists the same channel once in All and a search, "from n sources", and as the source has it inside a source', async () => {
    sameGroups = [[{ provider: 'netcast:s1', channel: ref(1) }, { provider: 'netcast:s2', channel: ref(1) }]]
    const w = await mountAt('/iptv?scope=all')
    await w.find('input[type="search"]').setValue('beta 001')
    await flushPromises()
    expect(w.text()).toContain('1 channel')
    expect(w.findAll('[data-idx]').length).toBe(1)
    expect(w.find('[data-test="from-sources"]').text()).toBe('from 2 sources')
    const inside = await mountAt('/iptv?source=s2')
    expect(inside.text()).toContain('5 channels')
    expect(inside.find('[data-test="from-sources"]').exists()).toBe(false)
  })

  it('offers the programme grid for a small source and says to use a folder for a large one', async () => {
    const small = await mountAt('/iptv?source=s2')
    await small.find('[data-test="view-programme"]').trigger('click')
    await flushPromises()
    expect(localStorage.getItem('dreamhub.iptv.viewMode')).toBe('programme')
    expect(small.find('[role="region"]').exists()).toBe(true)
    expect(channelGuide).toHaveBeenCalledTimes(5)
    expect(channelGuide.mock.calls[0]).toEqual(['tok-s2', 0])
    expect(small.find('[data-test="programme-big"]').exists()).toBe(false)
    expect(small.find('[data-test="select-mode"]').attributes('disabled')).toBeDefined()

    const big = await mountAt('/iptv?source=s1')
    expect(big.find('[data-test="programme-big"]').text()).toContain('Put the ones you watch in a folder')
    await big.find('[data-test="programme-to-tiles"]').trigger('click')
    await flushPromises()
    expect(big.find('[data-test="programme-big"]').exists()).toBe(false)
    expect(big.find('[data-idx="0"]').exists()).toBe(true)
    const all = await mountAt('/iptv?scope=all')
    await all.find('[data-test="view-programme"]').trigger('click')
    await flushPromises()
    expect(all.find('[data-test="programme-big"]').exists()).toBe(true)
  })

  it('has chips for the groups above a source, and picking one narrows the list', async () => {
    const w = await mountAt('/iptv?source=s1')
    const chips = w.findAll('[data-test="group-chips"] button')
    expect(chips.map((c) => c.text())).toEqual(['All', 'DE | News 200', 'Sport 100'])
    expect(chips[0].attributes('aria-pressed')).toBe('true')
    await chips[2].trigger('click')
    await flushPromises()
    expect(routerRef.currentRoute.value.query.group).toBe('Sport')
    expect(w.findAll('[data-test="group-chips"] button')[2].attributes('aria-pressed')).toBe('true')
  })

  it('says in the header whether the bouquet made from a source is in line', async () => {
    sourceLink = { linked: true, state: 'differs', bouquet: 'Pluto (TV)', new: 2, removed: 1, changed: 0, reorder: false }
    const w = await mountAt('/iptv?source=s2')
    expect(sourceBouquet).toHaveBeenCalledWith('netcast:s2', undefined)
    const note = w.find('[data-test="folder-link-state"]')
    expect(note.text()).toContain('Pluto (TV)')
    expect(note.text()).toContain('2 new, 1 removed')
    expect(w.find('[data-test="bring-in-line"]').exists()).toBe(true)
    expect(w.find('[data-test="forget-link"]').exists()).toBe(true)
  })

  it('does not show the A–Z strip for a short list', async () => {
    const short = await mountAt('/iptv?source=s2')
    expect(short.find('nav[aria-label="Jump to a letter"]').exists()).toBe(false)
  })

  it('has no accessibility violations in tiles, in the list, with the strip and the chips, and in the programme note', async () => {
    sourceLink = { linked: true, state: 'in_line', bouquet: 'Pluto (TV)', new: 0, removed: 0, changed: 0, reorder: false }
    const w = await mountAt('/iptv?source=s1')
    expect(w.find('nav[aria-label="Jump to a letter"]').exists()).toBe(true)
    expect(await axeViolations(w.element)).toEqual([])
    await w.find('button[aria-label="List"]').trigger('click')
    await flushPromises()
    expect(await axeViolations(w.element)).toEqual([])
    await w.find('[data-test="view-programme"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="programme-big"]').exists()).toBe(true)
    expect(await axeViolations(w.element)).toEqual([])
    // Three axe runs: slow on a loaded machine, so the default 5 s is not enough.
  }, 60_000)
})

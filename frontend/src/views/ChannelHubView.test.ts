import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import ChannelHubView from './ChannelHubView.vue'
import ChannelFinder from '@/components/channels/ChannelFinder.vue'
import { useBoxesStore } from '@/stores/boxes'

const calls: string[] = []
let withStreams = true
let payKnown = true
let vavoo: Record<string, unknown> = { state: 'notNeeded', enabled: true, entries: 0, memoryMB: 40 }
let issues: unknown[] = []
let boxCount = 1
let duplicates: { entries: { name: string; keep: boolean }[] }[] = []
// A bouquet's rows can be held back (gate) or replaced, to play late answers.
let bouquetGates: Record<string, ReturnType<typeof gate>> = {}
let bouquetEntries: Record<string, { ref: string; name: string; picon: boolean }[]> = {}
const gate = () => {
  let open!: () => void
  let reject!: (reason: Error) => void
  const promise = new Promise<void>((resolve, fail) => {
    open = resolve
    reject = fail
  })
  return { promise, open, reject }
}
const stream = (ref: string, name: string, kind: 'tv' | 'radio', bouquets: string[]) => ({ ref, name, kind, firstSeen: 1, bouquets, stream: 'netcast' as const })

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    channels: {
      bouquets: async () => ({ bouquets: [{ ref: 'b1', name: 'Mine', kind: 'tv', count: 2, feeds: ['Shield living room'] }, { ref: 'b2', name: 'Other', kind: 'tv', count: 1 }], editor: true }),
      bouquet: async (ref: string) => {
        if (bouquetGates[ref]) await bouquetGates[ref].promise
        return {
          entries: bouquetEntries[ref] ?? [
            { ref: 'r1', name: 'Das Erste', picon: true, pay: true },
            { ref: '4097:s1', name: 'Alpen Journal', picon: false, stream: 'netcast', source: 'bigtv', locked: true },
            { ref: 'r3', name: 'Freie Welle', picon: true },
          ],
        }
      },
      all: async (_refresh: boolean, streams: boolean) => {
        calls.push(`all streams=${streams}`)
        return {
          channels: [
            { ref: 'r1', name: 'Das Erste', kind: 'tv', provider: 'ARD', firstSeen: 1, bouquets: ['Mine'], pay: true, satellite: '192' },
            { ref: 'r2', name: 'SWR Radio', kind: 'radio', firstSeen: 1, bouquets: [], satellite: '130' },
            ...(withStreams ? [stream('4097:s1', 'Alpen Journal', 'tv', ['Mine']), stream('4097:s2', 'Jazz Stream', 'radio', ['Radio mix'])] : []),
          ],
          refreshedAt: 1,
          since: 0,
          satellites: [{ key: '130', name: 'Hotbird 13.0E', count: 1 }, { key: '192', name: 'Astra 19.2E', count: 1 }],
        }
      },
      access: async () => ({ payKnown: payKnown, lockKnown: true, parentalConfigured: true, locked: 1 }),
      vavooProxy: async () => vavoo,
      check: async () => ({ issues }),
      picons: async () => ({ sets: [{ name: 'Set A', path: '/a', covered: 3 }], total: 4, chosen: '' }),
      backups: async () => ({ backups: [], dir: '/tmp' }),
      tidyDuplicates: async () => ({ scanned: 1, groups: duplicates }),
      satellites: async () => ({ found: true, source: '/etc/tuxbox/satellites.xml', satellites: [{ key: '192', name: 'Astra 19.2E', transponders: 1, services: 1, inUse: true }] }),
      logoSets: async () => ({ sets: [], custom: false }),
      logoSearch: async () => ({ results: [] }),
    },
  },
}))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))

async function mountAt(url: string) {
  const pinia = createPinia()
  setActivePinia(pinia)
  useBoxesStore().boxes = Array.from({ length: boxCount }, (_, i) => ({ id: `b${i}`, name: `Box ${i}`, allowed: true }) as never)
  useBoxesStore().defaultId = 'b0'
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/channels', component: ChannelHubView }] })
  await router.push(url)
  const w = mount(ChannelHubView, {
    attachTo: document.body,
    global: {
      plugins: [i18n, pinia, router],
      stubs: {
        Icon: true,
        ChannelLogo: true,
        EntryEditSheet: { props: ['items', 'mode'], template: '<div data-test="entry-sheet">{{ mode }} {{ items[0].name }}</div>' },
        ChannelSyncPanel: { template: '<div data-test="sync" />' },
        RouterLink: { props: ['to'], template: '<a data-test="router-link" :href="to"><slot /></a>' },
        IptvEntrySheet: { props: ['entry'], template: '<div data-test="sheet">{{ entry.name }}</div>' },
        BouquetTransferSheet: { props: ['mode', 'bouquet', 'embedded'], template: '<div data-test="transfer">{{ mode }} {{ bouquet?.name }}</div>' },
        ChannelLogoPicker: { props: ['channel'], template: '<div data-test="picker">{{ channel.name }}</div>' },
        ChannelSideSheet: { props: { row: Object, readonly: Boolean }, emits: ['close', 'edit', 'stream'], template: '<div data-test="read-sheet">{{ row.name }}<span v-if="readonly"> readonly</span><button data-test="to-edit" @click="$emit(\'edit\')" /><button data-test="to-stream" @click="$emit(\'stream\')" /></div>' },
      },
    },
  })
  await flushPromises()
  return w
}

beforeEach(() => {
  bouquetGates = {}
  bouquetEntries = {}
  calls.length = 0
  withStreams = true
  payKnown = true
  duplicates = []
  vavoo = { state: 'notNeeded', enabled: true, entries: 0, memoryMB: 40 }
  issues = []
  boxCount = 1
})

describe('Bouquets used by a feed', () => {
  it('says on the card which feed carries the bouquet, and only there', async () => {
    const w = await mountAt('/channels')
    const notes = w.findAll('[data-test="bouquet-feeds"]')
    expect(notes).toHaveLength(1)
    expect(notes[0].text()).toBe('In feed Shield living room')
    w.unmount()
  })
})

describe('Channel list: internet channels', () => {
  it('opens the channel sheet from the name of an internet entry, the same one as for a box channel', async () => {
    const w = await mountAt('/channels')
    const open = w.findAll('[data-test="row-open"]').find((b) => b.text() === 'Alpen Journal')!
    await open.trigger('click')
    expect(w.find('[data-test="read-sheet"]').text()).toBe('Alpen Journal readonly')
    expect(w.findAll('button').filter((b) => b.text() === 'Details…')).toHaveLength(0)
    w.unmount()
  })

  it('has two filters, Kind and Origin, that combine', async () => {
    const w = await mountAt('/channels?tab=find')
    expect(calls).toEqual(['all streams=true'])
    const groups = w.findAll('[role="group"]')
    expect(groups.map((g) => g.attributes('aria-label'))).toEqual(['Kind', 'Origin', 'Access'])
    expect(groups[0].findAll('button').map((b) => b.text())).toEqual(['All', 'TV', 'Radio'])
    expect(groups[1].findAll('button').map((b) => b.text())).toEqual(['All', 'Tuner', 'IPTV'])
    const names = () => w.findAll('li .truncate.text-text').map((x) => x.text())
    const press = async (group: number, label: string) => {
      await w.findAll('[role="group"]')[group].findAll('button').find((b) => b.text() === label)!.trigger('click')
    }
    expect(names()).toEqual(['Das Erste', 'SWR Radio', 'Alpen Journal', 'Jazz Stream'])
    await press(1, 'IPTV')
    expect(names()).toEqual(['Alpen Journal', 'Jazz Stream'])
    // the chips that mean nothing for a stream are gone
    expect(w.findAll('button').map((b) => b.text())).not.toContain('New since the scan')
    await press(0, 'Radio')
    expect(names()).toEqual(['Jazz Stream'])
    await press(1, 'Tuner')
    expect(names()).toEqual(['SWR Radio'])
    await press(1, 'All')
    await press(0, 'TV')
    expect(names()).toEqual(['Das Erste', 'Alpen Journal'])
    expect(w.findAll('button').map((b) => b.text())).toContain('New since the scan')
    // Details… opens the same sheet
    await w.findAll('button').filter((b) => b.text() === 'Details…')[0].trigger('click')
    expect(w.find('[data-test="sheet"]').text()).toBe('Alpen Journal')
    expect(await axeViolations(w.element)).toEqual([])
    w.unmount()
  })

  it('still understands the old link ?kind=iptv (and ?kind=radio, ?kind=tv)', async () => {
    const pressed = (w: Awaited<ReturnType<typeof mountAt>>) =>
      w.findAll('[role="group"]').map((g) => g.findAll('button').find((b) => b.attributes('aria-pressed') === 'true')!.text())
    const names = (w: Awaited<ReturnType<typeof mountAt>>) => w.findAll('li .truncate.text-text').map((x) => x.text())
    let w = await mountAt('/channels?tab=find&kind=iptv')
    expect(pressed(w)).toEqual(['All', 'IPTV', 'All'])
    expect(names(w)).toEqual(['Alpen Journal', 'Jazz Stream'])
    w.unmount()
    w = await mountAt('/channels?tab=find&kind=radio')
    expect(pressed(w)).toEqual(['Radio', 'Tuner', 'All'])
    expect(names(w)).toEqual(['SWR Radio'])
    w.unmount()
    w = await mountAt('/channels?tab=find&kind=tv')
    expect(names(w)).toEqual(['Das Erste'])
    w.unmount()
  })

  it('the old link ?kind=iptv filters the bouquet it opens on, and a link to the finder leaves the bouquet alone', async () => {
    const pressed = (w: Awaited<ReturnType<typeof mountAt>>) =>
      w.findAll('[role="group"]').map((g) => g.findAll('button').find((b) => b.attributes('aria-pressed') === 'true')?.text())
    let w = await mountAt('/channels?kind=iptv')
    expect(pressed(w).slice(0, 2)).toEqual(['All', 'IPTV'])
    w.unmount()
    w = await mountAt('/channels')
    expect(pressed(w).slice(0, 2)).toEqual(['All', 'All'])
    w.unmount()
  })

  it('the empty IPTV filter points to IPTV', async () => {
    withStreams = false
    const w = await mountAt('/channels?tab=find&kind=iptv')
    const hint = w.find('[data-test="filter-empty"]')
    expect(hint.text()).toContain('Internet channels are chosen under IPTV')
    expect(hint.find('a').attributes('href')).toBe('/iptv')
    w.unmount()
  })

  it('marks IPTV in the bouquet, and the Origin filter works there too', async () => {
    const w = await mountAt('/channels')
    const badges = () => w.findAll('[data-test="stream-badge"]').map((b) => b.text())
    expect(badges()).toEqual(['Netcast · bigtv'])
    const origin = w.findAll('[role="group"]')[1]
    await origin.findAll('button').find((b) => b.text() === 'Tuner')!.trigger('click')
    expect(w.findAll('li h3, li .truncate.text-text').map((x) => x.text())).toEqual(['Das Erste', 'Freie Welle'])
    await origin.findAll('button').find((b) => b.text() === 'IPTV')!.trigger('click')
    expect(w.findAll('li .truncate.text-text').map((x) => x.text())).toEqual(['Alpen Journal'])
    await w.findAll('[role="group"]')[0].findAll('button').find((b) => b.text() === 'Radio')!.trigger('click')
    expect(w.find('[data-test="filter-empty"]').text()).toContain('chosen under IPTV')
    w.unmount()
  })

  it('puts the search for one channel’s logo at the end, after the sets (R3)', async () => {
    const w = await mountAt('/channels?tab=picons')
    const text = w.text()
    expect(text.indexOf('Logo for a single channel')).toBeGreaterThan(-1)
    expect(text.indexOf('Logo for a single channel')).toBeGreaterThan(text.indexOf('Logo sets of the box'))
    w.unmount()
  })
})

describe('Channel list: pay mark, lock, picture, IPTV pointer', () => {
  it('shows the Pay and Locked marks of the box in the bouquet', async () => {
    const w = await mountAt('/channels')
    const lis = w.findAll('ol > li')
    expect(lis[0].find('[data-test="pay-badge"]').exists()).toBe(true)
    expect(lis[1].find('[data-test="lock-badge"]').exists()).toBe(true)
    expect(lis[2].find('[data-test="pay-badge"]').exists()).toBe(false)
    w.unmount()
  })

  it('filters the bouquet by free or pay', async () => {
    const w = await mountAt('/channels')
    const press = (label: string) => w.find('[data-test="access-filter"]').findAll('button').find((b) => b.text() === label)!.trigger('click')
    const names = () => w.findAll('ol > li').map((li) => li.find('.truncate').text())
    expect(names()).toEqual(['Das Erste', 'Alpen Journal', 'Freie Welle'])
    await press('Encrypted')
    expect(names()).toEqual(['Das Erste'])
    await press('Free')
    expect(names()).toEqual(['Alpen Journal', 'Freie Welle'])
    w.unmount()
  })

  it('filters the finder by free or pay too, and says when the box could not tell', async () => {
    const w = await mountAt('/channels?tab=find')
    expect(w.find('[data-test="access-unknown"]').exists()).toBe(false)
    await w.find('[data-test="access-filter"]').findAll('button').find((b) => b.text() === 'Encrypted')!.trigger('click')
    expect(w.findAll('li .truncate.text-text').map((x) => x.text())).toEqual(['Das Erste'])
    w.unmount()
    payKnown = false
    const w2 = await mountAt('/channels?tab=find')
    expect(w2.find('[data-test="access-unknown"]').exists()).toBe(true)
    w2.unmount()
  })

  it('opens the one sheet of a channel, read only, from its picture or its name, and Edit goes into edit mode', async () => {
    const w = await mountAt('/channels')
    expect(w.find('[data-test="read-sheet"]').exists()).toBe(false)
    await w.findAll('[data-test="row-picture"]')[2].trigger('click')
    expect(w.find('[data-test="read-sheet"]').text()).toBe('Freie Welle readonly')
    await w.get('[data-test="to-edit"]').trigger('click')
    expect(w.find('[data-test="read-sheet"]').exists()).toBe(false)
    expect(w.find('[data-test="action-bar"]').exists()).toBe(true)
    w.unmount()
  })

  it('opens the stream dialog of the entry when the read-only sheet asks for a stream change', async () => {
    const w = await mountAt('/channels')
    await w.findAll('[data-test="row-open"]').find((b) => b.text() === 'Alpen Journal')!.trigger('click')
    await w.get('[data-test="to-stream"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="read-sheet"]').exists()).toBe(false)
    expect(w.find('[data-test="action-bar"]').exists()).toBe(true)
    expect(w.get('[data-test="entry-sheet"]').text()).toBe('edit Alpen Journal')
    w.unmount()
  })

  it('points an internet entry to IPTV, and a tuner channel not', async () => {
    const w = await mountAt('/channels')
    const links = w.findAll('[data-test="manage-iptv"]')
    expect(links).toHaveLength(1)
    expect(links[0].attributes('href')).toBe('/iptv')
    expect(links[0].text()).toBe('Manage under IPTV')
    w.unmount()
  })
})

describe('Channel list: one main action, the rest under More', () => {
  it('shows Edit and More; the other actions open with More, and Select and Tidy up are gone', async () => {
    const w = await mountAt('/channels')
    expect(w.find('[data-test="more-list"]').exists()).toBe(false)
    expect(w.find('[data-test="bouquet-rename"]').exists()).toBe(false)
    await w.get('[data-test="more-actions"]').trigger('click')
    expect(w.get('[data-test="bouquet-rename"]').text()).toBe('Rename')
    expect(w.get('[data-test="bouquet-sort"]').text()).toBe('Sort…')
    expect(w.get('[data-test="open-export"]').text()).toBe('Export…')
    expect(w.get('[data-test="bouquet-delete"]').text()).toBe('Delete')
    for (const gone of ['start-select', 'open-tidy']) expect(w.find(`[data-test="${gone}"]`).exists()).toBe(false)
    w.unmount()
  })
})

describe('Channel list: export and import', () => {
  it('opens the sheets from the bouquet page, one at a time', async () => {
    const w = await mountAt('/channels')
    expect(w.find('[data-test="transfer"]').exists()).toBe(false)
    await w.get('[data-test="more-actions"]').trigger('click')
    await w.get('[data-test="open-export"]').trigger('click')
    expect(w.get('[data-test="transfer"]').text()).toBe('export Mine')
    await w.get('[data-test="open-import"]').trigger('click')
    expect(w.get('[data-test="transfer"]').text()).toBe('import Mine')
    w.unmount()
  })
})

describe('Channel list: three tabs', () => {
  it('has Bouquets, Find channels and Tools, and no Table, Satellites, Logos or History tab', async () => {
    const w = await mountAt('/channels')
    const tabs = w.findAll('[role="tablist"] a, [role="tablist"] button, nav a').map((x) => x.text())
    expect(tabs).toEqual(['Bouquets', 'Find channels', 'Tools'])
    w.unmount()
  })

  it('shows the satellites and the history of changes under Tools, and the old tab addresses still land there', async () => {
    let w = await mountAt('/channels?tab=tools&section=satellites')
    expect(w.findAll('[data-test="satellite"]')).toHaveLength(1)
    w.unmount()
    w = await mountAt('/channels?tab=satellites')
    expect(w.findAll('[data-test="satellite"]')).toHaveLength(1)
    w.unmount()
    w = await mountAt('/channels?tab=history')
    expect(w.find('[data-test="history-tmp-note"]').exists()).toBe(true)
    w.unmount()
    w = await mountAt('/channels?tab=picons')
    expect(w.find('[data-test="tools"]').exists()).toBe(true)
    w.unmount()
  })

  it('has no Table: the old address shows the bouquets', async () => {
    const w = await mountAt('/channels?tab=table')
    expect(w.find('[data-test="table"]').exists()).toBe(false)
    expect(w.find('[data-test="start-edit"]').exists()).toBe(true)
    w.unmount()
  })
})

describe('Tools: the five sections and the read-only satellites (R3)', () => {
  const names = (w: Awaited<ReturnType<typeof mountAt>>) => w.findAll('[data-test^="tools-"]').filter((b) => b.element.tagName === 'BUTTON').map((b) => b.text())

  it('offers Logos, Export & Import, History, Check and Satellites; Copy from another box only with more than one box', async () => {
    let w = await mountAt('/channels?tab=tools')
    expect(names(w)).toEqual(['Logos', 'Export & Import', 'History', 'Check', 'Satellites'])
    w.unmount()
    boxCount = 2
    w = await mountAt('/channels?tab=tools')
    expect(names(w)).toEqual(['Logos', 'Export & Import', 'History', 'Check', 'Copy from another box', 'Satellites'])
    await w.get('[data-test="tools-copy"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="sync"]').exists()).toBe(true)
    w.unmount()
  })

  it('keeps the copy section away on a one-box household even by address', async () => {
    const w = await mountAt('/channels?tab=tools&section=copy')
    expect(w.find('[data-test="sync"]').exists()).toBe(false)
    expect(w.find('[data-test="logo-single"]').exists()).toBe(true)
    w.unmount()
  })

  it('exports any bouquet, not only the open one, and imports from the same page', async () => {
    const w = await mountAt('/channels?tab=tools&section=export')
    const transfers = w.findAll('[data-test="transfer"]').map((x) => x.text())
    expect(transfers).toEqual(['export Mine', 'import'])
    // the select shows the bouquet that is exported, not an empty choice
    expect((w.get('[data-test="export-bouquet"]').element as HTMLSelectElement).value).toBe('b1')
    await w.get('[data-test="export-bouquet"]').setValue('b2')
    expect(w.findAll('[data-test="transfer"]').map((x) => x.text())).toEqual(['export Other', 'import'])
    w.unmount()
  })

  it('puts the single-channel search at the end of Logos and says the check covers the bouquets', async () => {
    issues = [{ kind: 'noPicon', ref: 'r9', name: 'Nameless', bouquet: 'Mine' }, { kind: 'gone', ref: 'r8', name: 'Vanished', bouquet: 'Mine' }]
    const w = await mountAt('/channels?tab=tools&section=logos')
    const html = w.get('[data-test="tools"]').html()
    expect(html.indexOf('data-test="logo-missing"')).toBeLessThan(html.indexOf('data-test="logo-single"'))
    expect(w.get('[data-test="logo-missing"]').text()).toContain('channels of your bouquets')
    expect(w.get('[data-test="logo-missing"]').text()).toContain('Nameless')
    expect(w.find('[data-test="check-gone"]').exists()).toBe(false)
    w.unmount()
  })

  it('lists what the check finds in its own section, and says all is fine when it finds nothing', async () => {
    issues = [{ kind: 'gone', ref: 'r8', name: 'Vanished', bouquet: 'Mine' }, { kind: 'duplicate', ref: 'r1', name: 'Das Erste', bouquet: 'Mine' }]
    let w = await mountAt('/channels?tab=tools&section=check')
    expect(w.get('[data-test="check-gone"]').text()).toContain('Vanished')
    expect(w.get('[data-test="check-duplicate"]').text()).toContain('Das Erste')
    expect(w.find('[data-test="logo-missing"]').exists()).toBe(false)
    w.unmount()
    issues = []
    w = await mountAt('/channels?tab=check')
    expect(w.find('[data-test="check-allgood"]').exists()).toBe(true)
    w.unmount()
  })
})

describe('Channel list: the Vavoo helper is a warning only (R3)', () => {
  it('shows nothing while the helper runs, a warning with a link to IPTV when it does not', async () => {
    vavoo = { state: 'running', enabled: true, entries: 3, memoryMB: 40 }
    let w = await mountAt('/channels')
    expect(w.find('[data-test="vavoo-line"]').exists()).toBe(false)
    w.unmount()
    vavoo = { state: 'stopped', enabled: true, entries: 3, memoryMB: 40 }
    w = await mountAt('/channels')
    expect(w.get('[data-test="vavoo-warn"]').text()).toContain('3 entries here do not play')
    expect(w.get('[data-test="vavoo-open-iptv"]').attributes('href')).toBe('/iptv')
    expect(w.text()).not.toContain('Start now')
    w.unmount()
  })
})

describe('Channel list: the hint for duplicates', () => {
  it('says nothing when nothing stands twice', async () => {
    const w = await mountAt('/channels')
    expect(w.find('[data-test="duplicates-hint"]').exists()).toBe(false)
    w.unmount()
  })

  it('names what stands twice in the open bouquet', async () => {
    duplicates = [{ entries: [{ name: 'ATV', keep: true }, { name: 'ATV', keep: false }] }]
    const w = await mountAt('/channels')
    expect(w.get('[data-test="duplicates-hint"]').text()).toContain('ATV is in this bouquet twice')
    w.unmount()
  })
})

describe('Channel list: finding channels', () => {
  it('narrows the finder to one satellite, from the Satellites tab link or by hand', async () => {
    const names = (w: Awaited<ReturnType<typeof mountAt>>) => w.findAll('li .truncate.text-text').map((x) => x.text())
    let w = await mountAt('/channels?tab=find&satellite=192')
    expect(names(w)).toEqual(['Das Erste'])
    w.unmount()
    w = await mountAt('/channels?tab=find')
    expect(names(w)).toHaveLength(4)
    await w.get('[data-test="finder-reception"]').setValue('130')
    expect(names(w)).toEqual(['SWR Radio'])
    expect(w.get('[data-test="finder-reception"]').text()).toContain('Hotbird 13.0E (1)')
    w.unmount()
  })
})

  // W22: the finder's search and display filters survive a trip to another tab.
  it('keeps the typed search and a chosen filter when the tab is left and entered again', async () => {
    const w = await mountAt('/channels?tab=find')
    await w.get('[data-test="finder-search"]').setValue('Erste')
    await w.get('[data-test="finder-reception"]').setValue('192')
    const router = w.vm.$router
    await router.push({ query: { tab: 'bouquets' } })
    await flushPromises()
    expect(w.find('[data-test="finder-search"]').exists()).toBe(false)
    await router.push({ query: { tab: 'find' } })
    await flushPromises()
    expect((w.get('[data-test="finder-search"]').element as HTMLInputElement).value).toBe('Erste')
    expect((w.get('[data-test="finder-reception"]').element as HTMLSelectElement).value).toBe('192')
    w.unmount()
  })

// Review finding 2026-12-06: a late answer for an earlier bouquet replaced the rows
// of the bouquet that was selected afterwards, and the editor started from them.
describe('After the finder added a channel (F-035)', () => {
  it('shows the rows of the bouquet as they are now, so an edit starts from them', async () => {
    const w = await mountAt('/channels?tab=find')
    bouquetEntries = { b1: [{ ref: 'r1', name: 'Das Erste', picon: true }, { ref: 'new1', name: 'Added by the finder', picon: true }] }
    w.findComponent(ChannelFinder).vm.$emit('done', 'Added')
    await flushPromises()
    await w.vm.$router.push('/channels')
    await flushPromises()
    expect(w.text()).toContain('Added by the finder')
    w.unmount()
  })
})

describe('Switching bouquets quickly', () => {
  const pick = (w: Awaited<ReturnType<typeof mountAt>>, name: string) => w.findAll('button[aria-pressed]').find((b) => b.text().includes(name))!
  const names = (w: Awaited<ReturnType<typeof mountAt>>) => w.text()

  it('shows the rows of the bouquet that was selected last, whatever order the answers come in', async () => {
    const w = await mountAt('/channels')
    bouquetEntries = { b1: [{ ref: 'a1', name: 'Only in Mine', picon: true }], b2: [{ ref: 'b1', name: 'Only in Other', picon: true }] }
    bouquetGates = { b1: gate(), b2: gate() }
    await pick(w, 'Mine').trigger('click') // A
    await pick(w, 'Other').trigger('click') // B, selected last
    bouquetGates.b2.open() // B answers first …
    await flushPromises()
    bouquetGates.b1.open() // … A answers late
    await flushPromises()
    expect(pick(w, 'Other').attributes('aria-pressed')).toBe('true')
    expect(names(w)).toContain('Only in Other')
    expect(names(w)).not.toContain('Only in Mine')
    w.unmount()
  })

  it('keeps the later bouquet loading when the earlier one finishes first', async () => {
    const w = await mountAt('/channels')
    bouquetEntries = { b2: [{ ref: 'b1', name: 'Only in Other', picon: true }] }
    bouquetGates = { b1: gate(), b2: gate() }
    await pick(w, 'Mine').trigger('click')
    await pick(w, 'Other').trigger('click')
    bouquetGates.b1.open() // the earlier answer arrives while the later one is still on its way
    await flushPromises()
    expect(names(w)).toContain('Loading')
    expect(names(w)).not.toContain('Das Erste')
    bouquetGates.b2.open()
    await flushPromises()
    expect(names(w)).not.toContain('Loading')
    expect(names(w)).toContain('Only in Other')
    w.unmount()
  })
  it('keeps the selected rows visible when the previous bouquet fails late', async () => {
    const w = await mountAt('/channels')
    bouquetGates.b1 = gate()
    bouquetEntries.b2 = [{ ref: 'second', name: 'Only in Other', picon: true }]
    await pick(w, 'Mine').trigger('click')
    await pick(w, 'Other').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('Only in Other')
    bouquetGates.b1.reject(new Error('earlier bouquet unavailable'))
    await flushPromises()
    expect(pick(w, 'Other').attributes('aria-pressed')).toBe('true')
    expect(w.text()).toContain('Only in Other')
    w.unmount()
  })
})

import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import ChannelFinder from './ChannelFinder.vue'
import type { ChannelInfo } from '@/api/types'

const planBouquet = vi.fn()
const bouquet = vi.fn()
const apply = vi.fn()
const ch = (o: Partial<ChannelInfo> & { ref: string; name: string }): ChannelInfo => ({ kind: 'tv', firstSeen: 0, bouquets: [], ...o })
const channels: ChannelInfo[] = [
  ch({ ref: '1:0:19:1:1:1:C00000:0:0:0:', name: 'Das Erste HD', quality: 'hd', satellite: '192', provider: 'ARD', bouquets: ['Free TV'] }),
  ch({ ref: '1:0:1:2:1:1:C00000:0:0:0:', name: 'Neu Eins', satellite: '192', provider: 'Neu', new: true }),
  ch({ ref: '1:0:1:3:1:1:C00000:0:0:0:', name: 'Neu Zwei', satellite: '130', provider: 'Neu', pay: true }),
  ch({ ref: '1:0:1:4:1:1:EEEE0000:0:0:0:', name: 'Antenne Drei', satellite: 'T' }),
  ch({ ref: '1:0:2:5:1:1:C00000:0:0:0:', name: 'Radio Eins', kind: 'radio', satellite: '192' }),
  ch({ ref: '4097:0:1:0:0:0:0:0:0:0:http://x:Cam', name: 'Cam', stream: 'iptv', bouquets: ['Net'] }),
]
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    channels: {
      all: async () => ({ channels, since: 0, satellites: [{ key: '192', name: 'Astra', count: 3 }, { key: '130', count: 1 }, { key: 'T', count: 1 }] }),
      bouquet: (...a: unknown[]) => bouquet(...a),
      planBouquet: (...a: unknown[]) => planBouquet(...a),
    },
    plans: { apply: (...a: unknown[]) => apply(...a) },
  },
}))

const free = { ref: 'free', name: 'Free TV', kind: 'tv' as const, count: 1 }
const radio = { ref: 'radio', name: 'Radio', kind: 'radio' as const, count: 0 }

function mountFinder(props: Record<string, unknown> = {}, locale = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  return mount(ChannelFinder, {
    props: { bouquets: [free, radio], ...props },
    global: { plugins: [i18n], stubs: { ChannelLogo: true, RouterLink: { template: '<a><slot /></a>' }, PlanPreview: { props: ['confirmLabel'], emits: ['confirm'], template: '<div data-test="preview"><slot /><button data-test="confirm" @click="$emit(\'confirm\')">{{ confirmLabel }}</button></div>' } } },
  })
}
type W = ReturnType<typeof mountFinder>
const names = (w: W) => w.findAll('[data-test="finder-row"]').map((r) => r.find('.truncate').text())

beforeEach(() => {
  vi.clearAllMocks()
  bouquet.mockResolvedValue({ entries: [{ ref: '1:0:19:1:1:1:C00000:0:0:0:', name: 'Das Erste HD', picon: true }], revision: 'rev-free' })
  planBouquet.mockResolvedValue({ plan: { id: 'p1', changes: [{ type: 'channel.add', after: { name: 'Neu Eins' } }], warnings: [] } })
  apply.mockResolvedValue({})
})

describe('Sender finden', () => {
  it('lists the box’s channels and filters by Empfang, Qualität, Neu seit dem Suchlauf and In keinem Bouquet', async () => {
    const w = mountFinder()
    await flushPromises()
    expect(names(w)).toHaveLength(6)
    await w.get('[data-test="finder-reception"]').setValue('T')
    expect(names(w)).toEqual(['Antenne Drei'])
    expect(w.get('[data-test="finder-reception"]').text()).toContain('Antenna (DVB-T)')
    await w.get('[data-test="finder-reception"]').setValue('')
    await w.get('[data-test="finder-quality"]').setValue('hd')
    expect(names(w)).toEqual(['Das Erste HD'])
    await w.get('[data-test="finder-quality"]').setValue('')
    await w.get('[data-test="finder-onlyNew"]').trigger('click')
    expect(names(w)).toEqual(['Neu Eins'])
    await w.get('[data-test="finder-onlyNew"]').trigger('click')
    await w.get('[data-test="finder-onlyUnused"]').trigger('click')
    expect(names(w)).not.toContain('Das Erste HD')
    expect(names(w)).not.toContain('Cam')
  })

  it('freezes the destination while the preview is made and names that bouquet after (F-029)', async () => {
    const second = { ref: 'second', name: 'Second TV', kind: 'tv' as const, count: 0 }
    let release: (v: unknown) => void = () => {}
    planBouquet.mockReturnValue(new Promise((r) => (release = r)))
    const w = mountFinder({ bouquets: [free, second] })
    await flushPromises()
    await w.findAll('[data-test="finder-tick"]')[1].setValue(true)
    await w.get('[data-test="take"]').trigger('click')
    await w.get('[data-test="take-review"]').trigger('click')
    await flushPromises()
    expect(w.findAll('[data-test="take-target"]').every((r) => r.attributes('disabled') !== undefined)).toBe(true)
    release({ plan: { id: 'p1', changes: [{ type: 'channel.add', after: { name: 'Neu Eins' } }], warnings: [] } })
    await flushPromises()
    expect(planBouquet.mock.calls[0][0]).toBe('free')
    expect(w.get('[data-test="preview"]').text()).toContain('Free TV')
    await w.get('[data-test="confirm"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-test="finder-note"]').text()).toContain('Free TV')
  })

  it('lets the reception and provider selects shrink to the screen instead of their longest option (F-037)', async () => {
    const w = mountFinder()
    await flushPromises()
    for (const id of ['finder-reception', 'finder-provider']) {
      const classes = w.get(`[data-test="${id}"]`).classes()
      expect(classes).toEqual(expect.arrayContaining(['min-w-0', 'max-w-full']))
      expect(w.get(`[data-test="${id}-label"]`).classes()).toEqual(expect.arrayContaining(['min-w-0', 'max-w-full']))
    }
  })

  // W21: the provider select shows the active choice even when the search leaves none of its channels.
  it('keeps the chosen provider selected, with a zero count, after a search that empties it', async () => {
    const w = mountFinder()
    await flushPromises()
    await w.get('[data-test="finder-provider"]').setValue('ard')
    await w.get('[data-test="finder-search"]').setValue('neu')
    const select = w.get('[data-test="finder-provider"]').element as HTMLSelectElement
    expect(select.selectedIndex).toBeGreaterThanOrEqual(0)
    expect(select.selectedOptions[0].textContent).toContain('ARD (0)')
    await w.get('[data-test="finder-provider"]').setValue('')
    expect(names(w)).toContain('Neu Eins')
  })

  it('starts with what the address asked for', async () => {
    const w = mountFinder({ query: 'neu', satellite: '130' })
    await flushPromises()
    expect(names(w)).toEqual(['Neu Zwei'])
  })

  it('cannot tick an internet entry; it is made on the IPTV page', async () => {
    const w = mountFinder()
    await flushPromises()
    expect(w.findAll('[data-test="finder-tick"]')).toHaveLength(5)
    expect(w.get('[data-test="finder-iptv-note"]').text()).toContain('IPTV page')
  })

  it('takes the ticked channels into a bouquet as one plan with a backup, previewed first', async () => {
    const w = mountFinder()
    await flushPromises()
    expect(w.get('[data-test="take"]').attributes('disabled')).toBeDefined()
    const ticks = w.findAll('[data-test="finder-tick"]')
    await ticks[0].setValue(true) // already in the bouquet
    await ticks[1].setValue(true)
    expect(w.get('[data-test="finder-selected"]').text()).toBe('2 selected')
    await w.get('[data-test="take"]').trigger('click')
    expect(w.findAll('[data-test="take-target"]').map((r) => (r.element as HTMLInputElement).value)).toEqual(['free'])
    expect(planBouquet).not.toHaveBeenCalled()
    await w.get('[data-test="take-review"]').trigger('click')
    await flushPromises()
    // the bouquet as it is plus the new one at its end; what it holds is left as it is
    expect(planBouquet).toHaveBeenCalledWith('free', 'tv', [
      { ref: '1:0:19:1:1:1:C00000:0:0:0:', name: 'Das Erste HD', marker: undefined },
      { ref: '1:0:1:2:1:1:C00000:0:0:0:', name: 'Neu Eins' },
    ], 'rev-free')
    expect(apply).not.toHaveBeenCalled() // nothing is written before the confirmation
    expect(w.get('[data-test="preview"]').text()).toContain('is already in “Free TV”')
    await w.get('[data-test="confirm"]').trigger('click')
    await flushPromises()
    expect(apply).toHaveBeenCalledTimes(1)
    expect(apply).toHaveBeenCalledWith('p1')
    expect(w.emitted('done')).toHaveLength(1)
    expect(w.get('[data-test="finder-note"]').text()).toBe('1 channel added to “Free TV”.')
  })

  it('names the ticked channels that do not fit the bouquet’s kind', async () => {
    const w = mountFinder({ bouquets: [free] })
    await flushPromises()
    const ticks = w.findAll('[data-test="finder-tick"]')
    await ticks[1].setValue(true)
    await ticks[4].setValue(true) // Radio Eins
    await w.get('[data-test="take"]').trigger('click')
    await w.get('[data-test="take-review"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-test="preview"]').text()).toContain('Not added (wrong channel type for this bouquet): Radio Eins.')
  })

  it('says so when everything ticked is in the bouquet already, and plans nothing', async () => {
    const w = mountFinder()
    await flushPromises()
    await w.findAll('[data-test="finder-tick"]')[0].setValue(true)
    await w.get('[data-test="take"]').trigger('click')
    await w.get('[data-test="take-review"]').trigger('click')
    await flushPromises()
    expect(planBouquet).not.toHaveBeenCalled()
    expect(w.get('[data-test="take-dialog"]').text()).toContain('already in “Free TV”')
  })

  it('reads in German', async () => {
    const w = mountFinder({}, 'de')
    await flushPromises()
    expect(w.get('[data-test="finder-onlyNew"]').text()).toBe('Neu seit dem Suchlauf')
    expect(w.get('[data-test="finder-onlyUnused"]').text()).toBe('In keinem Bouquet')
    expect(w.get('[data-test="take"]').text()).toBe('In Bouquet übernehmen…')
  })

  it('has no "take pictures along" choice', async () => {
    const w = mountFinder()
    await flushPromises()
    await w.findAll('[data-test="finder-tick"]')[1].setValue(true)
    await w.get('[data-test="take"]').trigger('click')
    expect(w.get('[data-test="finder-panel"]').find('input[type="checkbox"]').exists()).toBe(false)
  })
})

describe('twins', () => {
  it('tells two lines of the same name and provider apart by transponder and service, and only those', async () => {
    const twins = [
      ch({ ref: '1:0:1:7A:3E9:1:C00000:0:0:0:', name: '#VAMOS', provider: 'Vamos', satellite: '192' }),
      ch({ ref: '1:0:1:7B:3EA:1:C00000:0:0:0:', name: '#VAMOS', provider: 'Vamos', satellite: '192' }),
    ]
    channels.push(...twins)
    try {
      const w = mountFinder({ query: 'vamos' })
      await flushPromises()
      expect(w.findAll('[data-test="finder-twin"]').map((x) => x.text())).toEqual(['3E9:7A', '3EA:7B'])
      await w.get('[data-test="finder-search"]').setValue('Eins')
      expect(w.findAll('[data-test="finder-twin"]')).toHaveLength(0)
    } finally {
      channels.splice(channels.length - 2, 2)
    }
  })
})

describe('texts', () => {
  it('has the finder and the sheet in the three languages', () => {
    const keys = (o: Record<string, unknown>) => Object.keys(o).sort()
    for (const k of ['finder', 'sheet'] as const) {
      expect(keys(de.channels[k] as Record<string, unknown>)).toEqual(keys(en.channels[k] as Record<string, unknown>))
      expect(keys(it_.channels[k] as Record<string, unknown>)).toEqual(keys(en.channels[k] as Record<string, unknown>))
    }
  })
})

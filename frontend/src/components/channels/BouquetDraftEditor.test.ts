import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import type { BouquetEntry } from '@/api/types'
import BouquetDraftEditor from './BouquetDraftEditor.vue'

const planBouquet = vi.fn()
const svc = (name: string, n: number, extra: Record<string, unknown> = {}) => ({ ref: `1:0:19:${n}:1:1:C00000:0:0:0:`, name, kind: 'tv', firstSeen: 0, bouquets: [], provider: 'ARD', satellite: '192', ...extra })
const services = [svc('Neu Eins', 11), svc('Neu Zwei', 12, { pay: true }), svc('Das Erste', 1)]
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: { channels: { planBouquet: (...a: unknown[]) => planBouquet(...a), all: async () => ({ channels: services, satellites: [{ key: '130', name: 'Hotbird 13.0E', count: 1 }, { key: '192', name: 'Astra 19.2E', count: 2 }] }) }, plans: { apply: vi.fn() } },
}))

const bouquet = { ref: 'b1', name: 'Mine', kind: 'tv' as const, count: 3 }
const entries: BouquetEntry[] = [
  { ref: '1:0:19:1:1:1:C00000:0:0:0:', name: 'Das Erste', picon: true },
  { ref: '4097:0:1:0:0:0:0:0:0:0:vavoo:ARTE', name: 'ARTE', picon: false, stream: 'iptv', vavoo: true },
  { ref: '8739:0:1:0:0:0:0:0:0:0:None', name: 'Sky Cinema', picon: false, stream: 'netcast' },
]

function mountEditor(props: Record<string, unknown> = {}) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(BouquetDraftEditor, {
    props: { bouquet, entries, ...props },
    global: { plugins: [i18n], stubs: { Icon: true, ChannelLogo: true, PlanPreview: { template: '<div data-test="preview"><slot /></div>' } } },
  })
}

describe('editing a bouquet: IPTV stays marked', () => {
  it('shows the badge on every IPTV row, with what is known about it', () => {
    const w = mountEditor()
    expect(w.findAll('[data-test="stream-badge"]').map((b) => b.text())).toEqual(['IPTV · Vavoo', 'Netcast'])
  })

  it('hides rows by the filters without touching the draft', async () => {
    const w = mountEditor({ originFilter: 'iptv' })
    const shown = () => w.findAll('li').filter((li) => li.attributes('style') !== 'display: none;').map((li) => li.find('.truncate').text())
    expect(shown()).toEqual(['ARTE', 'Sky Cinema'])
    // "down" on ARTE moves it past the hidden channel's neighbour, i.e. below Sky Cinema
    const button = (label: string) => w.findAll('button').find((b) => b.attributes('aria-label') === label)!
    expect(button('Move ARTE up').attributes('disabled')).toBeDefined() // Das Erste is hidden, nothing shown above
    await button('Move ARTE down').trigger('click')
    expect(shown()).toEqual(['Sky Cinema', 'ARTE'])
    await w.setProps({ originFilter: 'all' })
    expect(shown()).toEqual(['Das Erste', 'Sky Cinema', 'ARTE'])
  })

  it('shows the badge in the preview too', async () => {
    planBouquet.mockResolvedValue({
      plan: {
        id: 'p1',
        changes: [
          { type: 'channel.remove', before: { name: 'ARTE', stream: 'iptv', vavoo: true } },
          { type: 'channel.remove', before: { name: 'Das Erste' } },
        ],
      },
    })
    const w = mountEditor()
    // open a row and remove ARTE, then review
    await w.findAll('li button.min-w-0')[1].trigger('click')
    await w.find('[data-test="sheet-remove"]').trigger('click')
    await w.findAll('button').find((b) => b.text() === en.channels.edit.review)!.trigger('click')
    await flushPromises()
    const lines = w.find('[data-test="preview"]').findAll('li')
    expect(lines).toHaveLength(2)
    expect(lines[0].find('[data-test="stream-badge"]').text()).toBe('IPTV · Vavoo')
    expect(lines[1].find('[data-test="stream-badge"]').exists()).toBe(false)
  })
})

describe('a draft says which revision it started from (F-034)', () => {
  it('sends the revision of the loaded list with the review', async () => {
    planBouquet.mockClear()
    planBouquet.mockResolvedValue({ plan: { id: 'p2', changes: [] } })
    const w = mountEditor({ revision: 'rev-1' })
    await w.findAll('li button.min-w-0')[1].trigger('click')
    await w.find('[data-test="sheet-remove"]').trigger('click')
    await w.findAll('button').find((b) => b.text() === en.channels.edit.review)!.trigger('click')
    await flushPromises()
    expect(planBouquet.mock.calls[0][3]).toBe('rev-1')
  })
})

describe('the side sheet of a channel', () => {
  it('opens from the name, renames in the draft and closes', async () => {
    const w = mountEditor()
    expect(w.find('[data-test="side-sheet"]').exists()).toBe(false)
    await w.findAll('li button.min-w-0')[0].trigger('click')
    expect(w.find('[data-test="side-sheet"]').exists()).toBe(true)
    await w.find('[data-test="sheet-name"]').setValue('Das Erste Test')
    await w.find('[data-test="sheet-rename"]').trigger('click')
    await w.find('[data-test="sheet-name"]').element.closest('form')!.dispatchEvent(new Event('submit'))
    await flushPromises()
    expect(w.find('[data-test="side-sheet"]').exists()).toBe(false)
    expect(w.findAll('ol li')[0].text()).toContain('Das Erste Test')
    expect(w.get('[data-test="draft-state"]').text()).toBe('1 change in the draft') // a rename is one change
  })

  it('tells the page whether the draft holds changes, so leaving can ask first', async () => {
    const w = mountEditor()
    await w.findAll('li button.min-w-0')[1].trigger('click')
    await w.find('[data-test="sheet-remove"]').trigger('click')
    await flushPromises()
    expect(w.emitted('dirty')?.at(-1)).toEqual([true])
    w.unmount()
    expect(w.emitted('dirty')?.at(-1)).toEqual([false])
  })

  it('"Add channels" leads to Sender finden, and not with a draft in the making', async () => {
    const w = mountEditor()
    await w.find('[data-test="add-channels"]').trigger('click')
    expect(w.emitted('find')).toHaveLength(1)
    expect(w.find('[data-test="service-list"]').exists()).toBe(false) // the old add panel is gone
    await w.findAll('li button.min-w-0')[1].trigger('click')
    await w.find('[data-test="sheet-remove"]').trigger('click')
    await w.find('[data-test="add-channels"]').trigger('click')
    expect(w.emitted('find')).toHaveLength(1)
    expect(w.find('[data-test="result-note"]').text()).toContain(en.channels.bar.findDirty)
  })
})

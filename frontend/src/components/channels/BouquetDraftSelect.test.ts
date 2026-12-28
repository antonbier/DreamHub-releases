import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import type { BouquetEntry } from '@/api/types'
import BouquetDraftEditor from './BouquetDraftEditor.vue'
import { channelKey, placeAtEnd, sendTo } from '@/lib/bouquetDraft'

const planBouquet = vi.fn()
const planBouquetDrafts = vi.fn()
const bouquetEntries = vi.fn()
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    channels: {
      planBouquet: (...a: unknown[]) => planBouquet(...a),
      planBouquetDrafts: (...a: unknown[]) => planBouquetDrafts(...a),
      bouquet: (...a: unknown[]) => bouquetEntries(...a),
      all: async () => ({ channels: [] }),
    },
    plans: { apply: vi.fn() },
  },
}))

const free = { ref: 'free', name: 'Free TV', kind: 'tv' as const, count: 4 }
const sky = { ref: 'sky', name: 'SKY IPTV', kind: 'tv' as const, count: 1 }
const radio = { ref: 'radio', name: 'Radio', kind: 'radio' as const, count: 0 }
const ERSTE = '1:0:19:283D:3FB:1:C00000:0:0:0:'
const ARTE = '1:0:19:283E:3FB:1:C00000:0:0:0:'
const ATV = '4097:0:1:0:0:0:0:0:0:0:http%3a//127.0.0.1%3a4323/vavoo?url=atv:ATV'
const ATV2 = '4097:0:1:0:0:0:0:0:0:0:http%3a//127.0.0.1%3a4323/vavoo?url=atv2:ATV 2'
const entries: BouquetEntry[] = [
  { ref: ERSTE, name: 'Das Erste', picon: true },
  { ref: ATV, name: 'ATV', picon: false, stream: 'iptv', vavoo: true },
  { ref: ATV2, name: 'ATV 2', picon: false, stream: 'iptv', vavoo: true },
  { ref: ARTE, name: 'arte', picon: true },
]

function mountEditor(props: Record<string, unknown> = {}, messages = { en, de, it: it_ }, locale = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages })
  return mount(BouquetDraftEditor, {
    props: { bouquet: free, entries, bouquets: [free, sky, radio], ...props },
    global: { plugins: [i18n], stubs: { Icon: true, ChannelLogo: true, EntryEditSheet: { props: ['items', 'mode', 'blocked', 'leftOut'], emits: ['done', 'close'], template: '<div data-test="entry-sheet">{{ mode }}:{{ items.map((i) => i.name).join(",") }}:{{ blocked }}<button data-test="entry-done" @click="$emit(\'done\')" /></div>' }, PlanPreview: { template: '<div data-test="preview"><slot /></div>' } } },
  })
}

type W = ReturnType<typeof mountEditor>
const names = (w: W) => w.findAll('ol > li').filter((li) => li.attributes('style') !== 'display: none;').map((li) => li.find('.truncate').text())
const ticks = (w: W) => w.findAll('ol > li').filter((li) => li.attributes('style') !== 'display: none;').flatMap((li) => li.findAll('[data-test="row-tick"]'))
const click = (w: W, test: string) => w.find(`[data-test="${test}"]`).trigger('click')
const ticksOf = (w: W) => ticks(w).map((c) => (c.element as HTMLInputElement).checked)

beforeEach(() => {
  planBouquet.mockReset()
  planBouquetDrafts.mockReset()
  bouquetEntries.mockReset()
  bouquetEntries.mockResolvedValue({ entries: [{ ref: ARTE, name: 'arte', picon: true }] })
})

describe('select mode', () => {
  it('ticks all shown and inverts, only among what the filters show', async () => {
    const w = mountEditor({ originFilter: 'iptv' })
    expect(ticks(w)).toHaveLength(2) // ATV and ATV 2; the tuner channels are hidden
    await click(w, 'select-all')
    expect(ticksOf(w)).toEqual([true, true])
    expect(w.find('[data-test="select-count"]').text()).toBe('2 selected')
    await ticks(w)[0].setValue(false)
    expect(w.find('[data-test="select-count"]').text()).toBe('1 selected')
    await click(w, 'select-invert')
    expect(ticksOf(w)).toEqual([true, false])
  })

  it('does not change what the filters hide', async () => {
    const w = mountEditor({ originFilter: 'iptv' })
    await click(w, 'select-all')
    await click(w, 'remove-ticked')
    await w.setProps({ originFilter: 'all' })
    expect(names(w)).toEqual(['Das Erste', 'arte'])
  })

  it('always shows the ticks: there is no select button to press first', async () => {
    const w = mountEditor()
    expect(ticks(w)).toHaveLength(4)
    expect(w.find('[data-test="select-toggle"]').exists()).toBe(false)
  })

  it('sends the ticked entries to the start or the end, in their order', async () => {
    const w = mountEditor()
    await ticks(w)[1].setValue(true)
    await ticks(w)[3].setValue(true)
    await w.find('[data-test="more"]').trigger('click')
    await click(w, 'to-start')
    expect(names(w)).toEqual(['ATV', 'arte', 'Das Erste', 'ATV 2'])
    await ticks(w)[0].setValue(true) // still ticked: ATV and arte
    await w.find('[data-test="more"]').trigger('click')
    await click(w, 'to-end')
    expect(names(w)).toEqual(['Das Erste', 'ATV 2', 'ATV', 'arte'])
  })
})

describe('move and copy between bouquets', () => {
  it('moves into another bouquet and plans both bouquets as one', async () => {
    planBouquetDrafts.mockResolvedValue({ plan: { id: 'p', changes: [{ type: 'channel.remove', before: { name: 'ATV', bouquet: 'Free TV' } }] } })
    const w = mountEditor()
    await ticks(w)[1].setValue(true)
    await ticks(w)[2].setValue(true)
    await click(w, 'move')
    expect(w.findAll('[data-test="target"]')).toHaveLength(1) // the radio bouquet is not offered for TV channels
    await click(w, 'dialog-confirm')
    await flushPromises()
    expect(names(w)).toEqual(['Das Erste', 'arte'])
    expect(w.find('[data-test="result-note"]').text()).toBe('2 moved to “SKY IPTV”.')
    await w.findAll('button').find((b) => b.text() === en.channels.edit.review)!.trigger('click')
    await flushPromises()
    expect(planBouquet).not.toHaveBeenCalled()
    const sent = planBouquetDrafts.mock.calls[0][0]
    expect(sent.map((b: { ref: string }) => b.ref)).toEqual(['free', 'sky'])
    expect(sent[0].entries.map((e: { name: string }) => e.name)).toEqual(['Das Erste', 'arte'])
    expect(sent[1].entries.map((e: { name: string }) => e.name)).toEqual(['arte', 'ATV', 'ATV 2'])
    // The preview names the bouquet of a line.
    expect(w.find('[data-test="preview"]').text()).toContain('“ATV” is removed from “Free TV”')
    expect(w.find('[data-test="preview"]').text()).toContain('“Free TV”, “SKY IPTV”')
  })

  it('copies: the source keeps its entries; one the target has already is left out', async () => {
    const w = mountEditor()
    await ticks(w)[3].setValue(true) // arte, which SKY IPTV has already
    await ticks(w)[0].setValue(true)
    await click(w, 'copy')
    await click(w, 'dialog-confirm')
    await flushPromises()
    expect(names(w)).toEqual(['Das Erste', 'ATV', 'ATV 2', 'arte'])
    expect(w.find('[data-test="result-note"]').text()).toBe('1 copied to “SKY IPTV”. 1 was already in “SKY IPTV” and is left as it is.')
  })

  it('a move leaves a channel in place that the target has already', async () => {
    const w = mountEditor()
    await ticks(w)[3].setValue(true) // arte
    await click(w, 'move')
    await click(w, 'dialog-confirm')
    await flushPromises()
    expect(names(w)).toContain('arte')
    expect(w.find('[data-test="result-note"]').text()).toContain('already in')
  })

  it('two internet streams are two channels', () => {
    const rows = entries.map((e, i) => ({ key: `k${i}`, ref: e.ref, name: e.name, stream: e.stream }))
    expect(channelKey(rows[1])).not.toBe(channelKey(rows[2]))
    expect(channelKey({ ref: ERSTE })).toBe(channelKey({ ref: `${ERSTE}:Das Erste` }))
    const placed = placeAtEnd([rows[1]], [rows[1], rows[2], { key: 'm', ref: '', name: 'Head', marker: true }], () => 'new')
    expect(placed.rows.map((r) => r.name)).toEqual(['ATV', 'ATV 2'])
    expect(placed.already).toBe(1)
    expect(sendTo(rows, new Set(['k0']), 'end').map((r) => r.key)).toEqual(['k1', 'k2', 'k3', 'k0'])
  })

  it('says so when there is no other bouquet of the kind', async () => {
    const w = mountEditor({ bouquets: [free, radio] })
    await ticks(w)[0].setValue(true)
    await click(w, 'move')
    expect(w.find('[data-test="no-target"]').text()).toContain('There is no other TV bouquet')
    expect(w.find('[data-test="dialog-confirm"]').attributes('disabled')).toBeDefined()
  })

  it('keeps the draft and says so when the target cannot be read', async () => {
    bouquetEntries.mockRejectedValue(new Error('down'))
    const w = mountEditor()
    await ticks(w)[0].setValue(true)
    await click(w, 'move')
    await click(w, 'dialog-confirm')
    await flushPromises()
    expect(names(w)).toHaveLength(4)
    expect(w.find('[role="alert"]').text()).toContain('Could not read “SKY IPTV”')
  })

  it('plans one bouquet the old way when nothing else was touched', async () => {
    planBouquet.mockResolvedValue({ plan: { id: 'p', changes: [] } })
    const w = mountEditor()
    await ticks(w)[0].setValue(true)
    await click(w, 'remove-ticked')
    await w.findAll('button').find((b) => b.text() === en.channels.edit.review)!.trigger('click')
    await flushPromises()
    expect(planBouquet).toHaveBeenCalledTimes(1)
    expect(planBouquetDrafts).not.toHaveBeenCalled()
  })
})

describe('texts', () => {
  it('has every select text in en, de and it', () => {
    const keys = (o: unknown, p = ''): string[] =>
      Object.entries(o as Record<string, unknown>).flatMap(([k, v]) => (typeof v === 'object' && v ? keys(v, `${p}${k}.`) : [`${p}${k}`]))
    const want = [...keys(en.channels.select, 'select.'), ...keys(en.channels.changeIn, 'changeIn.')].sort()
    expect([...keys(de.channels.select, 'select.'), ...keys(de.channels.changeIn, 'changeIn.')].sort()).toEqual(want)
    expect([...keys(it_.channels.select, 'select.'), ...keys(it_.channels.changeIn, 'changeIn.')].sort()).toEqual(want)
  })

  it('reads in German', async () => {
    const w = mountEditor({}, { en, de, it: it_ }, 'de')
    await ticks(w)[0].setValue(true)
    expect(w.find('[data-test="select-count"]').text()).toBe('1 ausgewählt')
    expect(w.find('[data-test="select-all"]').text()).toBe('Alle angezeigten')
  })

  it('opens the entry sheet for one row and for the ticked rows, and waits for a clean draft', async () => {
    const w = mountEditor()
    await w.findAll('ol > li')[1].find('button.min-w-0').trigger('click') // open ATV's panel
    await click(w, 'sheet-stream-edit')
    expect(w.get('[data-test="entry-sheet"]').text()).toBe('edit:ATV:false')

    const boxes = ticks(w)
    await boxes[1].setValue(true)
    await boxes[2].setValue(true)
    await click(w, 'more')
    await click(w, 'guide-ticked')
    expect(w.get('[data-test="entry-sheet"]').text()).toBe('guide:ATV,ATV 2:false')
    await click(w, 'more')
    await click(w, 'type-ticked')
    expect(w.get('[data-test="entry-sheet"]').text()).toBe('type:ATV,ATV 2:false')

    // with a change in the draft the sheet is told to wait
    await click(w, 'remove-ticked')
    await boxes[0].setValue(true)
    await click(w, 'more')
    await click(w, 'guide-ticked')
    expect(w.get('[data-test="entry-sheet"]').text()).toMatch(/:true$/)
  })

  it('offers "Change stream" on an internet entry only, not on a tuner channel', async () => {
    const w = mountEditor()
    await w.findAll('ol > li')[0].find('button.min-w-0').trigger('click') // Das Erste: a tuner channel
    expect(w.find('[data-test="sheet-stream-edit"]').exists()).toBe(false)
    await w.findAll('ol > li')[1].find('button.min-w-0').trigger('click') // ATV: an internet entry
    expect(w.find('[data-test="sheet-stream-edit"]').exists()).toBe(true)
  })

  it('reads the bouquet again when the sheet is done', async () => {
    const w = mountEditor()
    await w.findAll('ol > li')[1].find('button.min-w-0').trigger('click')
    await click(w, 'sheet-stream-edit')
    await click(w, 'entry-done')
    expect(w.emitted('done')).toHaveLength(1)
  })
})

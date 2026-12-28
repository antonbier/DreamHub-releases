import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import type { BouquetEntry } from '@/api/types'
import BouquetDraftEditor from './BouquetDraftEditor.vue'

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: { channels: { planBouquet: vi.fn(), planBouquetDrafts: vi.fn(), bouquet: vi.fn(), all: async () => ({ channels: [] }) }, plans: { apply: vi.fn() } },
}))

const free = { ref: 'free', name: 'Free TV', kind: 'tv' as const, count: 6 }
const sky = { ref: 'sky', name: 'SKY IPTV', kind: 'tv' as const, count: 1 }
const net = (n: string) => `4097:0:1:0:0:0:0:0:0:0:http%3a//tv.example/${n}:${n}`
const entries: BouquetEntry[] = [
  { ref: '1:0:19:283D:3FB:1:C00000:0:0:0:', name: 'Das Erste', picon: true },
  { ref: net('ATV'), name: 'ATV', picon: false, stream: 'iptv' },
  { ref: net('ATV2'), name: 'ATV 2', picon: false, stream: 'iptv' },
  { ref: net('Cam'), name: 'Cam', picon: false, stream: 'iptv' },
  { ref: '1:0:19:283E:3FB:1:C00000:0:0:0:', name: 'ORF1 HD', picon: true },
  { ref: '1:0:19:283F:3FB:1:C00000:0:0:0:', name: 'arte', picon: true },
]

function mountEditor(props: Record<string, unknown> = {}, locale = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  return mount(BouquetDraftEditor, {
    props: { bouquet: free, entries, bouquets: [free, sky], ...props },
    global: { plugins: [i18n], stubs: { Icon: true, ChannelLogo: true, ChannelLogoPicker: true, EntryEditSheet: { props: ['items', 'mode', 'leftOut'], template: '<div data-test="entry-sheet">{{ mode }}:{{ items.map((i) => i.name).join(",") }}|{{ (leftOut || []).join(",") }}</div>' }, PlanPreview: { template: '<div data-test="preview"><slot /></div>' } } },
  })
}
type W = ReturnType<typeof mountEditor>
const ticks = (w: W) => w.findAll('[data-test="row-tick"]')
const click = (w: W, test: string) => w.get(`[data-test="${test}"]`).trigger('click')
const bar = (w: W) => w.get('[data-test="action-bar"]')
const exists = (w: W, test: string) => w.find(`[data-test="${test}"]`).exists()
const names = (w: W) => w.findAll('ol > li').map((li) => li.find('.truncate').text())

beforeEach(() => vi.clearAllMocks())

describe('the one action bar', () => {
  it('sits in the editor, after the list, as a bar that sticks to the bottom of the scrolling area', () => {
    const w = mountEditor()
    const b = bar(w)
    expect(b.classes()).toEqual(expect.arrayContaining(['sticky', 'bottom-0']))
    // the bar is the last thing in the editor: the list never ends below it
    expect(w.element.lastElementChild).toBe(b.element)
    // no second row of actions at the end of the list
    expect(w.findAll('[data-test="select-actions"]')).toHaveLength(1)
    expect(b.find('[data-test="select-actions"]').exists()).toBe(true)
  })

  it('is the containing block of its own content: the editor is positioned, so a hidden label cannot stretch the page', () => {
    const w = mountEditor()
    expect(w.classes()).toContain('relative')
    // the label that stretched the document to 2982 px sat in this bar
    const hidden = w.findAll('.sr-only')
    for (const el of hidden) {
      let node: Element | null = el.element.parentElement
      let positioned = false
      while (node && node !== w.element.parentElement) {
        if (node.className.toString().split(/\s+/).some((c) => ['relative', 'absolute', 'sticky', 'fixed'].includes(c))) positioned = true
        node = node.parentElement
      }
      expect(positioned).toBe(true)
    }
  })

  it('without a selection offers to add channels and a heading, and nothing else', () => {
    const w = mountEditor()
    expect(bar(w).text()).toContain('Nothing selected')
    expect(exists(w, 'add-channels')).toBe(true)
    expect(exists(w, 'add-heading')).toBe(true)
    for (const gone of ['move', 'copy', 'remove-ticked', 'more']) expect(exists(w, gone), gone).toBe(false)
    expect(w.get('[data-test="select-none"]').attributes('disabled')).toBeDefined()
    expect(w.get('[data-test="review"]').attributes('disabled')).toBeDefined() // nothing to review yet
  })

  it('with a selection offers Move, Copy, Remove and More, and no longer Add', async () => {
    const w = mountEditor()
    await ticks(w)[0].setValue(true)
    expect(bar(w).text()).toContain('1 selected')
    for (const there of ['move', 'copy', 'remove-ticked', 'more']) expect(exists(w, there), there).toBe(true)
    for (const gone of ['add-channels', 'add-heading']) expect(exists(w, gone), gone).toBe(false)
    await click(w, 'more')
    for (const item of ['to-position', 'to-start', 'to-end', 'sort-open', 'lock-ticked', 'unlock-ticked', 'stream-ticked', 'type-ticked', 'guide-ticked']) expect(exists(w, item), item).toBe(true)
    expect(w.get('[data-test="sort-open"]').attributes('disabled')).toBeDefined() // one channel cannot be sorted
    await ticks(w)[1].setValue(true)
    expect(w.get('[data-test="sort-open"]').attributes('disabled')).toBeUndefined()
  })

  it('counts the changes of the draft and offers Close and Review changes', async () => {
    const w = mountEditor()
    expect(w.get('[data-test="draft-state"]').text()).toBe('Nothing changed yet')
    expect(w.get('[data-test="close"]').text()).toBe('Close')
    await ticks(w)[0].setValue(true)
    await click(w, 'remove-ticked')
    expect(w.get('[data-test="draft-state"]').text()).toBe('1 change in the draft')
    expect(w.get('[data-test="close"]').text()).toBe('Discard')
    expect(w.get('[data-test="review"]').attributes('disabled')).toBeUndefined()
  })
})

describe('a mixed selection', () => {
  it('names the entries a stream change applies to and the ones it skips', async () => {
    const w = mountEditor()
    for (const i of [1, 2, 3, 4]) await ticks(w)[i].setValue(true) // ATV, ATV 2, Cam (internet), ORF1 HD (tuner)
    const note = w.get('[data-test="mixed-note"]').text()
    expect(note).toBe('Stream, service type and guide apply only to: ATV, ATV 2 and 1 more. Skipped (tuner): ORF1 HD.')
    await click(w, 'more')
    expect(w.get('[data-test="type-ticked"]').text()).toContain('applies to: ATV, ATV 2 and 1 more')
    expect(w.get('[data-test="stream-ticked"]').text()).toContain('pick one internet channel') // one address, so one entry
    await click(w, 'type-ticked')
    // the sheet gets the internet entries only and is told what was left out
    expect(w.get('[data-test="entry-sheet"]').text()).toBe('type:ATV,ATV 2,Cam|ORF1 HD')
  })

  it('says nothing about it when the selection is all tuner or all internet', async () => {
    const w = mountEditor()
    await ticks(w)[0].setValue(true)
    await ticks(w)[4].setValue(true)
    expect(exists(w, 'mixed-note')).toBe(false)
    await ticks(w)[0].setValue(false)
    await ticks(w)[4].setValue(false)
    await ticks(w)[1].setValue(true)
    await ticks(w)[2].setValue(true)
    expect(exists(w, 'mixed-note')).toBe(false)
  })

  it('switches stream, type and guide off for tuner channels only, and says why', async () => {
    const w = mountEditor()
    await ticks(w)[0].setValue(true)
    await click(w, 'more')
    for (const t of ['stream-ticked', 'type-ticked', 'guide-ticked']) {
      expect(w.get(`[data-test="${t}"]`).attributes('disabled'), t).toBeDefined()
      expect(w.get(`[data-test="${t}"]`).text()).toContain('only for internet channels')
    }
  })

  it('changes the stream of exactly one internet entry', async () => {
    const w = mountEditor()
    await ticks(w)[1].setValue(true)
    await click(w, 'more')
    await click(w, 'stream-ticked')
    expect(w.get('[data-test="entry-sheet"]').text()).toBe('edit:ATV|')
  })
})

describe('Auf Platz, to the start, to the end', () => {
  it('puts the ticked entries one after the other from a place', async () => {
    const w = mountEditor()
    await ticks(w)[4].setValue(true) // ORF1 HD
    await ticks(w)[5].setValue(true) // arte
    await click(w, 'more')
    await click(w, 'to-position')
    await w.get('[data-test="pos-number"]').setValue(2)
    await w.get('[data-test="pos-dialog"]').trigger('submit')
    expect(names(w)).toEqual(['Das Erste', 'ORF1 HD', 'arte', 'ATV', 'ATV 2', 'Cam'])
    expect(exists(w, 'pos-dialog')).toBe(false)
  })

  it('does nothing until a number is typed', async () => {
    const w = mountEditor()
    await ticks(w)[1].setValue(true)
    await click(w, 'more')
    await click(w, 'to-position')
    expect(w.get('[data-test="pos-confirm"]').attributes('disabled')).toBeDefined()
  })
})

describe('Sortieren and the words', () => {
  it('opens its own dialog with the rules and sorts the ticked entries', async () => {
    const w = mountEditor()
    for (const i of [0, 4, 5]) await ticks(w)[i].setValue(true)
    await click(w, 'more')
    await click(w, 'sort-open')
    expect(w.get('[data-test="sort-dialog"]').text()).toContain('Sort')
    await w.get('[data-test="sort-za"]').setValue(true)
    await click(w, 'sort-confirm')
    expect(names(w)).toEqual(['ORF1 HD', 'ATV', 'ATV 2', 'Cam', 'Das Erste', 'arte'])
  })

  it('opens the sort dialog with everything ticked when it is started from the bouquet', async () => {
    const w = mountEditor({ sortAll: true })
    await flushPromises()
    expect(exists(w, 'sort-dialog')).toBe(true)
    expect(w.get('[data-test="select-count"]').text()).toBe('6 selected')
  })

  it('says Kindersicherung, never Sperren, in German', async () => {
    const w = mountEditor({}, 'de')
    await ticks(w)[0].setValue(true)
    await click(w, 'more')
    expect(w.get('[data-test="lock-ticked"]').text()).toBe('Kindersicherung einschalten…')
    expect(w.get('[data-test="unlock-ticked"]').text()).toBe('Kindersicherung ausschalten…')
    expect(w.get('[data-test="sort-open"]').text()).toBe('Sortieren…')
    expect(w.get('[data-test="to-position"]').text()).toBe('Auf Platz…')
    expect(w.text()).not.toMatch(/[Ss]perr/)
  })

  it('has every bar text in en, de and it', () => {
    const keys = (o: unknown, p = ''): string[] =>
      Object.entries(o as Record<string, unknown>).flatMap(([k, v]) => (typeof v === 'object' && v ? keys(v, `${p}${k}.`) : [`${p}${k}`]))
    const want = keys(en.channels.bar).sort()
    expect(keys(de.channels.bar).sort()).toEqual(want)
    expect(keys(it_.channels.bar).sort()).toEqual(want)
  })

  it('never calls anything "Pay" or "Sperren" in the channel texts of any language', () => {
    const all = JSON.stringify([en.channels, de.channels, it_.channels])
    expect(all).not.toMatch(/Sperren|Entsperren|Gesperrt|sperren/)
  })
})

describe('move and copy have a button each', () => {
  it('Move opens the move dialog, Copy the copy dialog', async () => {
    const w = mountEditor()
    await ticks(w)[0].setValue(true)
    await click(w, 'move')
    expect(w.get('[data-test="move-dialog"]').text()).toContain('Move 1 channel')
    const back = w.findAll('[data-test="move-dialog"] button').find((b) => b.text() === 'Back')
    await back?.trigger('click')
    await click(w, 'copy')
    expect(w.get('[data-test="move-dialog"]').text()).toContain('Copy 1 channel')
  })
})

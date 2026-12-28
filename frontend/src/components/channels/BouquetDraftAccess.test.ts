// C4 of docs/CHANNEL_PROGRESS.md: range select, sort by rule, the pay mark and its filter,
// lock and unlock with the box's PIN, a new bouquet from the move dialog, the picture of a row.
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import type { BouquetEntry } from '@/api/types'
import BouquetDraftEditor from './BouquetDraftEditor.vue'

const planBouquet = vi.fn()
const planBouquets = vi.fn()
const bouquetsList = vi.fn()
const planLock = vi.fn()
const access = vi.fn()
const apply = vi.fn()
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    channels: {
      planBouquet: (...a: unknown[]) => planBouquet(...a),
      planBouquetDrafts: vi.fn(),
      planBouquets: (...a: unknown[]) => planBouquets(...a),
      bouquets: (...a: unknown[]) => bouquetsList(...a),
      bouquet: async () => ({ entries: [] }),
      planLock: (...a: unknown[]) => planLock(...a),
      access: (...a: unknown[]) => access(...a),
      all: async () => ({ channels: [] }),
    },
    plans: { apply: (...a: unknown[]) => apply(...a) },
  },
}))

const free = { ref: 'free', name: 'Free TV', kind: 'tv' as const, count: 4 }
const kids = { ref: 'kids', name: 'Kids', kind: 'tv' as const, count: 0 }
const ERSTE = '1:0:19:283D:3FB:1:C00000:0:0:0:'
const RTL = '1:0:19:2EE3:441:1:C00000:0:0:0:'
const ARTE = '1:0:19:283E:3FB:1:C00000:0:0:0:'
const ATV = '4097:0:1:0:0:0:0:0:0:0:http%3a//tv.example/atv.m3u8:ATV'
const entries: BouquetEntry[] = [
  { ref: ERSTE, name: 'Das Erste', picon: true, quality: 'hd' },
  { ref: RTL, name: 'RTL Television', picon: true, pay: true, quality: 'hd' },
  { ref: ATV, name: 'atv', picon: false, stream: 'iptv' },
  { ref: ARTE, name: 'arte', picon: true, locked: true, quality: 'sd' },
]

const PlanPreviewStub = { emits: ['confirm', 'cancel'], template: '<div data-test="preview"><slot /><button data-test="confirm" @click="$emit(\'confirm\')" /></div>' }

function mountEditor(props: Record<string, unknown> = {}, locale = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  return mount(BouquetDraftEditor, {
    props: { bouquet: free, entries, bouquets: [free, kids], ...props },
    global: { plugins: [i18n], stubs: { Icon: true, ChannelLogo: true, ChannelLogoPicker: { template: '<div data-test="picker" />' }, PlanPreview: PlanPreviewStub } },
  })
}
type W = ReturnType<typeof mountEditor>
const rows = (w: W) => w.findAll('ol > li').filter((li) => li.attributes('style') !== 'display: none;')
const names = (w: W) => rows(w).map((li) => li.find('.truncate').text())
const ticks = (w: W) => rows(w).flatMap((li) => li.findAll('[data-test="row-tick"]'))
const click = (w: W, test: string) => w.find(`[data-test="${test}"]`).trigger('click')

beforeEach(() => {
  for (const f of [planBouquet, planBouquets, bouquetsList, planLock, access, apply]) f.mockReset()
  access.mockResolvedValue({ payKnown: true, lockKnown: true, parentalConfigured: true, locked: 1 })
  apply.mockResolvedValue({})
})

describe('range select', () => {
  it('shift-click ticks everything from the last ticked entry to this one', async () => {
    const w = mountEditor()
    await ticks(w)[0].setValue(true)
    await ticks(w)[3].trigger('click', { shiftKey: true })
    await flushPromises()
    expect(ticks(w).map((c) => (c.element as HTMLInputElement).checked)).toEqual([true, true, true, true])
  })

  it('a plain click on another entry ticks just that one', async () => {
    const w = mountEditor()
    await ticks(w)[0].setValue(true)
    await ticks(w)[3].trigger('click')
    expect(ticks(w).map((c) => (c.element as HTMLInputElement).checked)).toEqual([true, false, false, true])
  })
})

async function sortBy(w: W, rule: string) {
  await click(w, 'more')
  await click(w, 'sort-open')
  await w.find(`[data-test="sort-${rule}"]`).setValue(true)
  await click(w, 'sort-confirm')
}

describe('sort by rule', () => {
  it('sorts the ticked entries among their own places and leaves the others', async () => {
    const w = mountEditor()
    await ticks(w)[0].setValue(true)
    await ticks(w)[1].setValue(true)
    await ticks(w)[3].setValue(true)
    await sortBy(w, 'az')
    // atv (not ticked) stays third; the three ticked names are sorted into the other places
    expect(names(w)).toEqual(['arte', 'Das Erste', 'atv', 'RTL Television'])
    expect(w.find('[data-test="result-note"]').text()).toContain('Nothing has been saved yet')
  })

  it('puts IPTV first, and free before pay', async () => {
    const w = mountEditor()
    await click(w, 'select-all')
    await sortBy(w, 'iptv')
    expect(names(w)[0]).toBe('atv')
    await sortBy(w, 'free')
    expect(names(w).at(-1)).toBe('RTL Television')
  })
})

describe('pay mark and the filter', () => {
  it('marks a pay channel in the row and a locked one with its lock', () => {
    const w = mountEditor()
    const lis = rows(w)
    expect(lis[1].find('[data-test="pay-badge"]').exists()).toBe(true)
    expect(lis[0].find('[data-test="pay-badge"]').exists()).toBe(false)
    expect(lis[3].find('[data-test="lock-badge"]').exists()).toBe(true)
  })

  it('shows only pay channels, or only free ones, hiding without changing the draft', async () => {
    const w = mountEditor({ accessFilter: 'pay' })
    expect(names(w)).toEqual(['RTL Television'])
    await w.setProps({ accessFilter: 'free' })
    expect(names(w)).toEqual(['Das Erste', 'atv', 'arte'])
    await w.setProps({ accessFilter: 'all' })
    expect(names(w)).toHaveLength(4)
  })
})

describe('lock and unlock', () => {
  async function ticked(w: W, ...at: number[]) {
    for (const i of at) await ticks(w)[i].setValue(true)
  }

  it('asks for the PIN once, sends it with the request, empties the field and marks the rows', async () => {
    planLock.mockResolvedValue({ plan: { id: 'p', changes: [{ type: 'channel.lock', after: { name: 'Das Erste', lock: 'locked' } }] } })
    const w = mountEditor()
    await ticked(w, 0)
    await click(w, 'more')
    await click(w, 'lock-ticked')
    await flushPromises()
    const pin = w.find('[data-test="lock-pin"]')
    expect((pin.element as HTMLInputElement).type).toBe('password')
    await pin.setValue('4711')
    await w.find('[data-test="lock-sheet"] form').trigger('submit')
    await flushPromises()
    expect(planLock).toHaveBeenCalledWith([ERSTE], true, '4711')
    expect(w.text()).not.toContain('4711')
    expect(w.find('[data-test="lock-sheet"]').text()).toContain('“Das Erste” goes under parental control')
    await click(w, 'confirm')
    await flushPromises()
    expect(apply).toHaveBeenCalledWith('p')
    expect(rows(w)[0].find('[data-test="lock-badge"]').exists()).toBe(true)
    expect(w.find('[data-test="lock-sheet"]').exists()).toBe(false)
    expect(w.find('[data-test="result-note"]').text()).toBe('1 channel is under parental control now.')
  })

  it('a box without parental control gets a pointer to its TV menu and no PIN field', async () => {
    access.mockResolvedValue({ payKnown: true, lockKnown: true, parentalConfigured: false, locked: 0 })
    const w = mountEditor()
    await ticked(w, 0)
    await click(w, 'more')
    await click(w, 'lock-ticked')
    await flushPromises()
    expect(w.find('[data-test="lock-unset"]').text()).toContain("box's own TV menu".replace("'", '’'))
    expect(w.find('[data-test="lock-pin"]').exists()).toBe(false)
    expect(planLock).not.toHaveBeenCalled()
  })

  it('unlocks a row from its own panel, and a refused PIN says so', async () => {
    const { ApiError } = await import('@/api/client')
    planLock.mockRejectedValue(Object.assign(new ApiError(409, 'channels_lock_pin_refused', 'x'), { code: 'channels_lock_pin_refused' }))
    const w = mountEditor()
    await rows(w)[3].find('button.min-w-0').trigger('click') // open the panel of "arte"
    expect(w.find('[data-test="sheet-lock"]').text()).toBe('Parental control off')
    await click(w, 'sheet-lock')
    await flushPromises()
    await w.find('[data-test="lock-pin"]').setValue('0000')
    await w.find('[data-test="lock-sheet"] form').trigger('submit')
    await flushPromises()
    expect(planLock).toHaveBeenCalledWith([ARTE], false, '0000')
    expect(w.find('[data-test="lock-sheet"]').text()).toContain('did not take the PIN')
    expect((w.find('[data-test="lock-pin"]').element as HTMLInputElement).value).toBe('')
  })
})

describe('new bouquet from the move dialog', () => {
  it('makes the bouquet as a plan of its own and chooses it as the target', async () => {
    planBouquets.mockResolvedValue({ plan: { id: 'nb', changes: [{ type: 'bouquet.create', after: { name: 'Sport' } }] } })
    bouquetsList.mockResolvedValue({ bouquets: [free, kids, { ref: 'sport', name: 'Sport', kind: 'tv', count: 0 }], editor: true })
    const w = mountEditor()
    await ticks(w)[0].setValue(true)
    await click(w, 'move')
    await click(w, 'new-bouquet-open')
    await w.find('[data-test="new-bouquet-name"]').setValue('Sport')
    await w.find('[data-test="new-bouquet"] form').trigger('submit')
    await flushPromises()
    expect(planBouquets).toHaveBeenCalledWith('create', 'tv', '', 'Sport')
    expect(apply).not.toHaveBeenCalled() // nothing is made before it is confirmed
    await click(w, 'confirm')
    await flushPromises()
    expect(apply).toHaveBeenCalledWith('nb')
    expect(planBouquet).not.toHaveBeenCalled() // the draft is not planned by this
    const targets = w.findAll('[data-test="target"]').map((r) => (r.element as HTMLInputElement).value)
    expect(targets).toEqual(['kids', 'sport'])
    expect((w.find('input[value="sport"]').element as HTMLInputElement).checked).toBe(true)
  })
})

describe('the picture of a row', () => {
  it('opens the side sheet, and its picture button the logo picker, for that channel', async () => {
    const w = mountEditor()
    expect(w.find('[data-test="picker"]').exists()).toBe(false)
    await rows(w)[0].find('[data-test="row-picture"]').trigger('click')
    expect(w.find('[data-test="side-sheet"]').exists()).toBe(true)
    await click(w, 'sheet-picture')
    expect(w.find('[data-test="picker"]').exists()).toBe(true)
    await click(w, 'sheet-picture')
    expect(w.find('[data-test="picker"]').exists()).toBe(false)
  })
})

describe('texts', () => {
  it('has the new texts in German and Italian too', () => {
    for (const l of [de, it_]) {
      const c = (l as unknown as { channels: Record<string, Record<string, unknown>> }).channels
      for (const k of ['lock', 'unlock', 'range', 'sortTitle', 'sortNote']) expect(c.select[k], k).toBeTruthy()
      expect(c.lockSheet.unset).toBeTruthy()
      expect(c.filter.accessOption).toBeTruthy()
    }
  })
})

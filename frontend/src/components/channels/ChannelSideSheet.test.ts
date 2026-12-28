import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import ChannelSideSheet from './ChannelSideSheet.vue'
import type { DraftRow } from '@/lib/bouquetDraft'

const zap = vi.fn()
const entryInfo = vi.fn()
vi.mock('vue-router', () => ({ useRouter: () => ({ push: vi.fn() }) }))
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    control: { zap: (...a: unknown[]) => zap(...a) },
    channels: {
      all: async () => ({ channels: [{ ref: '1:0:19:283D:3FB:1:C00000:0:0:0:', name: 'Das Erste', kind: 'tv', provider: 'ARD', satellite: '192', firstSeen: 0, bouquets: ['Free TV', 'Favourites'] }] }),
      entryInfo: (...a: unknown[]) => entryInfo(...a),
    },
  },
}))

const tuner: DraftRow = { key: 'k0', ref: '1:0:19:283D:3FB:1:C00000:0:0:0:', name: 'Das Erste', quality: 'hd' }
const net: DraftRow = { key: 'k1', ref: '4097:0:1:0:0:0:0:0:0:0:http%3a//tv.example/a:ATV', name: 'ATV', stream: 'iptv' }
const vavoo: DraftRow = { key: 'k2', ref: '4097:0:1:0:0:0:0:0:0:0:http%3a//vavoo.to/a:ORF', name: 'ORF', stream: 'iptv', vavoo: true }
const netcast: DraftRow = { key: 'k3', ref: '8193:0:1:1:0:0:0:0:0:0:', name: 'Radio', stream: 'netcast', source: 'x' }

function mountSheet(row: DraftRow, locale = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  return mount(ChannelSideSheet, { props: { row, number: 1, count: 6, bouquetRef: 'free' }, global: { plugins: [i18n], stubs: { ChannelLogo: true, Icon: true, ChannelLogoPicker: { template: '<div data-test="picker" />' } } } })
}
const has = (w: ReturnType<typeof mountSheet>, t: string) => w.find(`[data-test="${t}"]`).exists()

beforeEach(() => {
  vi.clearAllMocks()
  zap.mockResolvedValue({ zapped: 'x' })
  entryInfo.mockResolvedValue({ entries: [{ bouquet: 'free', ref: net.ref, address: 'http://tv.example/a', hasLogin: true, type: 4097, usedIn: [], timers: 0 }] })
})

describe('the side sheet of a channel', () => {
  it('shows chips, the bouquets it is in and plays it on the TV', async () => {
    const w = mountSheet(tuner)
    await flushPromises()
    expect(w.get('[data-test="sheet-chips"]').text()).toContain('hd')
    expect(w.get('[data-test="sheet-bouquets"]').text()).toContain('Free TV, Favourites')
    await w.get('[data-test="sheet-play"]').trigger('click')
    await flushPromises()
    expect(zap).toHaveBeenCalledWith(tuner.ref)
  })

  it('has no stream for a tuner channel, says why, and offers none of the internet buttons', async () => {
    const w = mountSheet(tuner)
    await flushPromises()
    expect(w.get('[data-test="sheet-stream"]').text()).toContain('no address of its own')
    expect(has(w, 'sheet-stream-edit')).toBe(false)
    expect(has(w, 'sheet-iptv')).toBe(false)
  })

  it('offers the stream and “Open in IPTV” for an internet entry; Vavoo gets the plain note', async () => {
    const w = mountSheet(net)
    await flushPromises()
    expect(has(w, 'sheet-stream-edit')).toBe(true)
    expect(has(w, 'sheet-iptv')).toBe(true)
    expect(has(w, 'vavoo-note')).toBe(false)
    const v = mountSheet(vavoo)
    expect(v.get('[data-test="vavoo-note"]').text()).toContain('Vavoo')
  })

  it('says a Netcast placeholder cannot be re-addressed', async () => {
    const w = mountSheet(netcast)
    expect(has(w, 'sheet-stream-edit')).toBe(false)
    expect(w.get('[data-test="sheet-stream"]').text()).toContain('Netcast placeholder')
  })

  it('folds the technical details; the address comes without a login only when opened', async () => {
    const w = mountSheet(net)
    await flushPromises()
    expect(entryInfo).not.toHaveBeenCalled()
    expect(w.get('[data-test="tech-ref"]').text()).toBe(net.ref)
    const d = w.get('[data-test="sheet-tech"]')
    ;(d.element as HTMLDetailsElement).open = true
    await d.trigger('toggle')
    await flushPromises()
    expect(entryInfo).toHaveBeenCalledWith([{ bouquet: 'free', ref: net.ref }])
    expect(w.get('[data-test="tech-address"]').text()).toContain('http://tv.example/a')
    expect(w.get('[data-test="tech-address"]').text()).toContain('with a login (not shown)')
  })

  it('opens the picture picker and hands name, place, removal, stream and parental control to the editor', async () => {
    const w = mountSheet(net)
    await flushPromises()
    await w.get('[data-test="sheet-picture"]').trigger('click')
    expect(has(w, 'picker')).toBe(true)
    await w.get('[data-test="sheet-name"]').setValue('ATV Neu')
    await w.get('[data-test="sheet-name"]').element.closest('form')!.dispatchEvent(new Event('submit'))
    await w.get('[data-test="sheet-number"]').setValue(3)
    await w.get('[data-test="sheet-number"]').element.closest('form')!.dispatchEvent(new Event('submit'))
    await w.get('[data-test="sheet-stream-edit"]').trigger('click')
    await w.get('[data-test="sheet-lock"]').trigger('click')
    await w.get('[data-test="sheet-remove"]').trigger('click')
    expect(w.emitted('rename')).toEqual([['ATV Neu']])
    expect(w.emitted('number')).toEqual([[3]])
    expect(w.emitted('stream')).toHaveLength(1)
    expect(w.emitted('lock')).toHaveLength(1)
    expect(w.emitted('remove')).toHaveLength(1)
  })

  it('opens from the right on a desktop and from below on a phone, and closes with Escape or the backdrop', async () => {
    const w = mountSheet(tuner)
    const sheet = w.get('[data-test="side-sheet"]')
    expect(sheet.classes().join(' ')).toContain('below-md:rounded-t-lg')
    expect(w.get('[data-test="side-sheet-backdrop"]').classes()).toEqual(expect.arrayContaining(['justify-end', 'below-md:items-end']))
    await sheet.trigger('keydown.esc')
    await w.get('[data-test="side-sheet-backdrop"]').trigger('click')
    expect(w.emitted('close')).toHaveLength(2)
  })

  it('closes with Escape wherever the focus is, and stops listening when it is gone', async () => {
    const w = mountSheet(tuner)
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    expect(w.emitted('close')).toHaveLength(1)
    const events = w.emitted('close')
    w.unmount()
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    expect(events).toHaveLength(1)
  })

  it('calls a tuner channel a DVB channel, not a plain transport stream', () => {
    const w = mountSheet(tuner)
    expect(w.get('[data-test="tech-type"]').text()).toBe('DVB channel from a tuner')
  })

  it('is the same sheet in the reading mode, without what belongs to the draft, and asks to edit', async () => {
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en, de, it: it_ } })
    const w = mount(ChannelSideSheet, { props: { row: vavoo, number: 1, count: 6, bouquetRef: 'free', readonly: true }, global: { plugins: [i18n], stubs: { ChannelLogo: true, Icon: true, ChannelLogoPicker: true } } })
    for (const gone of ['sheet-name', 'sheet-number', 'sheet-remove']) expect(has(w as never, gone), gone).toBe(false)
    for (const there of ['sheet-play', 'sheet-picture', 'sheet-stream-edit', 'sheet-lock', 'sheet-edit', 'sheet-readonly-note']) expect(has(w as never, there), there).toBe(true)
    await w.get('[data-test="sheet-edit"]').trigger('click')
    await w.get('[data-test="sheet-stream-edit"]').trigger('click')
    expect(w.emitted('edit')).toHaveLength(1)
    expect(w.emitted('stream')).toHaveLength(1)
  })

  it('reads in German', () => {
    const w = mountSheet(net, 'de')
    expect(w.text()).toContain('Auf dem Fernseher abspielen')
    expect(w.text()).toContain('Technische Angaben')
    expect(w.text()).toContain('In IPTV öffnen')
  })
})

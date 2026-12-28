import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import EntryEditSheet from './EntryEditSheet.vue'

const entryInfo = vi.fn()
const entryGuideProposals = vi.fn()
const planEntries = vi.fn()
const searchIptvTwins = vi.fn()
const apply = vi.fn()
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    channels: {
      entryInfo: (...a: unknown[]) => entryInfo(...a),
      entryGuideProposals: (...a: unknown[]) => entryGuideProposals(...a),
      planEntries: (...a: unknown[]) => planEntries(...a),
      searchIptvTwins: (...a: unknown[]) => searchIptvTwins(...a),
    },
    plans: { apply: (...a: unknown[]) => apply(...a) },
  },
}))
vi.mock('@/composables/usePlanError', () => ({ usePlanError: () => ({ planErrorMessage: (e: { message?: string }) => `E:${e.message}` }) }))

const CAM = '4097:0:1:0:0:0:0:0:0:0:http%3a//u%3ap@cam.example/a:Cam'
const NEWS = '4097:0:1:0:0:0:0:0:0:0:http%3a//news.example/b:Das Erste'
const NC = '8193:256:0:100:1:14:400000:0:0:0:netcastserver_x%3a//foo:Placeholder'
const ZDF = '1:0:19:2B66:3F3:1:C00000:0:0:0:'
const erste = { ref: '1:0:19:283D:3FB:1:C00000:0:0:0:', name: 'Das Erste HD' }
const info = (ref: string, name: string, extra: Record<string, unknown> = {}) => ({ bouquet: 'b1', ref, name, kind: 'iptv', locked: '', type: 4097, address: 'http://cam.example/a', usedIn: [], timers: 0, ...extra })
const plan = { id: 'p1', action: 'channels.entry', summary: 's', changes: [{ type: 'channel.entry.address', before: { name: 'Cam' }, after: { host: 'new.example' } }], warnings: [], expiresAt: '2026-11-30T12:10:00Z' }

function mountSheet(props: Record<string, unknown>, locale = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  return mount(EntryEditSheet, {
    props: props as never,
    global: { plugins: [i18n], stubs: { PlanPreview: { props: ['plan'], template: '<div data-test="preview"><slot /><button data-test="confirm" @click="$emit(\'confirm\')">go</button></div>' } } },
  })
}
const items = (...l: [string, string][]) => l.map(([ref, name]) => ({ bouquet: 'b1', ref, name }))

beforeEach(() => {
  vi.clearAllMocks()
  entryGuideProposals.mockResolvedValue({ proposals: [] })
  planEntries.mockResolvedValue({ plan })
  searchIptvTwins.mockResolvedValue({ results: [] })
  apply.mockResolvedValue(undefined)
})

describe('EntryEditSheet', () => {
  it('shows the address without its login, keeps it when the field is empty, and writes only after the preview is confirmed', async () => {
    entryInfo.mockResolvedValue({ entries: [info(CAM, 'Cam', { hasLogin: true })] })
    const w = mountSheet({ items: items([CAM, 'Cam']), mode: 'edit' })
    await flushPromises()
    expect(w.get('[data-test="entry-address"]').text()).toBe('http://cam.example/a')
    expect(w.text()).not.toContain('u:p')
    expect((w.get('[data-test="entry-review"]').element as HTMLButtonElement).disabled).toBe(true) // nothing to change yet

    await w.get('[data-test="entry-url"]').setValue('https://new.example/a.m3u8')
    await w.get('[data-test="entry-type-1"]').setValue(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(planEntries).toHaveBeenCalledWith([{ bouquet: 'b1', ref: CAM, url: 'https://new.example/a.m3u8', type: 1 }], false)
    expect(apply).not.toHaveBeenCalled()
    expect(w.get('[data-test="preview"]').text()).toContain('“Cam” plays from new.example from now on')
    await w.get('[data-test="confirm"]').trigger('click')
    await flushPromises()
    expect(apply).toHaveBeenCalledWith('p1')
    expect(w.emitted('done')).toHaveLength(1)
  })

  it('offers "change everywhere" only when other bouquets hold the entry, and sends it', async () => {
    entryInfo.mockResolvedValue({ entries: [info(CAM, 'Cam', { usedIn: [{ bouquet: 'b2', bouquetName: 'Kids (TV)', name: 'Cam' }], timers: 1 })] })
    const w = mountSheet({ items: items([CAM, 'Cam']), mode: 'edit' })
    await flushPromises()
    expect(w.get('[data-test="entry-used"]').text()).toContain('Kids (TV)')
    expect(w.get('[data-test="entry-used"]').text()).toContain('1 timer points')
    await w.get('[data-test="entry-url"]').setValue('http://x.example/a')
    await w.get('[data-test="entry-everywhere"]').setValue(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(planEntries).toHaveBeenCalledWith([expect.objectContaining({ url: 'http://x.example/a' })], true)
  })

  it('locks a tuner channel and a Netcast placeholder with the reason, and offers no form', async () => {
    entryInfo.mockResolvedValue({ entries: [{ bouquet: 'b1', ref: NC, name: 'Placeholder', kind: 'netcast', locked: 'netcast', usedIn: [], timers: 0 }] })
    const w = mountSheet({ items: items([NC, 'Placeholder']), mode: 'edit' })
    await flushPromises()
    expect(w.get('[data-test="entry-locked"]').text()).toContain('Netcast finds its stream by this address')
    expect(w.find('[data-test="entry-url"]').exists()).toBe(false)
    entryInfo.mockResolvedValue({ entries: [{ bouquet: 'b1', ref: ZDF, name: 'ZDF HD', kind: 'tuner', locked: 'tuner', usedIn: [], timers: 0 }] })
    const t = mountSheet({ items: items([ZDF, 'ZDF HD']), mode: 'edit' })
    await flushPromises()
    expect(t.get('[data-test="entry-locked"]').text()).toContain('timers and recordings point to its address')
    expect(t.find('[data-test="entry-url"]').exists()).toBe(false)
  })

  it('proposes a guide from the station name for many, chooses only the sure ones, and leaves the locked out', async () => {
    entryInfo.mockResolvedValue({ entries: [info(NEWS, 'Das Erste'), info(CAM, 'Cam'), { bouquet: 'b1', ref: NC, name: 'Placeholder', kind: 'netcast', locked: 'netcast', usedIn: [], timers: 0 }] })
    entryGuideProposals.mockResolvedValue({
      proposals: [
        { bouquet: 'b1', ref: NEWS, name: 'Das Erste', sure: erste, candidates: [erste] },
        { bouquet: 'b1', ref: CAM, name: 'Cam', candidates: [{ ref: ZDF, name: 'ZDF HD' }] },
      ],
    })
    const w = mountSheet({ items: items([NEWS, 'Das Erste'], [CAM, 'Cam'], [NC, 'Placeholder']), mode: 'guide' })
    await flushPromises()
    expect(w.findAll('[data-test="entry-guide-row"]')).toHaveLength(2) // the placeholder is not one of them
    expect(w.get('[data-test="entry-locked"]').text()).toContain('Placeholder')
    await w.get('[data-test="entry-review"]').trigger('click')
    await flushPromises()
    // only the sure match is sent; "Cam" stays as it is unless the person picks one
    expect(planEntries).toHaveBeenCalledWith([{ bouquet: 'b1', ref: NEWS, guide: erste.ref }], false)
  })

  it('sets the service type for many, only where it differs', async () => {
    entryInfo.mockResolvedValue({ entries: [info(NEWS, 'Das Erste'), info(CAM, 'Cam', { type: 1 })] })
    const w = mountSheet({ items: items([NEWS, 'Das Erste'], [CAM, 'Cam']), mode: 'type' })
    await flushPromises()
    await w.get('[data-test="entry-type-1"]').setValue(true)
    await w.get('[data-test="entry-review"]').trigger('click')
    await flushPromises()
    expect(planEntries).toHaveBeenCalledWith([{ bouquet: 'b1', ref: NEWS, type: 1 }], false)
  })

  it('waits for a clean draft and reads nothing then', async () => {
    const w = mountSheet({ items: items([CAM, 'Cam']), mode: 'edit', blocked: true })
    await flushPromises()
    expect(entryInfo).not.toHaveBeenCalled()
    expect(w.get('[data-test="entry-blocked"]').text()).toContain('Review or discard')
  })

  it('has its texts in German and Italian', async () => {
    entryInfo.mockResolvedValue({ entries: [info(CAM, 'Cam')] })
    for (const [loc, word] of [['de', 'Neue Adresse'], ['it', 'Nuovo indirizzo']] as const) {
      const w = mountSheet({ items: items([CAM, 'Cam']), mode: 'edit' }, loc)
      await flushPromises()
      expect(w.text()).toContain(word)
    }
  })

  it('has every entry text in en, de and it', () => {
    const keys = (o: unknown, p = ''): string[] =>
      Object.entries(o as Record<string, unknown>).flatMap(([k, v]) => (typeof v === 'object' && v ? keys(v, `${p}${k}.`) : [`${p}${k}`]))
    const of = (m: typeof en) => [...keys(m.channels.entry, 'entry.'), ...keys(m.channels.change.channel.entry, 'change.'), ...keys(m.channels.changeIn.channel.entry, 'changeIn.'), 'select.guide', 'select.serviceType'].sort()
    expect(of(de)).toEqual(of(en))
    expect(of(it_)).toEqual(of(en))
  })

  it('gives an entry without an identity one of its own: a plan with own, nothing else', async () => {
    entryInfo.mockResolvedValue({ entries: [info(NEWS, 'Das Erste', { identity: 'shared' })] })
    const w = mountSheet({ items: items([NEWS, 'Das Erste']), mode: 'identity' })
    await flushPromises()
    expect(w.get('[data-test="entry-identity"]').text()).toContain('identity of its own')
    await w.get('[data-test="entry-review"]').trigger('click')
    await flushPromises()
    expect(planEntries).toHaveBeenCalledWith([{ bouquet: 'b1', ref: NEWS, own: true }], false)
  })

  it('tells an entry with a channel\'s identity that its picture is the channel\'s, and plans nothing', async () => {
    entryInfo.mockResolvedValue({ entries: [info(NEWS, 'Das Erste', { identity: 'twin' })] })
    const w = mountSheet({ items: items([NEWS, 'Das Erste']), mode: 'identity' })
    await flushPromises()
    expect(w.get('[data-test="entry-twin"]').text()).toContain('picture is that channel')
    expect((w.get('[data-test="entry-review"]').element as HTMLButtonElement).disabled).toBe(true)
  })
})

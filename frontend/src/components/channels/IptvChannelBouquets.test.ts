import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import IptvChannelBouquets from './IptvChannelBouquets.vue'

let entries: Record<string, unknown>[] = []
const channelBouquets = vi.fn(async (..._a: unknown[]) => ({ bouquets: entries }))
const planEntry = vi.fn(async (..._a: unknown[]) => ({ plan: { id: 'p1', action: 'channels.iptv.entry', summary: 's', changes: [{ type: 'channel.rename', before: { name: 'Alpen' }, after: { newName: 'Alpen 1' } }], warnings: [], expiresAt: '2026-10-30T12:10:00Z' } }))
const apply = vi.fn(async (..._a: unknown[]) => undefined)
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    netcast: { channelBouquets: (...a: unknown[]) => channelBouquets(...a), planChannelEntry: (...a: unknown[]) => planEntry(...a) },
    plans: { apply: (...a: unknown[]) => apply(...a) },
    channels: {},
    health: async () => ({}),
  },
}))
vi.mock('@/composables/usePlanError', () => ({ usePlanError: () => ({ planErrorMessage: (e: { message?: string }) => `E:${e.message}` }) }))
vi.mock('@/components/channels/EntryEditSheet.vue', () => ({ default: { props: ['items', 'mode'], emits: ['done', 'close'], template: '<div data-test="edit-sheet" @click="$emit(\'done\')">{{ mode }}:{{ items[0].name }}</div>' } }))
vi.mock('@/components/channels/ChannelLogoPicker.vue', () => ({ default: { props: ['channel'], template: '<div data-test="picker">{{ channel.name }}</div>' } }))

const entry = { bouquet: 'b1', bouquetName: 'Mine (TV)', kind: 'tv', ref: '4097:0:1:0:0:0:0:0:0:0:http%3a//x/a:Alpen', name: 'Alpen', provider: 'netcast:one', source: 'One', channel: 'c1' }
const useSource = { provider: 'netcast:two', providerName: 'Two', channel: 'c2', name: 'Alpen', streams: 1 }

function mountIt(props: Record<string, unknown> = {}) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(IptvChannelBouquets, { props: { provider: 'netcast:one', channel: 'c1', canManage: true, use: null, ...props }, global: { plugins: [i18n, createPinia()] } })
}

describe('IptvChannelBouquets', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    entries = [entry]
  })

  it('lists the bouquets the channel is in, and says so when there are none', async () => {
    const w = mountIt()
    await flushPromises()
    expect(channelBouquets).toHaveBeenCalledWith('netcast:one', 'c1')
    expect(w.get('[data-test="bouquet-entry"]').text()).toContain('Mine (TV)')
    expect(w.emitted('count')?.[0]).toEqual([1])
    entries = []
    const none = mountIt()
    await flushPromises()
    expect(none.text()).toContain(en.iptv.sheet.bouquetsNone)
  })

  it('renames an entry only after the preview is confirmed', async () => {
    const w = mountIt()
    await flushPromises()
    await w.get('[data-test="entry-rename"]').trigger('click')
    await w.get('[data-test="entry-name"]').setValue('Alpen 1')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(planEntry).toHaveBeenCalledWith({ bouquet: 'b1', ref: entry.ref, name: 'Alpen 1' })
    expect(apply).not.toHaveBeenCalled()
    await w.findAll('button').find((b) => b.text() === en.channels.iptv.confirm)!.trigger('click')
    await flushPromises()
    expect(apply).toHaveBeenCalledWith('p1')
    expect(w.emitted('changed')).toHaveLength(1)
  })

  it('"Use this one" asks which entry, previews, and does not offer the stream an entry plays already', async () => {
    entries = [entry, { ...entry, bouquet: 'b2', bouquetName: 'Other (TV)', ref: '4097:0:1:0:0:0:0:0:0:0:http%3a//y/b:Alpen', provider: 'netcast:two', channel: 'c2' }]
    const w = mountIt({ use: useSource })
    await flushPromises()
    expect(w.findAll('[data-test="use-here"]')).toHaveLength(1) // the second entry plays Two's stream already
    await w.get('[data-test="use-here"]').trigger('click')
    await flushPromises()
    expect(planEntry).toHaveBeenCalledWith({ bouquet: 'b1', ref: entry.ref, use: { provider: 'netcast:two', channel: 'c2' } })
    expect(apply).not.toHaveBeenCalled()
  })

  it('opens the shared edit sheet for an entry, and reads the bouquets again when it is done', async () => {
    const w = mountIt()
    await flushPromises()
    await w.get('[data-test="entry-edit"]').trigger('click')
    expect(w.get('[data-test="edit-sheet"]').text()).toBe('edit:Alpen')
    channelBouquets.mockClear()
    await w.get('[data-test="edit-sheet"]').trigger('click') // done
    await flushPromises()
    expect(channelBouquets).toHaveBeenCalledTimes(1)
    expect(w.emitted('changed')).toHaveLength(1)
    expect(w.find('[data-test="edit-sheet"]').exists()).toBe(false)
  })

  it('opens the picon picker for an entry and offers no edit without the right', async () => {
    const w = mountIt()
    await flushPromises()
    await w.get('[data-test="entry-picon"]').trigger('click')
    expect(w.get('[data-test="picker"]').text()).toBe('Alpen')
    const ro = mountIt({ canManage: false })
    await flushPromises()
    expect(ro.find('[data-test="entry-rename"]').exists()).toBe(false)
    expect(ro.find('[data-test="sheet-make-bouquet"]').exists()).toBe(false)
  })

  it('has no accessibility violations, with the preview open', async () => {
    const w = mountIt()
    await flushPromises()
    await w.get('[data-test="entry-rename"]').trigger('click')
    await w.get('[data-test="entry-name"]').setValue('Alpen 1')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(await axeViolations(w.element)).toEqual([])
  })
})

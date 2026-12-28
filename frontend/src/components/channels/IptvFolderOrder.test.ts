import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import { axeViolations } from '@/test/axe'
import IptvFolderOrder from './IptvFolderOrder.vue'

const orderChannels = vi.fn(async (..._a: unknown[]) => undefined)
vi.mock('@/api/client', () => ({ ApiError: class extends Error {}, api: { netcast: { orderChannels: (...a: unknown[]) => orderChannels(...a) }, health: async () => ({}) } }))
vi.mock('@/composables/usePlanError', () => ({ usePlanError: () => ({ planErrorMessage: () => 'E' }) }))

const items = [
  { provider: 'p:1', channel: 'c', name: 'Charlie' },
  { provider: 'p:1', channel: 'a', name: 'alpha' },
  { provider: 'p:1', channel: 'b', name: 'Bravo' },
]
async function mountOrder() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(IptvFolderOrder, { props: { folderId: 3, name: 'News', items }, global: { plugins: [i18n, createPinia()] } })
  await flushPromises()
  return w
}
const names = (w: ReturnType<typeof mount>) => w.findAll('li').map((l) => l.find('.grow').text())

describe('IptvFolderOrder', () => {
  beforeEach(() => vi.clearAllMocks())

  it('moves a channel with the arrows and keeps the order at once', async () => {
    const w = await mountOrder()
    await w.get('button[aria-label="Move Bravo earlier"]').trigger('click')
    await flushPromises()
    expect(names(w)).toEqual(['Charlie', 'Bravo', 'alpha'])
    expect(orderChannels).toHaveBeenCalledWith(3, [
      { provider: 'p:1', channel: 'c' },
      { provider: 'p:1', channel: 'b' },
      { provider: 'p:1', channel: 'a' },
    ])
    expect(w.emitted('saved')).toHaveLength(1)
  })

  it('puts the first one no earlier and the last no later', async () => {
    const w = await mountOrder()
    expect((w.get('button[aria-label="Move Charlie earlier"]').element as HTMLButtonElement).disabled).toBe(true)
    expect((w.get('button[aria-label="Move Bravo later"]').element as HTMLButtonElement).disabled).toBe(true)
  })

  it('sorts A–Z ignoring capitals, and ends with Done', async () => {
    const w = await mountOrder()
    await w.get('[data-test="order-az"]').trigger('click')
    await flushPromises()
    expect(names(w)).toEqual(['alpha', 'Bravo', 'Charlie'])
    await w.get('[data-test="order-done"]').trigger('click')
    expect(w.emitted('done')).toHaveLength(1)
  })

  it('sorts by the channel number the lists give, the rest after them in their order', async () => {
    const numbered = [
      { provider: 'p:1', channel: 'c', name: 'Charlie' },
      { provider: 'p:1', channel: 'a', name: 'alpha', number: 9 },
      { provider: 'p:1', channel: 'b', name: 'Bravo', number: 2 },
      { provider: 'p:1', channel: 'd', name: 'Delta' },
    ]
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const w = mount(IptvFolderOrder, { props: { folderId: 3, name: 'News', items: numbered }, global: { plugins: [i18n, createPinia()] } })
    await flushPromises()
    await w.get('[data-test="order-number"]').trigger('click')
    await flushPromises()
    expect(names(w)).toEqual(['Bravo', 'alpha', 'Charlie', 'Delta'])
    expect(orderChannels).toHaveBeenCalledWith(3, [
      { provider: 'p:1', channel: 'b' },
      { provider: 'p:1', channel: 'a' },
      { provider: 'p:1', channel: 'c' },
      { provider: 'p:1', channel: 'd' },
    ])
  })

  it('does not offer the channel number when no channel has one', async () => {
    const w = await mountOrder()
    expect((w.get('[data-test="order-number"]').element as HTMLButtonElement).disabled).toBe(true)
  })

  it('has no accessibility violations', async () => {
    const w = await mountOrder()
    expect(await axeViolations(w.element)).toEqual([])
  })
})

import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import ViewListTile from './ViewListTile.vue'

let result: () => Promise<unknown> = () => Promise.resolve({ items: [] })
const calls: string[] = []

vi.mock('@/api/client', () => {
  class ApiError extends Error {
    code: string
    status: number
    constructor(status: number, code: string, message: string) {
      super(message)
      this.status = status
      this.code = code
    }
  }
  return { ApiError, api: { dashboard: { view: (source: string) => { calls.push(source); return result() } } } }
})
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'Europe/Berlin' } }) }))

const RouterLink = { props: ['to'], template: '<a :data-to="JSON.stringify(to)"><slot /></a>' }
async function show() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(ViewListTile, {
    props: { source: 'discovery.picks', query: { limit: 5 }, empty: 'dashboard.viewTile.noPicks', fallback: '/discovery' },
    global: { plugins: [i18n], stubs: { RouterLink, ErrorText: { template: '<span>failed</span>' } } },
  })
  await flushPromises()
  return w
}

beforeEach(() => {
  calls.length = 0
})

describe('ViewListTile', () => {
  it('says a switched-off source needs its feature, not that something failed', async () => {
    const { ApiError } = await import('@/api/client')
    result = () => Promise.reject(new ApiError(409, 'source_unavailable', 'off'))
    const w = await show()
    expect(w.find('[data-test="view-unavailable"]').exists()).toBe(true)
    expect(w.text()).not.toContain('failed')
    // and it says where to go, instead of leaving a dead end
    expect(w.find('[data-test="view-unavailable-open"]').attributes('data-to')).toBe('"/discovery"')
  })
  it('still shows a real failure as one', async () => {
    result = () => Promise.reject(new Error('boom'))
    expect((await show()).text()).toContain('failed')
  })
  it('offers a retry of its own after a failure, and shows the list when it works', async () => {
    result = () => Promise.reject(new Error('boom'))
    const w = await show()
    result = () => Promise.resolve({ items: [{ title: 'Tatort', subtitle: 'Das Erste' }] })
    await w.get('[data-test="view-retry"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('Tatort')
    expect(w.find('[data-test="view-retry"]').exists()).toBe(false)
  })
  it('lists items as links, with the empty text when there are none', async () => {
    result = () => Promise.resolve({ items: [{ title: '<b>Tatort</b>', subtitle: 'Das Erste' }] })
    const w = await show()
    expect(w.text()).toContain('<b>Tatort</b>')
    expect(w.find('b').exists()).toBe(false)
    result = () => Promise.resolve({ items: [] })
    expect((await show()).text()).toContain('No recommendations today.')
  })
  it('writes a size in the language\'s own number format', async () => {
    result = () => Promise.resolve({ items: [{ title: 'Film', subtitle: 'movie', size: 1_500_000_000 }] })
    const i18n = createI18n({ legacy: false, locale: 'de', fallbackLocale: 'en', messages: { en } })
    const w = mount(ViewListTile, {
      props: { source: 'media.recordings', query: {}, empty: 'dashboard.viewTile.noLargest', fallback: '/media', size: true },
      global: { plugins: [i18n], stubs: { RouterLink } },
    })
    await flushPromises()
    expect(w.text()).toContain('1,5')
    expect(w.text()).not.toContain('1.5 GB')
  })
  it('the films-tonight tile asks the guide source by its real id', async () => {
    const src = await import('./TonightTile.vue?raw')
    expect(src.default).toContain('source="guide.broadcasts"')
    expect(src.default).not.toContain('source="guide"')
  })
})

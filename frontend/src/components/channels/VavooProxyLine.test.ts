import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import VavooProxyLine from './VavooProxyLine.vue'

let status: Record<string, unknown>
const start = vi.fn()
let allowed = true

vi.mock('@/api/client', () => ({
  api: { channels: { vavooProxy: async () => status, startVavooProxy: () => start() } },
}))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => allowed }) }))

async function mountLine(props: Record<string, unknown> = {}) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(VavooProxyLine, { props, global: { plugins: [i18n], stubs: { RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } } })
  await flushPromises()
  return w
}

beforeEach(() => {
  start.mockReset()
  allowed = true
})

describe('the Vavoo proxy line', () => {
  it('says nothing on a box without Vavoo entries', async () => {
    status = { state: 'notNeeded', enabled: true, entries: 0, memoryMB: 40 }
    expect((await mountLine()).find('[data-test="vavoo-line"]').exists()).toBe(false)
    status = { state: 'unavailable', enabled: true, entries: 0, memoryMB: 40 }
    expect((await mountLine()).find('[data-test="vavoo-line"]').exists()).toBe(false)
  })

  it('names the state, the entries and the cost, and starts it on request', async () => {
    status = { state: 'off', enabled: false, entries: 2, memoryMB: 40 }
    start.mockResolvedValue({ state: 'running', enabled: false, entries: 2, memoryMB: 40 })
    const w = await mountLine()
    const text = w.find('[data-test="vavoo-line"]').text()
    expect(text).toContain('Vavoo proxy: off in the settings. 2 entries need it')
    expect(text).toContain('Unknown media type')
    expect(text).toContain('about 40 MB')
    await w.find('button').trigger('click')
    await flushPromises()
    expect(start).toHaveBeenCalledTimes(1)
    expect(w.find('[data-test="vavoo-line"]').text()).toContain('Vavoo proxy: running. 2 entries play through it.')
    expect(w.find('button').exists()).toBe(false)
  })

  it('offers no start without the right to manage channels, nor when memory is short', async () => {
    status = { state: 'stopped', enabled: true, entries: 1, memoryMB: 40 }
    allowed = false
    expect((await mountLine()).find('button').exists()).toBe(false)
    allowed = true
    status = { state: 'lowMemory', enabled: true, entries: 1, memoryMB: 40 }
    const w = await mountLine()
    expect(w.text()).toContain('little free memory')
    expect(w.find('button').exists()).toBe(false)
  })

  it('shows a failed start', async () => {
    status = { state: 'stopped', enabled: true, entries: 1, memoryMB: 40 }
    start.mockRejectedValue(new Error('x'))
    const w = await mountLine()
    await w.find('button').trigger('click')
    await flushPromises()
    expect(w.find('[role="alert"]').text()).toContain('did not start')
  })

  it('says in one plain sentence what the helper is, on its own page', async () => {
    status = { state: 'running', enabled: true, entries: 2, memoryMB: 40 }
    const w = await mountLine()
    expect(w.get('[data-test="vavoo-about"]').text()).toContain('play through a small helper on the box')
  })

  it('as a warning (the channel list) is silent while it runs, and links to IPTV when it does not', async () => {
    status = { state: 'running', enabled: true, entries: 2, memoryMB: 40 }
    expect((await mountLine({ warn: true })).find('[data-test="vavoo-line"]').exists()).toBe(false)
    status = { state: 'stopped', enabled: true, entries: 2, memoryMB: 40 }
    const w = await mountLine({ warn: true })
    expect(w.get('[data-test="vavoo-warn"]').text()).toContain('2 entries here do not play')
    expect(w.get('[data-test="vavoo-open-iptv"]').attributes('href')).toBe('/iptv')
    expect(w.find('button').exists()).toBe(false)
  })
})

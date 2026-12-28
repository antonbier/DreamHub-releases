import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import DeviceHubView from './DeviceHubView.vue'

let deviceFails = 0
let changesFails = 0
let hubsFails = 0
let hubsCalls = 0
const device = { deviceName: 'dm900', imageVersion: '9.9', frontends: [], model: 'x' }

vi.mock('vue-router', () => ({
  useRoute: () => ({ query: {} }),
  useRouter: () => ({ replace: vi.fn(), push: vi.fn() }),
  RouterLink: { template: '<a><slot /></a>' },
}))
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  lastError: { value: null },
  api: {
    deviceInfo: async () => {
      if (deviceFails-- > 0) throw new Error('503')
      return device
    },
    changes: async () => {
      if (changesFails-- > 0) throw new Error('503')
      return { changes: [{ id: 1, at: '2026-12-12T10:00:00Z', action: 'timer.create', summary: 'Added a timer', userId: 0, userName: '' }] }
    },
    hubs: async () => {
      hubsCalls++
      if (hubsFails-- > 0) throw new Error('503')
      return { hubs: [{ id: 'guide', name: 'guide', label: 'hub.guide', icon: 'guide', path: '/guide', group: 'tv', role: 'user', enabled: true, status: 'available', problems: [] }] }
    },
    profiles: { list: async () => ({ profiles: [] }) },
    boxSettings: { overview: async () => ({ available: false }) },
    admin: { logLevel: { get: async () => ({}) }, crashLogs: async () => ({ logs: [] }) },
  },
}))
vi.mock('@/stores/navigation', () => ({ useNavigationStore: () => ({ navigation: { sections: [] }, isFull: true, load: async () => {} }) }))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))
vi.mock('@/composables/useEventStream', () => ({ openEventStream: () => ({ close: () => {} }) }))

async function open() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(DeviceHubView, {
    global: {
      plugins: [i18n],
      stubs: { Icon: true, HubStatusBanner: true, TunerSignalPanel: true, ServicesPanel: true, ScriptsPanel: true, TerminalPanel: true, BoxSettingsPanel: true, SelfTestPanel: true, BoxNeedsDreamHub: true, ErrorText: { template: '<span data-test="err">Error</span>' } },
    },
  })
  await flushPromises()
  return w
}

beforeEach(() => {
  deviceFails = 0
  changesFails = 0
  hubsFails = 0
  hubsCalls = 0
})

describe('DeviceHubView overview', () => {
  // W27: one failed read does not hide the other.
  it('keeps the device information when only the change log fails, with a retry for the log', async () => {
    changesFails = 1
    const w = await open()
    expect(w.text()).toContain('dm900')
    expect(w.find('[data-test="device-failed"]').exists()).toBe(false)
    expect(w.find('[data-test="changes-failed"]').exists()).toBe(true)
    await w.get('[data-test="changes-retry"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('Added a timer')
    expect(w.find('[data-test="changes-failed"]').exists()).toBe(false)
  })

  // W52: jsdom does no layout, so only the classes that let the row wrap on narrow screens are checked.
  it('lets a change-log row wrap on narrow screens', async () => {
    const w = await open()
    const row = w.get('li.border-b')
    expect(row.classes()).toContain('below-sm:flex-wrap')
    expect(row.find('span.block').classes()).toEqual(expect.arrayContaining(['below-sm:whitespace-normal', 'below-sm:break-words']))
  })

  it('keeps the change log when only the device information fails', async () => {
    deviceFails = 1
    const w = await open()
    expect(w.text()).toContain('Added a timer')
    expect(w.find('[data-test="device-failed"]').exists()).toBe(true)
    await w.get('[data-test="device-retry"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('dm900')
  })

  // W28: a failed first diagnostics read is asked again on the next visit of the tab.
  it('reads the diagnostics again after a failure when the tab is opened again', async () => {
    hubsFails = 1
    const w = await open()
    const vm = w.vm as unknown as { tab: string }
    vm.tab = 'diagnostics'
    await flushPromises()
    expect(w.find('[data-test="diag-failed"]').exists()).toBe(true)
    vm.tab = 'overview'
    await flushPromises()
    vm.tab = 'diagnostics'
    await flushPromises()
    expect(hubsCalls).toBe(2)
    expect(w.find('[data-test="diag-failed"]').exists()).toBe(false)
  })
})

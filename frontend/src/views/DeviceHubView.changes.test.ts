import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import DeviceHubView from './DeviceHubView.vue'

// W50: the change log follows the profile and page size it was asked for.
type Asked = { limit: number; user: number; resolve: (r: { changes: unknown[] }) => void; reject: (e: Error) => void }
let asked: Asked[] = []
const entry = (id: number, summary: string, userId: number, userName: string) => ({ id, at: '2026-12-12T10:00:00Z', action: 'timer.create', summary, userId, userName })

vi.mock('vue-router', () => ({
  useRoute: () => ({ query: {} }),
  useRouter: () => ({ replace: vi.fn(), push: vi.fn() }),
  RouterLink: { template: '<a><slot /></a>' },
}))
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  lastError: { value: null },
  api: {
    deviceInfo: async () => ({ deviceName: 'dm900', imageVersion: '9.9', frontends: [], model: 'x' }),
    changes: (limit: number, user: number) => new Promise((resolve, reject) => asked.push({ limit, user, resolve, reject })),
    hubs: async () => ({ hubs: [] }),
    profiles: { list: async () => ({ profiles: [{ id: 1, name: 'Anna', color: 'blue' }, { id: 2, name: 'Ben', color: 'red' }] }) },
    boxSettings: { overview: async () => ({ available: false }) },
    admin: { logLevel: { get: async () => ({}) }, crashLogs: async () => ({ logs: [] }) },
  },
}))
vi.mock('@/stores/navigation', () => ({ useNavigationStore: () => ({ navigation: { sections: [] }, isFull: true, load: async () => {} }) }))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))
vi.mock('@/composables/useEventStream', () => ({ openEventStream: () => ({ close: () => {} }) }))

async function open(locale: 'en' | 'de' | 'it' = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const w = mount(DeviceHubView, {
    global: {
      plugins: [i18n],
      stubs: { Icon: true, HubStatusBanner: true, TunerSignalPanel: true, ServicesPanel: true, ScriptsPanel: true, TerminalPanel: true, BoxSettingsPanel: true, SelfTestPanel: true, BoxNeedsDreamHub: true, ErrorText: { template: '<span data-test="err">Error</span>' } },
    },
  })
  await flushPromises()
  return w
}
type W = Awaited<ReturnType<typeof open>>
const pick = async (w: W, user: number) => {
  await w.get('select').setValue(String(user)) // fires the change event
}
const log = (w: W) => w.findAll('ul li').map((l) => l.text()).join('|')

beforeEach(() => {
  asked = []
})

describe('DeviceHubView change log (W50)', () => {
  it('a late answer for the previous profile does not overwrite the chosen profile\'s entries', async () => {
    const w = await open()
    asked[0].resolve({ changes: [] }) // the first read: everyone
    await flushPromises()
    await pick(w, 1) // profile 1, slow
    await pick(w, 2) // profile 2
    expect(asked.map((a) => a.user)).toEqual([-1, 1, 2])
    asked[2].resolve({ changes: [entry(20, 'Timer of Ben', 2, 'Ben')] })
    await flushPromises()
    expect(log(w)).toContain('Timer of Ben')
    asked[1].resolve({ changes: [entry(10, 'Timer of Anna', 1, 'Anna')] })
    await flushPromises()
    expect(log(w)).toContain('Timer of Ben')
    expect(log(w)).not.toContain('Anna')
  })

  it('clears the previous profile\'s rows while the new profile loads and says so', async () => {
    const w = await open()
    asked[0].resolve({ changes: [entry(1, 'Old entry', 0, '')] })
    await flushPromises()
    expect(log(w)).toContain('Old entry')
    await pick(w, 1)
    expect(log(w)).not.toContain('Old entry')
    expect(w.find('[data-test="changes-loading"]').exists()).toBe(true)
    expect(w.text()).not.toContain(en.system.changes.empty)
    asked[1].resolve({ changes: [] })
    await flushPromises()
    expect(w.find('[data-test="changes-loading"]').exists()).toBe(false)
    expect(w.text()).toContain(en.system.changes.empty)
  })

  it('a late failure of an earlier read does not show the failure over newer entries', async () => {
    const w = await open()
    await pick(w, 1)
    await pick(w, 2)
    asked[2].resolve({ changes: [entry(20, 'Timer of Ben', 2, 'Ben')] })
    await flushPromises()
    asked[1].reject(new Error('503'))
    await flushPromises()
    expect(w.find('[data-test="changes-failed"]').exists()).toBe(false)
    expect(log(w)).toContain('Timer of Ben')
  })

  it('switching profile during "load more" answers for the new profile only, and starts at the first page', async () => {
    const w = await open()
    asked[0].resolve({ changes: Array.from({ length: 50 }, (_, i) => entry(i + 1, `E${i + 1}`, 1, 'Anna')) })
    await flushPromises()
    const more = w.findAll('button').find((b) => b.text() === en.system.changes.loadMore)!
    await more.trigger('click')
    expect(asked[1].limit).toBe(100)
    await pick(w, 2)
    expect(asked[2]).toMatchObject({ user: 2, limit: 50 })
    asked[2].resolve({ changes: [entry(99, 'Timer of Ben', 2, 'Ben')] })
    await flushPromises()
    asked[1].resolve({ changes: [entry(98, 'Late page of Anna', 1, 'Anna')] })
    await flushPromises()
    expect(log(w)).toContain('Timer of Ben')
    expect(log(w)).not.toContain('Late page')
  })

  it('a failed "load more" for the page that is still current falls back to the shown page size', async () => {
    const w = await open()
    asked[0].resolve({ changes: Array.from({ length: 50 }, (_, i) => entry(i + 1, `E${i + 1}`, 1, 'Anna')) })
    await flushPromises()
    await w.findAll('button').find((b) => b.text() === en.system.changes.loadMore)!.trigger('click')
    asked[1].reject(new Error('503'))
    await flushPromises()
    expect(w.find('[data-test="changes-failed"]').exists()).toBe(true)
    await w.get('[data-test="changes-retry"]').trigger('click')
    expect(asked[2].limit).toBe(50)
  })
})

describe('DeviceHubView change log search (W51)', () => {
  const page = (n: number) => Array.from({ length: n }, (_, i) => entry(i + 1, `Timer ${i + 1}`, 1, 'Anna'))
  const search = async (w: W, text: string) => w.get('input[type="search"]').setValue(text)

  it('a search without a match is not "no changes yet" and can be cleared', async () => {
    const w = await open()
    asked[0].resolve({ changes: page(3) })
    await flushPromises()
    await search(w, 'xyzxyz')
    expect(w.text()).not.toContain(en.system.changes.empty)
    expect(w.get('[data-test="changes-nomatch"]').text()).toContain('3 entries loaded so far')
    // all loaded: nothing older to search
    expect(w.find('[data-test="changes-loaded-only"]').exists()).toBe(false)
    await w.get('[data-test="changes-clear-filter"]').trigger('click')
    expect((w.get('input[type="search"]').element as HTMLInputElement).value).toBe('')
    expect(log(w)).toContain('Timer 1')
  })

  it('an empty history still says "no changes yet"', async () => {
    const w = await open()
    asked[0].resolve({ changes: [] })
    await flushPromises()
    expect(w.text()).toContain(en.system.changes.empty)
    await search(w, 'abc')
    expect(w.text()).toContain(en.system.changes.empty)
    expect(w.find('[data-test="changes-nomatch"]').exists()).toBe(false)
  })

  it('with more entries on the box, the miss says the search covers only the loaded ones and "load more" stays', async () => {
    const w = await open('de')
    asked[0].resolve({ changes: page(50) })
    await flushPromises()
    await search(w, 'xyzxyz')
    expect(w.get('[data-test="changes-nomatch"]').text()).toContain('50 bisher geladenen Einträgen')
    expect(w.get('[data-test="changes-loaded-only"]').text()).toContain('50')
    const more = w.findAll('button').find((b) => b.text() === de.system.changes.loadMore)!
    await more.trigger('click')
    expect(asked[1].limit).toBe(100)
  })

  it('a partial result with more on the box carries the same hint; a complete one does not', async () => {
    const w = await open()
    asked[0].resolve({ changes: page(50) })
    await flushPromises()
    await search(w, 'Timer 7')
    expect(log(w)).toContain('Timer 7')
    expect(w.find('[data-test="changes-loaded-only"]').exists()).toBe(true)
    await search(w, '')
    expect(w.find('[data-test="changes-loaded-only"]').exists()).toBe(false)
  })

  it('the three locale files all carry the new texts', () => {
    for (const l of [en, de, it_]) {
      expect(l.system.changes.noMatch).toBeTruthy()
      expect(l.system.changes.clearFilter).toBeTruthy()
      expect(l.system.changes.loadedOnly).toBeTruthy()
    }
  })
})

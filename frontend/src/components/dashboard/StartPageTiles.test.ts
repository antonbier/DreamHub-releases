import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createPinia, setActivePinia } from 'pinia'
import en from '@/locales/en.json'
import StatusTile from './StatusTile.vue'
import WeekPlanTile from './WeekPlanTile.vue'
import ContinueAllTile from './ContinueAllTile.vue'
import SearchAskTile from './SearchAskTile.vue'
import RecordingsTile from './RecordingsTile.vue'
import { useUiStore } from '@/stores/ui'

// The start page tiles of the simplification (docs/design/start-mock.html):
// the quiet status, the week plan, the merged "continue", the search tile and
// the recordings switch.

let answers: Record<string, unknown> = {}
let perms = new Set<string>()
const fail = new Set<string>()
const ask = (k: string) => (fail.has(k) ? Promise.reject(new Error('x')) : Promise.resolve(answers[k]))

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    hubs: () => ask('hubs'),
    timers: () => ask('timers'),
    media: { disk: () => ask('disk'), continue: () => ask('mediaContinue') },
    admin: { selfUpdate: () => ask('self') },
    apps: { updates: () => ask('apps') },
    netcast: { sources: () => ask('sources') },
    library: { continue: () => ask('libContinue') },
    dashboard: { view: () => Promise.resolve({ items: [] }) },
  },
}))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: (p: string) => perms.has(p) }) }))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))
vi.mock('@/composables/useLibrary', () => ({ useLibrary: () => ({ load: async () => {}, hasServers: { value: true }, servers: { value: [] } }) }))

const RouterLink = { props: ['to'], template: '<a :data-to="JSON.stringify(to)"><slot /></a>' }
async function show(component: object) {
  setActivePinia(createPinia())
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(component, { global: { plugins: [i18n], stubs: { Icon: true, RouterLink, PosterImage: true, ErrorText: true, RecentRecordingsTile: { template: '<p>recent</p>' } } } })
  await flushPromises()
  return w
}

beforeEach(() => {
  answers = {
    hubs: { hubs: [] },
    timers: { timers: [] },
    disk: { disks: [{ model: 'HDD', freeText: '263.9 GB', capacityText: '2 TB', usedPercent: 87 }] },
    self: {},
    apps: { count: 0 },
    sources: { sources: [] },
    libContinue: { items: [] },
    mediaContinue: { available: true, items: [] },
  }
  perms = new Set(['settings.global', 'system'])
  fail.clear()
})

describe('Status tile', () => {
  it('is one quiet line while all is well', async () => {
    const w = await show(StatusTile)
    expect(w.find('[data-test="status-ok"]').text()).toContain('All in order')
    expect(w.find('[data-test="status-ok"]').text()).toContain('No conflicts among planned recordings right now.')
    expect(w.find('[data-test="status-problems"]').exists()).toBe(false)
  })

  it('names a clash, a full disk and an update, each with the place that fixes it', async () => {
    const now = Math.floor(Date.now() / 1000)
    answers.timers = { timers: [{ serviceReference: 'a', serviceName: 'x', name: 'Tatort', begin: now + 100, end: now + 900, disabled: false, state: 0, conflict: true }] }
    answers.disk = { disks: [{ model: 'HDD', freeText: '38.0 GB', capacityText: '2 TB', usedPercent: 98 }] }
    answers.self = { latest: { version: '0.15.0' } }
    const w = await show(StatusTile)
    const text = w.find('[data-test="status-problems"]').text()
    expect(text).toContain('1 timer clashes')
    expect(text).toContain('nearly full')
    expect(text).toContain('0.15.0')
    expect(w.findAll('a').map((a) => a.attributes('data-to'))).toEqual(expect.arrayContaining(['"/timers"', '"/media"', '"/settings/system"']))
  })

  it('does not call a part that cannot be read a problem, and leaves out what a viewer may not see', async () => {
    perms = new Set()
    fail.add('timers')
    fail.add('disk')
    const w = await show(StatusTile)
    expect(w.find('[data-test="status-ok"]').exists()).toBe(true)
    expect(w.find('[data-test="status-ok"]').text()).not.toContain('No tuner conflicts')
  })
})

describe('Status tile, slow parts', () => {
  it('shows its line without waiting for the update check', async () => {
    perms = new Set(['settings.global', 'system'])
    answers.self = new Promise(() => {}) // never answers
    answers.apps = new Promise(() => {})
    const w = await show(StatusTile)
    expect(w.text()).not.toContain('Loading')
    expect(w.find('[data-test="status-ok"]').exists()).toBe(true)
  })
})

describe('Week plan tile', () => {
  it('shows seven days with the timers of each and marks a clash', async () => {
    const day = 86_400
    const base = Math.floor(Date.now() / 1000) + 2 * day
    answers.timers = { timers: [
      { serviceReference: 'a', name: 'A', begin: base, end: base + 100, disabled: false, state: 0, conflict: true },
      { serviceReference: 'b', name: 'B', begin: base + 60, end: base + 200, disabled: false, state: 0 },
      { serviceReference: 'c', name: 'Off', begin: base, end: base + 100, disabled: true, state: 3 },
    ] }
    const w = await show(WeekPlanTile)
    const days = w.findAll('[data-day]')
    expect(days).toHaveLength(7)
    expect(days[0].text()).toContain('Today')
    expect(days[2].text()).toContain('2 timers')
    expect(days[2].text()).toContain('clash')
    expect(days[1].text()).toContain('–')
  })
})

describe('Continue watching tile (merged)', () => {
  it('says once that there is nothing, with the way to the library', async () => {
    const w = await show(ContinueAllTile)
    expect(w.find('[data-test="continue-empty"]').text()).toContain('Nothing to continue.')
    expect(w.find('[data-test="continue-empty"] a').attributes('data-to')).toBe('"/library"')
  })

  it('shows the recordings stopped half-way without the empty line', async () => {
    answers.mediaContinue = { available: true, items: [{ path: '/m/a.ts', title: 'Tatort', resume: 600, length: 5400, share: 0.1 }] }
    const w = await show(ContinueAllTile)
    expect(w.text()).toContain('Tatort')
    expect(w.find('[data-test="continue-empty"]').exists()).toBe(false)
  })
})

describe('Search tile', () => {
  it('asks the search palette to open', async () => {
    const w = await show(SearchAskTile)
    const ui = useUiStore()
    expect(ui.searchRequest).toBe(0)
    await w.find('[data-test="search-ask"]').trigger('click')
    expect(ui.searchRequest).toBe(1)
  })
})

describe('Recordings tile', () => {
  it('offers the biggest recordings only to whoever may manage recordings', async () => {
    const without = await show(RecordingsTile)
    expect(without.find('[data-test="switch-recent"]').exists()).toBe(true)
    expect(without.find('[data-test="switch-largest"]').exists()).toBe(false)
    perms.add('recordings.manage')
    const withIt = await show(RecordingsTile)
    expect(withIt.find('[data-test="switch-largest"]').exists()).toBe(true)
    await withIt.find('[data-test="switch-unwatched"]').trigger('click')
    expect(withIt.find('[data-test="switch-unwatched"]').attributes('aria-pressed')).toBe('true')
  })
})

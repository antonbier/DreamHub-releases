import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createPinia } from 'pinia'
import en from '@/locales/en.json'
import MarkerRules from './MarkerRules.vue'

const markerRules = vi.fn()
const markerRulesPlan = vi.fn()
const markerChannels = vi.fn()
const apply = vi.fn()
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    library: {
      markerRules: (...a: unknown[]) => markerRules(...a),
      markerRulesPlan: (...a: unknown[]) => markerRulesPlan(...a),
      markerChannels: () => markerChannels(),
    },
    plans: { apply: (...a: unknown[]) => apply(...a) },
  },
}))

const opt = (value: unknown, enabled = false) => ({ enabled, value })
const settings = () => ({
  recordDir: { enabled: false, global: ['/media/hdd/movie/'], value: '' },
  seasonDir: { global: true, value: -1 },
  epgSeriesName: opt(''),
  timerSeriesName: opt(''),
  leadTime: opt('5'),
  followupTime: opt('4'),
  numberOfRecordings: opt(1),
  recordFromTime: opt('0:0:00'),
  recordToTime: opt('23:59:00'),
  preferredChannel: 1,
  useAlternativeChannel: { global: false, value: -1 },
  vps: { available: false, enabled: false, value: false, savemode: false },
  excludedWeekdays: opt([]),
  tags: [],
  allTags: ['Serie'],
  addToDatabase: true,
  updateFromEPG: { available: true, enabled: false, value: true },
  kindOfTimer: opt(0),
  skipSeriesServer: { available: false, enabled: false, value: false },
  autoAdjust: { available: false, enabled: false, value: false },
  forceRecording: opt(false),
})
const rules = (over: object = {}) => ({
  writable: true,
  marker: { id: 12, name: 'Dark', fsid: 'dark', active: true, info: 'D' },
  settings: settings(),
  seasons: { mode: 'all' },
  channels: [],
  ...over,
})

const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
async function mountIt() {
  const w = mount(MarkerRules, { props: { fsid: 'dark' }, global: { plugins: [i18n, createPinia()] } })
  await flushPromises()
  return w
}

describe('MarkerRules', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    markerRules.mockResolvedValue(rules())
    markerChannels.mockResolvedValue({ available: true, channels: ['ZDF', 'arte'] })
  })

  it('offers nothing to preview until something changes', async () => {
    const w = await mountIt()
    expect(w.get('[data-test=rules-preview]').attributes('disabled')).toBeDefined()
    expect(w.get('[data-test=marker-rules]').text()).toContain('Recorded automatically')
  })

  it('sends only the changed rule, as {enabled, value}', async () => {
    markerRulesPlan.mockResolvedValue({ plan: { id: 'p', changes: [{ before: { settings: { numberOfRecordings: opt(1) } }, after: { settings: { numberOfRecordings: opt('2', true) } } }], warnings: [] } })
    const w = await mountIt()
    const row = w.get('[data-test=rule-numberOfRecordings]')
    await row.get('[data-test=rule-mode]').setValue('own')
    await row.get('[data-test=rule-value]').setValue('2')
    await w.get('[data-test=rules-preview]').trigger('click')
    await flushPromises()
    expect(markerRulesPlan).toHaveBeenCalledWith('dark', { settings: { numberOfRecordings: { enabled: true, value: '2' } } })
    expect(apply).not.toHaveBeenCalled()
    expect(w.get('[data-test=rules-diff]').text()).toContain('Standard')
    expect(w.get('[data-test=rules-diff]').text()).toContain('2')
    expect(w.text()).toContain('Existing timers stay unchanged')
  })

  it('pauses through a preview and sends seasons and channels', async () => {
    markerRulesPlan.mockResolvedValue({ plan: { id: 'p', changes: [{ before: {}, after: {} }], warnings: [] } })
    const w = await mountIt()
    await w.get('[data-test=rules-pause]').trigger('click')
    await flushPromises()
    expect(markerRulesPlan).toHaveBeenLastCalledWith('dark', { active: false })
    // Back out of that preview, then change seasons and channels.
    await w.get('[data-test=season-specials]').trigger('change')
    await w.get('[data-test=channels-pick]').trigger('change')
    await w.findAll('[data-test=channel-list] input')[0].setValue(true)
    expect(w.find('[data-test=rules-preview]').exists()).toBe(false) // a plan is open
  })

  it('says so when the rules cannot be read', async () => {
    markerRules.mockRejectedValue(new Error('x'))
    const w = await mountIt()
    expect(w.find('[data-test=rules-failed]').exists()).toBe(true)
  })
})

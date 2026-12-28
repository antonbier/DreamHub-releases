import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import GuideTonight from './GuideTonight.vue'
import { zonedUnix } from '@/lib/zonedTime'
import type { Timer } from '@/api/types'

const TZ = 'Europe/Berlin'
let events: { title: string; start: number; duration: number }[] = []
let timers: { serviceReference: string; begin: number; end: number; disabled: boolean; justPlay: boolean }[] = []
vi.mock('@/composables/useDisplayTimeZone', async () => {
  const { ref } = await import('vue')
  return { useDisplayTimeZone: () => ({ timeZone: ref('Europe/Berlin') }) }
})
vi.mock('@/api/client', () => ({
  api: { guide: { grid: async () => ({ channels: [{ events: events.map((e) => ({ ...e, serviceReference: '1:0:1:1:1:1:C00000:0:0:0:', serviceName: 'X', description: '' })) }] }) } },
}))
vi.mock('@/components/programme/ProgrammeCard.vue', () => ({ default: { props: ['title', 'hasTimer'], template: '<div class="card" :data-timer="hasTimer">{{ title }}</div>' } }))

async function mountAt(clock: number) {
  vi.setSystemTime(clock * 1000)
  const w = mount(GuideTonight, {
    props: { bouquet: 'b', filterActive: false, passes: () => true, timers: timers as unknown as Timer[] },
    global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en } }), createPinia()], stubs: { DayPicker: true } },
  })
  await flushPromises()
  return w
}

describe('GuideTonight', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.useFakeTimers({ toFake: ['Date'] })
  })
  afterEach(() => vi.useRealTimers())

  it('shows only what starts in the slot, not what runs into it', async () => {
    const from = zonedUnix(TZ, 0, 19, 55)
    events = [
      { title: 'Started before', start: from - 2 * 3600, duration: 3 * 3600 },
      { title: 'Prime film', start: from + 20 * 60, duration: 90 * 60 },
    ]
    const w = await mountAt(from - 3600)
    expect(w.findAll('.card').map((c) => c.text())).toEqual(['Prime film'])
  })

  it('marks a card whose programme a timer already records', async () => {
    const from = zonedUnix(TZ, 0, 19, 55)
    const start = from + 20 * 60
    events = [
      { title: 'With timer', start, duration: 90 * 60 },
      { title: 'Without timer', start: start + 5 * 3600, duration: 90 * 60 },
    ]
    timers = [{ serviceReference: '1:0:1:1:1:1:C00000:0:0:0:', begin: start - 300, end: start + 90 * 60 + 300, disabled: false, justPlay: false }]
    const w = await mountAt(from - 3600)
    expect(w.findAll('.card').map((c) => [c.text(), c.attributes('data-timer')])).toEqual([['With timer', 'true']])
    timers = []
  })

  // F-009: the page refreshes its timers after a timer is created; the card follows without a reload.
  it('marks the card as soon as the page hands it the new timer', async () => {
    const from = zonedUnix(TZ, 0, 19, 55)
    const start = from + 20 * 60
    events = [{ title: 'Prime film', start, duration: 90 * 60 }]
    timers = []
    const w = await mountAt(from - 3600)
    expect(w.find('.card').attributes('data-timer')).toBe('false')
    await w.setProps({ timers: [{ serviceReference: '1:0:1:1:1:1:C00000:0:0:0:', begin: start - 300, end: start + 90 * 60 + 300, disabled: false, justPlay: false }] as unknown as Timer[] })
    expect(w.find('.card').attributes('data-timer')).toBe('true')
  })

  // W09: a programme that ends leaves the evening list while the page stays open.
  it('drops a programme once it is over, without a reload', async () => {
    vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] })
    const from = zonedUnix(TZ, 0, 19, 55)
    events = [
      { title: 'Short film', start: from + 5 * 60, duration: 20 * 60 },
      { title: 'Prime film', start: from + 10 * 60, duration: 90 * 60 },
    ]
    const w = await mountAt(from + 10 * 60)
    expect(w.findAll('.card').map((c) => c.text())).toEqual(['Short film', 'Prime film'])
    await vi.advanceTimersByTimeAsync(20 * 60_000)
    await flushPromises()
    expect(w.findAll('.card').map((c) => c.text())).toEqual(['Prime film'])
  })

  it('says so when tonight is over, and offers tomorrow', async () => {
    const from = zonedUnix(TZ, 0, 19, 55)
    events = [{ title: 'Prime film', start: from + 20 * 60, duration: 90 * 60 }]
    const w = await mountAt(from + 4 * 3600)
    expect(w.findAll('.card')).toHaveLength(0)
    expect(w.text()).toContain("This evening's programmes are over.")
    expect(w.find('button').text()).toBe('Show tomorrow')
  })
})

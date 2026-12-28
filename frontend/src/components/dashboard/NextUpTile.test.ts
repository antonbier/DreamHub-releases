import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import NextUpTile from './NextUpTile.vue'

let timersFail = false
let episodesFail = false
let srState = 'ok'
const now = Math.floor(Date.now() / 1000)
vi.mock('@/api/client', () => ({
  api: {
    connectors: async () => ({ connectors: [{ id: 'serienrecorder', state: srState }] }),
    timers: async () => {
      if (timersFail) throw new Error('down')
      return { timers: [{ serviceReference: 'a', serviceName: 'ZDF', name: 'Terra X', begin: now + 600, end: now + 1200, state: 0, disabled: false }] }
    },
    series: {
      upcoming: async () => {
        if (episodesFail) throw new Error('down')
        return { episodes: [{ series: 'Dark', title: 'x', channel: 'arte', serviceReference: 'b', season: '1', episode: '1', startTime: now + 3000, fsID: 'd' }] }
      },
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))

const mountTile = async () => {
  const w = mount(NextUpTile, { global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en } })], stubs: { RouterLink: true } } })
  await flushPromises()
  return w
}

// W15: a failed source is said, and a retry brings it back.
describe('NextUpTile', () => {
  beforeEach(() => {
    timersFail = false
    episodesFail = false
    srState = 'ok'
  })

  it('says the timers are missing when only the timer read fails, and recovers on retry', async () => {
    timersFail = true
    const w = await mountTile()
    expect(w.text()).toContain('Dark')
    expect(w.text()).not.toContain('Terra X')
    expect(w.get('[data-test="next-up-partial"]').text()).toContain('Timers could not be read.')
    timersFail = false
    await w.get('[data-test="next-up-retry"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('Terra X')
    expect(w.find('[data-test="next-up-partial"]').exists()).toBe(false)
  })

  it('does not call a failed episode read an empty schedule', async () => {
    episodesFail = true
    timersFail = false
    const w = await mountTile()
    expect(w.text()).toContain('Terra X')
    expect(w.get('[data-test="next-up-partial"]').text()).toContain('SerienRecorder')
  })

  it('stays quiet about the episodes on a box without SerienRecorder', async () => {
    episodesFail = true
    srState = 'not_installed'
    const w = await mountTile()
    expect(w.text()).toContain('Terra X')
    expect(w.find('[data-test="next-up-partial"]').exists()).toBe(false)
  })

  it('shows no warning when both reads succeed', async () => {
    const w = await mountTile()
    expect(w.find('[data-test="next-up-partial"]').exists()).toBe(false)
  })
})

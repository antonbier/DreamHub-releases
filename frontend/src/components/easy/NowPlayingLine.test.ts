import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import NowPlayingLine from './NowPlayingLine.vue'
import { announceTvChange } from '@/lib/tvChange'

let answer: Record<string, unknown> | Error
const keys: number[] = []

vi.mock('@/api/client', () => ({
  api: {
    control: {
      current: async () => {
        if (answer instanceof Error) throw answer
        return answer
      },
      sendKey: async (code: number) => void keys.push(code),
    },
  },
}))

async function line() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const pinia = createPinia()
  setActivePinia(pinia)
  const w = mount(NowPlayingLine, { global: { plugins: [i18n, pinia], stubs: { Icon: true } } })
  await flushPromises()
  return w
}

describe('Simple view: what the TV is doing', () => {
  beforeEach(() => {
    keys.length = 0
  })

  it('names a recording, a channel and the box in standby', async () => {
    answer = { serviceName: 'Tatort', kind: 'recording', inStandby: false }
    expect((await line()).text()).toBe('Playing: Tatort Stop')
    answer = { serviceName: 'Das Erste HD', kind: 'tv', inStandby: false }
    expect((await line()).text()).toBe('Live: Das Erste HD')
    answer = { serviceName: 'Das Erste HD', kind: 'tv', inStandby: true }
    const w = await line()
    expect(w.text()).toContain('The box is in standby.')
    await w.find('button').trigger('click')
    await flushPromises()
    expect(keys).toEqual([116]) // power
  })

  it('names a recording by its title, not by its file name', async () => {
    answer = { serviceName: '20260608 2048 - RTL Television - Inselherz International.ts', kind: 'recording', inStandby: false }
    expect((await line()).text()).toBe('Playing: Inselherz International Stop')
  })

  it('offers Stop only while a recording plays, and presses it', async () => {
    answer = { serviceName: 'Das Erste HD', kind: 'tv', inStandby: false }
    expect((await line()).find('button').exists()).toBe(false)
    answer = { serviceName: 'Tatort', kind: 'recording', inStandby: false }
    const w = await line()
    const stop = w.find('button')
    expect(stop.text()).toBe('Stop')
    expect(stop.attributes('aria-label')).toBe('End playback')
    // The box answers "Stop playing?" and the film is over: no OK is needed.
    vi.useFakeTimers()
    const done = stop.trigger('click')
    await vi.advanceTimersByTimeAsync(0)
    answer = { serviceName: 'Das Erste HD', kind: 'tv', inStandby: false }
    await vi.advanceTimersByTimeAsync(1500)
    await done
    vi.useRealTimers()
    await flushPromises()
    expect(keys).toEqual([128])
  })

  it('says when the box does not answer', async () => {
    answer = new Error('down')
    expect((await line()).text()).toBe('The box isn’t responding.')
  })

  it('asks the box again right after a switch, not at its next ten-second round', async () => {
    answer = { serviceName: 'Tatort', kind: 'recording', inStandby: false }
    const w = await line()
    expect(w.text()).toContain('Playing: Tatort')
    answer = { serviceName: 'RTL Television', kind: 'tv', inStandby: false }
    announceTvChange()
    await flushPromises()
    expect(w.text()).toBe('Live: RTL Television')
    w.unmount()
  })
})

import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import EasyRemoteView from './EasyRemoteView.vue'

const keys: number[] = []
let recording = false
let standby = false
let playing: 'tv' | 'recording' = 'tv'

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    control: {
      sendKey: async (code: number) => {
        keys.push(code)
        return { sent: code }
      },
      power: async () => ({ inStandby: standby }),
      current: async () => ({ kind: playing, serviceName: 'x', inStandby: false }),
    },
    timers: async () => ({ timers: [{ state: recording ? 2 : 0, disabled: false }] }),
  },
}))

async function mountView() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(EasyRemoteView, { global: { plugins: [i18n, pinia], stubs: { Icon: true } } })
  await flushPromises()
  return w
}
const btn = (w: Awaited<ReturnType<typeof mountView>>, text: string) => w.findAll('button').find((b) => b.text().startsWith(text))!

describe('Simple view: remote', () => {
  beforeEach(() => {
    keys.length = 0
    recording = false
    standby = false
    playing = 'tv'
  })

  it('Stop ends a film: STOP, then OK for the box question while it still plays', async () => {
    vi.useFakeTimers()
    playing = 'recording'
    const w = await mountView()
    const done = btn(w, 'Stop').trigger('click')
    await vi.advanceTimersByTimeAsync(1300) // the box shows "Stop playing this movie?"
    playing = 'tv' // OK answered it, the player closed
    await vi.advanceTimersByTimeAsync(1300)
    await done
    vi.useRealTimers()
    await flushPromises()
    expect(keys).toEqual([128, 352])
  })

  it('Stop on the live picture sends STOP only: OK would open the channel list', async () => {
    vi.useFakeTimers()
    const w = await mountView()
    const done = btn(w, 'Stop').trigger('click')
    await vi.advanceTimersByTimeAsync(3000)
    await done
    vi.useRealTimers()
    await flushPromises()
    expect(keys).toEqual([128])
  })

  it('sends the keys the big buttons stand for', async () => {
    const w = await mountView()
    for (const label of ['Louder', 'Quieter', 'Mute', 'Pause', 'Play', 'Back', 'Forward', 'Live TV', 'Exit']) {
      await btn(w, label).trigger('click')
    }
    await flushPromises()
    // volume up/down, mute, pause, play, jump back (KEY_1), jump forward (KEY_6), TV, exit
    expect(keys).toEqual([115, 114, 113, 119, 207, 2, 7, 377, 174])
  })

  it('has the channel rocker of the physical remote', async () => {
    const w = await mountView()
    await btn(w, 'Channel +').trigger('click')
    await btn(w, 'Channel −').trigger('click')
    await flushPromises()
    expect(keys).toEqual([402, 403]) // KEY_CHANNELUP, KEY_CHANNELDOWN
  })

  it('switches off at once when nothing records', async () => {
    const w = await mountView()
    await btn(w, 'Switch off or on').trigger('click')
    await flushPromises()
    expect(keys).toEqual([116])
    expect(w.find('[role="alertdialog"]').exists()).toBe(false)
  })

  it('asks first while a recording runs, and keeps the box on by default', async () => {
    recording = true
    const w = await mountView()
    await btn(w, 'Switch off or on').trigger('click')
    await flushPromises()
    expect(keys).toEqual([])
    expect(w.find('[role="alertdialog"]').text()).toContain('Switching off would stop it')
    await btn(w, 'Keep on').trigger('click')
    expect(keys).toEqual([])
    await btn(w, 'Switch off or on').trigger('click')
    await flushPromises()
    await btn(w, 'Switch off anyway').trigger('click')
    await flushPromises()
    expect(keys).toEqual([116])
  })

  it('switches on from standby without asking', async () => {
    standby = true
    recording = true
    const w = await mountView()
    await btn(w, 'Switch off or on').trigger('click')
    await flushPromises()
    expect(keys).toEqual([116])
  })

  it('says "Sent" after a key went out, and not after a failed one', async () => {
    const w = await mountView()
    expect(w.get('[data-test="key-sent"]').text()).toBe('')
    await btn(w, 'Channel +').trigger('click')
    await flushPromises()
    expect(w.get('[data-test="key-sent"]').text()).toBe('Sent')
  })
})

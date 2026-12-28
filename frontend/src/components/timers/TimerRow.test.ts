import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import TimerRow from './TimerRow.vue'
import type { Timer } from '@/api/types'

const now = Math.floor(Date.now() / 1000)
const timer = (over: Partial<Timer>): Timer =>
  ({ serviceReference: '1:0:1:A:', serviceName: 'ZDF', name: 'Terra X', begin: now + 3600, end: now + 7200, state: 0, disabled: false, repeated: 0, conflict: true, mayChange: true, ...over }) as Timer

function mountRow(t: Timer) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(TimerRow, { props: { timer: t, timeZone: 'UTC', deleting: null }, global: { plugins: [i18n], stubs: { DropdownMenu: true } } })
}

describe('TimerRow', () => {
  it('warns of a conflict and offers Disable for a timer ahead', () => {
    const w = mountRow(timer({}))
    expect(w.text()).toContain('likely tuner conflict')
    expect(w.find('[data-test="timer-switch"]').attributes('aria-checked')).toBe('true')
  })

  it('neither warns nor offers Disable once its time is over, even if the box still says waiting', () => {
    const w = mountRow(timer({ begin: now - 7200, end: now - 3600 }))
    expect(w.text()).not.toContain('likely tuner conflict')
    expect(w.find('[data-test="timer-switch"]').exists()).toBe(false)
  })

  // D5: only what differs from normal.
  it('says nothing for a normal waiting timer, marks recording, series and switched-off ones', () => {
    const plain = mountRow(timer({ conflict: false }))
    expect(plain.text()).not.toContain('Scheduled')
    expect(plain.find('[data-test="timer-state"]').exists()).toBe(false)
    expect(plain.find('[data-test="timer-series-icon"]').exists()).toBe(false)
    expect(mountRow(timer({ conflict: false, state: 2 })).find('[data-test="timer-state"]').text()).toBe('Recording')
    expect(mountRow(timer({ conflict: false, source: 'serienrecorder' })).find('[data-test="timer-series-icon"]').exists()).toBe(true)
    const off = mountRow(timer({ conflict: false, disabled: true, state: 3 }))
    expect(off.find('[data-test="timer-switch"]').attributes('aria-checked')).toBe('false')
  })

  it('switching emits toggle', async () => {
    const w = mountRow(timer({ conflict: false }))
    await w.find('[data-test="timer-switch"]').trigger('click')
    expect(w.emitted('toggle')).toHaveLength(1)
  })

  // R3-2-03: says with which timer it clashes.
  it('names the timers it clashes with', () => {
    const w = mountRow(timer({ conflictWith: ['Tatort (Das Erste HD)', 'Heat (arte)'] }))
    expect(w.find('[data-test="timer-conflict"]').text()).toBe('· likely tuner conflict with Tatort (Das Erste HD) and Heat (arte)')
  })

  // Found on the box: seven rows had seven buttons named "Disable".
  it('names its timer in the action, so a list of them can be told apart', () => {
    const w = mountRow(timer({}))
    expect(w.findAll('button').some((b) => b.attributes('aria-label') === 'Disable – Terra X')).toBe(true)
  })

  // T2: Edit is offered for a timer that is still ahead, not for one that has run.
  it('emits edit from the menu, but offers no edit for a finished timer', async () => {
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const open = (t: Timer) =>
      mount(TimerRow, {
        props: { timer: t, timeZone: 'UTC', deleting: null },
        global: { plugins: [i18n], stubs: { DropdownMenu: { template: '<div><slot name="panel" :close="() => {}" /></div>' } } },
      })
    const w = open(timer({ conflict: false }))
    await w.find('[data-test="timer-edit"]').trigger('click')
    expect(w.emitted('edit')).toHaveLength(1)
    expect(open(timer({ begin: now - 7200, end: now - 3600, state: 3 })).find('[data-test="timer-edit"]').exists()).toBe(false)
  })
})

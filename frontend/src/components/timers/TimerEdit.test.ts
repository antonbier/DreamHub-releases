import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createPinia } from 'pinia'
import en from '@/locales/en.json'
import TimerEdit from './TimerEdit.vue'
import type { Timer } from '@/api/types'
import type { EditState } from './types'

const base = 1_800_000_000
const timer = (over: Partial<Timer> = {}): Timer =>
  ({ serviceReference: '1:0:1:A:', serviceName: 'ZDF', name: 'Terra X', description: '', begin: base, end: base + 3600, state: 0, disabled: false, repeated: 0, afterEvent: '3', location: 'None', tags: '', conflict: false, mayChange: true, ...over }) as Timer

function mountEdit(t: Timer, state: EditState | null = null) {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(TimerEdit, { props: { timer: t, locations: ['/media/hdd/movie/'], timeZone: 'UTC', state }, global: { plugins: [i18n, createPinia()] } })
}

describe('TimerEdit', () => {
  it('offers nothing to preview until something changes', async () => {
    const w = mountEdit(timer())
    expect(w.find('[data-test="edit-preview"]').attributes('disabled')).toBeDefined()
    await w.find('[data-test="edit-name"]').setValue('Terra X Spezial')
    expect(w.find('[data-test="edit-preview"]').attributes('disabled')).toBeUndefined()
  })

  it('sends only the changed fields, times as Unix seconds', async () => {
    const w = mountEdit(timer())
    await w.find('[data-test="edit-name"]').setValue('Neu')
    await w.findAll('button').find((b) => b.text() === '+5' && b.attributes('aria-label')?.startsWith('End'))!.trigger('click')
    await w.find('form').trigger('submit')
    expect(w.emitted('preview')![0]).toEqual([{ name: 'Neu', end: base + 3600 + 300 }])
  })

  it('refuses an end before the start', async () => {
    const w = mountEdit(timer())
    await w.find('[data-test="edit-end"]').setValue('2000-01-01T00:00')
    expect(w.find('[data-test="edit-problem"]').text()).toContain('end must be after')
    expect(w.find('[data-test="edit-preview"]').attributes('disabled')).toBeDefined()
  })

  it('locks the start of a running timer', () => {
    const w = mountEdit(timer({ state: 2 }))
    expect(w.find('[data-test="edit-begin"]').attributes('disabled')).toBeDefined()
    expect(w.find('[data-test="edit-end"]').attributes('disabled')).toBeUndefined()
    expect(w.find('[data-test="edit-enabled"]').exists()).toBe(false)
  })

  it('shows Before → After for what the plan changes', () => {
    const before = timer()
    const after = timer({ name: 'Neu', end: base + 4200 })
    const plan = { id: 'p', action: 'timer.change', createdAt: '', expiresAt: '', warnings: [], changes: [{ type: 'timer.change', before, after }] }
    const w = mountEdit(before, { key: 'k', plan, busy: false } as EditState)
    const rows = w.findAll('[data-test="edit-diff"] li').map((l) => l.text())
    expect(rows).toHaveLength(2)
    expect(rows[0]).toContain('Terra X')
    expect(rows[0]).toContain('Neu')
    expect(rows[1]).toContain('End')
  })
})

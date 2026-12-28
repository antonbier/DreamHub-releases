import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import PlanPreview from './PlanPreview.vue'

const i18n = createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false, messages: { en: {} } })
const plan = { id: 'p', action: 'x', createdAt: '', expiresAt: '', changes: [], warnings: [] }
const make = () => mount(PlanPreview, { global: { plugins: [i18n] }, props: { plan, confirmLabel: 'Do it' }, attachTo: document.body })
const esc = () => document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }))

describe('PlanPreview Escape', () => {
  beforeEach(() => setActivePinia(createPinia()))
  afterEach(() => {
    document.body.innerHTML = ''
  })

  it('cancels with Escape even when the focus is elsewhere', () => {
    const w = make()
    ;(document.activeElement as HTMLElement | null)?.blur()
    esc()
    expect(w.emitted('cancel')).toHaveLength(1)
    w.unmount()
  })

  it('closes only the newest of several open previews', () => {
    const a = make()
    const b = make()
    esc()
    expect(b.emitted('cancel')).toHaveLength(1)
    expect(a.emitted('cancel')).toBeUndefined()
    b.unmount()
    esc()
    expect(a.emitted('cancel')).toHaveLength(1)
    a.unmount()
  })

  it('leaves an Escape that something else handled', () => {
    const w = make()
    document.addEventListener('keydown', (e) => e.preventDefault(), { once: true, capture: true })
    esc()
    expect(w.emitted('cancel')).toBeUndefined()
    w.unmount()
  })
})

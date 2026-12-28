import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import RemotePad from './RemotePad.vue'

vi.mock('@/api/client', () => ({ api: { control: { key: async () => ({}) } }, ApiError: class extends Error {} }))

// W23: the four colour keys are a comfortable touch target, not a 28 px strip.
describe('RemotePad', () => {
  it('makes the colour keys at least 44 px high', () => {
    setActivePinia(createPinia())
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const w = mount(RemotePad, { global: { plugins: [i18n], stubs: { Icon: true } } })
    const keys = w.findAll('button.grid-cols-4 button, .grid-cols-4 button')
    expect(keys).toHaveLength(4)
    for (const k of keys) expect(k.classes()).toContain('h-11')
  })
})

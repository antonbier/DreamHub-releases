import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import ApiTokensPanel from './ApiTokensPanel.vue'

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: { health: async () => ({ version: '0' }), boxes: { list: async () => ({ boxes: [] }) }, tokens: { list: async () => ({ tokens: [] }) } },
}))

// The API reference is a document of its own (light, with its own scripts): the app only ever links to it,
// always as a tab of its own, never inside the app.
describe('ApiTokensPanel: the API reference link', () => {
  it('opens the reference in a new tab, without an opener', async () => {
    setActivePinia(createPinia())
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
    const w = mount(ApiTokensPanel, { global: { plugins: [i18n] } })
    await flushPromises()
    const a = w.get('[data-test="api-reference"]')
    expect(a.attributes('href')).toBe('/api/')
    expect(a.attributes('target')).toBe('_blank')
    expect(a.attributes('rel')).toContain('noopener')
    expect(a.text()).toContain('new tab')
  })
})

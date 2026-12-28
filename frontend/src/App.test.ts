import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { reactive } from 'vue'
import { createPinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'

// While whoami hasn't answered the shell shows nothing; on a slow network that
// was a blank screen. The pending state now carries a status line (R4-6-01).
const authState = reactive({ checked: false, authenticated: false, profileRequired: false, unreachable: false, unreachableDetail: '' })
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ authState, check: vi.fn(async () => {}), me: {}, can: () => true }) }))

describe('App while the first answer is pending', () => {
  it('has a status line in every language', async () => {
    for (const [locale, msgs] of [['en', en], ['de', de], ['it', it_]] as const) {
      expect((msgs as typeof en).unreachable.checking.length).toBeGreaterThan(5)
      expect(locale).toBeTruthy()
    }
    const { default: App } = await import('./App.vue')
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', name: 'home', component: { template: '<div/>' } }] })
    const w = mount(App, { global: { plugins: [i18n, createPinia(), router] } })
    expect(w.get('[role="status"]').text()).toBe('Connecting to DreamHub…')
  })
})

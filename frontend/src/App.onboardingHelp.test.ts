import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { reactive } from 'vue'
import { createPinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'

// The setup wizard has the whole screen to itself, but its "Read the manual" buttons ask the Help panel to open.
// The panel was only part of the normal shell, so in the wizard the buttons did nothing.
const authState = reactive({ checked: true, authenticated: true, profileRequired: false, unreachable: false, unreachableDetail: '' })
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ authState, check: vi.fn(async () => {}), me: {}, can: () => true }) }))

describe('App in the setup wizard', () => {
  it('has the Help panel next to the wizard', async () => {
    const { default: App } = await import('./App.vue')
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/', name: 'onboarding', component: { template: '<p id="wizard">wizard</p>' } }],
    })
    await router.push('/')
    const w = mount(App, {
      global: { plugins: [i18n, createPinia(), router], stubs: { HelpPanel: { template: '<aside id="help-stub" />' } } },
    })
    expect(w.find('#wizard').exists()).toBe(true)
    expect(w.find('#help-stub').exists()).toBe(true)
  })
})

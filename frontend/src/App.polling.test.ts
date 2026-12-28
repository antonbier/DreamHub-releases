import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, shallowMount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { reactive } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'

// The box list is re-read every 30 seconds while the shell is shown. Behind
// the login form (or after the shell is gone) that polling must stop, and
// coming back must leave exactly one interval (report B03).
const authState = reactive({ checked: true, authenticated: true, profileRequired: false, unreachable: false, unreachableDetail: '' })
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ authState, check: vi.fn(async () => {}), me: {}, can: () => true }) }))
vi.mock('@/composables/useGlobalShortcuts', () => ({ useGlobalShortcuts: () => {} }))

const refresh = vi.hoisted(() => vi.fn(async () => {}))
const load = vi.hoisted(() => vi.fn(async () => {}))
const stopWatching = vi.hoisted(() => vi.fn())
const disconnect = vi.hoisted(() => vi.fn())
const connect = vi.hoisted(() => vi.fn())
const shellLoads = vi.hoisted(() => vi.fn())
vi.mock('@/stores/boxes', () => ({ useBoxesStore: () => ({ load, refresh, stopWatching }) }))
vi.mock('@/stores/preferences', () => ({ usePreferencesStore: () => ({ load: shellLoads, simple: false, sidebarSimple: false }) }))
vi.mock('@/stores/navigation', () => ({ useNavigationStore: () => ({ load: shellLoads, sections: [] }) }))
vi.mock('@/stores/notifications', () => ({ useNotificationsStore: () => ({ load: shellLoads, connect, disconnect }) }))

async function mountApp() {
  const { default: App } = await import('./App.vue')
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', name: 'home', component: { template: '<div/>' } }] })
  await router.push('/')
  const w = shallowMount(App, { global: { plugins: [i18n, router] } })
  await flushPromises()
  return w
}

describe('App polls the box list only inside the signed-in shell', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })
  afterEach(() => {
    vi.useRealTimers()
    authState.authenticated = true
    authState.unreachable = false
  })

  it('stops behind the login form and restarts once on return', async () => {
    vi.useFakeTimers()
    const w = await mountApp()
    await vi.advanceTimersByTimeAsync(31_000)
    expect(refresh).toHaveBeenCalledTimes(1)

    authState.authenticated = false
    await flushPromises()
    refresh.mockClear()
    await vi.advanceTimersByTimeAsync(90_000)
    expect(refresh).not.toHaveBeenCalled()
    expect(stopWatching).toHaveBeenCalled()

    expect(w.findComponent({ name: 'LoginScreen' }).exists()).toBe(true)
    authState.authenticated = true
    await flushPromises()
    await vi.advanceTimersByTimeAsync(31_000)
    expect(refresh).toHaveBeenCalledTimes(1)
    w.unmount()
    refresh.mockClear()
    await vi.advanceTimersByTimeAsync(90_000)
    expect(refresh).not.toHaveBeenCalled()
  })

  // Report B01: the connectivity screen's own "retry" event used to be the only
  // thing that restarted the shell data, and the screen can already be gone
  // when it fires. The shell now follows the auth state alone.
  it('loads the whole shell when the box comes back, with no event from the error screen', async () => {
    authState.authenticated = false
    authState.unreachable = true
    const w = await mountApp()
    expect(load).not.toHaveBeenCalled()
    expect(shellLoads).not.toHaveBeenCalled()

    authState.authenticated = true
    authState.unreachable = false
    await flushPromises()
    expect(load).toHaveBeenCalledTimes(1)
    expect(shellLoads).toHaveBeenCalledTimes(3) // preferences, navigation, notifications
    expect(connect).toHaveBeenCalledTimes(1)

    // Going away and coming back starts it again, exactly once more.
    authState.authenticated = false
    authState.unreachable = true
    await flushPromises()
    expect(disconnect).toHaveBeenCalled()
    authState.authenticated = true
    authState.unreachable = false
    await flushPromises()
    expect(load).toHaveBeenCalledTimes(2)
    expect(connect).toHaveBeenCalledTimes(2)
    w.unmount()
  })
})

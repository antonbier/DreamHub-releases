import { describe, expect, it, vi } from 'vitest'

vi.mock('@/composables/useAuth', () => ({
  useAuth: () => ({ authState: { checked: true }, me: { value: { name: 'viewer' } }, can: () => false, check: async () => {}, simple: { value: false } }),
}))
vi.mock('@/lib/onboarding', () => ({ isSetupDone: async () => true }))

import router from './index'

describe('router guard', () => {
  // F-070: a link to a page the profile may not open ends on Start with a note, not silently.
  it('sends a restricted link to Start and says so in the query', async () => {
    await router.push('/automation')
    expect(router.currentRoute.value.path).toBe('/')
    expect(router.currentRoute.value.query.restricted).toBe('1')
  })
})

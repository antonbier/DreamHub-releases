import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import ProfilePicker from './ProfilePicker.vue'

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    profiles: {
      list: async () => ({ profiles: [{ id: 1, name: 'Anna', color: '#fff', hasPin: true }, { id: 2, name: 'Ben', color: '#000', hasPin: false }] }),
      startSession: vi.fn(),
    },
  },
}))
vi.mock('@/api/authState', () => ({ authState: {}, setProfileToken: vi.fn() }))

async function open() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(ProfilePicker, { attachTo: document.body, global: { plugins: [i18n], stubs: { Icon: true, ProfileAvatar: true } } })
  await flushPromises()
  return w
}

// W43: coming back from the PIN field puts the focus on the profile that was chosen.
describe('ProfilePicker focus', () => {
  it('returns focus to the chosen profile after "Other profile", without a PIN being sent', async () => {
    const w = await open()
    await w.get('[data-profile="1"]').trigger('click')
    await flushPromises()
    expect(document.activeElement?.tagName).toBe('INPUT')
    await w.get('[data-test="picker-back"]').trigger('click')
    await flushPromises()
    expect((document.activeElement as HTMLElement | null)?.getAttribute('data-profile')).toBe('1')
    w.unmount()
  })

  it('returns to the list with Escape, with the same focus', async () => {
    const w = await open()
    await w.get('[data-profile="1"]').trigger('click')
    await flushPromises()
    await w.get('form').trigger('keydown', { key: 'Escape' })
    await flushPromises()
    expect((document.activeElement as HTMLElement | null)?.getAttribute('data-profile')).toBe('1')
    w.unmount()
  })
})

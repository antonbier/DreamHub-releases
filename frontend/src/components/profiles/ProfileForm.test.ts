import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import ProfileForm from './ProfileForm.vue'
import MyPinPanel from './MyPinPanel.vue'

vi.mock('@/api/client', () => ({ api: { boxes: { list: async () => ({ boxes: [] }) }, profiles: { setMyPin: async () => ({}) } } }))
let hasPin = true
vi.mock('@/composables/useAuth', async () => {
  const { ref } = await import('vue')
  return { useAuth: () => ({ me: ref({ hasPin }), check: async () => {} }) }
})

const i18n = () => createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })

describe('ProfileForm', () => {
  const mountForm = () => mount(ProfileForm, { props: { colors: ['blue'], error: '', busy: false }, global: { plugins: [i18n()] } })

  it('says why saving is off: a name is missing', async () => {
    const w = mountForm()
    expect(w.find('[data-test="profile-missing"]').text()).toBe('Give the profile a name.')
    expect(w.find('button[type="submit"]').attributes('disabled')).toBeDefined()
    await w.find('[data-test="profile-name"]').setValue('Guest')
    await flushPromises()
    expect(w.find('[data-test="profile-missing"]').exists()).toBe(false)
    expect(w.find('button[type="submit"]').attributes('disabled')).toBeUndefined()
  })

  it('keeps only digits in the PIN field and names the rule while it is too short', async () => {
    const w = mountForm()
    await w.find('[data-test="profile-name"]').setValue('Guest')
    await w.find('[data-test="profile-pin"]').setValue('1a2 3')
    expect((w.find('[data-test="profile-pin"]').element as HTMLInputElement).value).toBe('123')
    expect(w.find('[data-test="profile-missing"]').text()).toBe('4 to 8 digits.')
    await w.find('[data-test="profile-pin"]').setValue('1234')
    expect(w.find('button[type="submit"]').attributes('disabled')).toBeUndefined()
  })
})

describe('MyPinPanel', () => {
  it('asks for the current PIN in words while it is missing', async () => {
    hasPin = true
    const w = mount(MyPinPanel, { global: { plugins: [i18n()] } })
    await w.find('[data-test="mypin-new"]').setValue('4321')
    expect(w.find('[data-test="mypin-hint"]').text()).toBe('Enter your current PIN first.')
    await w.find('[data-test="mypin-current"]').setValue('1111')
    expect(w.find('[data-test="mypin-hint"]').text()).toBe('4 to 8 digits.')
    expect(w.find('button[type="submit"]').attributes('disabled')).toBeUndefined()
  })
})

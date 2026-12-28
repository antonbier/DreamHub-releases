import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import SettingsFieldInput from './SettingsFieldInput.vue'

function field(key: string) {
  return { key, type: 'string', scope: 'global', label: 'settings.jellyfin.url', default: '', value: '', hasValue: false, isDefault: true } as never
}

describe('SettingsFieldInput hints', () => {
  it('the Jellyfin / Emby address says what to enter, with an example', () => {
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const w = mount(SettingsFieldInput, { props: { field: field('jellyfin.url'), modelValue: '', original: '' }, global: { plugins: [i18n] } })
    expect(w.find('[data-test="jellyfin-url-hint"]').text()).toContain('http://192.168.1.20:8096')
  })

  it('a clear button names its field, so several of them on one page can be told apart', () => {
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const f = { key: 'jellyseerr.apiKey', type: 'secret', scope: 'global', label: 'settings.jellyfin.url', default: '', value: '', hasValue: true, isDefault: false } as never
    const w = mount(SettingsFieldInput, { props: { field: f, modelValue: '', original: '' }, global: { plugins: [i18n] } })
    const names = w.findAll('button').map((b) => b.attributes('aria-label') ?? '')
    expect(names.some((n) => n.includes(' – '))).toBe(true)
  })

  it('a long explanation is a hint under the field, the label stays short', () => {
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const f = { key: 'library.sourcePreference', type: 'enum', scope: 'global', label: 'settings.library.sourcePreference', default: 'auto', options: ['auto'], value: 'auto', hasValue: false, isDefault: true } as never
    const w = mount(SettingsFieldInput, { props: { field: f, modelValue: 'auto', original: 'auto' }, global: { plugins: [i18n] } })
    expect(w.find('label').text().length).toBeLessThan(40)
    expect(w.text()).toContain('Automatic: a complete one first')
  })

  it('the time zone offers the browser\'s zone names as you type', () => {
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const f = { key: 'general.timezone', type: 'timezone', scope: 'user', label: 'settings.general.timezone', default: '', value: '', hasValue: false, isDefault: true } as never
    const w = mount(SettingsFieldInput, { props: { field: f, modelValue: '', original: '' }, global: { plugins: [i18n] } })
    expect(w.find('input').attributes('list')).toBe('setting-general.timezone-zones')
    expect(w.findAll('datalist option').some((o) => o.attributes('value') === 'Europe/Berlin')).toBe(true)
  })

  it('an emptied number box stays empty instead of becoming 0', async () => {
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const f = { key: 'ai.dailyTokens', type: 'int', scope: 'global', label: 'settings.general.timezone', default: 200000, value: 200000, hasValue: false, isDefault: true } as never
    const w = mount(SettingsFieldInput, { props: { field: f, modelValue: 200000, original: 200000 }, global: { plugins: [i18n] } })
    await w.find('input').setValue('')
    expect(w.emitted('update:modelValue')?.[0]).toEqual([''])
    await w.find('input').setValue('42')
    expect(w.emitted('update:modelValue')?.[1]).toEqual([42])
  })

  it('a switch has no reset link under it', () => {
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const f = { key: 'auth.enabled', type: 'bool', scope: 'global', label: 'settings.auth.enabled', default: false, value: true, hasValue: false, isDefault: false } as never
    const w = mount(SettingsFieldInput, { props: { field: f, modelValue: true, original: true }, global: { plugins: [i18n] } })
    expect(w.text()).not.toContain('Reset to default')
    expect(w.text()).toContain('sign in with this name')
  })
})

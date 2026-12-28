import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import SettingsSectionCard from './SettingsSectionCard.vue'

const secret = { key: 'webcontrol.password', type: 'secret', scope: 'global', label: 'settings.webcontrol.password', default: '', value: '', hasValue: false, isDefault: true }
const section = { id: 'webcontrol', title: 'settings.webcontrol.title', fields: [secret] }
const form = { drafts: {}, errors: {}, setValue() {}, resetField() {}, isDirty: () => false, sectionDirty: () => false, cancelSection() {} }

function card(state?: 'ok' | 'unreachable') {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  return mount(SettingsSectionCard, {
    props: { sections: [section], form, open: false, connectorOf: state ? () => state : undefined } as never,
    global: { plugins: [i18n] },
  })
}

describe('SettingsSectionCard summary', () => {
  it('does not report a missing key on a connector that answers', () => {
    expect(card('ok').text()).not.toContain(en.settings.page.summary.keyMissing)
  })
  it('still reports a missing key when nothing answers or the state is unknown', () => {
    expect(card('unreachable').text()).toContain(en.settings.page.summary.keyMissing)
    expect(card().text()).toContain(en.settings.page.summary.keyMissing)
  })
})

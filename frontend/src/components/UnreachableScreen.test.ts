import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import UnreachableScreen from './UnreachableScreen.vue'

const show = (detail: string) => {
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  return mount(UnreachableScreen, { global: { plugins: [i18n] }, props: { check: async () => {}, detail } }).text()
}

describe('UnreachableScreen', () => {
  it('blames the box only when nothing answered', () => {
    expect(show('host:8765 · TypeError: Failed to fetch')).toContain("The Dreambox isn't answering")
  })
  it('says DreamHub answered with an error on an HTTP 5xx', () => {
    const text = show('host:8765 · HTTP 500 internal')
    expect(text).toContain('DreamHub returned an error')
    expect(text).not.toContain("Dreambox isn't answering")
  })
  it('keeps the host-not-allowed text', () => {
    expect(show('host:8765 · HTTP 421 host_not_allowed')).toContain("this address isn't allowed")
  })
})

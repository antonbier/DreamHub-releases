import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import ChannelFilters from './ChannelFilters.vue'

const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
const mountIt = (props: Record<string, unknown>) => mount(ChannelFilters, { props: { kind: 'all', origin: 'all', access: 'all', ...props }, global: { plugins: [i18n] } })

describe('ChannelFilters on a phone', () => {
  it('folds the groups under one button that says how many filters are set', async () => {
    const w = mountIt({ kind: 'tv', access: 'pay' })
    const toggle = w.get('[data-test="filters-toggle"]')
    expect(toggle.text()).toBe('Filters2')
    expect(toggle.attributes('aria-expanded')).toBe('false')
    expect(w.find('.below-sm\\:hidden').exists()).toBe(true) // folded on a phone, always shown on wider screens
    await toggle.trigger('click')
    expect(toggle.attributes('aria-expanded')).toBe('true')
    expect(w.find('.below-sm\\:hidden').exists()).toBe(false)
  })

  it('shows no number when nothing is set', () => {
    expect(mountIt({}).get('[data-test="filters-toggle"]').text()).toBe('Filters')
  })
})

import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import LoadError from './LoadError.vue'

describe('LoadError', () => {
  it('says what failed and offers to try again', async () => {
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
    const w = mount(LoadError, { props: { message: 'Something went wrong.' }, global: { plugins: [i18n] } })
    expect(w.get('[role="alert"]').text()).toContain('Something went wrong.')
    await w.get('button').trigger('click')
    expect(w.emitted('retry')).toHaveLength(1)
  })
})

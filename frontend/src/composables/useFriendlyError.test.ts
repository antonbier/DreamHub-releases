import { describe, expect, it } from 'vitest'
import { defineComponent } from 'vue'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import { ApiError } from '@/api/client'
import { useFriendlyError } from './useFriendlyError'

function friendlyText(code: string, status: number): string {
  let text = ''
  const C = defineComponent({
    setup() {
      text = useFriendlyError().friendly(new ApiError(status, code, 'x')).text
      return () => null
    },
  })
  mount(C, { global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en } })] } })
  return text
}

describe('friendly errors for first-time setups', () => {
  it.each([
    ['host_not_allowed', 421, /allowed hosts|DREAMHUB_ALLOWED_HOSTS/],
    ['csrf_failed', 403, /reverse proxy/],
    ['box_unreachable', 422, /reach the box/],
    ['box_waking', 503, /switched on/],
    ['feed_preparing', 503, /prepared/],
  ])('%s has its own sentence', (code, status, re) => {
    expect(friendlyText(code, status)).toMatch(re)
  })
  it('keeps the generic sentence for unknown codes', () => {
    expect(friendlyText('something_new', 400)).toBe(en.error.friendly.generic)
  })
})

import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import { mount } from '@vue/test-utils'
import { defineComponent } from 'vue'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import { ApiError } from '@/api/client'
import { usePlanError } from './usePlanError'

function messageFor(locale: 'en' | 'de' | 'it', err: unknown): string {
  const i18n = createI18n({ legacy: false, locale, messages: { en, de, it: it_ } })
  let out = ''
  const C = defineComponent({
    setup() {
      out = usePlanError().planErrorMessage(err)
      return () => null
    },
  })
  mount(C, { global: { plugins: [i18n] } })
  return out
}

describe('planErrorMessage for a declarative extension action', () => {
  const codes = ['extension_action_failed', 'extension_secret_missing', 'wol_unavailable']
  for (const code of codes) {
    it(`${code} has its own sentence in every language`, () => {
      const generic = messageFor('en', new ApiError(500, 'something_unknown', 'x'))
      for (const loc of ['en', 'de', 'it'] as const) {
        const m = messageFor(loc, new ApiError(502, code, 'x'))
        expect(m).not.toBe(messageFor(loc, new ApiError(500, 'something_unknown', 'x')))
        expect(m).not.toContain('error.plan')
      }
      expect(generic).not.toBe('')
    })
  }
})

describe('planErrorMessage for a refused timer (R2-9-02)', () => {
  it('names the reason of the field instead of "the timer details are invalid", in every language', () => {
    for (const loc of ['en', 'de', 'it'] as const) {
      const generic = messageFor(loc, new ApiError(400, 'validation_failed', 'x'))
      const over = messageFor(loc, new ApiError(400, 'validation_failed', 'x', undefined, { end: { code: 'timer.inPast' } }))
      expect(over).not.toBe(generic)
      expect(over).not.toContain('error.plan')
      const long = messageFor(loc, new ApiError(400, 'validation_failed', 'x', undefined, { end: { code: 'timer.tooLong', params: { maxHours: 24 } } }))
      expect(long).toContain('24')
    }
    expect(messageFor('en', new ApiError(400, 'validation_failed', 'x', undefined, { end: { code: 'timer.inPast' } }))).toMatch(/already over/)
  })

  it('keeps the general sentence for a field code it has no sentence for', () => {
    const m = messageFor('en', new ApiError(400, 'validation_failed', 'x', undefined, { name: { code: 'required' } }))
    expect(m).toBe('The timer details are invalid.')
  })
})

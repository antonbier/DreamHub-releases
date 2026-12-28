import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import DryRunResult from './DryRunResult.vue'
import type { RuleDryRun } from '@/api/types'

function verdict(result: Partial<RuleDryRun>): string {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(DryRunResult, { props: { result: { matched: 0, conditionsHold: true, wouldTrigger: false, ...result } }, global: { plugins: [i18n, createPinia()] } })
  return w.get('[data-test="verdict"]').text()
}

describe('DryRunResult verdict', () => {
  it('says that no such event has happened when there is no history to try the rule on', () => {
    expect(verdict({})).toBe(en.automation.dry.noEvents)
    expect(verdict({ events: [] })).toBe(en.automation.dry.noEvents)
  })

  it('says that none of the events matched when there were some', () => {
    expect(verdict({ events: [{ at: '2026-11-11T10:00:00Z', matched: false, params: {} }] })).toBe(en.automation.dry.noMatch)
  })
})

import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import DeclSummaryList from './DeclSummaryList.vue'
import type { DeclSummary } from '@/api/types'

const summary = (value: number): DeclSummary => ({
  id: 'meter', name: 'Meter', description: '', hosts: [], internet: false, selfSigned: false, secrets: [], sources: [], actions: [], widgets: 0,
  events: [{ id: 'hot', source: 'power', field: 'watts', when: 'above', value }],
}) as DeclSummary

describe('DeclSummaryList: events (F-041)', () => {
  it('names the level an event fires at, so a changed threshold reads differently', () => {
    const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
    const text = (v: number) => mount(DeclSummaryList, { props: { summary: summary(v) }, global: { plugins: [i18n] } }).get('[data-test="events"]').text()
    expect(text(50)).toContain('rises above 50')
    expect(text(5)).toContain('rises above 5')
    expect(text(50)).not.toBe(text(5))
  })
})

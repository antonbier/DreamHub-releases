import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { defineComponent, h } from 'vue'
import { createPinia } from 'pinia'
import en from '@/locales/en.json'
import { useProblem } from './useProblem'

function describeWith(problem: Parameters<ReturnType<typeof useProblem>['describe']>[0]): string {
  let out = ''
  const C = defineComponent({
    setup() {
      out = useProblem().describe(problem)
      return () => h('div')
    },
  })
  mount(C, { global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en } }), createPinia()] } })
  return out
}

describe('useProblem', () => {
  it('says "no AI provider" instead of naming a brand the person has not chosen', () => {
    expect(describeWith({ code: 'connector.notConfigured', params: { connector: 'OpenAI' } })).toBe('No AI provider is set up yet')
    expect(describeWith({ code: 'connector.notConfigured', params: { connector: 'Plex' } })).toBe("Plex isn't configured yet")
  })

  // R3-2-03: the preview names the timers it clashes with and what to do.
  it('names the timers a likely conflict is with', () => {
    const text = describeWith({
      code: 'timer.conflict',
      params: { tuners: 1, estimate: true, with: [{ name: 'Tatort', serviceName: 'Das Erste HD', begin: 1, end: 2 }, { name: 'Heat', serviceName: 'arte', begin: 1, end: 2 }] },
    })
    expect(text).toContain('Tatort (Das Erste HD) and Heat (arte)')
    expect(text).toContain('The box has 1')
    expect(text).toContain(en.hub.guide)
  })
})


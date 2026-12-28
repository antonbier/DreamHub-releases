import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import { axeViolations } from '@/test/axe'
import LibraryProgramme from './LibraryProgramme.vue'
import type { LibraryProgramme as Programme } from '@/api/types'

const calls: string[] = []
let answer: Programme = { available: true, events: [] }
let failPlan = false
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    library: { programme: async () => answer },
    timerPlan: async (req: { name: string; begin: number; eventId?: number }) => {
      calls.push(`plan:${req.name}:${req.begin}:${req.eventId}`)
      if (failPlan) throw new Error('x')
      return { plan: { id: 'p1', summary: 'Record', steps: [] } }
    },
    plans: {
      apply: async (id: string) => {
        calls.push(`apply:${id}`)
        answer = { available: true, events: answer.events.map((e) => ({ ...e, timer: 'planned' as const })) }
      },
    },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))
vi.mock('@/components/PlanPreview.vue', () => ({
  default: {
    emits: ['confirm', 'cancel'],
    template: '<div data-testid="plan-preview"><slot /><button data-testid="confirm" @click="$emit(\'confirm\')">ok</button><button data-testid="cancel" @click="$emit(\'cancel\')">no</button></div>',
  },
}))

const ev = (over = {}) => ({ eventId: 7, serviceReference: '1:A', serviceName: 'Das Erste', title: 'Dark', begin: 4_000_000_000, end: 4_000_003_000, ...over })

async function mountIt(locale: 'en' | 'de' | 'it' = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const w = mount(LibraryProgramme, { props: { instance: 'plex-1', itemRef: 's1' }, global: { plugins: [i18n] } })
  await flushPromises()
  return w
}

describe('LibraryProgramme', () => {
  it('shows season and episode and the short text of a broadcast, the guide\'s description first', async () => {
    answer = { available: true, events: [ev({ season: 19, episode: 5, description: 'Der Koenig. Kurztext.', overview: 'Die Beschreibung des Guides.' }), ev({ eventId: 9, description: 'Nur Kurztext' })] }
    const w = await mountIt()
    expect(w.get('[data-testid="programme-code"]').text()).toBe('S19E05')
    expect(w.findAll('[data-testid="programme-code"]')).toHaveLength(1)
    const texts = w.findAll('[data-testid="programme-text"]').map((t) => t.text())
    expect(texts).toEqual(['Die Beschreibung des Guides.', 'Nur Kurztext'])
  })

  it('lists coming broadcasts; Record? shows a preview first and writes only on confirm', async () => {
    calls.length = 0
    answer = { available: true, events: [ev(), ev({ eventId: 8, begin: 4_000_100_000, end: 4_000_103_000, timer: 'planned' })] }
    const w = await mountIt()
    expect(w.findAll('[data-testid="programme-row"]')).toHaveLength(2)
    expect(w.findAll('[data-testid="programme-record"]')).toHaveLength(1) // the planned one has no button
    expect(w.find('[data-testid="programme-planned"]').exists()).toBe(true)
    await w.get('[data-testid="programme-record"]').trigger('click')
    await flushPromises()
    expect(calls).toEqual(['plan:Dark:4000000000:7']) // preview only
    expect(w.find('[data-testid="programme-plan"]').exists()).toBe(true)
    await w.get('[data-testid="cancel"]').trigger('click')
    expect(calls).toEqual(['plan:Dark:4000000000:7'])
    await w.get('[data-testid="programme-record"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="confirm"]').trigger('click')
    await flushPromises()
    expect(calls.at(-1)).toBe('apply:p1')
    expect(w.find('[data-testid="programme-record"]').exists()).toBe(false)
    expect(w.get('[data-testid="programme-notice"]').text()).toBe('The timer is set.')
  })

  it('says so when nothing is coming or the box cannot be asked, and shows a failed preview', async () => {
    answer = { available: true, events: [] }
    expect((await mountIt()).find('[data-testid="programme-empty"]').exists()).toBe(true)
    answer = { available: false, events: [] }
    expect((await mountIt('de')).get('[data-testid="programme-offline"]').text()).toContain('nicht erreichbar')
    answer = { available: true, events: [ev()] }
    failPlan = true
    const w = await mountIt('it')
    await w.get('[data-testid="programme-record"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="programme-error"]').exists()).toBe(true)
    expect(w.find('[data-testid="programme-plan"]').exists()).toBe(false)
    failPlan = false
  })

  it('has no accessibility violations', async () => {
    answer = { available: true, events: [ev()] }
    const w = await mountIt()
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
  })
})

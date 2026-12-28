import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import { axeViolations } from '@/test/axe'
import LibraryMarker from './LibraryMarker.vue'
import type { LibraryMarker as Answer } from '@/api/types'

const calls: string[] = []
let answer: Answer = { available: true, writable: true, marker: { name: 'Dark', fsid: 'dark', active: true, numberOfRecords: 3 } }
let failPlan = false
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    library: {
      marker: async () => answer,
      markerPlan: async (_i: string, _r: string, body: { action: string; removeTimer?: boolean }) => {
        calls.push(`plan:${body.action}:${body.removeTimer ?? ''}`)
        if (failPlan) throw new Error('x')
        return { plan: { id: 'p1', summary: 's', steps: [] } }
      },
    },
    plans: {
      apply: async (id: string) => {
        calls.push(`apply:${id}`)
        answer = { ...answer, marker: { ...answer.marker!, active: !answer.marker!.active } }
      },
    },
  },
}))
vi.mock('@/components/PlanPreview.vue', () => ({
  default: {
    props: ['confirmLabel'],
    emits: ['confirm', 'cancel'],
    template: '<div data-testid="plan-preview"><slot /><button data-testid="confirm" @click="$emit(\'confirm\')">{{ confirmLabel }}</button><button data-testid="cancel" @click="$emit(\'cancel\')">no</button></div>',
  },
}))

async function mountIt(locale: 'en' | 'de' | 'it' = 'en') {
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  // The component renders RouterLinks: without a router they threw an unhandled
  // rejection that failed the whole run.
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: { template: '<div />' } }] })
  const w = mount(LibraryMarker, { props: { instance: 'plex-1', itemRef: 's1' }, global: { plugins: [i18n, router] } })
  await flushPromises()
  return w
}

const fresh = (a: Partial<Answer> = {}) => {
  calls.length = 0
  failPlan = false
  answer = { available: true, writable: true, marker: { name: 'Dark', fsid: 'dark', active: true, numberOfRecords: 3 }, ...a }
}

describe('LibraryMarker', () => {
  it('pause is a preview first; the apply happens only on confirm and the page then shows paused', async () => {
    fresh()
    const w = await mountIt()
    expect(w.get('[data-testid="marker-state"]').text()).toContain('records this series')
    await w.get('[data-testid="marker-toggle"]').trigger('click')
    await flushPromises()
    expect(calls).toEqual(['plan:pause:']) // preview only
    expect(w.get('[data-testid="marker-plan"]').text()).toContain('Dark')
    await w.get('[data-testid="cancel"]').trigger('click')
    expect(calls).toEqual(['plan:pause:'])
    await w.get('[data-testid="marker-toggle"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="confirm"]').trigger('click')
    await flushPromises()
    expect(calls).toEqual(['plan:pause:', 'plan:pause:', 'apply:p1'])
    expect(w.get('[data-testid="marker-state"]').text()).toContain('paused')
    expect(w.get('[data-testid="marker-toggle"]').text()).toContain('Resume')
  })

  it('remove names whether the timers go too', async () => {
    fresh()
    const w = await mountIt()
    await w.get('[data-testid="marker-remove-timers"]').setValue(true)
    await w.get('[data-testid="marker-remove"]').trigger('click')
    await flushPromises()
    expect(calls).toEqual(['plan:remove:true'])
    expect(w.get('[data-testid="marker-plan"]').text()).toContain('timers')
  })

  it('shows nothing without SerienRecorder, and no buttons for an unknown plugin version', async () => {
    fresh({ available: false, marker: null })
    expect((await mountIt()).find('[data-testid="library-marker"]').exists()).toBe(false)
    fresh({ writable: false })
    const w = await mountIt()
    expect(w.find('[data-testid="marker-readonly"]').exists()).toBe(true)
    expect(w.find('[data-testid="marker-toggle"]').exists()).toBe(false)
    fresh({ marker: null })
    const n = await mountIt()
    expect(n.get('[data-testid="marker-state"]').text()).toContain('no marker')
    expect(n.find('[data-testid="marker-toggle"]').exists()).toBe(false)
  })

  it('a refused preview is told, nothing is applied', async () => {
    fresh()
    failPlan = true
    const w = await mountIt()
    await w.get('[data-testid="marker-toggle"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="marker-error"]').exists()).toBe(true)
    expect(calls.some((c) => c.startsWith('apply'))).toBe(false)
  })

  it.each(['de', 'it'] as const)('speaks %s and has no accessibility violations', async (loc) => {
    fresh()
    const w = await mountIt(loc)
    expect(w.text()).not.toContain('library.marker')
    expect(await axeViolations(w.element as HTMLElement)).toEqual([])
  })
})

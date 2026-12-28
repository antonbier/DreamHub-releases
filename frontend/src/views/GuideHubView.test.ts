import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import GuideHubView from './GuideHubView.vue'

// 2030-06-10 22:30 UTC start; the plan's window (margins) runs past midnight in UTC.
const start = Date.UTC(2030, 5, 10, 22, 30) / 1000
const plan = (begin: number, end: number) => ({ id: 'p1', warnings: [], changes: [{ after: { recordBegin: begin, recordEnd: end } }] })
let planned = plan(start - 300, start + 7200)

vi.mock('vue-router', async () => {
  const { reactive } = await import('vue')
  // Reactive, so a test can change the address the way a search result does (W41).
  const route = reactive({ path: '/guide', query: { at: String(Date.UTC(2030, 5, 10, 22, 30) / 1000), ref: '1:0:1', title: 'Late film', dur: '3600', ch: 'Ch' } as Record<string, string> })
  return { RouterLink: { template: '<a><slot /></a>' }, useRoute: () => route, __route: route }
})
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    guide: { bouquets: async () => ({ bouquets: [] }) },
    timers: async () => ({ timers: [] }),
    timerPlan: async () => ({ plan: planned }),
    plans: { apply: async () => ({}) },
  },
}))
vi.mock('@/composables/useDisplayTimeZone', () => ({ useDisplayTimeZone: () => ({ timeZone: { value: 'UTC' } }) }))
vi.mock('@/composables/usePlanError', () => ({ usePlanError: () => ({ planErrorMessage: () => 'E' }) }))
vi.mock('@/stores/enrich', () => ({ useEnrichStore: () => ({ enabled: false, probe: async () => {}, info: () => undefined }) }))

const routeOf = async () => ((await import('vue-router')) as unknown as { __route: { query: Record<string, string> } }).__route

async function open() {
  const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
  const w = mount(GuideHubView, {
    attachTo: document.body,
    global: {
      plugins: [i18n, createPinia()],
      stubs: { GuideGrid: true, GuideNowNext: true, GuideTonight: true, GuideChannel: true, GuideFilters: true, GuideRepeats: true, HubStatusBanner: true, Icon: true, RouterLink: true },
    },
  })
  await flushPromises()
  const record = w.findAll('button').find((b) => b.text() === 'Record')!
  await record.trigger('click')
  await flushPromises()
  return w
}

describe('GuideHub recording preview', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
    planned = plan(start - 300, start + 7200)
  })

  it('names the day of the end when the recording window crosses midnight (F-089)', async () => {
    const w = await open()
    const text = w.find('[role="group"]').text()
    expect(text).toContain('6/10, 10:25 PM – Tue, 6/11, 12:30 AM')
    w.unmount()
  })

  it('does not repeat the day when the window stays inside one day', async () => {
    planned = plan(start - 3600, start - 600)
    const w = await open()
    expect(w.find('[role="group"]').text()).toContain('6/10, 9:30 PM – 10:20 PM')
    w.unmount()
  })

  // Escape is the programme dialog's own (its focus trap closes the whole dialog and
  // hands focus to what opened it), so the Cancel button is the path that stays inside.
  it('puts the focus back on Record after cancelling the preview (F-088)', async () => {
    const w = await open()
    await w.findAll('button').find((b) => b.text() === 'Cancel')!.trigger('click')
    await flushPromises()
    expect(document.activeElement?.textContent?.trim()).toBe('Record')
    w.unmount()
  })

  // W41: a second programme at the same minute opens too; the address is its whole identity.
  it('opens the programme of a new address that has the same start time', async () => {
    const w = await open()
    expect(w.text()).toContain('Late film')
    const route = await routeOf()
    route.query = { at: String(start), ref: '1:0:2', title: 'Parallel show', dur: '3600', ch: 'Other' }
    await flushPromises()
    expect(w.text()).toContain('Parallel show')
    w.unmount()
  })
})

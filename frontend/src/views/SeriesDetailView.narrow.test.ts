import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import SeriesDetailView from './SeriesDetailView.vue'

vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: {
    health: async () => ({ time: new Date().toISOString() }),
    series: {
      detail: async () => ({
        marker: { id: 7, name: 'Tatort', fsid: 't', active: true, info: '', channels: '', seasons: '', numberOfRecords: 0, recordfolder: '/x' },
        cover: false,
        upcoming: [],
        recordings: [],
        broadcasts: [{ serviceReference: '1:0', serviceName: 'Das Erste HD', title: 'Tatort: Borowski und der gute Mensch', description: '', start: 1_900_100_000, duration: 3000, id: 5, hasTimer: false }],
        episodes: { state: 'ok', matchable: false, seasons: [] },
        unavailable: [],
      }),
    },
    library: { markerRules: async () => ({}), markerChannels: async () => ({ channels: [] }) },
    timerPlan: async () => ({ plan: { id: 'p1', changes: [] } }),
    plans: { apply: async () => ({}) },
  },
}))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/stores/enrich', () => ({ useEnrichStore: () => ({ enabled: false, info: () => undefined }) }))
vi.mock('@/composables/useEnrichExtras', async () => {
  const { ref } = await import('vue')
  return { useEnrichExtras: () => ({ logoSrc: ref(''), chips: ref([]), sources: ref([]) }) }
})

describe('SeriesDetailView broadcasts on narrow screens (W60)', () => {
  it('stacks the airing, wraps title and channel and names the airing in the record button', async () => {
    setActivePinia(createPinia())
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/timers/series/:id', component: SeriesDetailView, props: (r) => ({ id: Number(r.params.id) }) }] })
    await router.push('/timers/series/7?tab=broadcasts')
    await router.isReady()
    const i18n = createI18n({ legacy: false, locale: 'en', fallbackLocale: 'en', messages: { en } })
    const w = mount(SeriesDetailView, { props: { id: 7 }, global: { plugins: [i18n, router] } })
    await flushPromises()
    const li = w.get('[data-test="panel-broadcasts"] li')
    expect(li.get('div').classes()).toEqual(expect.arrayContaining(['below-sm:flex-col', 'below-sm:items-start']))
    expect(li.find('span.block').classes()).toEqual(expect.arrayContaining(['below-sm:whitespace-normal', 'below-sm:break-words']))
    const btn = li.get('button')
    expect(btn.attributes('aria-label')).toContain('Tatort: Borowski und der gute Mensch, Das Erste HD')
  })
})

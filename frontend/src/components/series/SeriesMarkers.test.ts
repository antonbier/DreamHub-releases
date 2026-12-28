import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import SeriesMarkers from './SeriesMarkers.vue'

// W61: markers and upcoming episodes are two requests; a failing one must not hide the other.
type Gate = { resolve: (v: unknown) => void; reject: (e: Error) => void }
let markerGates: Gate[] = []
let upcomingGates: Gate[] = []
const gate = (list: Gate[]) => new Promise((resolve, reject) => list.push({ resolve, reject }))
const marker = (id: number, name: string) => ({ id, name, fsid: `fs${id}`, wlid: '', active: true, info: 'info', channels: 'Das Erste', numberOfRecords: 0, seasons: '', recordfolder: '' })
const episode = (fsID: string) => ({ series: 'S', title: 'Folge', channel: 'Das Erste', serviceReference: '1:0', season: '1', episode: '2', startTime: 1800000000, fsID })

vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/composables/useBoxWeb', () => ({ useBoxWeb: () => () => '' }))
vi.mock('@/composables/useDisplayTimeZone', async () => {
  const { ref } = await import('vue')
  const timeZone = ref('UTC')
  return { useDisplayTimeZone: () => ({ timeZone }) }
})
vi.mock('@/api/client', () => ({
  ApiError: class extends Error {},
  api: { series: { markers: () => gate(markerGates), upcoming: () => gate(upcomingGates) } },
}))

async function mountMarkers(locale: 'en' | 'de' | 'it' = 'en') {
  setActivePinia(createPinia())
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', messages: { en, de, it: it_ } })
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<i/>' } }] })
  const w = mount(SeriesMarkers, {
    global: { plugins: [i18n, router], stubs: { SeriesMarkerMake: true, PosterImage: true, Icon: true, ErrorText: { template: '<span data-test="err">Error</span>' } } },
  })
  await flushPromises()
  return w
}
const names = (w: Awaited<ReturnType<typeof mountMarkers>>) => w.findAll('[data-test="markers"] li').map((l) => l.text())

beforeEach(() => {
  markerGates = []
  upcomingGates = []
})

describe('SeriesMarkers (W61)', () => {
  it('shows the markers when only the upcoming episodes fail, with a retry for those', async () => {
    const w = await mountMarkers()
    markerGates[0].resolve({ markers: [marker(1, 'Küstenkommissar')] })
    upcomingGates[0].reject(new Error('503'))
    await flushPromises()
    expect(names(w).join()).toContain('Küstenkommissar')
    expect(w.find('[data-test="err"]').exists()).toBe(false)
    expect(w.get('[data-test="upcoming-failed"]').text()).toContain(en.series.upcomingFailed)
    expect(w.find('[data-test="markers-empty"]').exists()).toBe(false)
    expect(w.find('[data-test="marker-next"]').exists()).toBe(false)
    // retry asks only the upcoming episodes
    await w.get('[data-test="upcoming-retry"]').trigger('click')
    expect(markerGates).toHaveLength(1)
    expect(upcomingGates).toHaveLength(2)
    upcomingGates[1].resolve({ episodes: [episode('fs1')] })
    await flushPromises()
    expect(w.find('[data-test="upcoming-failed"]').exists()).toBe(false)
    expect(w.find('[data-test="marker-next"]').exists()).toBe(true)
  })

  it('a failing marker request is the error state with its own retry, and the upcoming episodes alone do not make a list', async () => {
    const w = await mountMarkers()
    markerGates[0].reject(new Error('503'))
    upcomingGates[0].resolve({ episodes: [episode('fs1')] })
    await flushPromises()
    expect(w.find('[data-test="err"]').exists()).toBe(true)
    expect(w.find('[data-test="markers"]').exists()).toBe(false)
    expect(w.find('[data-test="markers-empty"]').exists()).toBe(false)
    await w.get('[data-test="markers-retry"]').trigger('click')
    expect(markerGates).toHaveLength(2)
    markerGates[1].resolve({ markers: [marker(1, 'Küstenkommissar')] })
    await flushPromises()
    expect(w.find('[data-test="err"]').exists()).toBe(false)
    expect(names(w).join()).toContain('Küstenkommissar')
    expect(w.find('[data-test="marker-next"]').exists()).toBe(true)
  })

  it('both succeeding with nothing shows the empty text and no error', async () => {
    const w = await mountMarkers()
    markerGates[0].resolve({ markers: [] })
    upcomingGates[0].resolve({ episodes: [] })
    await flushPromises()
    expect(w.find('[data-test="markers-empty"]').exists()).toBe(true)
    expect(w.find('[data-test="upcoming-failed"]').exists()).toBe(false)
    expect(w.find('[data-test="err"]').exists()).toBe(false)
  })

  it('shows the markers as soon as they arrive, while the episodes are still on their way', async () => {
    const w = await mountMarkers()
    markerGates[0].resolve({ markers: [marker(1, 'Küstenkommissar')] })
    await flushPromises()
    expect(names(w).join()).toContain('Küstenkommissar')
  })

  it('the failure text exists in German and Italian', async () => {
    for (const [loc, text] of [['de', de.series.upcomingFailed], ['it', it_.series.upcomingFailed]] as const) {
      const w = await mountMarkers(loc)
      markerGates[0].resolve({ markers: [marker(1, 'X')] })
      upcomingGates[0].reject(new Error('503'))
      await flushPromises()
      expect(w.get('[data-test="upcoming-failed"]').text()).toContain(text)
      w.unmount()
      markerGates = []
      upcomingGates = []
    }
  })
})

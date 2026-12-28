import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import en from '@/locales/en.json'
import de from '@/locales/de.json'
import it_ from '@/locales/it.json'
import SearchPalette from './SearchPalette.vue'

// Real locale files; every request is held until the test answers it (W56, W58).
type Hit = { hubId: string; hubLabel: string; title: string; path: string; actions?: unknown[] }
const asked: Array<{ q: string; opt?: { fast?: boolean; hubs?: string[] }; resolve: (r: { results: Hit[] | null; late?: string[] }) => void; reject: (e: Error) => void }> = []
const pushed: string[] = []

vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ can: () => true }) }))
vi.mock('@/api/client', () => ({
  api: {
    search: (q: string, _l?: number, opt?: { fast?: boolean; hubs?: string[] }) => new Promise((resolve, reject) => asked.push({ q, opt, resolve, reject })),
    settings: { get: async () => ({ sections: [] }) },
    help: async () => null,
    apps: { installed: async () => ({ apps: [] }) },
    extensions: { list: async () => ({ extensions: [] }) },
    guide: { bouquets: async () => ({ bouquets: [] }), grid: async () => ({ channels: [] }) },
    library: { continue: async () => ({ items: [] }) },
    plans: { apply: async () => ({}) },
    health: async () => ({ time: new Date().toISOString() }),
  },
}))
vi.mock('vue-router', () => ({ useRouter: () => ({ push: (p: string) => void pushed.push(p) }), useRoute: () => ({ path: '/' }) }))
vi.mock('@/composables/useHelp', () => ({ useHelp: () => ({ open: () => {} }) }))

const timer = (title: string): Hit => ({
  hubId: 'timers',
  hubLabel: 'hub.timers',
  title,
  path: `/timers?timer=${encodeURIComponent(title)}`,
  actions: [{ id: 'play', ref: '1:0:0' }],
})

async function openPalette(locale: 'en' | 'de' | 'it' = 'en') {
  setActivePinia(createPinia())
  const i18n = createI18n({ legacy: false, locale, fallbackLocale: 'en', missingWarn: false, fallbackWarn: false, messages: { en, de, it: it_ } })
  const w = mount(SearchPalette, { global: { plugins: [i18n] }, attachTo: document.body })
  document.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true }))
  await flushPromises()
  return w
}
type W = Awaited<ReturnType<typeof openPalette>>
const typeNow = (w: W, text: string) => w.find('input').setValue(text)
const settle = () => vi.advanceTimersByTimeAsync(200)
const rowLabels = (w: W) => w.findAll('[data-row]').map((b) => b.text())

beforeEach(() => {
  vi.useFakeTimers()
  asked.length = 0
  pushed.length = 0
})
afterEach(() => {
  vi.useRealTimers()
  document.body.innerHTML = ''
})

describe('SearchPalette: rows of the previous query (W56)', () => {
  it('drops the old rows and their actions at the first keystroke, even before the debounce is over', async () => {
    const w = await openPalette()
    await typeNow(w, 'test')
    await settle()
    asked[0].resolve({ results: [timer('Testsignal')], late: [] })
    await flushPromises()
    expect(rowLabels(w).join('|')).toContain('Testsignal')
    expect(w.find('[data-action="play"]').exists()).toBe(true)

    await typeNow(w, 'testx') // nothing is asked yet: the debounce is running
    expect(asked).toHaveLength(1)
    expect(rowLabels(w).join('|')).not.toContain('Testsignal')
    expect(w.find('[data-action="play"]').exists()).toBe(false)
    expect(w.find('[data-test="searching"]').text()).toBe(en.search.loading)
    expect(w.find('[data-test="no-quick-match"]').exists()).toBe(false)
  })

  it('Enter during the wait opens only the page of all results for the current text, never the old hit', async () => {
    const w = await openPalette()
    await typeNow(w, 'test')
    await settle()
    asked[0].resolve({ results: [timer('Testsignal')], late: [] })
    await flushPromises()
    await typeNow(w, 'testx')
    await w.find('[role="dialog"]').trigger('keydown', { key: 'Enter' })
    expect(pushed).toEqual(['/search?q=testx'])
  })

  it('an old answer arriving after a newer one leaves no rows and no actions of the old query', async () => {
    const w = await openPalette()
    await typeNow(w, 'test')
    await settle()
    await typeNow(w, 'testx')
    await settle()
    expect(asked.map((a) => a.q)).toEqual(['test', 'testx'])
    asked[1].resolve({ results: [], late: [] })
    await flushPromises()
    asked[0].resolve({ results: [timer('Testsignal')], late: [] })
    await flushPromises()
    expect(rowLabels(w).join('|')).not.toContain('Testsignal')
    expect(w.find('[data-action="play"]').exists()).toBe(false)
    expect(w.find('[data-test="searching"]').exists()).toBe(false)
    expect(w.find('[data-test="no-quick-match"]').exists()).toBe(true)
  })

  it('shows progress in German and Italian as well', async () => {
    for (const [loc, text] of [['de', de.search.loading], ['it', it_.search.loading]] as const) {
      const w = await openPalette(loc)
      await typeNow(w, 'abc')
      expect(w.find('[data-test="searching"]').text()).toBe(text)
      w.unmount()
      document.body.innerHTML = ''
    }
  })
})

describe('SearchPalette: a slow source that fails (W58)', () => {
  it('keeps the hits already received and says some sources could not be reached', async () => {
    const w = await openPalette()
    await typeNow(w, 'test')
    await settle()
    asked[0].resolve({ results: [timer('Testsignal')], late: ['guide'] })
    await flushPromises()
    expect(asked[1].opt).toEqual({ hubs: ['guide'] })
    expect(w.find('[data-test="searching"]').exists()).toBe(true)
    asked[1].reject(new Error('503'))
    await flushPromises()
    expect(rowLabels(w).join('|')).toContain('Testsignal')
    expect(w.find('[data-test="some-failed"]').text()).toBe(en.search.someFailed)
    expect(w.find('[data-test="searching"]').exists()).toBe(false)
    expect(w.find('[data-test="quick-failed"]').exists()).toBe(false)
  })

  it('a late answer or failure of the slow source for an older query changes nothing', async () => {
    const w = await openPalette()
    await typeNow(w, 'test')
    await settle()
    asked[0].resolve({ results: [timer('Testsignal')], late: ['guide'] })
    await flushPromises()
    await typeNow(w, 'other')
    await settle()
    asked[2].resolve({ results: [timer('Other')], late: [] })
    await flushPromises()
    asked[1].reject(new Error('503'))
    await flushPromises()
    expect(rowLabels(w).join('|')).toContain('Other')
    expect(w.find('[data-test="some-failed"]').exists()).toBe(false)
    asked[1].resolve({ results: [{ hubId: 'guide', hubLabel: 'Guide', title: 'Late old', path: '/guide' }] })
    await flushPromises()
    expect(rowLabels(w).join('|')).not.toContain('Late old')
  })

  it('a failed first request is still the "search did not work" state with retry (F-087)', async () => {
    const w = await openPalette()
    await typeNow(w, 'test')
    await settle()
    asked[0].reject(new Error('502'))
    await flushPromises()
    expect(w.find('[data-test="quick-failed"]').exists()).toBe(true)
    expect(w.find('[data-test="some-failed"]').exists()).toBe(false)
    await w.find('[data-test="quick-retry"]').trigger('click')
    await settle()
    expect(asked).toHaveLength(2)
    expect(w.find('[data-test="quick-failed"]').exists()).toBe(false)
  })
})
